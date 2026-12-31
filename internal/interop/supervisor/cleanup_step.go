// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"fmt"
	"strings"
	"time"
)

// cleanupStep names what the owner is doing. The names reach error texts, so
// they hold nothing that comes from the worker.
type cleanupStep string

const (
	stepMeasure   cleanupStep = "measuring its use"
	stepRunning   cleanupStep = "running"
	stepGrace     cleanupStep = "grace period"
	stepLastUse   cleanupStep = "measuring its last use"
	stepTerminate cleanupStep = "ending the process"
	stepAdmission cleanupStep = "closing the connection"
	stepExit      cleanupStep = "waiting for its exit"
	stepReap      cleanupStep = "reaping the process"
	stepOutput    cleanupStep = "draining its output"
	stepScratch   cleanupStep = "deleting its files"
	stepFinished  cleanupStep = "finished"
)

type startedStep struct {
	name  cleanupStep
	began time.Time
}

// enter records that the owner begins a step. A running worker is measured
// again and again, and only the latest measurement is kept.
func (w *worker) enter(step cleanupStep) {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.enterLocked(step)
}

func (w *worker) enterLocked(step cleanupStep) {
	if step == stepMeasure {
		w.steps = w.steps[:0]
	}
	w.steps = append(w.steps, startedStep{name: step, began: time.Now()})
}

// unfinishedCleanup is the error of a caller whose time is up. It lists every
// step that took time, because several slow ones can use it up together. Time
// before the shutdown does not count. After a cancel command the steps can add
// up to less than the limit, because the worker still ran for part of it.
func (w *worker) unfinishedCleanup() error {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	now, start := time.Now(), w.deadline.Add(-shutdownBound)
	since := func(step startedStep, end time.Time) time.Duration {
		began := step.began
		if began.Before(start) {
			began = start
		}
		return end.Sub(began).Round(time.Millisecond)
	}
	state, spent := "not started", []string(nil)
	for i, step := range w.steps {
		if step.name == stepFinished {
			state = "finished as the time ran out"
			break
		}
		state = "unfinished"
		if i == len(w.steps)-1 {
			spent = append(spent, fmt.Sprintf("%s %v so far", step.name, since(step, now)))
		} else if took := since(step, w.steps[i+1].began); took > 0 && step.name != stepRunning {
			spent = append(spent, fmt.Sprintf("%s %v", step.name, took))
		}
	}
	if len(spent) == 0 {
		return fmt.Errorf("%w: cleanup %s", errWorkerUnhealthy, state)
	}
	return fmt.Errorf("%w: cleanup %s: %s", errWorkerUnhealthy, state, strings.Join(spent, ", "))
}
