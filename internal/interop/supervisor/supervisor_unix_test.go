// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"errors"
	"io"
	"net"
	"os"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"golang.org/x/sys/unix"

	"gopmgr/internal/interop/ipc"
)

func connectTestWorker() int {
	// Test-only address handoff. The worker bootstrap has its own contract.
	address, err := io.ReadAll(io.LimitReader(os.Stdin, 101))
	if err != nil || len(address) == 0 || len(address) > 100 {
		return 80
	}
	conn, err := net.DialTimeout("unix", string(address), 5*time.Second)
	if err != nil {
		return 81
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetDeadline(time.Now().Add(5 * time.Second)); err != nil {
		return 82
	}
	if _, err := conn.Write([]byte("ready")); err != nil {
		return 83
	}
	if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		return 84
	}
	return 21
}

func TestSupervisorRegistersNativeWorkerAndClosesAdmission(t *testing.T) {
	var owner supervisor
	input, addressWriter, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	defer func() { _ = addressWriter.Close() }()
	launch := makeWorkerLaunch(t, "worker-test-connect")
	launch.stdio[0] = input
	run, err := owner.start(ipc.UnixTransport{}, launch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	descriptor := run.endpoint.Descriptor()
	if _, err := io.WriteString(addressWriter, descriptor.Address); err != nil {
		t.Fatal(err)
	}
	if err := addressWriter.Close(); err != nil {
		t.Fatal(err)
	}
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
		var ready [5]byte
		if _, err := io.ReadFull(conn, ready[:]); err != nil || string(ready[:]) != "ready" {
			t.Fatalf("worker exchange: %q, %v", ready, err)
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
	if _, err := os.Lstat(descriptor.Address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker socket after shutdown: %v, want not exist", err)
	}
}

func TestSupervisorClosesEndpointWhenLaunchFails(t *testing.T) {
	var owner supervisor
	transport := &capturingTransport{}
	launch := makeWorkerLaunch(t, "worker-test-connect")
	launch.path += ".missing"
	if run, err := owner.start(transport, launch); run != nil || !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("failed launch = %v, %v", run, err)
	}
	if _, err := os.Lstat(transport.endpoint.Descriptor().Address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker socket after failed start: %v, want not exist", err)
	}
}

func TestSupervisorCleansUpChildWhenAdmissionFails(t *testing.T) {
	var owner supervisor
	transport := &capturingTransport{closeBeforeRegistration: true}
	launch := makeWorkerLaunch(t, "worker-test-descendant")
	output, err := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = output.Close() }()
	launch.stdio[1] = output
	if run, err := owner.start(transport, launch); run != nil || !errors.Is(err, net.ErrClosed) {
		t.Fatalf("failed admission = %v, %v", run, err)
	}
	if _, err := os.Lstat(transport.endpoint.Descriptor().Address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker socket after failed admission: %v, want not exist", err)
	}
	if transport.expectedPID <= 0 {
		t.Fatal("fixture did not reach child PID registration")
	}
	// Signal zero checks for the child without consuming a wait status.
	if err := unix.Kill(transport.expectedPID, 0); !errors.Is(err, unix.ESRCH) {
		t.Fatalf("failed startup retained child PID %d: %v", transport.expectedPID, err)
	}
	owner.mu.Lock()
	defer owner.mu.Unlock()
	if len(owner.runs) != 0 {
		t.Fatal("failed startup retained a worker after cleanup")
	}
}

type capturingTransport struct {
	ipc.UnixTransport
	endpoint                ipc.Endpoint
	closeBeforeRegistration bool
	expectedPID             int
}

func (t *capturingTransport) Listen() (ipc.Endpoint, error) {
	var err error
	t.endpoint, err = t.UnixTransport.Listen()
	if err == nil && t.closeBeforeRegistration {
		if err = t.endpoint.Close(); err == nil {
			return &recordedAdmission{Endpoint: t.endpoint, pid: &t.expectedPID}, nil
		}
	}
	return t.endpoint, err
}

type recordedAdmission struct {
	ipc.Endpoint
	pid *int
}

func (e *recordedAdmission) Expect(pid int) error {
	*e.pid = pid
	return e.Endpoint.Expect(pid)
}

func makeWorkerLaunch(t *testing.T, role string) workerLaunch {
	t.Helper()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return workerLaunch{
		pluginID: "fixture",
		path:     executable,
		argv:     []string{executable, role},
		dir:      t.TempDir(),
	}
}

type controlledProcess struct {
	exit       chan error
	reapPermit chan struct{}
	signals    atomic.Int32
	reaps      atomic.Int32
}

func (p *controlledProcess) observeExit() error { return <-p.exit }
func (p *controlledProcess) terminate() error {
	p.signals.Add(1)
	return nil
}
func (p *controlledProcess) reap() (*os.ProcessState, error) {
	p.reaps.Add(1)
	<-p.reapPermit
	return nil, nil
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
		var owner supervisor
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

func TestSupervisorClosesAdmissionWithoutSignalingAfterLostOwnership(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var owner supervisor
		run, err := owner.reserve("fixture")
		if err != nil {
			t.Fatal(err)
		}
		endpoint := &observedEndpoint{}
		run.endpoint = endpoint
		process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
		defer close(process.reapPermit)
		process.exit <- unix.ECHILD
		go run.own(process, false)
		<-run.done
		if !errors.Is(run.err, unix.ECHILD) || process.signals.Load() != 0 || process.reaps.Load() != 0 || !endpoint.closed.Load() {
			t.Fatalf("lost ownership: err = %v, signals = %d, reaps = %d, IPC closed = %v", run.err, process.signals.Load(), process.reaps.Load(), endpoint.closed.Load())
		}
		if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
			t.Fatalf("launch with unresolved ownership = %v", err)
		}
	})
}
