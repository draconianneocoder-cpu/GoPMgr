// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"errors"
	"io"
	"os"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestMain(m *testing.M) {
	switch {
	case slices.Equal(os.Args[1:], []string{"worker-test-noise"}):
		os.Exit(writeWorkerNoise())
	case slices.Equal(os.Args[1:], []string{"worker-test-bootstrap-refused"}):
		os.Exit(rejectFixtureBootstrap(20))
	case slices.Equal(os.Args[1:], []string{"worker-test-bootstrap-expired"}):
		os.Exit(rejectFixtureBootstrap(24))
	case len(os.Args) == 2 && strings.HasPrefix(os.Args[1], "worker-test-grpc-lifecycle-"):
		os.Exit(grpcFixtureWorker(os.Args[1]))
	case len(os.Args) == 2 && slices.Contains([]string{"worker-test-grpc-ready", "worker-test-grpc-stall", "worker-test-grpc-no-proof", "worker-test-grpc-disjoint", "worker-test-grpc-wrong-job", "worker-test-grpc-missing-job", "worker-test-grpc-duplicate", "worker-test-grpc-gap", "worker-test-grpc-bad-host"}, os.Args[1]):
		os.Exit(grpcFixtureWorker(os.Args[1]))
	case slices.Equal(os.Args[1:], []string{"worker-test-grpc-raw"}):
		os.Exit(rawFixtureWorker())
	case slices.Equal(os.Args[1:], []string{"worker-test-connect"}):
		os.Exit(connectTestWorker())
	case slices.Equal(os.Args[1:], []string{"worker-test-exit"}):
		os.Exit(37)
	case slices.Equal(os.Args[1:], []string{"worker-test-exit-20"}):
		os.Exit(20)
	case slices.Equal(os.Args[1:], []string{"worker-test-stop"}):
		if err := unix.Kill(os.Getpid(), unix.SIGSTOP); err != nil {
			os.Exit(93)
		}
		os.Exit(94)
	case slices.Equal(os.Args[1:], []string{"worker-test-leader"}):
		// The descendant inherits the group and the pipe's writer. The
		// leader exits while the descendant is still using the writer.
		_, err := os.StartProcess(os.Args[0], []string{os.Args[0], "worker-test-descendant"}, &os.ProcAttr{
			Files: []*os.File{nil, os.Stdout, nil},
		})
		if err != nil {
			os.Exit(90)
		}
		os.Exit(37)
	case slices.Equal(os.Args[1:], []string{"worker-test-descendant"}):
		if _, err := os.Stdout.Write([]byte{'R'}); err != nil {
			os.Exit(91)
		}
		// Give a broken test a bounded lifetime independently of group kill.
		time.Sleep(30 * time.Second)
		os.Exit(92)
	}
	os.Exit(m.Run())
}

func TestTerminateGroupAfterLeaderExit(t *testing.T) {
	process, pipe, exited := startTestProcess(t, "worker-test-leader")
	workerPID := process.pid()
	expectWorkerReady(t, pipe)
	expectWorkerExit(t, exited)

	// Data arriving on the pipe does not prove the descendant is still
	// alive. A short deadline distinguishes an open writer from EOF.
	if err := pipe.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	if _, err := pipe.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatalf("descendant pipe before group termination: %v, want deadline exceeded", err)
	}

	state := terminateAndReapTestProcess(t, process, pipe)
	if got := state.ExitCode(); got != 37 {
		t.Fatalf("leader exit code = %d, want 37", got)
	}
	var status unix.WaitStatus
	if _, err := unix.Wait4(workerPID, &status, unix.WNOHANG, nil); !errors.Is(err, unix.ECHILD) {
		t.Fatalf("wait after reap: %v, want ECHILD", err)
	}
}

func TestReapNormalExitWithoutDescendants(t *testing.T) {
	process, pipe, exited := startTestProcess(t, "worker-test-exit")
	expectWorkerExit(t, exited)
	state := terminateAndReapTestProcess(t, process, pipe)
	if got := state.ExitCode(); got != 37 {
		t.Fatalf("leader exit code = %d, want 37", got)
	}
}

// A child can exit before the observer registers for its exit event. Darwin
// then refuses the registration, and the leader must still be reported as
// exited and stay reapable.
func TestObserveExitOfAlreadyExitedWorker(t *testing.T) {
	process, pipe, exited := startTestProcess(t, "worker-test-exit")
	expectWorkerExit(t, exited)
	if err := process.observeExit(); err != nil {
		t.Fatalf("observe an exited, unreaped worker: %v", err)
	}
	state := terminateAndReapTestProcess(t, process, pipe)
	if got := state.ExitCode(); got != 37 {
		t.Fatalf("leader exit code = %d, want 37", got)
	}
}

