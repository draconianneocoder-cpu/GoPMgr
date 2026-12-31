// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"crypto/sha256"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
	"gopmgr/internal/interop/registry"
)

func connectTestWorker() int {
	bootstrap := readFixtureBootstrap()
	if bootstrap == nil {
		return 80
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := dialFixture(ctx, bootstrap.Address)
	if err != nil {
		return 81
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return 82
	}
	digest := sha256.Sum256(bootstrap.Credential)
	clear(bootstrap.Credential)
	if _, err := conn.Write(digest[:]); err != nil {
		return 83
	}
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		return 84
	}
	return 21
}

func TestSupervisorRegistersNativeWorkerAndClosesAdmission(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	launch := makeWorkerLaunch(t, "worker-test-connect")
	run, err := owner.start(t.Context(), 0, fixtureTransport, launch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	descriptor := run.endpoint.Descriptor()
	type acceptance struct {
		conn net.Conn
		err  error
	}
	accepted := make(chan acceptance)
	stopAccept := make(chan struct{})
	defer close(stopAccept)
	go func() {
		conn, err := run.endpoint.Listener().Accept()
		select {
		case accepted <- acceptance{conn: conn, err: err}:
		case <-stopAccept:
			if conn != nil {
				_ = conn.Close()
			}
		}
	}()
	select {
	case result := <-accepted:
		if result.err != nil {
			t.Fatal(result.err)
		}
		conn := result.conn
		defer func() { _ = conn.Close() }()
		if err := conn.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
			t.Fatal(err)
		}
		var childDigest [sha256.Size]byte
		if _, err := io.ReadFull(conn, childDigest[:]); err != nil {
			t.Fatalf("read fixture credential digest: %v", err)
		}
		claims := make(chan *[32]byte, 2)
		start := make(chan struct{})
		for range 2 {
			go func() {
				<-start
				claims <- run.claimBootstrapCredential()
			}()
		}
		close(start)
		claimed := 0
		for range 2 {
			if key := <-claims; key != nil {
				matches := sha256.Sum256(key[:]) == childDigest
				clear(key[:])
				if !matches {
					t.Error("host credential differed from the private startup frame")
				}
				claimed++
			}
		}
		if claimed != 1 {
			t.Fatalf("concurrent claims succeeded %d times, want exactly one", claimed)
		}
		if err := conn.Close(); err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("native worker was not admitted")
	}
	if err := run.shutdown(); err != nil {
		t.Fatal(err)
	}
	if run.state.ExitCode() != 21 || run.escalated {
		t.Fatalf("graceful worker status = %v, escalated = %v", run.state, run.escalated)
	}
	requireEndpointGone(t, descriptor.Address)
}

func TestSupervisorLimitsParallelWorkers(t *testing.T) {
	const limit = 3
	owner := supervisor{maxWorkers: limit}
	type attempt struct {
		transport *capturingTransport
		run       *worker
		err       error
	}
	attempts := make(chan attempt)
	begin := make(chan struct{})
	for range limit + 2 {
		launch := makeWorkerLaunch(t, "worker-test-connect")
		go func() {
			<-begin
			transport := &capturingTransport{Transport: fixtureTransport}
			run, err := owner.start(t.Context(), 0, transport, launch)
			attempts <- attempt{transport: transport, run: run, err: err}
		}()
	}
	close(begin)
	var started []attempt
	for range limit + 2 {
		result := <-attempts
		if result.err == nil {
			t.Cleanup(func() { _ = result.run.shutdown() })
			started = append(started, result)
			continue
		}
		if !errors.Is(result.err, errWorkerCapacity) || result.transport.endpoint != nil {
			t.Errorf("launch beyond the limit = %v, opened endpoint %v", result.err, result.transport.endpoint)
		}
	}
	if len(started) != limit || t.Failed() {
		t.Fatalf("%d workers started at once, want %d", len(started), limit)
	}

	crashed, stopped, sibling := started[0], started[1], started[2]
	process, err := os.FindProcess(crashed.transport.expectedPID)
	if err != nil {
		t.Fatal(err)
	}
	if err := process.Kill(); err != nil {
		t.Fatal(err)
	}
	select {
	case <-crashed.run.done:
	case <-time.After(5 * time.Second):
		t.Fatal("crashed worker was not cleaned up")
	}
	requireOneFreeSlot(t, &owner)
	_ = stopped.run.shutdown()
	requireOneFreeSlot(t, &owner)
	for _, ended := range []attempt{crashed, stopped} {
		// Output that ends while a sibling runs shows that the sibling did not
		// inherit it.
		if ended.run.err != nil || !ended.run.stdout.complete || !ended.run.stderr.complete {
			t.Fatalf("ended worker: stdout = %+v, stderr = %+v, error %v", ended.run.stdout, ended.run.stderr, ended.run.err)
		}
		requireProcessGone(t, ended.transport.expectedPID)
		requireEndpointGone(t, ended.transport.endpoint.Descriptor().Address)
	}

	// The fixture exits with 21 only after its own connection closes normally.
	conn, err := sibling.run.endpoint.Listener().Accept()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, make([]byte, sha256.Size)); err != nil {
		t.Errorf("read from the surviving worker: %v", err)
	}
	if err := errors.Join(conn.Close(), sibling.run.shutdown()); err != nil {
		t.Fatal(err)
	}
	if sibling.run.state.ExitCode() != 21 {
		t.Fatalf("surviving worker status = %v", sibling.run.state)
	}
	requireProcessGone(t, sibling.transport.expectedPID)
	requireEndpointGone(t, sibling.transport.endpoint.Descriptor().Address)
}

