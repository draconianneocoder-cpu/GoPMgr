// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"errors"
	"sync"
)

// simulationQueue runs schedule simulations one at a time, because each may
// use the memory docs/testing/resource-resilience-assurance.md records for
// one, and stops them when what they work for has gone. The zero value is
// ready to use.
type simulationQueue struct {
	mu   sync.Mutex
	turn chan struct{} // holds one value while a simulation has its turn
	// group ends when stop is called, and with it every simulation that has
	// entered since the stop before; nil until the next one enters.
	group     context.Context
	stopGroup context.CancelCauseFunc
}

// simulation is one simulation's turn. ctx ends when it must stop, with the
// reason as its cause; leave gives up the turn and may be called again.
type simulation struct {
	ctx   context.Context
	leave func()
}

var (
	errSimulationStopped       = errors.New("simulation stopped")
	errSimulationProjectClosed = errors.New("the project was closed while the simulation was in progress, so it was stopped")
)

// enter waits for a turn. It returns the reason if the simulation is
// stopped first. host is the application's context, which ends when the
// window closes; nil outside the desktop application.
func (q *simulationQueue) enter(host context.Context) (*simulation, error) {
	if host != nil && host.Err() != nil {
		return nil, errSimulationStopped
	}
	q.mu.Lock()
	if q.turn == nil {
		q.turn = make(chan struct{}, 1)
	}
	if q.group == nil {
		q.group, q.stopGroup = context.WithCancelCause(context.Background())
	}
	turn := q.turn
	ctx, cancel := context.WithCancelCause(q.group)
	q.mu.Unlock()

	release := func() { cancel(nil) }
	if host != nil {
		unwatch := context.AfterFunc(host, func() { cancel(errSimulationStopped) })
		release = func() { unwatch(); cancel(nil) }
	}
	select {
	case turn <- struct{}{}:
		return &simulation{ctx: ctx, leave: sync.OnceFunc(func() { release(); <-turn })}, nil
	case <-ctx.Done():
		release()
		return nil, context.Cause(ctx)
	}
}

// stop ends every simulation that has entered or is waiting to. It returns
// at once; each ends when it next checks its context.
func (q *simulationQueue) stop(reason error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.group != nil {
		q.stopGroup(reason)
		q.group, q.stopGroup = nil, nil
	}
}

// StopSimulations stops the schedule simulations and risk-report exports
// that are running or waiting. Each returns errSimulationStopped, unless it
// had already finished simulating.
func (a *App) StopSimulations() {
	a.simulations.stop(errSimulationStopped)
}
