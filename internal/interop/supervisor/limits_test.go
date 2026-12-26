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
	"testing"
	"time"

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/registry"
)

// Test budgets. They say nothing about what a product worker needs.
// The memory budget is generous because the race detector multiplies what a
// fixture uses; tests of that limit set their own.
var fixtureLimits = registry.Limits{Memory: 8 << 30, Scratch: 1 << 20}

// fixtureScratchFill is well over the test budget.
const fixtureScratchFill = 4 << 20

var fixtureSpool *os.File

// fillFixtureScratch writes to the working directory, as a worker does that
// was given no other place to write. The file stays open, as a spool file
// does: Windows directory listings can lag behind the size of an open file.
func fillFixtureScratch() bool {
	var err error
	if fixtureSpool, err = os.Create("spool"); err != nil {
		return false
	}
	_, err = fixtureSpool.Write(make([]byte, fixtureScratchFill))
	return err == nil
}

// scratchParent isolates the directory in which workers get their scratch.
func scratchParent(t *testing.T) string {
	t.Helper()
	parent := t.TempDir()
	for _, name := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(name, parent)
	}
	return parent
}

func requireNoScratch(t *testing.T, parent string) {
	t.Helper()
	if left, err := os.ReadDir(parent); err != nil || len(left) != 0 {
		t.Fatalf("scratch left behind: %v, %v", left, err)
	}
}

func startFixture(t *testing.T, owner *supervisor, role string) *worker {
	t.Helper()
	return startLaunch(t, owner, makeWorkerLaunch(t, role))
}

func startWithMemory(t *testing.T, owner *supervisor, role string, memory int64) *worker {
	t.Helper()
	launch := makeWorkerLaunch(t, role)
	launch.limits.Memory = memory
	return startLaunch(t, owner, launch)
}

func startLaunch(t *testing.T, owner *supervisor, launch workerLaunch) *worker {
	t.Helper()
	run, err := owner.start(t.Context(), 0, fixtureTransport, launch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	return run
}

// serveFixtureJob sends Execute and hands the running job to the test.
func serveFixtureJob(ctx context.Context, run *worker, job func(*jobStream) error) error {
	return run.serveNegotiatedSession(ctx, time.Now().Add(6*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, jobID: "fixture-job",
	}, func(stream *jobStream) error {
		if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
			Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "schedule.inspect"}},
		}); err != nil {
			return err
		}
		return job(stream)
	})
}

// awaitStop returns once the host has begun to end the worker.
func awaitStop(t *testing.T, run *worker) {
	t.Helper()
	select {
	case <-run.stop:
	case <-time.After(5 * time.Second):
		t.Error("worker was not stopped")
	}
}

func readUntilEnd(stream *jobStream) error {
	for {
		if _, err := stream.Recv(); err != nil {
			return err
		}
	}
}

// One worker goes over its budget while another works. Only the first is
// ended, at once, and nothing of it stays behind.
func TestWorkerOverScratchLimitIsEndedAlone(t *testing.T) {
	parent := scratchParent(t)
	owner := supervisor{maxWorkers: 2}
	greedy := startFixture(t, &owner, "worker-test-grpc-ends-scratch")
	modest := startFixture(t, &owner, "worker-test-grpc-ends-completed")
	err := serveFixtureJob(t.Context(), modest, func(stream *jobStream) error {
		var stopped time.Time
		err := serveFixtureJob(t.Context(), greedy, func(stream *jobStream) error {
			awaitStop(t, greedy)
			stopped = time.Now()
			return readUntilEnd(stream)
		})
		requireFailure(t, err, Failure{Kind: FailureLimit, Resource: ResourceScratch, ExitCode: -1})
		if took := time.Since(stopped); took >= shutdownGrace {
			t.Errorf("worker over its limit was given %s to leave", took)
		}
		_, err = stream.Recv()
		return err
	})
	if err != nil {
		t.Fatalf("worker within its budget: %v", err)
	}
	if greedy.escalated {
		t.Fatal("limit was reported as a missed grace period")
	}
	requireNoScratch(t, parent)
	if len(owner.runs) != 0 {
		t.Fatalf("%d slots still taken", len(owner.runs))
	}
}

// Before READY no file was sent, so the file cannot be what is too large.
func TestScratchLimitBeforeReadyIsAFailedStart(t *testing.T) {
	parent := scratchParent(t)
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-scratch-early")
	err := serveFixtureJob(t.Context(), run, readUntilEnd)
	requireFailure(t, err, Failure{Kind: FailureStart, ExitCode: -1})
	if errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("limit was not enforced during startup: %v", err)
	}
	requireNoScratch(t, parent)
}

func TestCancelOutranksScratchLimit(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-ends-scratch")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := serveFixtureJob(ctx, run, func(stream *jobStream) error {
		awaitStop(t, run)
		cancel()
		return readUntilEnd(stream)
	})
	requireFailure(t, err, Failure{Kind: FailureCanceled, ExitCode: -1})
}

