// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

// Package supervisor owns local worker process lifecycles.
package supervisor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"syscall"
	"time"

	"gopmgr/internal/interop/ipc"
	"gopmgr/internal/interop/registry"
)

// P04-D4 engineering budgets. Final values depend on representative hardware.
const (
	shutdownGrace = time.Second
	shutdownBound = 2 * time.Second
	// A requested shutdown ends the diagnostic drain this long before its
	// deadline, so the waiting caller receives the drain error itself.
	diagnosticMargin = 250 * time.Millisecond
)

var (
	errWorkerUnhealthy = errors.New("worker plugin unhealthy")
	// Nothing is wrong with the plugin or its input: a slot is free again once
	// another worker is gone.
	errWorkerCapacity = errors.New("worker limit reached")
)

type supervisor struct {
	// maxWorkers is fixed before the first launch. Without it, no worker
	// starts.
	maxWorkers int

	mu sync.Mutex
	// A run stays here, and counts against maxWorkers, until its worker is
	// reaped and the worker's output has closed.
	runs map[*worker]struct{}
	// Closed when a run is removed. Nil if no job has waited since.
	freed chan struct{}
}

// workerLaunch says how to start a worker. newLaunch makes one from a release.
type workerLaunch struct {
	pluginID  string
	limits    registry.Limits
	verify    func() error // Runs before every start. Without it, none happens.
	path      string
	argv      []string
	bootstrap bootstrapIdentity
}

func (l workerLaunch) checkFiles() error {
	if l.verify == nil {
		return errors.New("worker has no file check")
	}
	return l.verify()
}

type workerProcess interface {
	observeExit() error
	terminate() error
	reap() (*os.ProcessState, error)
	memoryUse() (int64, error)
}

type worker struct {
	supervisor  *supervisor
	pluginID    string
	identity    bootstrapIdentity
	endpoint    ipc.Endpoint
	diagnostics *workerDiagnostics
	limits      registry.Limits
	scratch     string
	stop        chan struct{}
	done        chan struct{}

	// Shutdown and bootstrap state are guarded by supervisor.mu.
	deadline          time.Time
	cancelDeadline    time.Time // Set by a cancel command; see startGrace.
	unhealthy         bool
	bootstrap         *[32]byte
	bootstrapExpiry   time.Time
	bootstrapTimer    *time.Timer // Non-nil until startup completes or is revoked.
	bootstrapTimedOut bool
	bootstrapReady    bool  // Exit codes 20 and 24 are reserved until READY.
	settled           bool  // The host has the job's final result.
	enforced          error // Why the owner ended the worker; see enforce.
	exceeded          Resource
	leftOverMemory    bool  // It left by itself after passing its memory limit.
	deleteErr         error // Why the last attempt to delete scratch failed.
	scratchErr        error // Set if scratch was still there at the deadline.

	steps []startedStep // What the owner did last, under the same lock; see enter.

	// Written by the owner, read after done is closed.
	state     *os.ProcessState
	err       error
	escalated bool
	stdout    diagnosticCounts
	stderr    diagnosticCounts
}

func (s *supervisor) reserve(pluginID string) (*worker, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.isUnhealthy(pluginID) {
		return nil, errWorkerUnhealthy
	}
	if len(s.runs) >= s.maxWorkers {
		return nil, errWorkerCapacity
	}
	if s.runs == nil {
		s.runs = make(map[*worker]struct{})
	}
	run := &worker{supervisor: s, pluginID: pluginID, stop: make(chan struct{}), done: make(chan struct{})}
	s.runs[run] = struct{}{}
	return run, nil
}

func (s *supervisor) isUnhealthy(pluginID string) bool {
	now := time.Now()
	for run := range s.runs {
		if run.pluginID == pluginID && (run.unhealthy || (!run.deadline.IsZero() && !now.Before(run.deadline))) {
			return true
		}
	}
	return false
}

// reserveWhenFree waits up to limit for a slot, or until ctx ends. A lost
// worker keeps its slot until the host restarts, so the wait must end.
func (s *supervisor) reserveWhenFree(ctx context.Context, pluginID string, limit time.Duration) (*worker, error) {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	for expired := false; ; {
		// Taken before the attempt, so a slot freed after it is not missed.
		freed := s.slotFreed()
		run, err := s.reserve(pluginID)
		if expired || !errors.Is(err, errWorkerCapacity) {
			return run, err
		}
		select {
		case <-freed:
		case <-timer.C:
			// One last attempt also reports a quarantine that began meanwhile.
			expired = true
		case <-ctx.Done():
			return nil, errors.Join(err, context.Cause(ctx))
		}
	}
}

func (s *supervisor) slotFreed() <-chan struct{} {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.freed == nil {
		s.freed = make(chan struct{})
	}
	return s.freed
}

