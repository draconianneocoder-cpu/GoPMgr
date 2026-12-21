// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

// Package supervisor owns local worker process lifecycles.
package supervisor

import (
	"errors"
	"fmt"
	"os"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"gopmgr/internal/interop/ipc"
)

// P04-D4 engineering budgets. Final values depend on representative hardware.
const (
	shutdownGrace = time.Second
	shutdownBound = 2 * time.Second
	// A requested shutdown ends the diagnostic drain this long before its
	// deadline, so the waiting caller receives the drain error itself.
	diagnosticMargin = 250 * time.Millisecond
)

var errWorkerUnhealthy = errors.New("worker plugin unhealthy")

type supervisor struct {
	mu   sync.Mutex
	runs map[*worker]struct{}
}

// workerLaunch is supplied by trusted host code. Executable provenance and
// construction of fixed worker arguments belong to the verified launcher.
type workerLaunch struct {
	pluginID  string
	path      string
	argv      []string
	dir       string
	bootstrap bootstrapIdentity
}

type workerProcess interface {
	observeExit() error
	terminate() error
	reap() (*os.ProcessState, error)
}

type worker struct {
	supervisor  *supervisor
	pluginID    string
	endpoint    ipc.Endpoint
	diagnostics *workerDiagnostics
	stop        chan struct{}
	done        chan struct{}

	// deadline and unhealthy are guarded by supervisor.mu.
	deadline  time.Time
	unhealthy bool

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

func (s *supervisor) start(transport ipc.Transport, launch workerLaunch) (*worker, error) {
	run, err := s.reserve(launch.pluginID)
	if err != nil {
		return nil, err
	}
	endpoint, err := transport.Listen()
	if err != nil {
		run.finish(false)
		return nil, fmt.Errorf("create worker endpoint: %w", err)
	}
	run.endpoint = endpoint
	expires := time.Now().Add(bootstrapLifetime)
	frame, err := encodeBootstrap(launch.bootstrap, endpoint.Descriptor(), expires)
	if err != nil {
		closeErr := closeAdmission(endpoint)
		run.finish(false)
		return nil, errors.Join(err, closeErr)
	}
	defer clear(frame)
	diagnostics, err := openWorkerDiagnostics()
	if err != nil {
		closeErr := closeAdmission(endpoint)
		run.finish(false)
		return nil, errors.Join(err, closeErr)
	}
	reader, writer, err := os.Pipe()
	if err != nil {
		cleanupErr := errors.Join(closeAdmission(endpoint), diagnostics.closeUnused())
		run.finish(false)
		return nil, errors.Join(fmt.Errorf("open worker bootstrap pipe: %w", err), cleanupErr)
	}
	stdio := [3]*os.File{reader, diagnostics.stdout.writer, diagnostics.stderr.writer}
	process, err := startProcess(launch.path, launch.argv, launch.dir, stdio)
	readCloseErr := reader.Close()
	if err != nil {
		cleanupErr := errors.Join(readCloseErr, writer.Close(), closeAdmission(endpoint), diagnostics.closeUnused())
		run.finish(false)
		return nil, errors.Join(err, cleanupErr)
	}
	run.diagnostics = diagnostics
	err = errors.Join(readCloseErr, diagnostics.start())
	if err == nil {
		err = endpoint.Expect(process.pid())
	}
	if err == nil {
		err = sendBootstrap(writer, frame, expires)
	}
	err = errors.Join(err, writer.Close())
	if err == nil {
		// This final admission check commits publication. A quarantine that
		// began during setup therefore aborts the unpublished child.
		s.mu.Lock()
		if s.isUnhealthy(launch.pluginID) {
			err = errWorkerUnhealthy
		}
		s.mu.Unlock()
	}
	if err != nil {
		run.requestShutdown()
		go run.own(process, true)
		return nil, errors.Join(fmt.Errorf("prepare worker admission: %w", err), run.shutdown())
	}
	go run.own(process, false)
	return run, nil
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
		return errWorkerUnhealthy
	}
}

func (w *worker) requestShutdown() time.Time {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.deadline.IsZero() {
		w.deadline = time.Now().Add(shutdownBound)
		close(w.stop)
	}
	return w.deadline
}

func (w *worker) own(process workerProcess, abortStartup bool) {
	// The observer keeps the leader waitable. This owner alone can reap,
	// and joins the observation before doing so.
	exited := make(chan error, 1)
	go func() { exited <- process.observeExit() }()

	observed := false
	var observeErr error
	if !abortStartup {
		observed, observeErr = w.waitForGrace(exited)
	}
	// Prefer a result already available at escalation or startup abort.
	if !observed {
		select {
		case observeErr = <-exited:
			observed = true
		default:
		}
	}
	w.escalated = !abortStartup && !observed
	var terminateErr error
	if errors.Is(observeErr, unix.ECHILD) {
		w.markUnhealthy()
	} else {
		terminateErr = process.terminate()
		if terminateErr != nil {
			w.markUnhealthy()
		}
	}
	closeErr := closeAdmission(w.endpoint)
	if !observed {
		observeErr = <-exited
	}
	// No other part of the host may reap this child. If ownership has
	// nevertheless been lost, its numeric process ID is no longer ours.
	var reapErr error
	if !errors.Is(observeErr, unix.ECHILD) {
		w.state, reapErr = process.reap()
	}
	var diagnosticErr error
	// start always attaches diagnostics; only tests that own a simulated
	// process without pipes leave them nil.
	if w.diagnostics != nil {
		w.supervisor.mu.Lock()
		deadline := w.deadline
		w.supervisor.mu.Unlock()
		if deadline.IsZero() {
			deadline = time.Now().Add(shutdownBound - shutdownGrace)
		} else {
			deadline = deadline.Add(-diagnosticMargin)
		}
		w.stdout, w.stderr, diagnosticErr = w.diagnostics.finish(deadline)
	}
	var startupErr error
	if reapErr == nil && w.state != nil {
		startupErr = bootstrapExitFailure(w.state.ExitCode())
	}
	w.err = errors.Join(startupErr, terminateErr, closeErr, observeErr, reapErr, diagnosticErr)
	lost := terminateErr != nil || reapErr != nil || errors.Is(observeErr, unix.ECHILD)
	outputHeld := w.diagnostics != nil && (!w.stdout.complete || !w.stderr.complete)
	w.finish(lost || outputHeld)
	// Whatever still holds the output outlived containment. The caller has its
	// result; this owner stays to end the quarantine once the output closes,
	// or until the host exits.
	if outputHeld && w.diagnostics.waitClosed(w.stdout, w.stderr) && !lost {
		w.endQuarantine()
	}
}

// waitForGrace reports whether the observer finished before escalation.
func (w *worker) waitForGrace(exited <-chan error) (bool, error) {
	select {
	case err := <-exited:
		return true, err
	case <-w.stop:
	}
	w.supervisor.mu.Lock()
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

func (w *worker) markUnhealthy() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.unhealthy = true
}

func (w *worker) endQuarantine() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	delete(w.supervisor.runs, w)
}

func (w *worker) finish(unhealthy bool) {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.unhealthy = unhealthy
	if !unhealthy {
		delete(w.supervisor.runs, w)
	}
	close(w.done)
}