// requireOneFreeSlot also takes the slot, so each call needs one more to have
// been released.
func requireOneFreeSlot(t *testing.T, owner *supervisor) {
	t.Helper()
	if _, err := owner.reserve("replacement"); err != nil {
		t.Fatalf("launch after a worker ended = %v", err)
	}
	if _, err := owner.reserve("replacement"); !errors.Is(err, errWorkerCapacity) {
		t.Fatalf("launch beyond the limit = %v", err)
	}
}

func TestSupervisorWithoutLimitRefusesLaunch(t *testing.T) {
	var owner supervisor
	if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerCapacity) {
		t.Fatalf("launch without a worker limit = %v", err)
	}
	owner.maxWorkers = 1
	for name, limits := range map[string]registry.Limits{
		"scratch": {Memory: fixtureLimits.Memory},
		"memory":  {Scratch: fixtureLimits.Scratch},
	} {
		launch := makeWorkerLaunch(t, "worker-test-connect")
		launch.limits = limits
		run, err := owner.start(t.Context(), 0, fixtureTransport, launch)
		if run != nil || !isFailure(err, FailureHost) || len(owner.runs) != 0 {
			t.Fatalf("launch without a %s limit = %v, %v with %d slots taken", name, run, err, len(owner.runs))
		}
	}
}

// Waiting ends when a slot comes free, at the limit, or when the caller stops.
// A lost worker never frees its slot, so the limit is the only way out then.
func TestSupervisorWaitsForFreeSlot(t *testing.T) {
	const limit = 10 * time.Second
	stale := errors.New("fixture stale session")
	for name, tc := range map[string]struct {
		after  time.Duration // When act runs.
		act    func(holder *worker, cancel context.CancelCauseFunc)
		caller time.Duration // The caller's own deadline, if any.
		want   error         // Nil if the job gets the slot.
		waited time.Duration
	}{
		"worker ends": {after: 3 * time.Second, waited: 3 * time.Second,
			act: func(holder *worker, _ context.CancelCauseFunc) { holder.finish(false) }},
		"quarantine ends": {after: 3 * time.Second, waited: 4 * time.Second,
			act: func(holder *worker, _ context.CancelCauseFunc) {
				holder.finish(true)
				time.Sleep(time.Second)
				holder.endQuarantine()
			}},
		"slot stays taken": {want: errWorkerCapacity, waited: limit},
		"caller cancels": {after: 3 * time.Second, want: stale, waited: 3 * time.Second,
			act: func(_ *worker, cancel context.CancelCauseFunc) { cancel(stale) }},
		"caller deadline": {caller: 2 * time.Second, want: errWorkerCapacity, waited: 2 * time.Second},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := supervisor{maxWorkers: 1}
				holder, err := owner.reserve("holder")
				if err != nil {
					t.Fatal(err)
				}
				ctx, cancel := context.WithCancelCause(t.Context())
				defer cancel(nil)
				if tc.caller != 0 {
					timed, stop := context.WithTimeout(ctx, tc.caller)
					defer stop()
					ctx = timed
				}
				if tc.act != nil {
					go func() {
						time.Sleep(tc.after)
						tc.act(holder, cancel)
					}()
				}
				began := time.Now()
				run, err := owner.reserveWhenFree(ctx, "fixture", limit)
				if waited := time.Since(began); waited != tc.waited {
					t.Errorf("waited %s, want %s", waited, tc.waited)
				}
				if !errors.Is(err, tc.want) || (run != nil) != (tc.want == nil) {
					t.Fatalf("slot = %v, %v; want error %v", run, err, tc.want)
				}
			})
		})
	}
}