// start launches one worker once it has a slot. Its error is a *Failure.
func (s *supervisor) start(ctx context.Context, slotWait time.Duration, transport ipc.Transport, launch workerLaunch) (*worker, error) {
	run, err := s.reserveWhenFree(ctx, launch.pluginID, slotWait)
	if err == nil {
		run, err = s.launch(run, transport, launch)
	}
	return run, launchFailure(err)
}

func (s *supervisor) launch(run *worker, transport ipc.Transport, launch workerLaunch) (*worker, error) {
	run.limits = launch.limits
	err := checkLimits(run.limits)
	if err == nil {
		err = launch.checkFiles()
	}
	if err != nil {
		run.finish(false)
		return nil, err
	}
	if err := run.openScratch(); err != nil {
		run.finish(false)
		return nil, err
	}
	endpoint, err := transport.Listen()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: %w", workerEndpointFailed, err), run.releaseUnstarted())
	}
	run.endpoint = endpoint
	run.identity = launch.bootstrap
	expires := time.Now().Add(bootstrapLifetime)
	// The wire deadline has millisecond precision. Keep the monotonic
	// deadline while aligning both sides to that same boundary.
	expires = expires.Add(-time.Duration(expires.Nanosecond() % int(time.Millisecond)))
	frame, credential, err := prepareBootstrap(launch.bootstrap, endpoint.Descriptor(), expires)
	if err != nil {
		return nil, errors.Join(err, closeAdmission(endpoint), run.releaseUnstarted())
	}
	defer clear(frame)
	defer func() {
		if credential != nil {
			clear(credential[:])
		}
	}()
	diagnostics, err := openWorkerDiagnostics()
	if err != nil {
		return nil, errors.Join(err, closeAdmission(endpoint), run.releaseUnstarted())
	}
	reader, writer, err := openWorkerInput()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("open worker bootstrap pipe: %w", err),
			closeAdmission(endpoint), diagnostics.closeUnused(), run.releaseUnstarted())
	}
	stdio := [3]*os.File{reader, diagnostics.stdout.writer, diagnostics.stderr.writer}
	process, err := startProcess(launch.path, launch.argv, run.scratch, run.limits.Memory, stdio)
	readCloseErr := reader.Close()
	if err != nil {
		return nil, errors.Join(fmt.Errorf("%w: %w", workerProcessFailed, err), readCloseErr, writer.Close(),
			closeAdmission(endpoint), diagnostics.closeUnused(), run.releaseUnstarted())
	}
	run.diagnostics = diagnostics
	err = errors.Join(readCloseErr, diagnostics.start())
	if err == nil {
		err = endpoint.Expect(process.pid())
	}
	if err == nil {
		err = sendBootstrap(writer, frame, expires)
	}
	clear(frame)
	err = errors.Join(err, writer.Close())
	if err == nil {
		// This final admission check commits publication. A quarantine that
		// began during setup therefore aborts the unpublished child.
		s.mu.Lock()
		switch {
		case s.isUnhealthy(launch.pluginID):
			err = errWorkerUnhealthy
		case !time.Now().Before(expires):
			err = errBootstrapExpired
		default:
			run.retainBootstrapCredentialLocked(credential, expires)
			credential = nil
		}
		s.mu.Unlock()
	}
	if err != nil {
		clear(credential[:])
		credential = nil
		run.requestShutdown()
		go run.own(process, true)
		if !errors.Is(err, errWorkerUnhealthy) {
			// A quarantined plugin must not look like a launch worth retrying.
			err = fmt.Errorf("%w: %w", workerAdmissionFailed, err)
		}
		return nil, run.reportQuarantine(errors.Join(err, run.shutdown()))
	}
	go run.own(process, false)
	return run, nil
}

// claimBootstrapCredential transfers the key to trusted session code once.
// The caller owns clearing the returned buffer when the handshake ends.
// Taking the key leaves the startup deadline armed.
func (w *worker) claimBootstrapCredential() *[32]byte {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.bootstrap == nil {
		return nil
	}
	if !time.Now().Before(w.bootstrapExpiry) {
		w.expireBootstrapLocked()
		return nil
	}
	credential := w.bootstrap
	w.bootstrap = nil
	return credential
}

// confirmBootstrapReady commits startup after the caller verifies READY
// on the admitted stream. It races expiry and shutdown under supervisor.mu.
func (w *worker) confirmBootstrapReady(ctx context.Context, handshakeDeadline time.Time) bool {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.bootstrapTimer == nil {
		return false
	}
	now := time.Now()
	if !now.Before(w.bootstrapExpiry) {
		w.expireBootstrapLocked()
		return false
	}
	if w.bootstrap != nil || !now.Before(handshakeDeadline) || ctx.Err() != nil {
		return false
	}
	w.retireBootstrapLocked()
	w.bootstrapReady = true
	return true
}

