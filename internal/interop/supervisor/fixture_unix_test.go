// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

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

// watchProcess returns a function that waits for the end of a process.
func watchProcess(_ *testing.T, pid int) (func(time.Duration) bool, error) {
	return func(limit time.Duration) bool {
		for end := time.Now().Add(limit); ; time.Sleep(5 * time.Millisecond) {
			if errors.Is(unix.Kill(pid, 0), unix.ESRCH) {
				return true
			}
			if !time.Now().Before(end) {
				return false
			}
		}
	}, nil
}

// tcpSockets counts a process's TCP sockets in any state.
func tcpSockets(pid int) (int, error) {
	if runtime.GOOS == "darwin" {
		// This lists every open file. Asked for TCP alone, lsof answers the same
		// for a process without any and for one that it cannot look at.
		output, err := exec.Command("lsof", "-nP", "-p", strconv.Itoa(pid), "-FP").Output()
		if err != nil {
			return 0, fmt.Errorf("list the process's open files: %w", err)
		}
		return bytes.Count(output, []byte("\nPTCP")), nil
	}
	owned := map[string]bool{}
	descriptors, err := filepath.Glob(filepath.Join("/proc", strconv.Itoa(pid), "fd", "*"))
	if err != nil || len(descriptors) == 0 {
		return 0, errors.Join(errors.New("cannot read the process's open files"), err)
	}
	for _, descriptor := range descriptors {
		target, err := os.Readlink(descriptor)
		if err != nil && !errors.Is(err, os.ErrNotExist) { // One can close meanwhile.
			return 0, err
		}
		if inode, ok := strings.CutPrefix(target, "socket:["); ok {
			owned[strings.TrimSuffix(inode, "]")] = true
		}
	}
	count := 0
	for _, table := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		rows, err := os.ReadFile(table)
		if err != nil {
			return 0, err
		}
		for row := range strings.Lines(string(rows)) {
			if fields := strings.Fields(row); len(fields) > 9 && owned[fields[9]] {
				count++
			}
		}
	}
	return count, nil
}

func duplicateWriter(writer *os.File) (*os.File, error) {
	fd, err := unix.Dup(int(writer.Fd()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "held diagnostic fixture"), nil
}

// heldScratchCause is what the system says about a directory that holdScratch holds.
const heldScratchCause = unix.EACCES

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