func TestTerminateGroupWhileObservingExit(t *testing.T) {
	process, pipe, exited := startTestProcess(t, "worker-test-descendant")
	expectWorkerReady(t, pipe)
	if err := process.terminate(); err != nil {
		t.Fatal(err)
	}
	expectWorkerExit(t, exited)
	state := terminateAndReapTestProcess(t, process, pipe)
	if status := state.Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGKILL {
		t.Fatalf("leader exit status = %v, want SIGKILL", status)
	}
	if err := process.terminate(); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("terminate after reap: %v, want process already finished", err)
	}
}

func TestObserveExitDoesNotReportStoppedWorker(t *testing.T) {
	process, _, exited := startTestProcess(t, "worker-test-stop")
	var status unix.WaitStatus
	// Darwin's Go WaitStatus.Stopped excludes SIGSTOP. Check the native
	// wait status directly for the explicit stop requested by the fixture.
	wantStop := unix.WaitStatus(unix.SIGSTOP)<<8 | 0x7f
	deadline := time.Now().Add(5 * time.Second)
	for {
		pid, err := unix.Wait4(process.pid(), &status, unix.WUNTRACED|unix.WNOHANG, nil)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			t.Fatalf("wait for stop: %v", err)
		}
		if pid == process.pid() {
			if status.Exited() || status.Signaled() {
				// Wait4 consumed terminal status, so cleanup cannot use the PID.
				exited.reapedByStopCheck = true
			}
			if status != wantStop {
				t.Fatalf("worker stop status = %#x, want %#x", status, wantStop)
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("worker did not stop")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-exited.done:
		t.Fatalf("stopped worker reported terminal exit: %v", exited.err)
	case <-time.After(50 * time.Millisecond):
	}
	if err := process.terminate(); err != nil {
		t.Fatal(err)
	}
	expectWorkerExit(t, exited)
	state, err := process.reap()
	if err != nil {
		t.Fatal(err)
	}
	if status := state.Sys().(syscall.WaitStatus); status.Signal() != syscall.SIGKILL {
		t.Fatalf("worker exit status = %v, want SIGKILL", status)
	}
}

type workerObservation struct {
	done              chan struct{}
	err               error
	reapedByStopCheck bool
}

func startTestProcess(t *testing.T, role string) (*ownedProcess, *os.File, *workerObservation) {
	t.Helper()
	pipe, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pipe.Close() })
	worker, err := os.Executable()
	if err != nil {
		_ = writer.Close()
		t.Fatal(err)
	}
	process, err := startProcess(worker, []string{worker, role}, t.TempDir(), [3]*os.File{nil, writer, nil})
	_ = writer.Close()
	if err != nil {
		t.Fatal(err)
	}
	exited := &workerObservation{done: make(chan struct{})}
	go func() {
		exited.err = process.observeExit()
		close(exited.done)
	}()
	t.Cleanup(func() {
		if process.process == nil || exited.reapedByStopCheck {
			return
		}
		select {
		case <-exited.done:
			if errors.Is(exited.err, unix.ECHILD) {
				return
			}
		default:
		}
		if err := process.terminate(); err != nil {
			t.Error(err)
		}
		select {
		case <-exited.done:
			if exited.err == nil {
				if _, err := process.reap(); err != nil {
					t.Error(err)
				}
			}
		case <-time.After(5 * time.Second):
			t.Error("worker did not exit after test cleanup")
		}
	})
	return process, pipe, exited
}

func expectWorkerReady(t *testing.T, pipe *os.File) {
	t.Helper()
	if err := pipe.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	if _, err := io.ReadFull(pipe, ready[:]); err != nil || ready[0] != 'R' {
		t.Fatalf("worker ready byte = %q, err = %v", ready, err)
	}
}

func expectWorkerExit(t *testing.T, exited *workerObservation) {
	t.Helper()
	select {
	case <-exited.done:
		if exited.err != nil {
			t.Fatal(exited.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("worker exit was not observed")
	}
}

func terminateAndReapTestProcess(t *testing.T, process *ownedProcess, pipe *os.File) *os.ProcessState {
	t.Helper()
	if err := process.terminate(); err != nil {
		t.Fatal(err)
	}
	if err := pipe.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := pipe.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("worker pipe after group termination: %v, want EOF", err)
	}
	state, err := process.reap()
	if err != nil {
		t.Fatal(err)
	}
	return state
}
