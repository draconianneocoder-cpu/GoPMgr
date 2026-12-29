// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"errors"
	"slices"
	"sync"

	"gopmgr/internal/db"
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

var (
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
type heavyQueue struct {
	mu       sync.Mutex
	tasks    []*heavyTask // the first has the turn, the others wait
	revision uint64
	// changed, if set, is told each new state. Two calls can overlap, so
	// only the state with the highest revision counts.
	changed func(HeavyWorkWire)
}

// heavyTask is one task's turn. ctx ends when the task is to stop, with the
// reason as its cause; leave gives up the turn and may be called again.
type heavyTask struct {
	kind   heavyKind
	ctx    context.Context
	cancel context.CancelCauseFunc
	turn   chan struct{} // closed when the task gets its turn
	leave  func()
}

// HeavyWorkWire tells the window which heavy task runs and which wait.
type HeavyWorkWire struct {
	Revision uint64      `json:"revision"`
	Running  heavyKind   `json:"running"` // empty when none runs
	Waiting  []heavyKind `json:"waiting"`
}

// enter waits for a turn. It returns the reason if the task is to stop
// first. host is the application's context, which ends when the window
// closes; nil outside the desktop application. call is the context of the
// call itself; nil if it has none.
func (q *heavyQueue) enter(kind heavyKind, host, call context.Context) (*heavyTask, error) {
	if host != nil && host.Err() != nil {
		return nil, kind.stopped()
	}
	if call == nil {
		call = context.Background()
	}
	ctx, cancel := context.WithCancelCause(call)
	t := &heavyTask{kind: kind, ctx: ctx, cancel: cancel, turn: make(chan struct{})}
	unwatch := func() bool { return true }
	if host != nil {
		unwatch = context.AfterFunc(host, func() { cancel(kind.stopped()) })
	}
	t.leave = sync.OnceFunc(func() {
		unwatch()
		cancel(nil)
		q.remove(t)
	})
	q.add(t)
	select {
	case <-t.turn:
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

func (q *heavyQueue) add(t *heavyTask) {
	q.mu.Lock()
	q.tasks = append(q.tasks, t)
	if len(q.tasks) == 1 {
		close(t.turn)
	}
	q.publishAndUnlock()
}

// remove takes t out, whether it runs or waits, and gives the turn on.
func (q *heavyQueue) remove(t *heavyTask) {
	q.mu.Lock()
	i := slices.Index(q.tasks, t)
	q.tasks = slices.Delete(q.tasks, i, i+1)
	if i == 0 && len(q.tasks) > 0 {
		close(q.tasks[0].turn)
	}
	q.publishAndUnlock()
}

// publishAndUnlock tells changed the state that q.mu, which it releases, has
// guarded.
func (q *heavyQueue) publishAndUnlock() {
	q.revision++
	state := HeavyWorkWire{Revision: q.revision, Waiting: []heavyKind{}}
	for i, t := range q.tasks {
		if i == 0 {
			state.Running = t.kind
		} else {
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
	for i, t := range q.tasks {
		if err := reason(t.kind, i > 0); err != nil {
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
func (a *App) startHeavy(kind heavyKind, scope heavyScope, call context.Context, admit func(memoryLimit) error) (*heavyTask, error) {
	task, err := a.heavy.enter(kind, a.ctx, call)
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