func TestSupervisorClosesEndpointWhenLaunchFails(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	transport := &capturingTransport{Transport: fixtureTransport}
	launch := makeWorkerLaunch(t, "worker-test-connect")
	launch.path += ".missing"
	if run, err := owner.start(t.Context(), 0, transport, launch); run != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed launch = %v, %v", run, err)
	} else {
		requireStartFailed(t, err)
	}
	requireEndpointGone(t, transport.endpoint.Descriptor().Address)
	if len(owner.runs) != 0 {
		t.Fatal("failed launch blocks a later one")
	}
}

func requireStartFailed(t *testing.T, err error) {
	t.Helper()
	var failure workerStartupFailure
	if !errors.As(err, &failure) {
		t.Fatalf("launch error = %v, want PLUGIN_START_FAILED", err)
	}
}

func TestSupervisorReportsEndpointFailure(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	cause := errors.New("fixture endpoint failure")
	run, err := owner.start(t.Context(), 0, refusingTransport{err: cause}, makeWorkerLaunch(t, "worker-test-connect"))
	if run != nil || !errors.Is(err, cause) {
		t.Fatalf("launch without an endpoint = %v, %v", run, err)
	}
	requireStartFailed(t, err)
}

type refusingTransport struct {
	ipc.Transport
	err error
}

func (t refusingTransport) Listen() (ipc.Endpoint, error) { return nil, t.err }

// A sibling can be quarantined while this worker starts. The launch must end
// as unhealthy, because a startup failure invites a retry.
func TestSupervisorAbortsLaunchQuarantinedDuringSetup(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	sibling, err := owner.reserve("fixture")
	if err != nil {
		t.Fatal(err)
	}
	transport := &capturingTransport{Transport: fixtureTransport, onExpect: sibling.markUnhealthy}
	run, err := owner.start(t.Context(), 0, transport, makeWorkerLaunch(t, "worker-test-descendant"))
	if run != nil || !errors.Is(err, errWorkerUnhealthy) {
		t.Fatalf("launch during quarantine = %v, %v", run, err)
	}
	var failure workerStartupFailure
	if errors.As(err, &failure) {
		t.Fatalf("quarantine reported as a startup failure: %v", err)
	}
	requireProcessGone(t, transport.expectedPID)
}

func TestSupervisorCleansUpChildWhenAdmissionFails(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	transport := &capturingTransport{Transport: fixtureTransport, closeBeforeRegistration: true}
	launch := makeWorkerLaunch(t, "worker-test-descendant")
	if run, err := owner.start(t.Context(), 0, transport, launch); run != nil || !errors.Is(err, net.ErrClosed) {
		t.Fatalf("failed admission = %v, %v", run, err)
	} else {
		requireStartFailed(t, err)
	}
	requireEndpointGone(t, transport.endpoint.Descriptor().Address)
	if transport.expectedPID <= 0 {
		t.Fatal("fixture did not reach child PID registration")
	}
	requireProcessGone(t, transport.expectedPID)
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if len(owner.runs) != 0 {
		t.Fatal("failed startup retained a worker after cleanup")
	}
}

type capturingTransport struct {
	ipc.Transport
	endpoint                ipc.Endpoint
	closeBeforeRegistration bool
	onExpect                func()
	expectedPID             int
}

func (t *capturingTransport) Listen() (ipc.Endpoint, error) {
	var err error
	t.endpoint, err = t.Transport.Listen()
	if err == nil && t.closeBeforeRegistration {
		err = t.endpoint.Close()
	}
	if err != nil {
		return t.endpoint, err
	}
	return &recordedAdmission{Endpoint: t.endpoint, pid: &t.expectedPID, onExpect: t.onExpect}, nil
}

type recordedAdmission struct {
	ipc.Endpoint
	pid      *int
	onExpect func()
}

func (e *recordedAdmission) Expect(pid int) error {
	*e.pid = pid
	if e.onExpect != nil {
		e.onExpect()
	}
	return e.Endpoint.Expect(pid)
}

