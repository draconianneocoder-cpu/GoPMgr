// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"
	"runtime"

	"gopmgr/internal/db"
	"gopmgr/internal/kernel"
	"gopmgr/internal/sysmem"
)

// A simulation may use a share of the computer's memory. Where that is too
// little for every worker it runs with fewer, which takes longer and gives
// the same results, and it is refused only if one does not fit (owner
// decision, docs/review/simulation-memory-owner-decision-2026-12-26.md).
const (
	// simulationShare is the most of the installed memory a simulation may
	// use, and simulationAvailShare the most of what the system says is
	// available, where it does.
	simulationShare      = 0.25
	simulationAvailShare = 0.50
	// saveReserve stays free for saving, where the system says how much is
	// free (owner decision,
	// docs/review/heavy-work-memory-owner-decision-2026-12-28.md).
	saveReserve = 1_000_000_000
	// simulationUnreadLimit is what it may use where the computer's memory
	// cannot be read, as on Windows (sysmem.Supported).
	simulationUnreadLimit = 1 << 30

	// simulationBytesPerTask and simulationBytesPerDataByte are what loading,
	// decoding and scheduling a chart takes, for each task and for each byte
	// it is stored in. They cover the highest readings of the measurements in
	// docs/testing/resource-resilience-assurance.md, and SQLite's own copies.
	simulationBytesPerTask     = 1800
	simulationBytesPerDataByte = 8
)

// simulationLimit is the memory a simulation may use, in bytes.
type simulationLimit struct {
	allowed uint64 // at most, on this computer
	now     uint64 // less than allowed if little is free
	unread  bool   // the computer's memory is not known
}

// simulationLimitFor gives the limit for a reading of the computer's memory.
// A failed reading, or one of no memory, never means that there is no limit.
func simulationLimitFor(mem sysmem.Info, err error) simulationLimit {
	if err != nil || mem.Total == 0 {
		return simulationLimit{allowed: simulationUnreadLimit, now: simulationUnreadLimit, unread: true}
	}
	l := simulationLimit{allowed: uint64(simulationShare * float64(mem.Total))}
	l.now = l.allowed
	if mem.AvailableKnown {
		free := mem.Available - min(mem.Available, saveReserve)
		l.now = min(l.now, free, uint64(simulationAvailShare*float64(mem.Available)))
	}
	return l
}

// workers gives how many of the requested workers fit beside the fixed
// bytes, at least one, or the reason there is no room for one.
func (l simulationLimit) workers(fixed, perWorker uint64, requested int) (int, error) {
	if fixed <= l.now && perWorker <= l.now-fixed {
		if perWorker == 0 {
			return requested, nil
		}
		// #nosec G115 -- the quotient is at most requested, an int.
		return int(min((l.now-fixed)/perWorker, uint64(max(requested, 1)))), nil
	}
	const mb = 1_000_000
	need := fixed/mb + perWorker/mb + 2 // rounded up
	switch {
	case l.unread:
		return 0, fmt.Errorf("the simulation did not run: it needs about %d MB of memory, more than the %d MB allowed where GoPMgr cannot read how much this computer has. Split the schedule into smaller charts and simulate each", need, l.allowed/mb)
	case fixed > l.allowed || perWorker > l.allowed-fixed:
		return 0, fmt.Errorf("the simulation did not run: it needs about %d MB of memory, more than the %d MB allowed on this computer. Split the schedule into smaller charts, or use a computer with more memory", need, l.allowed/mb)
	default:
		return 0, fmt.Errorf("the simulation did not run: it needs about %d MB of memory, more than the %d MB it may use of what is free now. Close other programs, then try again", need, l.now/mb)
	}
}

// simulationMemory estimates what loading and simulating a chart takes: the
// bytes that do not depend on the workers, and those each worker adds.
func simulationMemory(e db.ChartExtent, iterations int) (fixed, perWorker uint64) {
	shared, perWorker := kernel.MonteCarloMemory(e.Nodes, e.Edges, iterations)
	// #nosec G115 -- lengths and counts are not negative, and SQLite stores
	// at most 2^31 bytes in one value, so this cannot overflow either.
	return shared + uint64(e.Bytes)*simulationBytesPerDataByte + uint64(e.Nodes)*simulationBytesPerTask, perWorker
}

// admit refuses a simulation of a stored chart that has no room for one
// worker, before the chart is loaded.
func (l simulationLimit) admit(d *db.Database, chartID string, iterations int) error {
	// #nosec G115 -- an eighth of a uint64 fits an int64.
	stored, err := d.ChartExtent(chartID, int64(l.now/simulationBytesPerDataByte))
	if err != nil {
		return err
	}
	_, err = l.workersFor(stored, iterations, 1)
	return err
}

// workersFor gives the workers a simulation of a chart may use, or why it
// may not run. requested is RunMonteCarlo's: none or less asks for one per
// processor.
func (l simulationLimit) workersFor(e db.ChartExtent, iterations, requested int) (int, error) {
	if requested <= 0 {
		requested = runtime.NumCPU()
	}
	fixed, perWorker := simulationMemory(e, iterations)
	return l.workers(fixed, perWorker, requested)
}
