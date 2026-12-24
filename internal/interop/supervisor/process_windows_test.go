// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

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

	"golang.org/x/sys/windows"
)

const (
	platformRole       = "worker-test-launch"
	awkwardArgument    = "quoted \"path\" with spaces\\"
	parentOnlyVariable = "GOPMGR_TEST_PARENT_ONLY"
)

// runPlatformRole checks what this worker received, then stays alive so its
// host can look for handles it should not have.
func runPlatformRole() int {
	if !slices.Equal(os.Args[1:], []string{platformRole, awkwardArgument}) {
		return 93
	}
	dir, err := os.Getwd()
	if err != nil || !strings.EqualFold(os.Getenv("TEMP"), dir) || !strings.EqualFold(os.Getenv("TMP"), dir) {
		return 94
	}
	if os.Getenv("SystemRoot") == "" || len(os.Environ()) != 3 {
		return 95
	}
	if _, err := os.Stdout.Write([]byte{'R'}); err != nil {
		return 96
	}
	time.Sleep(30 * time.Second)
	return 92
}

func TestWorkerJobEndsWholeTree(t *testing.T) {
	for name, end := range map[string]func(*ownedProcess) error{
		"terminate": (*ownedProcess).terminate,
		// What Windows does for the worker's tree if the host itself dies.
		"last job handle closes": (*ownedProcess).closeJob,
	} {
		t.Run(name, func(t *testing.T) {
			process, output := startWindowsWorker(t, "worker-test-leader")
			requireWorkerReady(t, process, output)
			awaitWorkerExit(t, process)
			// The leader is gone, but its descendant holds the output open.
			if err := output.SetReadDeadline(time.Now().Add(50 * time.Millisecond)); err != nil {
				t.Fatal(err)
			}
			if _, err := output.Read(make([]byte, 1)); !errors.Is(err, os.ErrDeadlineExceeded) {
				t.Fatalf("descendant output before cleanup: %v, want deadline exceeded", err)
			}
			if err := end(process); err != nil {
				t.Fatal(err)
			}
			requireStreamEnd(t, output)
			state, err := process.reap()
			if err != nil || state.ExitCode() != 37 {
				t.Fatalf("leader after cleanup = %v, %v, want its own exit code 37", state, err)
			}
		})
	}
}

// A worker that cannot be contained must never run. Resuming it succeeds only
// if the refused launch left its thread suspended.
func TestUncontainedWorkerNeverRuns(t *testing.T) {
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	suspended, err := os.StartProcess(executable, []string{executable, "worker-test-descendant"}, &os.ProcAttr{
		Files: []*os.File{null, null, null},
		Sys:   &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW},
	})
	if err != nil {
		t.Fatal(err)
	}
	pid := suspended.Pid
	process := &ownedProcess{process: suspended} // No job to assign it to.
	t.Cleanup(func() { _ = suspended.Kill() })
	if err := process.containAndResume(); err == nil {
		t.Fatal("launch continued without containment")
	}
	if err := resumeWorker(uint32(pid)); err != nil {
		t.Fatalf("uncontained worker was not left suspended: %v", err)
	}
	if err := process.abandon(); err != nil {
		t.Fatal(err)
	}
	requireProcessGone(t, pid)
}

func TestWorkerJobEndsRunningLeader(t *testing.T) {
	process, output := startWindowsWorker(t, "worker-test-descendant")
	requireWorkerReady(t, process, output)
	if err := process.terminate(); err != nil {
		t.Fatal(err)
	}
	awaitWorkerExit(t, process)
	state, err := process.reap()
	if err != nil || state.ExitCode() != 1 {
		t.Fatalf("terminated leader = %v, %v, want exit code 1", state, err)
	}
	if err := process.terminate(); !errors.Is(err, os.ErrProcessDone) {
		t.Fatalf("terminate after reap: %v, want process already finished", err)
	}
}

func TestWorkerReceivesOnlyLaunchInputs(t *testing.T) {
	t.Setenv(parentOnlyVariable, "fixture")
	reader, writer, err := openWorkerOutput()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = reader.Close(); _ = writer.Close() })
	if err := windows.SetHandleInformation(windows.Handle(writer.Fd()),
		windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		t.Fatal(err)
	}
	process, output := startWindowsWorker(t, platformRole, awkwardArgument)
	requireWorkerReady(t, process, output)
	// Only a copy inside the running worker could keep this stream open.
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	requireStreamEnd(t, reader)
}

func TestWorkerLaunchRefusesMissingStream(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for missing := range 3 {
		stdio := [3]*os.File{null, null, null}
		stdio[missing] = nil
		process, err := startProcess(executable, []string{executable, "worker-test-exit"}, t.TempDir(), fixtureLimits.Memory, stdio)
		if process != nil || err == nil {
			t.Fatalf("launch without stream %d = %v, %v", missing, process, err)
		}
	}
}

// The host closes its end as soon as it has written the bootstrap, usually
// before the worker has started reading.
func TestWorkerInputSurvivesHostClose(t *testing.T) {
	reader, writer, err := openWorkerInput()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = reader.Close() }()
	sent := strings.Repeat("frame", 800)
	if _, err := writer.WriteString(sent); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	if got, err := io.ReadAll(reader); err != nil || string(got) != sent {
		t.Fatalf("worker read %d bytes, %v, want the %d sent", len(got), err, len(sent))
	}
}

func startWindowsWorker(t *testing.T, args ...string) (*ownedProcess, *os.File) {
	t.Helper()
	return startWindowsWorkerWithin(t, fixtureLimits.Memory, args...)
}

func startWindowsWorkerWithin(t *testing.T, memory int64, args ...string) (*ownedProcess, *os.File) {
	t.Helper()
	output, writer, err := openWorkerOutput()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = output.Close() })
	defer func() { _ = writer.Close() }()
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	process, err := startProcess(executable, append([]string{executable}, args...), t.TempDir(), memory, [3]*os.File{null, writer, null})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if process.process == nil {
			return
		}
		// Kill also reaches a worker that a defect left outside its job.
		if err := process.process.Kill(); err != nil && !errors.Is(err, os.ErrProcessDone) {
			t.Error(err)
		}
		if err := errors.Join(process.terminate(), process.observeExit()); err != nil {
			t.Error(err)
		}
		if _, err := process.reap(); err != nil {
			t.Error(err)
		}
	})
	return process, output
}

func requireWorkerReady(t *testing.T, process *ownedProcess, output *os.File) {
	t.Helper()
	if err := output.SetReadDeadline(time.Now().Add(10 * time.Second)); err != nil {
		t.Fatal(err)
	}
	var ready [1]byte
	if _, err := io.ReadFull(output, ready[:]); err != nil || ready[0] != 'R' {
		// The fixture's exit code says which of its checks failed.
		awaitWorkerExit(t, process)
		state, reapErr := process.reap()
		t.Fatalf("worker ready byte = %q, err = %v; worker ended with %v, %v", ready, err, state, reapErr)
	}
}

func requireStreamEnd(t *testing.T, stream *os.File) {
	t.Helper()
	if err := stream.SetReadDeadline(time.Now().Add(5 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := stream.Read(make([]byte, 1)); !errors.Is(err, io.EOF) {
		t.Fatalf("stream = %v, want EOF", err)
	}
}

func awaitWorkerExit(t *testing.T, process *ownedProcess) {
	t.Helper()
	exited := make(chan error, 1)
	go func() { exited <- process.observeExit() }()
	select {
	case err := <-exited:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("worker exit was not observed")
	}
}