func makeWorkerLaunch(t *testing.T, role string) workerLaunch {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return workerLaunch{
		pluginID:  "fixture",
		path:      executable,
		argv:      []string{executable, role},
		limits:    fixtureLimits,
		verify:    func() error { return nil },
		bootstrap: bootstrapIdentity{operationID: "fixture-operation", workerID: "fixture-worker", maximumMinor: 2},
	}
}

type controlledProcess struct {
	exit       chan error
	reapPermit chan struct{}
	state      *os.ProcessState // Returned by reap; nil unless a test sets it.
	signals    atomic.Int32
	reaps      atomic.Int32
	memory     atomic.Int64 // Returned by memoryUse, with memoryErr.
	memoryErr  error
}

func (p *controlledProcess) observeExit() error { return <-p.exit }
func (p *controlledProcess) terminate() error {
	p.signals.Add(1)
	return nil
}
func (p *controlledProcess) memoryUse() (int64, error) { return p.memory.Load(), p.memoryErr }

func (p *controlledProcess) reap() (*os.ProcessState, error) {
	p.reaps.Add(1)
	<-p.reapPermit
	return p.state, nil
}

type observedEndpoint struct {
	ipc.Endpoint
	closed atomic.Bool
	permit <-chan struct{}
}

func (e *observedEndpoint) Close() error {
	e.closed.Store(true)
	if e.permit != nil {
		<-e.permit
	}
	return nil
}

func TestSupervisorSharesDeadlineAndQuarantinesUntilReaped(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := supervisor{maxWorkers: 2}
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		parallel, err := owner.reserve("fixture")
		if err != nil {
			t.Fatalf("healthy parallel launch: %v", err)
		}
		closePermit := make(chan struct{})
		defer close(closePermit)
		endpoint := &observedEndpoint{permit: closePermit}
		run.endpoint = endpoint
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
		defer close(process.reapPermit)
		defer close(process.exit)
		run.scratch, run.limits = t.TempDir(), fixtureLimits
		go run.own(process, false)

		start := time.Now()
		first := make(chan error, 1)
		second := make(chan error, 1)
		go func() { first <- run.shutdown() }()
		synctest.Wait()
		time.Sleep(999 * time.Millisecond)
		go func() { second <- run.shutdown() }()
		synctest.Wait()
		if process.signals.Load() != 0 || endpoint.closed.Load() {
			t.Fatal("worker cleanup started before the grace deadline")
		}
		time.Sleep(time.Millisecond)
		synctest.Wait()
		if process.signals.Load() != 1 || !endpoint.closed.Load() || process.reaps.Load() != 0 {
			t.Fatalf("at grace: signals = %d, IPC closed = %v, reaps = %d", process.signals.Load(), endpoint.closed.Load(), process.reaps.Load())
		}
		process.exit <- nil
		synctest.Wait()
		if process.reaps.Load() != 0 {
			t.Fatal("worker was reaped while endpoint closure was blocked")
		}
		closePermit <- struct{}{}
		synctest.Wait()
		if process.reaps.Load() != 1 {
			t.Fatalf("reaps = %d, want one after IPC closure", process.reaps.Load())
		}
		time.Sleep(time.Second)
		synctest.Wait()
		for _, result := range []chan error{first, second} {
			select {
			case err := <-result:
				if !errors.Is(err, errWorkerUnhealthy) {
					t.Fatalf("shutdown at %s: %v", time.Since(start), err)
				}
			default:
				t.Fatalf("shutdown exceeded shared deadline at %s", time.Since(start))
			}
		}
		parallel.finish(false)
		if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
			t.Fatalf("launch during unreaped cleanup = %v", err)
		}
		other, err := owner.reserve("different")
		if err != nil {
			t.Fatalf("other plugin launch = %v", err)
		}
		other.finish(false)
		process.reapPermit <- struct{}{}
		<-run.done
		fresh, err := owner.reserve("fixture")
		if err != nil {
			t.Fatalf("launch after reap = %v", err)
		}
		fresh.finish(false)
	})
}

// slowProcess takes the given time for each thing that its owner waits for.
type slowProcess struct {
	measure, end, exit, collect time.Duration
	ended                       chan struct{}
}

func (p *slowProcess) memoryUse() (int64, error) {
	time.Sleep(p.measure)
	return 0, nil
}

func (p *slowProcess) terminate() error {
	time.Sleep(p.end)
	close(p.ended)
	return nil
}

func (p *slowProcess) observeExit() error {
	<-p.ended
	time.Sleep(p.exit)
	return nil
}

