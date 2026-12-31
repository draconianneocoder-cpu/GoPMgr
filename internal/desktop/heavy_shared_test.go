// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"errors"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"runtime/metrics"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"
)

// shownStates makes q tell its states to the returned functions: the newest
// one, which is what the window shows, and whether any said that another copy
// of GoPMgr has the turn.
func shownStates(q *heavyQueue) (newest func() HeavyWorkWire, sawOther func() bool) {
	var mu sync.Mutex
	var last HeavyWorkWire
	var other bool
	q.changed = func(s HeavyWorkWire) {
		mu.Lock()
		defer mu.Unlock()
		other = other || (s.Running == "" && len(s.Waiting) > 0)
		if s.Revision > last.Revision {
			last = s
		}
	}
	return func() HeavyWorkWire { mu.Lock(); defer mu.Unlock(); return last },
		func() bool { mu.Lock(); defer mu.Unlock(); return other }
}

// Two open copies of GoPMgr that each took a quarter of the memory took half
// of it together. Both start as the program does, on one data folder.
func TestTwoOpenCopiesTakeTurns(t *testing.T) {
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	var copies [2]*App
	for i := range copies {
		app, err := NewApp()
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { app.shutdown(context.Background()) })
		copies[i] = app
	}
	newest, _ := shownStates(&copies[1].heavy)
	first, err := copies[0].heavy.enter(heavyReport, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	type result struct {
		task *heavyTask
		err  error
	}
	second := make(chan result, 1)
	go func() {
		task, err := copies[1].heavy.enter(heavyLevelling, 0, nil, nil)
		second <- result{task, err}
	}()
	for deadline := time.Now().Add(30 * time.Second); len(newest().Waiting) == 0; time.Sleep(time.Millisecond) {
		if time.Now().After(deadline) || len(second) > 0 {
			t.Fatal("the second copy did not wait for the first")
		}
	}
	if s := newest(); s.Running != "" || !slices.Equal(s.Waiting, []heavyKind{heavyLevelling}) {
		t.Errorf("the second window was told %+v, want levelling to wait and nothing of its own to run", s)
	}
	first.leave()
	r := <-second
	if r.err != nil {
		t.Fatal(r.err)
	}
	if s := newest(); s.Running != heavyLevelling || len(s.Waiting) != 0 {
		t.Errorf("after its turn came the second window was told %+v, want levelling to run", s)
	}
	r.task.leave()
}

// Whatever ends a wait for a task of the same window must end one for
// another copy too; without that the user could not even quit. The task then
// holds nothing that another one needs.
func TestAWaitForAnotherCopyCanBeEnded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "turn")
	synctest.Test(t, func(t *testing.T) {
		elsewhere, app := heavyQueue{lockPath: path}, &App{heavy: heavyQueue{lockPath: path}}
		other, err := elsewhere.enter(heavyReport, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		app.heavy.changed = func(s HeavyWorkWire) {
			if s.Running == heavyLevelling {
				t.Errorf("announced levelling while another copy held the turn: %+v", s)
			}
		}
		host, closeWindow := context.WithCancel(context.Background())
		for _, tc := range []struct {
			name string
			end  func()
			want error
		}{
			{"stop waiting", func() { app.StopWaitingWork("") }, errHeavyWaitStopped},
			{"sign-out", app.heavy.stopForSession, errSessionChanged},
			{"the project closes", app.heavy.stopForProject, errHeavyProjectClosed},
			{"the window closes", closeWindow, errHeavyWaitStopped},
		} {
			done := make(chan error, 1)
			go func() { _, err := app.heavy.enter(heavyLevelling, 8<<20, host, nil); done <- err }()
			time.Sleep(time.Minute)
			synctest.Wait()
			if len(done) != 0 {
				t.Fatalf("%s: the task did not wait: %v", tc.name, <-done)
			}
			probe := make(chan error, 1)
			go func() { _, err := app.heavy.enter(heavyReport, 1, host, nil); probe <- err }()
			synctest.Wait()
			if len(probe) != 1 || !errors.Is(<-probe, errWaitingBytesFull) {
				t.Fatal("shared-lock waiter did not reserve its inputs")
			}
			tc.end()
			if err := <-done; !errors.Is(err, tc.want) {
				t.Errorf("%s: the wait ended with %v, want %v", tc.name, err, tc.want)
			}
		}
		other.leave()
		for _, q := range []*heavyQueue{&app.heavy, &elsewhere} {
			task, err := q.enter(heavyReport, 0, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			task.leave()
		}
	})
}

// Pause the handoff after the local turn passes, before the next caller
// checks the file lock. Stop waiting must still reach that caller.
func TestStopWaitingDuringSharedHandoff(t *testing.T) {
	app := &App{heavy: heavyQueue{lockPath: filepath.Join(t.TempDir(), "turn")}}
	first, err := app.heavy.enter(heavyReport, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	defer cancel(nil)
	next := &heavyTask{kind: heavyLevelling, ctx: ctx, cancel: cancel, turn: make(chan struct{})}
	if err := app.heavy.add(next); err != nil {
		first.leave()
		t.Fatal(err)
	}
	defer app.heavy.remove(next)
	first.leave()
	app.StopWaitingWork(string(heavyLevelling))
	if err := context.Cause(ctx); !errors.Is(err, errHeavyWaitStopped) {
		t.Fatalf("stop during handoff: got %v, want %v", err, errHeavyWaitStopped)
	}
}

// The next task of the same copy must not meet the lock of the one before
// it: it would wait for nothing and tell the user of a copy that is not
// there.
func TestTasksOfOneCopyDoNotWaitForThemselves(t *testing.T) {
	q := heavyQueue{lockPath: filepath.Join(t.TempDir(), "turn")}
	_, sawOther := shownStates(&q)
	var tasks sync.WaitGroup
	for range 8 {
		tasks.Go(func() {
			for range 50 {
				task, err := q.enter(heavyReport, 0, nil, nil)
				if err != nil {
					t.Error(err)
					return
				}
				task.leave()
			}
		})
	}
	tasks.Wait()
	if sawOther() {
		t.Error("a task was told that another copy has the turn")
	}
}

// Go keeps the memory of a finished task to use it again. Another copy of
// GoPMgr cannot, so taking turns alone left both copies as large as before.
func TestAFinishedTaskGivesItsMemoryBack(t *testing.T) {
	kept := func() uint64 {
		s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/memory/classes/heap/free:bytes"}}
		metrics.Read(s)
		return s[0].Value.Uint64() + s[1].Value.Uint64()
	}
	q := heavyQueue{lockPath: filepath.Join(t.TempDir(), "turn")}
	task, err := q.enter(heavyReport, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	debug.FreeOSMemory() // what earlier tests freed must not hide the task's memory
	before := kept()
	work := make([]byte, 256<<20)
	runtime.KeepAlive(work)
	if grown := kept() - before; grown < 200<<20 {
		t.Fatalf("the task took %d MiB, too little to show anything", grown>>20)
	}
	task.leave()
	if after := kept(); after > before+64<<20 {
		t.Errorf("after its turn GoPMgr keeps %d MiB more than before", (after-before)>>20)
	}
}

// The turn between copies protects memory. Where the file cannot be locked,
// as on some network drives, work goes on as it did before there was one.
func TestWorkGoesOnWhereCopiesCannotTakeTurns(t *testing.T) {
	q := heavyQueue{lockPath: filepath.Join(t.TempDir(), "missing", "turn")}
	call, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	task, err := q.enter(heavyReport, 0, nil, call)
	if err != nil {
		t.Fatal(err)
	}
	task.leave()
}
