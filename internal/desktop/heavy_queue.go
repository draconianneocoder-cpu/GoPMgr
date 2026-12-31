// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"errors"
	"fmt"
	"log"
	"reflect"
	"runtime/debug"
	"slices"
	"sync"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/filelock"
)

// heavyKind names a task that can need much memory. The interface has a name
// for each (heavy.kind.* in its message catalog).
type heavyKind string

const (
	heavySimulation     heavyKind = "simulation"
	heavyRiskReport     heavyKind = "risk_report"
	heavyScheduleImport heavyKind = "schedule_import"
	heavyMeasurement    heavyKind = "import_measurement"
	heavyTableImport    heavyKind = "table_import"
	heavyLevelling      heavyKind = "levelling"
	heavySplitPreview   heavyKind = "split_preview"
	heavyHistogram      heavyKind = "histogram"
	heavyScheduleAudit  heavyKind = "schedule_audit"
	heavyScheduleExport heavyKind = "schedule_export"
	heavyCalendarExport heavyKind = "calendar_export"
	heavyReportCheck    heavyKind = "report_check"
	heavyReport         heavyKind = "report"
)

// simulates reports whether StopSimulations stops the task.
func (k heavyKind) simulates() bool { return k == heavySimulation || k == heavyRiskReport }

// needsProject reports whether the task works on the open project.
func (k heavyKind) needsProject() bool { return k != heavyMeasurement && k != heavyTableImport }

// stopped is the error of a task that the user stopped.
func (k heavyKind) stopped() error {
	if k.simulates() {
		return errSimulationStopped
	}
	return errHeavyWaitStopped
}

// The owner approved 16 waiting places per copy on 2026-12-30.
const maxHeavyWaiting = 16

// Decoded waiting inputs per copy (MEM-04, 2026-12-31). One extra
// byte represents any oversized request without overflowing the sum.
const maxWaitingBytes = 8 << 20

func inputBytes(fields ...string) int {
	n := 0
	for _, field := range fields {
		if len(field) > maxWaitingBytes-n {
			return maxWaitingBytes + 1
		}
		n += len(field)
	}
	return n
}

func reportInputBytes(sections []documents.ReportSection, fields ...string) int {
	stride := int(reflect.TypeFor[documents.ReportSection]().Size())
	if cap(sections) > maxWaitingBytes/stride {
		return maxWaitingBytes + 1
	}
	n := cap(sections)*stride + inputBytes(fields...)
	for i := range sections {
		if n > maxWaitingBytes {
			return maxWaitingBytes + 1
		}
		s := &sections[i]
		n += inputBytes(s.DocumentID, s.Title, s.Description)
		if a := s.ScheduleAudit; a != nil {
			n += int(reflect.TypeFor[documents.ScheduleAuditSection]().Size()) + inputBytes(a.ChartID, a.ReportingDate, a.Profile)
		}
	}
	return min(n, maxWaitingBytes+1)
}

var (
	errWaitingInputTooLarge    = errors.New("This request exceeds the 8 MiB input limit. Reduce its size and try again.")
	errWaitingBytesFull        = errors.New("Waiting tasks would exceed the 8 MiB input limit. Try again after another task starts or is cancelled.")
	errHeavyQueueFull          = fmt.Errorf("%d large tasks are already waiting. Try again when a place is free.", maxHeavyWaiting)
	errSimulationStopped       = errors.New("simulation stopped")
	errSimulationProjectClosed = errors.New("the project was closed while the simulation was in progress, so it was stopped")
	errHeavyWaitStopped        = errors.New("you stopped waiting for another task to finish, so this was not done")
	errHeavyProjectClosed      = errors.New("the project was closed while this waited for another task to finish, so it was not done")
	errHeavyProjectChanged     = errors.New("the open project changed while this waited for another task to finish, so it was not done; try again")
)

// heavyQueue runs heavy tasks one at a time, in the order they were asked
// for, because each may use the share of memory that is set for all of them
// (docs/review/heavy-work-memory-owner-decision-2026-12-28.md). Saving never
// takes a turn. A task must not ask for a second turn while it has one: it
// would wait for itself. The zero value is ready to use.
//
// Open copies of GoPMgr with the same lockPath take turns too
// (docs/review/shared-memory-owner-decisions-2026-12-29.md). The order is
// kept within a copy, not between copies.
type heavyQueue struct {
	mu       sync.Mutex
	tasks    []*heavyTask // the first has the turn, the others wait
	revision uint64
	lockPath string // set before use; empty if other copies do not count
	// changed, if set, is told each new state. Two calls can overlap, so
	// only the state with the highest revision counts.
	changed func(HeavyWorkWire)
}

// The local queue head still waits until the shared turn is resolved.
type heavyPhase uint8

const (
	heavyPending heavyPhase = iota
	heavyElsewhere
	heavyRunning
)