// A worker is published once. The callback may race completion or early
// shutdown, which retire the timer under the same lock.
func (w *worker) retainBootstrapCredentialLocked(credential *[32]byte, expires time.Time) {
	w.bootstrap = credential
	w.bootstrapExpiry = expires
	w.bootstrapTimer = time.AfterFunc(time.Until(expires), func() {
		w.supervisor.mu.Lock()
		defer w.supervisor.mu.Unlock()
		w.expireBootstrapLocked()
	})
}

func (w *worker) expireBootstrapLocked() {
	if w.bootstrapTimer == nil {
		return
	}
	w.bootstrapTimedOut = true
	// A delayed callback or late detection does not extend the shutdown budget.
	w.beginShutdownLocked(w.bootstrapExpiry.Add(shutdownBound))
}

func (w *worker) retireBootstrapLocked() {
	if w.bootstrap != nil {
		clear(w.bootstrap[:])
		w.bootstrap = nil
	}
	if w.bootstrapTimer != nil {
		w.bootstrapTimer.Stop()
		w.bootstrapTimer = nil
	}
}

// shutdown waits for at most the remainder of the shared caller budget.
// The caller cancels any admitted RPC stream before requesting shutdown.
func (w *worker) shutdown() error {
	select {
	case <-w.done:
		return w.err
	default:
	}
	deadline := w.requestShutdown()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-w.done:
		return w.err
	case <-timer.C:
		return w.unfinishedCleanup()
	}
}

func (w *worker) requestShutdown() time.Time {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.deadline.IsZero() {
		now := time.Now()
		if w.bootstrapTimer != nil && !now.Before(w.bootstrapExpiry) {
			w.expireBootstrapLocked()
		} else {
			w.beginShutdownLocked(now.Add(shutdownBound))
		}
	}
	return w.deadline
}

// startGrace gives a worker that is told to cancel the usual time to leave.
// The session goes on meanwhile, so that the worker can answer, and the
// limits still apply. When the time is up, or the session ends earlier, the
// shutdown keeps the deadline that was set here.
func (w *worker) startGrace() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.settled || !w.deadline.IsZero() || !w.cancelDeadline.IsZero() {
		return
	}
	w.cancelDeadline = time.Now().Add(shutdownBound)
	time.AfterFunc(shutdownGrace, func() {
		w.supervisor.mu.Lock()
		defer w.supervisor.mu.Unlock()
		if w.deadline.IsZero() && !w.cancelDeadline.IsZero() {
			w.beginShutdownLocked(w.cancelDeadline)
		}
	})
}

func (w *worker) beginShutdownLocked(deadline time.Time) {
	if !w.cancelDeadline.IsZero() && w.cancelDeadline.Before(deadline) {
		deadline = w.cancelDeadline
	}
	w.retireBootstrapLocked()
	w.deadline = deadline
	close(w.stop)
}

