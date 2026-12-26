// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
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
	owner := supervisor{maxWorkers: 2}
	run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-noise"))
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

// A process outside the worker's containment can keep a pipe open after the
// worker is reaped. The caller still hears back on time, with an error.
func TestSupervisorQuarantinesHeldDiagnosticStream(t *testing.T) {
	tests := map[string]struct {
		shutdownRequested bool
		handshakeExpired  bool
		callerCanceled    bool
		exit, relaunch    error
	}{
		"spontaneous exit":   {},
		"requested shutdown": {shutdownRequested: true},
		"handshake timeout":  {handshakeExpired: true},
		"canceled caller":    {callerCanceled: true},
		// A worker that was never reaped stays blocked for its own reason.
		"lost ownership": {exit: syscall.ECHILD, relaunch: errWorkerUnhealthy},
	}
	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			t.Parallel() // Pipe deadlines need real time.
			owner := supervisor{maxWorkers: 2}
			run, err := owner.reserve("fixture")
			if err != nil {
				t.Fatal(err)
			}
			run.endpoint = &observedEndpoint{}
			run.scratch, run.limits = t.TempDir(), fixtureLimits
			run.diagnostics, err = openWorkerDiagnostics()
			if err != nil {
				t.Fatal(err)
			}
			held, err := duplicateWriter(run.diagnostics.stdout.writer)
			if err != nil {
				_ = run.diagnostics.closeUnused()
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = held.Close() })
			if err := run.diagnostics.start(); err != nil {
				_, _, _ = run.diagnostics.finish(time.Now())
				t.Fatal(err)
			}
			process := &controlledProcess{exit: make(chan error, 1), reapPermit: make(chan struct{})}
			close(process.reapPermit)
			if test.handshakeExpired || test.callerCanceled {
				owner.mu.Lock()
				run.retainBootstrapCredentialLocked(&[32]byte{1}, time.Now().Add(time.Minute))
				owner.mu.Unlock()
				go func() {
					<-run.stop
					process.exit <- nil
				}()
			} else {
				process.exit <- test.exit
			}
			owned := make(chan struct{})
			own := func() {
				run.own(process, false)
				close(owned)
			}
			// A failed start allows a retry, unless the plugin is blocked too.
			requireBlockedStart := func(deadline time.Time, reason workerStartupFailure) {
				t.Helper()
				err := run.serveSession(t.Context(), deadline, "fixture-job", nil, nil)
				if !errors.Is(err, reason) || !errors.Is(err, errWorkerUnhealthy) {
					t.Fatalf("session of a quarantined worker = %v, want %q and unhealthy", err, reason)
				}
				requireFailure(t, err, Failure{Kind: FailureUnhealthy, ExitCode: -1})
			}
			if test.shutdownRequested {
				deadline := run.requestShutdown()
				go own()
				// The caller must learn the cause, not only that time ran out.
				if err := run.shutdown(); !errors.Is(err, os.ErrDeadlineExceeded) || errors.Is(err, errWorkerUnhealthy) {
					t.Fatalf("shutdown with a held stream = %v", err)
				}
				// The drain uses the shutdown budget, not a fresh interval.
				if left := time.Until(deadline); left > 500*time.Millisecond {
					t.Fatalf("drain ended %s before the shutdown deadline", left)
				}
			} else {
				go own()
			}
			if test.handshakeExpired {
				requireBlockedStart(time.Now(), workerHandshakeExpired)
			}
			if test.callerCanceled {
				// Scratch that a second attempt deletes is not why.
				time.AfterFunc(300*time.Millisecond, holdScratch(t, run.scratch))
				ctx, cancel := context.WithCancel(t.Context())
				cancel()
				err := run.serveSession(ctx, time.Now().Add(time.Minute), "fixture-job", nil, nil)
				if !errors.Is(err, context.Canceled) || errors.Is(err, errScratchHeld) {
					t.Fatalf("canceled session = %v, want the cancel too and no word of scratch", err)
				}
				requireFailure(t, err, Failure{Kind: FailureUnhealthy, ExitCode: -1})
			}
			select {
			case <-run.done:
			case <-time.After(10 * time.Second):
				t.Fatal("a held diagnostic stream blocked worker cleanup")
			}
			if !errors.Is(run.err, os.ErrDeadlineExceeded) || run.stdout != (diagnosticCounts{}) || !run.stderr.complete {
				t.Fatalf("held stdout = %+v, stderr = %+v, error %v", run.stdout, run.stderr, run.err)
			}
			if !test.shutdownRequested && !test.handshakeExpired && !test.callerCanceled {
				requireBlockedStart(time.Now().Add(time.Second), workerNeverReady)
			}
			// Whatever holds the pipe outlived containment, so the plugin must
			// not start again until it lets go.
			if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
				t.Fatalf("launch while worker output is held = %v", err)
			}
			if other, err := owner.reserve("other"); err != nil {
				t.Fatalf("launch of another plugin = %v", err)
			} else {
				// The held worker still counts against the limit, and its own
				// plugin still learns the reason that a wait cannot fix.
				if _, err := owner.reserve("third"); !errors.Is(err, errWorkerCapacity) {
					t.Fatalf("launch beyond the limit = %v", err)
				}
				if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
					t.Fatalf("launch of the held plugin at the limit = %v", err)
				}
				other.finish(false)
			}
			// More than a pipe holds: its writer must not be left blocked.
			wrote := make(chan error, 1)
			go func() {
				_, err := held.Write(make([]byte, 1<<20))
				wrote <- err
			}()
			select {
			case err := <-wrote:
				if err != nil {
					t.Fatalf("write to a held stream after the drain = %v", err)
				}
			case <-time.After(5 * time.Second):
				t.Fatal("a held stream blocked its writer after the drain")
			}
			// It can also still write files after the first deletion.
			if err := os.MkdirAll(filepath.Join(run.scratch, "late"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := held.Close(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-owned:
			case <-time.After(5 * time.Second):
				t.Fatal("the owner did not notice that worker output closed")
			}
			if _, err := os.Stat(run.scratch); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("scratch written while the output was held = %v, want it deleted", err)
			}
			if _, err := owner.reserve("fixture"); !errors.Is(err, test.relaunch) {
				t.Fatalf("launch after worker output closed = %v, want %v", err, test.relaunch)
			}
		})
	}
}
