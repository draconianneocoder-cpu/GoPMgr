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

// A descendant that left the process group can keep a pipe open after the
// worker is reaped. The owner must still finish, on time and with an error.
func TestSupervisorBoundsDrainOfHeldDiagnosticStream(t *testing.T) {
	tests := map[string]struct{ shutdownRequested bool }{
		"spontaneous exit":   {shutdownRequested: false},
		"requested shutdown": {shutdownRequested: true},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // Pipe deadlines need real time.
			var owner supervisor
			run, err := owner.reserve("fixture")
			if err != nil {
				t.Fatal(err)
			}
			run.endpoint = &observedEndpoint{}
			run.diagnostics, err = openWorkerDiagnostics()
			if err != nil {
				t.Fatal(err)
			}
			fd, err := unix.Dup(int(run.diagnostics.stdout.writer.Fd()))
			if err != nil {
				_ = run.diagnostics.closeUnused()
				t.Fatal(err)
			}
			held := os.NewFile(uintptr(fd), "held diagnostic fixture")
			t.Cleanup(func() { _ = held.Close() })
			if err := run.diagnostics.start(); err != nil {
				_, _, _ = run.diagnostics.finish(time.Now())
				t.Fatal(err)
			}
			process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
			close(process.reapPermit)
			process.exit <- nil
			if test.shutdownRequested {
				deadline := run.requestShutdown()
				go run.own(process, false)
				// The caller must learn the cause, not only that time ran out.
				if err := run.shutdown(); !errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, errWorkerUnhealthy) {
					t.Fatalf("shutdown with a held stream = %v", err)
				}
				// The drain uses the shutdown budget, not a fresh interval.
				if left := time.Until(deadline); left > 500*time.Millisecond {
					t.Fatalf("drain ended %s before the shutdown deadline", left)
				}
			} else {
				go run.own(process, false)
			}
			select {
			case <-run.done:
			case <-time.After(10 * time.Second):
				t.Fatal("a held diagnostic stream blocked worker cleanup")
			}
			if !errors.Is(run.err, os.ErrDeadlineExceeded) || run.stdout != (diagnosticCounts{}) || !run.stderr.complete {
				t.Fatalf("held stdout = %+v, stderr = %+v, error %v", run.stdout, run.stderr, run.err)
			}
			fresh, err := owner.reserve("fixture")
			if err != nil {
				t.Fatalf("launch after a drain error = %v", err)
			}
			fresh.finish(false)
		})
	}
}
