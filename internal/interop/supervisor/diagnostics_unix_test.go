// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/unix"

	"gopmgr/internal/interop/ipc"
)

func writeWorkerNoise() int {
	if readFixtureBootstrap() == nil {
		return 98
	}
	const marker = "private-fixture-task-note"
	// Coverage-enabled fixture children write counters in their test scratch
	// directory instead of adding a runtime warning to the expected stderr.
	if err := os.Setenv("GOCOVERDIR", "."); err != nil {
		return 97
	}
	if _, err := os.Stdout.WriteString(strings.Repeat(marker, 49000)); err != nil {
		return 95
	}
	if _, err := os.Stderr.WriteString(strings.Repeat(marker, 31000)); err != nil {
		return 96
	}
	return 37
}

func TestSupervisorDrainsBothDiagnosticStreamsBeyondCap(t *testing.T) {
	var owner supervisor
	run, err := owner.start(ipc.UnixTransport{}, makeWorkerLaunch(t, "worker-test-noise"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	select {
	case <-run.done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker output blocked process exit")
	}
	if run.err != nil || run.state == nil || run.state.ExitCode() != 37 {
		t.Fatalf("noisy worker ended with process state %v, error %v", run.state, run.err)
	}
	// The fixture token has 25 bytes, emitted 49,000 and 31,000 times.
	wantStdout := diagnosticCounts{withinWindow: 65536, excess: 1159464, complete: true}
	wantStderr := diagnosticCounts{withinWindow: 65536, excess: 709464, complete: true}
	if run.stdout != wantStdout || run.stderr != wantStderr {
		t.Fatalf("worker diagnostic counts = %+v, %+v, want %+v, %+v", run.stdout, run.stderr, wantStdout, wantStderr)
	}
}

func TestWorkerDiagnosticDeadlineMarksHeldStreamIncomplete(t *testing.T) {
	diagnostics, err := openWorkerDiagnostics()
	if err != nil {
		t.Fatal(err)
	}
	// Hold a separate writer open as a descendant would. No child process
	// needs to outlive the test to exercise the stalled read.
	fd, err := unix.Dup(int(diagnostics.stdout.writer.Fd()))
	if err != nil {
		_ = diagnostics.closeUnused()
		t.Fatal(err)
	}
	held := os.NewFile(uintptr(fd), "held diagnostic fixture")
	t.Cleanup(func() { _ = held.Close() })
	if err := diagnostics.start(); err != nil {
		_, _, _ = diagnostics.finish(time.Now())
		t.Fatal(err)
	}
	stdout, _, err := diagnostics.finish(time.Now().Add(100 * time.Millisecond))
	if !errors.Is(err, os.ErrDeadlineExceeded) || stdout.complete || stdout.withinWindow != 0 || stdout.excess != 0 {
		t.Fatalf("held stdout = %+v, error %v", stdout, err)
	}
}
