// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"context"
	"errors"
	"net"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"gopmgr/internal/interop/ipc"
)

const (
	javaProgram = "runtime/bin/java"
	// What jcmd reports for a runtime that lets no tool attach.
	attachRefusal = "AttachNotSupportedException"
)

var fixtureTransport ipc.Transport = ipc.UnixTransport{}

func dialFixture(ctx context.Context, address string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", address)
}

func requireEndpointGone(t *testing.T, address string) {
	t.Helper()
	if _, err := os.Lstat(address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker endpoint after cleanup: %v, want not exist", err)
	}
}

func requireProcessGone(t *testing.T, pid int) {
	t.Helper()
	// Signal zero checks for the child without consuming a wait status.
	if err := unix.Kill(pid, 0); !errors.Is(err, unix.ESRCH) {
		t.Fatalf("child PID %d after cleanup: %v, want no such process", pid, err)
	}
}

func duplicateWriter(writer *os.File) (*os.File, error) {
	fd, err := unix.Dup(int(writer.Fd()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "held diagnostic fixture"), nil
}

// holdScratch makes the directory impossible to delete until released.
func holdScratch(t *testing.T, dir string) func() {
	t.Helper()
	locked := filepath.Join(dir, "locked")
	if err := os.MkdirAll(filepath.Join(locked, "inner"), 0o700); err != nil {
		t.Error(err)
	}
	if err := os.Chmod(locked, 0); err != nil {
		t.Error(err)
	}
	return func() {
		if err := os.Chmod(locked, 0o700); err != nil {
			t.Error(err)
		}
	}
}

// A budget that cannot be checked is not a budget, so the host ends the
// worker and takes the blame.
func TestUnmeasurableScratchEndsWorker(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-ends-waiting")
	var release func()
	err := serveFixtureJob(t.Context(), run, func(stream *jobStream) error {
		release = holdScratch(t, run.scratch)
		awaitStop(t, run)
		release()
		return readUntilEnd(stream)
	})
	requireFailure(t, err, Failure{Kind: FailureHost, ExitCode: -1})
}

// startReadyFixture starts a process that says when it has done its work.
func startReadyFixture(t *testing.T, role string) *ownedProcess {
	t.Helper()
	process, output, _ := startTestProcess(t, role)
	expectWorkerReady(t, output)
	return process
}
