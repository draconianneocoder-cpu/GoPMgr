// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"context"
	"errors"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"

	"gopmgr/internal/interop/ipc"
)

const (
	javaProgram = "runtime/bin/java.exe"
	// What jcmd reports for a runtime that lets no tool attach. The runtime
	// takes 11 seconds to refuse, and 100 is its ATTACH_ERROR_DISABLED.
	attachRefusal = "Remote thread failed for unknown reason (100)"
)

var fixtureTransport ipc.Transport = ipc.PipeTransport{}

func dialFixture(ctx context.Context, address string) (net.Conn, error) {
	return winio.DialPipeContext(ctx, address)
}

func requireEndpointGone(t *testing.T, address string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := winio.DialPipeContext(ctx, address)
	if conn != nil {
		_ = conn.Close()
	}
	if !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker endpoint after cleanup: %v, want not exist", err)
	}
}

func requireProcessGone(t *testing.T, pid int) {
	t.Helper()
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
		return // No process has this ID.
	}
	if err != nil {
		t.Fatalf("open child PID %d after cleanup: %v", pid, err)
	}
	defer func() { _ = windows.CloseHandle(process) }()
	// Another program, such as a scanner, can keep an exited process open.
	if event, err := windows.WaitForSingleObject(process, 0); err != nil || event != windows.WAIT_OBJECT_0 {
		t.Fatalf("child PID %d still runs after cleanup: wait result %#x, %v", pid, event, err)
	}
}

// watchProcess returns a function that waits for the end of a process. The open
// handle keeps the ID from being given to another one.
func watchProcess(t *testing.T, pid int) (func(time.Duration) bool, error) {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = windows.CloseHandle(process) })
	return func(limit time.Duration) bool {
		event, err := windows.WaitForSingleObject(process, uint32(limit.Milliseconds()))
		return err == nil && event == windows.WAIT_OBJECT_0
	}, nil
}

// tcpSockets counts a process's TCP sockets in any state.
func tcpSockets(pid int) (int, error) {
	count := 0
	for _, protocol := range []string{"TCP", "TCPv6"} {
		rows, err := exec.Command("netstat", "-ano", "-p", protocol).Output()
		if err != nil {
			return 0, err
		}
		for row := range strings.Lines(string(rows)) {
			fields := strings.Fields(row)
			if len(fields) > 3 && strings.HasPrefix(fields[0], "TCP") && fields[len(fields)-1] == strconv.Itoa(pid) {
				count++
			}
		}
	}
	return count, nil
}

func duplicateWriter(writer *os.File) (*os.File, error) {
	current := windows.CurrentProcess()
	var duplicate windows.Handle
	if err := windows.DuplicateHandle(current, windows.Handle(writer.Fd()), current, &duplicate,
		0, false, windows.DUPLICATE_SAME_ACCESS); err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(duplicate), "held diagnostic fixture"), nil
}

// heldScratchCause is what the system says about a file that holdScratch holds.
const heldScratchCause = windows.ERROR_SHARING_VIOLATION

// holdScratch keeps a file open without sharing it, as a scanner may.
func holdScratch(t *testing.T, dir string) func() {
	t.Helper()
	name, err := windows.UTF16PtrFromString(filepath.Join(dir, "held"))
	if err != nil {
		t.Error(err)
	}
	handle, err := windows.CreateFile(name, windows.GENERIC_WRITE, 0, nil, windows.CREATE_NEW, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		t.Error(err)
	}
	return func() {
		if err := windows.CloseHandle(handle); err != nil {
			t.Error(err)
		}
	}
}

// startReadyFixture starts a process that says when it has done its work.
func startReadyFixture(t *testing.T, role string) *ownedProcess {
	t.Helper()
	process, output := startWindowsWorker(t, role)
	requireWorkerReady(t, process, output)
	return process
}

// Windows refuses memory above a hard cap, so a worker that asks for too much
// at once fails by itself before the host looks. The user still has to learn
// that the job was too large, not that the plugin crashed.
func TestWorkerRefusedMemoryReportsTheLimit(t *testing.T) {
	// No host watches this worker, so it can only leave by itself. What its job
	// remembers is what the host compares with the limit afterwards; see
	// TestWorkerThatLeftOverItsMemoryLimitReportsIt.
	const limit = fixtureMemoryHeld / 2
	process, output := startWindowsWorkerWithin(t, limit, "worker-test-memory")
	awaitWorkerExit(t, process)
	if used, err := process.memoryUse(); err != nil || used <= limit {
		t.Errorf("a refused worker's job remembers %d bytes, %v; want more than its limit of %d", used, err, limit)
	}
	requireStreamEnd(t, output)
	if _, err := process.reap(); err != nil {
		t.Error(err)
	}

	// In a session the host may look first or find the worker gone. The user
	// is told the same.
	owner := supervisor{maxWorkers: 1}
	run := startWithMemory(t, &owner, "worker-test-grpc-ends-burst", fixtureMemoryBudget)
	requireFailure(t, serveFixtureJob(t.Context(), run, readUntilEnd),
		Failure{Kind: FailureLimit, Resource: ResourceMemory, ExitCode: -1})
}