// heavyTask is one task's turn. ctx ends when the task is to stop, with the
// reason as its cause; leave gives up the turn and may be called again.
type heavyTask struct {
	inputBytes int
	kind       heavyKind
	ctx        context.Context
	cancel     context.CancelCauseFunc
	turn       chan struct{} // closed when first in the local queue
	leave      func()
	phase      heavyPhase // guarded by the queue's mu
	detached   bool       // removed with other cancelled waiters, also guarded by mu
	unlock     func()     // gives the turn on to other copies; nil if not taken
}

// sharedRetry is how often a task asks again for a turn that another copy
// of GoPMgr has. The system could wait for it, but such a wait has no end
// when the user stops waiting or quits.
const sharedRetry = 100 * time.Millisecond

// HeavyWorkWire tells the window which heavy task runs and which wait.
type HeavyWorkWire struct {
	Revision uint64      `json:"revision"`
	Running  heavyKind   `json:"running"` // empty when none runs here; if one waits then, another copy has the turn
	Waiting  []heavyKind `json:"waiting"`
}

// enter waits for a turn. It returns the reason if the task is to stop
// first. host is the application's context, which ends when the window
// closes; nil outside the desktop application. call is the context of the
// call itself; nil if it has none.
func (q *heavyQueue) enter(kind heavyKind, bytes int, host, call context.Context) (*heavyTask, error) {
	if host != nil && host.Err() != nil {
		return nil, kind.stopped()
	}
	if call == nil {
		call = context.Background()
	}
	ctx, cancel := context.WithCancelCause(call)
	t := &heavyTask{inputBytes: bytes, kind: kind, ctx: ctx, cancel: cancel, turn: make(chan struct{})}
	unwatch := func() bool { return true }
	if host != nil {
		unwatch = context.AfterFunc(host, func() { cancel(kind.stopped()) })
	}
	t.leave = sync.OnceFunc(func() {
		unwatch()
		cancel(nil)
		// First, or the next task here would find the turn still taken.
		if t.unlock != nil {
			// Go keeps the memory of a finished task for the next one,
			// which another copy of GoPMgr cannot use.
			debug.FreeOSMemory()
			t.unlock()
		}
		q.remove(t)
	})
	if err := q.add(t); err != nil {
		unwatch()
		cancel(err)
		return nil, err
	}
	select {
	case <-t.turn:
		q.takeShared(t)
	case <-ctx.Done():
	}
	// Both can have happened; a task that is to stop never starts.
	if ctx.Err() != nil {
		err := context.Cause(ctx)
		t.leave()
		return nil, err
	}
	return t, nil
}

// takeShared waits until no other copy of GoPMgr runs a heavy task, or until
// t is to stop. Where the lock does not work, t goes on: work that is
// refused for good would be worse than two tasks at once.
func (q *heavyQueue) takeShared(t *heavyTask) {
	for q.lockPath != "" && t.ctx.Err() == nil {
		unlock, err := filelock.Try(q.lockPath)
		if err == nil {
			t.unlock = unlock
			break
		}
		if !errors.Is(err, filelock.ErrHeld) {
			log.Printf("heavy: other open copies of GoPMgr are not waited for: %v", err)
			break
		}
		q.setPhase(t, heavyElsewhere)
		select {
		case <-time.After(sharedRetry):
		case <-t.ctx.Done():
			return
		}
	}
	q.setPhase(t, heavyRunning)
}

func (q *heavyQueue) setPhase(t *heavyTask, phase heavyPhase) {
	q.mu.Lock()
	// Serialize the grant with StopWaitingWork. If stopping won, enter
	// releases any lock already acquired without announcing a running task.
	if t.phase == phase || t.ctx.Err() != nil {
		q.mu.Unlock()
		return
	}
	t.phase = phase
	q.publishAndUnlock()
}

func (q *heavyQueue) add(t *heavyTask) error {
	q.mu.Lock()
	if err := context.Cause(t.ctx); err != nil {
		q.mu.Unlock()
		return err
	}
	if t.inputBytes > maxWaitingBytes {
		q.mu.Unlock()
		return errWaitingInputTooLarge
	}
	// A head checking or waiting for the shared lock still needs a place.
	// Count cancelled entries until removal so the list itself stays bounded.
	waiting := q.tasks
	if len(waiting) > 0 && waiting[0].phase == heavyRunning {
		waiting = waiting[1:]
	}
	if len(waiting) >= maxHeavyWaiting {
		q.mu.Unlock()
		return errHeavyQueueFull
	}
	// Derive the balance from the same locked snapshot as the place count.
	// Promotion and cancellation need no separate accounting updates.
	remaining := maxWaitingBytes - t.inputBytes
	for _, other := range waiting {
		if other.inputBytes > remaining {
			q.mu.Unlock()
			return errWaitingBytesFull
		}
		remaining -= other.inputBytes
	}
	q.tasks = append(q.tasks, t)
	if len(q.tasks) == 1 {
		close(t.turn)
	}
	q.publishAndUnlock()
	return nil
}