func (p *slowProcess) reap() (*os.ProcessState, error) {
	time.Sleep(p.collect)
	return nil, nil
}

// Several slow steps can use up the time together, so the last one alone could
// accuse the wrong step.
func TestUnfinishedShutdownStatesWhereTheTimeWent(t *testing.T) {
	for name, tc := range map[string]struct {
		process slowProcess
		closing time.Duration
		want    string
	}{
		"measuring": {process: slowProcess{measure: 5 * time.Second},
			want: "measuring its use 2s so far"},
		"measured before": {process: slowProcess{measure: 30 * time.Millisecond, collect: 5 * time.Second},
			want: "grace period 1s, reaping the process 1s so far"},
		"ending": {process: slowProcess{end: 5 * time.Second},
			want: "grace period 1s, ending the process 1s so far"},
		"closing": {closing: 5 * time.Second,
			want: "grace period 1s, closing the connection 1s so far"},
		"exit": {process: slowProcess{exit: 5 * time.Second},
			want: "grace period 1s, waiting for its exit 1s so far"},
		"reaping": {process: slowProcess{collect: 5 * time.Second},
			want: "grace period 1s, reaping the process 1s so far"},
		"several": {process: slowProcess{end: 50 * time.Millisecond, collect: 5 * time.Second}, closing: 900 * time.Millisecond,
			want: "grace period 1s, ending the process 50ms, closing the connection 900ms, reaping the process 50ms so far"},
	} {
		t.Run(name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := supervisor{maxWorkers: 1}
				run, err := owner.reserve("fixture")
				if err != nil {
					t.Fatal(err)
				}
				closing := make(chan struct{})
				time.AfterFunc(1150*time.Millisecond+tc.process.end+tc.closing, func() { close(closing) })
				run.endpoint = &observedEndpoint{permit: closing}
				run.scratch, run.limits = t.TempDir(), fixtureLimits
				tc.process.ended = make(chan struct{})
				go run.own(&tc.process, false)

				time.Sleep(150 * time.Millisecond) // The first measurement starts after 100 ms.
				err = run.shutdown()
				want := "worker plugin unhealthy: cleanup unfinished: " + tc.want
				if !errors.Is(err, errWorkerUnhealthy) || err.Error() != want {
					t.Errorf("shutdown = %q, want %q", err, want)
				}
				<-run.done
				// A caller can also time out just as the owner finishes.
				if err := run.unfinishedCleanup(); !strings.HasPrefix(err.Error(), "worker plugin unhealthy: cleanup finished as the time ran out: ") {
					t.Errorf("after the owner finished: %v", err)
				}
			})
		})
	}
}

