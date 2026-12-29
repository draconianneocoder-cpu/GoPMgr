// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"

	"gopmgr/internal/db"
	"gopmgr/internal/sysmem"
)

// useMemory makes large tasks read mem as the computer's memory. Tests
// using it do not run in parallel: the seam is a package variable.
func useMemory(t *testing.T, mem sysmem.Info, err error) {
	t.Helper()
	old := capacityMemory
	capacityMemory = func() (sysmem.Info, error) { return mem, err }
	t.Cleanup(func() { capacityMemory = old })
}

// The rules approved on 2026-12-26, 28 and 29: fewer workers first, then a
// refusal. The figures are worked out by hand from a quarter of installed
// memory; half of what is free where that is known, and 1 GB less than that,
// but always 64 MB; and 1 GiB where memory cannot be read.
func TestSimulationWorkersFitTheMemoryAllowed(t *testing.T) {
	const mib = 1 << 20
	unread := errors.New("cannot read memory")
	for _, tc := range []struct {
		name             string
		mem              sysmem.Info
		memErr           error
		fixed, perWorker uint64
		requested, want  int
		refusal          string
	}{
		{"all fit", sysmem.Info{Total: 8 * gib}, nil, 48 * mib, 100 * mib, 10, 10, ""},
		{"fewer fit", sysmem.Info{Total: 8 * gib}, nil, 48 * mib, 500 * mib, 10, 4, ""},
		{"one just fits", sysmem.Info{Total: 8 * gib}, nil, 1048 * mib, 1000 * mib, 10, 1, ""},
		{"one byte too many", sysmem.Info{Total: 8 * gib}, nil, 1048*mib + 1, 1000 * mib, 10, 0, "on this computer"},
		{"the schedule alone is too large", sysmem.Info{Total: 8 * gib}, nil, 3 * gib, 1, 10, 0, "on this computer"},
		{"little is free", sysmem.Info{Total: 32 * gib, Available: 4 * gib, AvailableKnown: true}, nil, 48 * mib, 500 * mib, 10, 4, ""},
		{"so little is free that saving needs it", sysmem.Info{Total: 32 * gib, Available: 1_500_000_000, AvailableKnown: true}, nil, 100_000_000, 100_000_000, 10, 4, ""},
		{"less is free than saving needs, for a small one", sysmem.Info{Total: 32 * gib, Available: 999_999_999, AvailableKnown: true}, nil, 34_000_000, 15_000_000, 10, 2, ""},
		{"less is free than saving needs", sysmem.Info{Total: 32 * gib, Available: 999_999_999, AvailableKnown: true}, nil, 50_000_000, 14_000_001, 10, 0, "free now"},
		{"a small one that is too large for the computer", sysmem.Info{Total: 200_000_000, Available: 1, AvailableKnown: true}, nil, 50_000_000, 1, 10, 0, "on this computer"},
		{"plenty is free", sysmem.Info{Total: 8 * gib, Available: 7 * gib, AvailableKnown: true}, nil, 48 * mib, 500 * mib, 10, 4, ""},
		{"too little is free", sysmem.Info{Total: 32 * gib, Available: gib, AvailableKnown: true}, nil, 500 * mib, 100 * mib, 10, 0, "free now"},
		{"nothing is free", sysmem.Info{Total: 32 * gib, AvailableKnown: true}, nil, 64_000_000, 1, 10, 0, "free now"},
		{"too large however much is free", sysmem.Info{Total: 8 * gib, Available: gib, AvailableKnown: true}, nil, 3 * gib, 1, 10, 0, "on this computer"},
		{"memory cannot be read", sysmem.Info{}, unread, 24 * mib, 200 * mib, 10, 5, ""},
		{"a reading of nothing", sysmem.Info{}, nil, 24 * mib, 200 * mib, 10, 5, ""},
		{"too large where memory cannot be read", sysmem.Info{}, unread, gib, 1, 10, 0, "cannot read"},
		{"too large for a limit set for GoPMgr", sysmem.Info{Total: 2_000_000_000, Available: 2_000_000_000, AvailableKnown: true, Limited: true}, nil, 500_000_000, 1, 10, 0,
			"more than the 500 MB allowed. This computer limits GoPMgr to 2000 MB. Split the schedule into smaller charts, or raise that memory limit"},
		{"little is free within that limit", sysmem.Info{Total: 2_000_000_000, Available: 300_000_000, AvailableKnown: true, Limited: true}, nil, 64_000_000, 1, 10, 0,
			"more than the 64 MB it may use of what is free now. This computer limits GoPMgr to 2000 MB. Close other programs or raise that memory limit, then try again"},
		// A limit is set for GoPMgr but cannot be read: 1 GiB, or less where the
		// computer's own memory allows less.
		{"an unread limit on a large computer", sysmem.Info{Total: 32 * gib}, unread, gib, 1, 10, 0, "1073 MB allowed where GoPMgr cannot read"},
		{"an unread limit on a small computer", sysmem.Info{Total: 2_000_000_000}, unread, 500_000_000, 1, 10, 0, "500 MB allowed where GoPMgr cannot read"},
		{"an unread limit with little free", sysmem.Info{Total: 32 * gib, Available: 1_200_000_000, AvailableKnown: true}, unread, 200_000_000, 1, 10, 0, "200 MB allowed where GoPMgr cannot read"},
		{"a sum past what a uint64 holds", sysmem.Info{Total: 8 * gib}, nil, 2, math.MaxUint64, 10, 0, "on this computer"},
	} {
		got, err := memoryLimitFor(tc.mem, tc.memErr).workers(tc.fixed, tc.perWorker, tc.requested)
		if got != tc.want {
			t.Errorf("%s: %d workers, want %d", tc.name, got, tc.want)
		}
		if tc.refusal == "" {
			if err != nil {
				t.Errorf("%s: refused: %v", tc.name, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), tc.refusal) {
			t.Errorf("%s: refusal %v, want one that says %q", tc.name, err, tc.refusal)
		}
	}
}

// A computer with room for one worker gives the results of one with room
// for eight: the limit changes how long a simulation takes and nothing else.
func TestLimitedSimulationGivesTheSameResults(t *testing.T) {
	app, _, chart := newMonteCarloTestApp(t)
	useMemory(t, sysmem.Info{Total: 64 * gib}, nil)
	full, err := app.RunChartMonteCarlo(chart.ID, 500, 8)
	if err != nil {
		t.Fatal(err)
	}
	if full.Workers != 8 {
		t.Fatalf("%d workers with plenty of memory, want the 8 asked for", full.Workers)
	}

	// Room for the first worker and not for the eighth.
	fixed, perWorker := simulationMemory(db.ChartExtent{Bytes: int64(len(chart.Data)), Nodes: 2, Edges: 1}, 500)
	useMemory(t, sysmem.Info{Total: 4 * (fixed + perWorker)}, nil)
	limited, err := app.RunChartMonteCarlo(chart.ID, 500, 8)
	if err != nil {
		t.Fatal(err)
	}
	if limited.Workers != 1 {
		t.Fatalf("%d workers where one fits", limited.Workers)
	}
	limited.Workers = full.Workers
	if !reflect.DeepEqual(limited, full) {
		t.Fatalf("one worker gave %+v\neight gave %+v", limited, full)
	}
}

// SQLite and Go do not read every chart alike: Go also takes a list named
// "Nodes" for the nodes. The tasks that were loaded decide in the end, so
// that such a chart is not taken for one without tasks.
func TestSimulationCountsTheTasksItLoaded(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	chart.ID, chart.Version = "", 0
	chart.Data = strings.NewReplacer(`"nodes"`, `"Nodes"`, `"edges"`, `"Edges"`).Replace(chart.Data)
	chart, err := d.SaveChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	size := db.ChartExtent{Bytes: int64(len(chart.Data)), Nodes: 2, Edges: 1}
	fixed, perWorker := simulationMemory(size, 500)
	for _, tc := range []struct {
		room uint64
		want int
	}{{fixed + perWorker, 1}, {fixed, 0}} {
		useMemory(t, sysmem.Info{Total: 4 * tc.room}, nil)
		r, err := app.RunChartMonteCarlo(chart.ID, 500, 8)
		if (err != nil) != (tc.want == 0) || r.Workers != tc.want {
			t.Errorf("room for %d workers: got %d, %v", tc.want, r.Workers, err)
		}
	}
}

// A schedule that does not fit is refused before it is read, by the run and
// by the report, and the next simulation gets its turn. This chart cannot be
// decoded, so an answer about its contents would show that it was read.
func TestSimulationIsRefusedBeforeItsChartIsLoaded(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	unreadable, err := d.SaveChart(db.Chart{ProjectID: chart.ProjectID, Kind: "cpm", Title: "Unreadable", Data: `{"nodes":[{"id":1}]}`})
	if err != nil {
		t.Fatal(err)
	}
	// Its 20 bytes are too many for the first computer. The second has room
	// for them and not for the task they hold.
	var refusals []error
	for _, total := range []uint64{400, 4000} {
		useMemory(t, sysmem.Info{Total: total}, nil)
		_, runErr := app.RunChartMonteCarlo(unreadable.ID, 1, 0)
		_, reportErr := app.ExportChartMonteCarloRiskReport(unreadable.ID, 1, 0)
		refusals = append(refusals, runErr, reportErr)
	}
	for _, err := range refusals {
		if err == nil || !strings.Contains(err.Error(), "memory") {
			t.Errorf("refusal = %v, want one about memory", err)
			continue
		}
		// The panel reads these two as the user's own choice to end it.
		if strings.Contains(err.Error(), "simulation stopped") || strings.Contains(err.Error(), "export cancelled") {
			t.Errorf("refusal %q would be shown as a stop", err)
		}
	}

	useMemory(t, sysmem.Info{Total: 64 * gib}, nil)
	if r, err := app.RunChartMonteCarlo(chart.ID, 500, 0); err != nil || !r.Valid {
		t.Fatalf("the next simulation: %v", err)
	}
}