// staysWithFullScratch waits until the worker has filled its scratch, and then
// through several measurements that do not end it.
func staysWithFullScratch(stream *jobStream, run *worker) error {
	for {
		info, err := os.Stat(filepath.Join(run.scratch, "spool"))
		if err == nil && info.Size() == fixtureScratchFill {
			break
		}
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if err := stream.Context().Err(); err != nil {
			return err
		}
		time.Sleep(10 * time.Millisecond)
	}
	select {
	case <-run.stop:
		return errors.New("worker was stopped for its scratch")
	case <-time.After(5 * limitInterval):
		return nil
	}
}

// The host has the whole result, so what the worker writes next cannot make
// the job fail.
func TestScratchLimitDoesNotUndoFinalResult(t *testing.T) {
	parent := scratchParent(t)
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-ends-completed-scratch")
	err := serveFixtureJob(t.Context(), run, func(stream *jobStream) error {
		if _, err := stream.Recv(); err != nil {
			return err
		}
		// Around the guard, which would hold back such a late command.
		if err := stream.stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
			Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{}}}); err != nil {
			return err
		}
		return staysWithFullScratch(stream, run)
	})
	if err != nil {
		t.Fatal(err)
	}
	requireNoScratch(t, parent)
}

// A virus scanner, for example, can keep a file open for a moment. The job's
// result stands, and the slot returns once the files are gone.
func TestScratchThatCannotBeDeletedKeepsTheSlot(t *testing.T) {
	parent := scratchParent(t)
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-ends-completed")
	var release func()
	err := serveFixtureJob(t.Context(), run, func(stream *jobStream) error {
		_, err := stream.Recv()
		release = holdScratch(t, run.scratch)
		return err
	})
	if err != nil {
		t.Fatalf("completed job = %v", err)
	}
	if _, err := owner.reserve("fixture"); !errors.Is(err, errWorkerUnhealthy) {
		t.Fatalf("launch while scratch remains = %v, want quarantine", err)
	}
	freed := owner.slotFreed()
	release()
	select {
	case <-freed:
	case <-time.After(10 * time.Second):
		t.Fatal("slot was not returned after the scratch could be deleted")
	}
	requireNoScratch(t, parent)
}

// A job that fails because its scratch is held says why, or nobody can find
// what held it. A worker can put project text in a file name, so none is named.
func TestQuarantineStatesWhyScratchRemains(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-ends-waiting")
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var release func()
	err := serveFixtureJob(ctx, run, func(stream *jobStream) error {
		release = holdScratch(t, run.scratch)
		cancel()
		return readUntilEnd(stream)
	})
	freed := owner.slotFreed()
	release()
	requireFailure(t, err, Failure{Kind: FailureUnhealthy, ExitCode: -1})
	if !errors.Is(err, errScratchHeld) || !errors.Is(err, heldScratchCause) {
		t.Errorf("quarantine = %v, want the reason %v: %v", err, errScratchHeld, heldScratchCause)
	}
	for _, name := range []string{filepath.Base(run.scratch), "held", "locked"} {
		if strings.Contains(err.Error(), name) {
			t.Errorf("quarantine names a file: %v", err)
		}
	}
	select {
	case <-freed:
	case <-time.After(10 * time.Second):
		t.Fatal("slot was not returned after the scratch could be deleted")
	}
}

func TestFailedLaunchLeavesNoScratch(t *testing.T) {
	missing := makeWorkerLaunch(t, "worker-test-exit")
	missing.path = filepath.Join(t.TempDir(), "missing")
	parent := scratchParent(t)
	owner := supervisor{maxWorkers: 1}
	if _, err := owner.start(t.Context(), 0, fixtureTransport, missing); err == nil {
		t.Fatal("missing executable started")
	}
	if _, err := owner.start(t.Context(), 0, refusingTransport{err: errors.New("fixture")}, missing); err == nil {
		t.Fatal("launch without an endpoint succeeded")
	}
	requireNoScratch(t, parent)
}

func TestScratchUse(t *testing.T) {
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, make([]byte, 1<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "a", "b"), 0o700); err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"top": 100, "a/one": 5000, "a/b/two": 7} {
		if err := os.WriteFile(filepath.Join(dir, name), make([]byte, size), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Three files and two directories, each charged 4096 bytes on top.
	want := int64(100 + 5000 + 7 + 5*4096)
	if err := os.Symlink(outside, filepath.Join(dir, "link")); err == nil {
		want += 4096 // The link itself, not what it names.
	}
	stopped := make(chan struct{})
	close(stopped)
	for name, tc := range map[string]struct {
		dir   string
		limit int64
		stop  chan struct{}
		check func(int64) bool
	}{
		"whole tree":     {dir, 1 << 30, nil, func(n int64) bool { return n == want }},
		"ends over":      {dir, 4096, nil, func(n int64) bool { return n > 4096 && n < want }},
		"ends when told": {dir, 1 << 30, stopped, func(n int64) bool { return n == 0 }},
	} {
		if used, err := scratchUse(tc.dir, tc.limit, tc.stop); err != nil || !tc.check(used) {
			t.Errorf("%s: %d bytes, %v; the tree holds %d", name, used, err, want)
		}
	}
	// Only the owner removes the directory, and only after the last
	// measurement. One that is missing earlier was moved, not emptied.
	if used, err := scratchUse(filepath.Join(dir, "gone"), 1<<30, nil); err == nil {
		t.Errorf("missing directory measured as %d bytes, want an error", used)
	}
}