func (w *worker) own(process workerProcess, abortStartup bool) {
	// The observer keeps the leader waitable. This owner alone can reap,
	// and joins the observation before doing so.
	exited := make(chan error, 1)
	go func() {
		err := process.observeExit()
		w.supervisor.mu.Lock()
		w.retireBootstrapLocked()
		w.supervisor.mu.Unlock()
		exited <- err
	}()

	observed := false
	var observeErr error
	if !abortStartup {
		observed, observeErr = w.waitForGrace(process, exited)
	}
	// Prefer a result already available at escalation or startup abort.
	if !observed {
		select {
		case observeErr = <-exited:
			observed = true
		default:
		}
	}
	if observed && observeErr == nil {
		// Windows refuses memory above its cap. A worker that fails over that
		// has left, but the job still knows the most it asked for.
		w.enter(stepLastUse)
		used, err := process.memoryUse()
		w.leftOverMemory = err == nil && used > w.limits.Memory
	}
	w.escalated = !abortStartup && !observed && w.enforced == nil
	var terminateErr error
	if errors.Is(observeErr, syscall.ECHILD) {
		w.markUnhealthy()
	} else {
		w.enter(stepTerminate)
		terminateErr = process.terminate()
		if terminateErr != nil {
			w.markUnhealthy()
		}
	}
	w.enter(stepAdmission)
	closeErr := closeAdmission(w.endpoint)
	if !observed {
		w.enter(stepExit)
		observeErr = <-exited
	}
	// No other part of the host may reap this child. If ownership has
	// nevertheless been lost, its numeric process ID is no longer ours.
	var reapErr error
	if !errors.Is(observeErr, syscall.ECHILD) {
		w.enter(stepReap)
		w.state, reapErr = process.reap()
	}
	deleted := w.deleteScratch()
	w.supervisor.mu.Lock()
	deadline := w.deadline
	w.supervisor.mu.Unlock()
	if deadline.IsZero() {
		deadline = time.Now().Add(shutdownBound - shutdownGrace)
	} else {
		deadline = deadline.Add(-diagnosticMargin)
	}
	var diagnosticErr error
	// start always attaches diagnostics; only tests that own a simulated
	// process without pipes leave them nil.
	if w.diagnostics != nil {
		w.enter(stepOutput)
		w.stdout, w.stderr, diagnosticErr = w.diagnostics.finish(deadline)
	}
	// Exit observation has revoked admission to the key and joined the
	// observer above. Neither the timeout cause nor readiness can change.
	var startupErr error
	if reapErr == nil && w.state != nil && !w.bootstrapReady {
		startupErr = bootstrapExitFailure(w.state.ExitCode())
	}
	if w.bootstrapTimedOut {
		startupErr = errors.Join(startupErr, errBootstrapExpired)
	}
	if w.enforced != nil && w.exceeded != ResourceNone && !w.bootstrapReady {
		startupErr = errors.Join(startupErr, workerOverLimitEarly)
	}
	w.err = errors.Join(startupErr, w.enforced, terminateErr, closeErr, observeErr, reapErr, diagnosticErr)
	lost := terminateErr != nil || reapErr != nil || errors.Is(observeErr, syscall.ECHILD)
	outputHeld := w.diagnostics != nil && (!w.stdout.complete || !w.stderr.complete)
	// The drain may have used up the time, or the worker may have come back
	// late. Deleting usually takes less than the rest of the caller's margin.
	if soonest := time.Now().Add(diagnosticMargin / 2); deadline.Before(soonest) {
		deadline = soonest
	}
	w.enter(stepScratch)
	scratchHeld := !closedBy(deleted, deadline)
	if scratchHeld {
		w.noteScratchHeld()
	}
	w.finish(lost || outputHeld || scratchHeld)
	// Whatever still holds the output outlived containment. The caller has its
	// result; this owner stays to end the quarantine once the output has closed
	// and the scratch directory is gone, or until the host exits.
	released := !outputHeld || w.diagnostics.waitClosed(w.stdout, w.stderr)
	<-deleted
	if outputHeld {
		<-w.deleteScratch() // What held the output could still write.
	}
	if (outputHeld || scratchHeld) && released && !lost {
		w.endQuarantine()
	}
}

func closedBy(done <-chan struct{}, deadline time.Time) bool {
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-done:
		return true
	case <-timer.C:
		return false
	}
}

// waitForGrace reports whether the observer finished before escalation. Until
// shutdown begins it also holds the worker to its limits. A worker that breaks
// them gets no grace.
func (w *worker) waitForGrace(process workerProcess, exited <-chan error) (bool, error) {
	measure := time.NewTimer(limitInterval)
	defer measure.Stop()
	var watch limitWatch
	w.enter(stepRunning)
	for running := true; running; {
		select {
		case err := <-exited:
			return true, err
		case <-w.stop:
			running = false
		case <-measure.C:
			w.enter(stepMeasure)
			if w.overLimit(process, &watch) {
				return false, nil
			}
			w.enter(stepRunning)
			measure.Reset(limitInterval)
		}
	}
	w.supervisor.mu.Lock()
	w.enterLocked(stepGrace)
	graceEnd := w.deadline.Add(shutdownGrace - shutdownBound)
	w.supervisor.mu.Unlock()
	timer := time.NewTimer(time.Until(graceEnd))
	defer timer.Stop()
	select {
	case err := <-exited:
		return true, err
	case <-timer.C:
		return false, nil
	}
}

func closeAdmission(endpoint ipc.Endpoint) error {
	if err := endpoint.Close(); err != nil {
		return fmt.Errorf("close worker admission: %w", err)
	}
	return nil
}

// reportQuarantine adds the quarantine to a startup failure that left one
// behind. On its own the failure allows a retry, which would be refused.
func (w *worker) reportQuarantine(err error) error {
	var startup workerStartupFailure
	if !errors.As(err, &startup) || errors.Is(err, errWorkerUnhealthy) {
		return err
	}
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.unhealthy {
		err = errors.Join(errWorkerUnhealthy, err)
	}
	return err
}

func (w *worker) markUnhealthy() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.unhealthy = true
}

func (w *worker) endQuarantine() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.releaseSlotLocked()
}

// releaseSlotLocked wakes every waiting job. They compete for the slot again.
func (w *worker) releaseSlotLocked() {
	delete(w.supervisor.runs, w)
	if w.supervisor.freed != nil {
		close(w.supervisor.freed)
		w.supervisor.freed = nil
	}
}

func (w *worker) finish(unhealthy bool) {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.unhealthy = unhealthy
	w.enterLocked(stepFinished)
	if !unhealthy {
		w.releaseSlotLocked()
	}
	close(w.done)
}
