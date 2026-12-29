// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"math"
	"runtime"

	"gopmgr/internal/db"
	"gopmgr/internal/kernel"
)

// A simulation is a large task and is held to memoryLimit. Where that is too
// little for every worker it runs with fewer, which takes longer and gives
// the same results, and it is refused only if one does not fit (owner
// decision, docs/review/simulation-memory-owner-decision-2026-12-26.md).
const (
	// simulationBytesPerTask and simulationBytesPerDataByte are what loading,
	// decoding and scheduling a chart takes, for each task and for each byte
	// it is stored in. They cover the highest readings of the measurements in
	// docs/testing/resource-resilience-assurance.md, and SQLite's own copies.
	simulationBytesPerTask     = 1800
	simulationBytesPerDataByte = 8
)

// workers gives how many of the requested workers fit beside the fixed
// bytes, at least one, or the reason there is no room for one.
func (l memoryLimit) workers(fixed, perWorker uint64, requested int) (int, error) {
	if fixed <= l.now && perWorker <= l.now-fixed {
		if perWorker == 0 {
			return requested, nil
		}
		// #nosec G115 -- the quotient is at most requested, an int.
		return int(min((l.now-fixed)/perWorker, uint64(max(requested, 1)))), nil
	}
	need := fixed + perWorker
	if need < fixed { // more than a uint64 holds
		need = math.MaxUint64
	}
	return 0, l.refuse(heavySimulation, need)
}

// simulationMemory estimates what loading and simulating a chart takes: the
// bytes that do not depend on the workers, and those each worker adds.
func simulationMemory(e db.ChartExtent, iterations int) (fixed, perWorker uint64) {
	shared, perWorker := kernel.MonteCarloMemory(e.Nodes, e.Edges, iterations)
	// #nosec G115 -- lengths and counts are not negative, and SQLite stores
	// at most 2^31 bytes in one value, so this cannot overflow either.
	return shared + uint64(e.Bytes)*simulationBytesPerDataByte + uint64(e.Nodes)*simulationBytesPerTask, perWorker
}

// admitSimulation refuses a simulation of a stored chart that has no room for
// one worker, before the chart is loaded.
func (l memoryLimit) admitSimulation(d *db.Database, chartID string, iterations int) error {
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
func (l memoryLimit) workersFor(e db.ChartExtent, iterations, requested int) (int, error) {
	if requested <= 0 {
		requested = runtime.NumCPU()
	}
	fixed, perWorker := simulationMemory(e, iterations)
	return l.workers(fixed, perWorker, requested)
}