// One timer runs from the cancel command. What happens next neither restarts it
// nor adds to it. Only a completed job lifts it: the cancel came too late.
func TestCancelCommandKeepsOneDeadline(t *testing.T) {
	for _, tc := range []struct {
		name string
		// next runs in its own goroutine, right after the command.
		next func(run *worker, stream *jobStream, process *controlledProcess)
		// answer is what the worker sends. next decides when the host reads it.
		answer *v1.WorkerEvent
		// blocked keeps the command itself in the transport.
		blocked           bool
		killed, abandoned time.Duration
	}{
		{name: "session goes on", killed: time.Second, abandoned: 2 * time.Second},
		{name: "command is stuck", blocked: true, killed: time.Second, abandoned: 2 * time.Second},
		{name: "session ends just before", killed: time.Second, abandoned: 2 * time.Second,
			next: func(run *worker, _ *jobStream, _ *controlledProcess) {
				time.Sleep(999 * time.Millisecond)
				_ = run.shutdown()
			}},
		{name: "second command", killed: time.Second, abandoned: 2 * time.Second,
			next: func(_ *worker, stream *jobStream, _ *controlledProcess) {
				time.Sleep(900 * time.Millisecond)
				_ = stream.sendNext(fixtureCancel())
			}},
		{name: "over the memory limit", killed: 500 * time.Millisecond, abandoned: 2 * time.Second,
			next: func(_ *worker, _ *jobStream, process *controlledProcess) {
				time.Sleep(450 * time.Millisecond)
				process.memory.Store(fixtureLimits.Memory + 1)
			}},
		{name: "job fails", killed: time.Second, abandoned: 2 * time.Second,
			answer: &v1.WorkerEvent{JobId: "job", Sequence: 3, Event: &v1.WorkerEvent_Failed{Failed: &v1.JobFailed{}}},
			next:   func(_ *worker, stream *jobStream, _ *controlledProcess) { _, _ = stream.Recv() }},
		{name: "job completes", killed: 4 * time.Second, abandoned: 5 * time.Second,
			answer: &v1.WorkerEvent{JobId: "job", Sequence: 3, Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}},
			next: func(run *worker, stream *jobStream, _ *controlledProcess) {
				_, _ = stream.Recv()
				_ = stream.sendNext(fixtureCancel()) // There is nothing left to cancel.
				time.Sleep(3 * time.Second)          // The host is busy with the result.
				_ = run.shutdown()
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := supervisor{maxWorkers: 1}
				run, err := owner.reserve("fixture")
				if err != nil {
					t.Fatal(err)
				}
				run.endpoint = &observedEndpoint{}
				run.scratch, run.limits = t.TempDir(), fixtureLimits
				process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
				release := make(chan struct{})
				stream := &jobStream{jobID: "job", sent: 1, received: 2, state: jobRunning,
					startGrace: run.startGrace, settle: run.settle,
					stream: lifecycleTestStream{ctx: t.Context(),
						send: func(*v1.HostCommand) error {
							if tc.blocked {
								<-release
							}
							return nil
						},
						recv: func() (*v1.WorkerEvent, error) { return tc.answer, nil },
					}}
				go run.own(process, false)

				start := time.Now()
				go func() {
					if err := stream.sendNext(fixtureCancel()); err == nil && tc.next != nil {
						tc.next(run, stream, process)
					}
				}()
				for process.signals.Load() == 0 && time.Since(start) < 10*time.Second {
					time.Sleep(time.Millisecond)
					synctest.Wait()
				}
				if killed := time.Since(start); killed != tc.killed {
					t.Errorf("worker was ended after %v, want %v", killed, tc.killed)
				}
				err = run.shutdown()
				if abandoned := time.Since(start); !errors.Is(err, errWorkerUnhealthy) || abandoned != tc.abandoned {
					t.Errorf("host stopped waiting after %v with %v, want %v", abandoned, err, tc.abandoned)
				}
				close(release)
				process.exit <- nil
				close(process.reapPermit)
				<-run.done
			})
		})
	}
}

func fixtureCancel() *v1.HostCommand {
	return &v1.HostCommand{Command: &v1.HostCommand_Cancel{
		Cancel: &v1.CancelCommand{Reason: v1.CancelReason_CANCEL_REASON_REQUESTED}}}
}

func TestSupervisorClosesAdmissionWithoutSignalingAfterLostOwnership(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := supervisor{maxWorkers: 2}
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		endpoint := &observedEndpoint{}
		run.endpoint = endpoint
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
		defer close(process.reapPermit)
		process.exit <- syscall.ECHILD
		run.scratch, run.limits = t.TempDir(), fixtureLimits
		go run.own(process, false)
		<-run.done
		if !errors.Is(run.err, syscall.ECHILD) || process.signals.Load() != 0 || process.reaps.Load() != 0 || !endpoint.closed.Load() {
			t.Fatalf("lost ownership: err = %v, signals = %d, reaps = %d, IPC closed = %v", run.err, process.signals.Load(), process.reaps.Load(), endpoint.closed.Load())
		}
		if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
			t.Fatalf("launch with unresolved ownership = %v", err)
		}
	})
}