// remove takes t out, whether it runs or waits, and gives the turn on.
func (q *heavyQueue) remove(t *heavyTask) {
	q.mu.Lock()
	if t.detached {
		q.mu.Unlock()
		return
	}
	// A single stop can cancel many callers. Remove them in one pass so
	// the window never gets a shrinking list of already stopped tasks.
	// Only the head's own leave can release its turn and shared lock.
	head := q.tasks[0]
	q.tasks = slices.DeleteFunc(q.tasks, func(other *heavyTask) bool {
		if other == t {
			return true
		}
		if other != head && other.ctx.Err() != nil {
			other.detached = true
			return true
		}
		return false
	})
	if t == head && len(q.tasks) > 0 {
		close(q.tasks[0].turn)
	}
	q.publishAndUnlock()
}

// publishAndUnlock tells changed the state that q.mu, which it releases, has
// guarded.
func (q *heavyQueue) publishAndUnlock() {
	// Until the first lock attempt resolves, neither a running task nor
	// a wait for another copy would be accurate.
	if len(q.tasks) > 0 && q.tasks[0].phase == heavyPending {
		q.mu.Unlock()
		return
	}
	q.revision++
	state := HeavyWorkWire{Revision: q.revision, Waiting: []heavyKind{}}
	for i, t := range q.tasks {
		if i == 0 && t.phase == heavyRunning {
			state.Running = t.kind
		} else if t.ctx.Err() == nil {
			state.Waiting = append(state.Waiting, t.kind)
		}
	}
	changed := q.changed
	q.mu.Unlock()
	if changed != nil {
		changed(state)
	}
}

// stop ends each task, running or waiting, for which reason gives one. It
// returns at once. A waiting task ends then; a running one keeps its turn
// until it has noticed.
func (q *heavyQueue) stop(reason func(kind heavyKind, waiting bool) error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	for _, t := range q.tasks {
		if err := reason(t.kind, t.phase != heavyRunning); err != nil {
			t.cancel(err)
		}
	}
}

// stopForSession ends every task when its user signs out.
func (q *heavyQueue) stopForSession() {
	q.stop(func(heavyKind, bool) error { return errSessionChanged })
}

// stopForProject ends every task that works on the project being closed.
func (q *heavyQueue) stopForProject() {
	q.stop(func(kind heavyKind, _ bool) error {
		switch {
		case kind.simulates():
			return errSimulationProjectClosed
		case kind.needsProject():
			return errHeavyProjectClosed
		default:
			return nil
		}
	})
}

// StopSimulations stops the schedule simulations and risk-report exports
// that are running or waiting. Each returns errSimulationStopped, unless it
// had already finished simulating.
func (a *App) StopSimulations() {
	a.heavy.stop(func(kind heavyKind, _ bool) error {
		if kind.simulates() {
			return errSimulationStopped
		}
		return nil
	})
}

// StopWaitingWork ends the heavy tasks of one kind, or of every kind if it
// is empty, that still wait for their turn. The running one goes on.
func (a *App) StopWaitingWork(kind string) {
	a.heavy.stop(func(k heavyKind, waiting bool) error {
		if waiting && (kind == "" || kind == string(k)) {
			return k.stopped()
		}
		return nil
	})
}

// heavyScope is the project and session a heavy task was asked for in.
type heavyScope struct {
	db    *db.Database // nil when no project is open
	epoch uint64
}

func (a *App) heavyScope() heavyScope {
	a.mu.RLock()
	defer a.mu.RUnlock()
	return heavyScope{db: a.db, epoch: a.epoch}
}

// startHeavy waits for a turn, then makes sure that the project and session
// the task was asked for in are still the open ones: a repair can replace
// the project's handle without ending the tasks that wait. The caller must
// hold no lock, transaction or loaded chart, and must leave the turn before
// it asks the user for anything. call is as in enter. admit, if set, refuses
// a task that needs too much memory: memory is read when the task has its
// turn, because the one before it may have held most of it.
func (a *App) startHeavy(kind heavyKind, bytes int, scope heavyScope, call context.Context, admit func(memoryLimit) error) (*heavyTask, error) {
	task, err := a.heavy.enter(kind, bytes, a.ctx, call)
	if err != nil {
		return nil, err
	}
	now := a.heavyScope()
	switch {
	case now.epoch != scope.epoch:
		err = errSessionChanged
	case kind.needsProject() && now.db != scope.db:
		err = errHeavyProjectChanged
	case admit != nil:
		err = admit(memoryLimitFor(capacityMemory()))
	}
	if err != nil {
		task.leave()
		return nil, err
	}
	return task, nil
}