func TestSupervisorShutsDownIncompleteBootstrap(t *testing.T) {
	for _, scenario := range []struct {
		name   string
		claim  bool
		after  time.Duration
		detect func(*testing.T, *worker, time.Time)
	}{
		{name: "timer", after: 2 * time.Second},
		{name: "timer after claim", claim: true, after: 2 * time.Second},
		{name: "claim after delayed timer", after: 2 * time.Second, detect: func(t *testing.T, run *worker, _ time.Time) {
			if key := run.claimBootstrapCredential(); key != nil {
				clear(key[:])
				t.Fatal("overdue claim acquired the key")
			}
		}},
		{name: "shutdown at expiry", after: time.Second, detect: requireExpiredShutdownBudget},
		{name: "shutdown after claim at expiry", claim: true, after: time.Second, detect: requireExpiredShutdownBudget},
		{name: "ready after claim at expiry", claim: true, after: time.Second, detect: func(t *testing.T, run *worker, expires time.Time) {
			if run.confirmBootstrapReady(t.Context(), run.bootstrapExpiry) {
				t.Fatal("READY at expiry completed startup before the timer callback")
			}
			select {
			case <-run.stop:
			default:
				t.Fatal("late READY did not start shutdown")
			}
			requireExpiredShutdownBudget(t, run, expires)
		}},
		{name: "shutdown after delayed timer", after: 2 * time.Second, detect: requireExpiredShutdownBudget},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := supervisor{maxWorkers: 2}
				run, err := owner.reserve("fixture")
				if err != nil {
					t.Fatal(err)
				}
				endpoint := &observedEndpoint{}
				run.endpoint = endpoint
				process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{}, 1)}
				defer close(process.exit)
				defer close(process.reapPermit)
				start := time.Now()
				expires := start.Add(time.Second)
				owner.mu.Lock()
				run.retainBootstrapCredentialLocked(&[32]byte{1}, expires)
				if scenario.detect != nil {
					run.bootstrapTimer.Stop()
				}
				owner.mu.Unlock()
				run.scratch, run.limits = t.TempDir(), fixtureLimits
				go run.own(process, false)

				if scenario.claim {
					key := run.claimBootstrapCredential()
					if key == nil {
						t.Fatal("key unavailable before expiry")
					}
					clear(key[:])
				}
				time.Sleep(scenario.after)
				if scenario.detect != nil {
					scenario.detect(t, run, expires)
				}
				time.Sleep(time.Until(start.Add(2 * time.Second)))
				synctest.Wait()
				if process.signals.Load() != 1 || !endpoint.closed.Load() || process.reaps.Load() != 0 {
					t.Fatalf("expiry cleanup: signals = %d, closed = %v, reaps = %d",
						process.signals.Load(), endpoint.closed.Load(), process.reaps.Load())
				}
				process.exit <- nil
				process.reapPermit <- struct{}{}
				<-run.done
				var failure workerStartupFailure
				if !errors.Is(run.err, errBootstrapExpired) || !errors.As(run.err, &failure) {
					t.Fatalf("expiry returned %v, want typed startup failure", run.err)
				}
				if process.signals.Load() != 1 || process.reaps.Load() != 1 {
					t.Fatalf("completion: signals = %d, reaps = %d, want one each",
						process.signals.Load(), process.reaps.Load())
				}
			})
		})
	}
}

func requireExpiredShutdownBudget(t *testing.T, run *worker, expires time.Time) {
	t.Helper()
	if got, want := run.requestShutdown(), expires.Add(2*time.Second); !got.Equal(want) {
		t.Errorf("shutdown budget ends %s from expiry, want %s", got.Sub(expires), want.Sub(expires))
	}
}

func TestSupervisorKeepsWorkerWithConfirmedReadiness(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		owner := supervisor{maxWorkers: 2}
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		endpoint := &observedEndpoint{}
		run.endpoint = endpoint
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{}, 1)}
		defer close(process.exit)
		defer close(process.reapPermit)
		owner.mu.Lock()
		run.retainBootstrapCredentialLocked(&[32]byte{1}, time.Now().Add(time.Second))
		owner.mu.Unlock()
		run.scratch, run.limits = t.TempDir(), fixtureLimits
		go run.own(process, false)

		if run.confirmBootstrapReady(t.Context(), run.bootstrapExpiry) {
			t.Fatal("READY completed startup without a key claim")
		}
		key := run.claimBootstrapCredential()
		if key == nil {
			t.Fatal("key unavailable before expiry")
		}
		clear(key[:])
		canceled, cancel := context.WithCancel(t.Context())
		cancel()
		if run.confirmBootstrapReady(canceled, run.bootstrapExpiry) {
			t.Fatal("canceled READY committed startup")
		}
		if run.confirmBootstrapReady(t.Context(), time.Now()) {
			t.Fatal("READY committed after the session deadline with bootstrap still valid")
		}
		if !run.confirmBootstrapReady(t.Context(), run.bootstrapExpiry) {
			t.Fatal("timely READY after key claim did not complete startup")
		}
		if run.confirmBootstrapReady(t.Context(), run.bootstrapExpiry) {
			t.Fatal("second READY completed the same startup")
		}
		time.Sleep(3 * time.Second)
		synctest.Wait()
		select {
		case <-run.stop:
			t.Fatal("confirmed readiness did not stop bootstrap expiry")
		default:
		}
		if endpoint.closed.Load() || process.signals.Load() != 0 {
			t.Fatal("confirmed readiness triggered cleanup")
		}
		process.exit <- nil
		process.reapPermit <- struct{}{}
		<-run.done
		if run.err != nil {
			t.Fatalf("ready worker exit: %v", run.err)
		}
	})
}

// Exit codes 20 and 24 belong to the bootstrap only until READY. After
// that, a worker's own exit status must not read as a startup failure.
func TestSupervisorReservesBootstrapExitsUntilReady(t *testing.T) {
	for _, test := range []struct {
		name        string
		code        int
		ready       bool
		wantStartup bool
	}{
		{"refused after claim before READY", 20, false, true},
		{"exit 20 after READY", 20, true, false},
		{"exit 37 after READY", 37, true, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			role := "worker-test-exit"
			if test.code == 20 {
				role = "worker-test-exit-20"
			}
			err := exec.Command(os.Args[0], role).Run()
			var exitErr *exec.ExitError
			if !errors.As(err, &exitErr) || exitErr.ExitCode() != test.code {
				t.Fatalf("fixture exit = %v, want %d", err, test.code)
			}

			owner := supervisor{maxWorkers: 2}
			run, err := owner.reserve("fixture")
			if err != nil {
				t.Fatal(err)
			}
			run.endpoint = &observedEndpoint{}
			process := &controlledProcess{
				exit:       make(chan error, 1),
				reapPermit: make(chan struct{}, 1),
				state:      exitErr.ProcessState,
			}
			owner.mu.Lock()
			run.retainBootstrapCredentialLocked(&[32]byte{1}, time.Now().Add(time.Minute))
			owner.mu.Unlock()
			run.scratch, run.limits = t.TempDir(), fixtureLimits
			go run.own(process, false)

			key := run.claimBootstrapCredential()
			if key == nil {
				t.Fatal("key unavailable before expiry")
			}
			clear(key[:])
			if test.ready && !run.confirmBootstrapReady(context.Background(), time.Now().Add(time.Minute)) {
				t.Fatal("timely READY after key claim did not complete startup")
			}
			process.exit <- nil
			process.reapPermit <- struct{}{}
			<-run.done

			var failure workerStartupFailure
			gotStartup := errors.As(run.err, &failure)
			if gotStartup != test.wantStartup {
				t.Fatalf("exit %d (ready %v) startup failure = %v, want %v: %v",
					test.code, test.ready, gotStartup, test.wantStartup, run.err)
			}
			if test.wantStartup && failure != workerBootstrapRefused {
				t.Fatalf("startup failure = %q, want %q", failure, workerBootstrapRefused)
			}
			if !test.wantStartup && run.err != nil {
				t.Fatalf("exit after READY reported %v, want the same result as any other exit", run.err)
			}
			if run.state == nil || run.state.ExitCode() != test.code {
				t.Fatalf("process state = %v, want exit %d", run.state, test.code)
			}
		})
	}
}

func TestSupervisorRetiresClaimedBootstrapOnTeardown(t *testing.T) {
	for _, scenario := range []struct {
		name     string
		shutdown bool
	}{
		{name: "observed exit"},
		{name: "explicit shutdown", shutdown: true},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				owner := supervisor{maxWorkers: 2}
				run, err := owner.reserve("fixture")
				if err != nil {
					t.Fatal(err)
				}
				run.endpoint = &observedEndpoint{}
				process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{}, 1)}
				defer close(process.exit)
				defer close(process.reapPermit)
				owner.mu.Lock()
				run.retainBootstrapCredentialLocked(&[32]byte{1}, time.Now().Add(time.Second))
				owner.mu.Unlock()
				run.scratch, run.limits = t.TempDir(), fixtureLimits
				go run.own(process, false)
				key := run.claimBootstrapCredential()
				if key == nil {
					t.Fatal("key unavailable before expiry")
				}
				clear(key[:])
				if scenario.shutdown {
					run.requestShutdown()
				} else {
					process.exit <- nil
					synctest.Wait()
				}
				if run.confirmBootstrapReady(t.Context(), run.bootstrapExpiry) {
					t.Fatal("READY completed startup after teardown began")
				}
				// Delay teardown beyond the original expiry so a stale
				// timer cannot hide behind eventual process cleanup.
				time.Sleep(2 * time.Second)
				synctest.Wait()
				if scenario.shutdown {
					process.exit <- nil
				}
				process.reapPermit <- struct{}{}
				<-run.done
				if run.err != nil {
					t.Fatalf("worker teardown acquired a startup failure: %v", run.err)
				}
			})
		})
	}
}
