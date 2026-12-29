// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"fmt"
	"reflect"
	"runtime"
	"testing"
)

// Structural tests for the participant index (PS-04 RES-A-1). The hand
// oracle and the differential test prove the detector's output; these prove
// the index stays proportional to runs of days, not to days, and that split
// days become non-overlapping, non-adjacent runs.

func TestOccupiedRuns(t *testing.T) {
	cases := []struct {
		name  string
		task  *Task
		limit int
		want  [][2]int
	}{
		{"the longest span the kernel allocates for is one run",
			&Task{Duration: maxAllocationDays, ES: 0, EF: maxAllocationDays}, maxAllocationDays, [][2]int{{0, maxAllocationDays}}},
		{"a span beyond the allocation limit has no run",
			&Task{Duration: 1, ES: 0, EF: maxAllocationDays + 1}, 10, nil},
		{"a span is clipped to the profile",
			&Task{Duration: 50, ES: 5, EF: 55}, 10, [][2]int{{5, 10}}},
		{"a span wholly past the profile has no run",
			&Task{Duration: 1, ES: 20, EF: 21}, 10, nil},
		{"a zero-duration task without split days has no run",
			&Task{Duration: 0, ES: 0, EF: 0}, 10, nil},
		{"split days are sorted, deduplicated, merged when adjacent and clipped",
			&Task{Duration: 3, ES: 0, EF: 3, WorkDays: []int{5, 3, 3, 4, 9, -1, 12}}, 10, [][2]int{{3, 6}, {9, 10}}},
		{"split days of a zero-duration task still count",
			&Task{Duration: 0, WorkDays: []int{2}}, 10, [][2]int{{2, 3}}},
		{"an empty, non-nil WorkDays list means the span",
			&Task{Duration: 2, ES: 1, EF: 3, WorkDays: []int{}}, 10, [][2]int{{1, 3}}},
		{"a zero-length profile has no run",
			&Task{Duration: 0, WorkDays: []int{0}}, 0, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := occupiedRuns(c.task, c.limit); !reflect.DeepEqual(got, c.want) {
				t.Errorf("occupiedRuns = %v, want %v", got, c.want)
			}
		})
	}
}

func TestOverallocationMembershipRunsArePerEntryAndResource(t *testing.T) {
	shared := &Task{ID: "S", Duration: 2, ES: 0, EF: 2, Assignments: []Assignment{{Resource: "r"}}}
	tasks := map[string]*Task{
		// Two assignments to r and one to s: one run each, not one per assignment.
		"a": {ID: "A", Duration: 3, ES: 0, EF: 3, Assignments: []Assignment{{Resource: "r"}, {Resource: "r"}, {Resource: "s"}, {Resource: ""}}},
		// Two keys aliasing one task: two entries, so two runs.
		"k1": shared,
		"k2": shared,
		// Assigned only to a resource with no profile: no runs anywhere.
		"z": {ID: "Z", Duration: 0, ES: 0, EF: 0, Assignments: []Assignment{{Resource: "q"}}},
	}
	entries := overallocationEntries(tasks)
	runs := overallocationMembershipRuns(entries, resourceHorizon(tasks))

	keys := make([]string, len(entries))
	for i, e := range entries {
		keys[i] = e.key
	}
	if want := []string{"a", "k1", "k2", "z"}; !reflect.DeepEqual(keys, want) {
		t.Fatalf("entry order = %v, want %v (printed ID, then key)", keys, want)
	}
	want := map[string][]overallocationRun{
		"r": {{start: 0, end: 3, entry: 0}, {start: 0, end: 2, entry: 1}, {start: 0, end: 2, entry: 2}},
		"s": {{start: 0, end: 3, entry: 0}},
	}
	if !reflect.DeepEqual(runs, want) {
		t.Errorf("runs = %+v, want %+v", runs, want)
	}
}

// BenchmarkDetectOverallocationsWithPlanLarge covers the T2 and T3 tiers,
// which the participant scan this index replaced made impractical to run
// routinely. Same fixture generator as overallocation_bench_test.go.
func BenchmarkDetectOverallocationsWithPlanLarge(b *testing.B) {
	for _, tier := range []struct {
		name  string
		tasks int
	}{{"T2_50000", 50_000}, {"T3_100000", 100_000}} {
		b.Run(tier.name, func(b *testing.B) {
			tasks, plan := benchmarkOverallocationSchedule(tier.tasks)
			records := collectOverallocations(tasks, plan)
			refs := 0
			for _, rec := range records {
				refs += len(rec.TaskIDs)
			}
			b.ReportAllocs()
			for b.Loop() {
				DetectOverallocations(tasks, plan, nil)
			}
			b.ReportMetric(float64(len(records)), "breaches/op")
			b.ReportMetric(float64(refs), "task-refs/op")
		})
	}
}

func TestOverallocationAllocationDoesNotScaleWithUnassignedHorizon(t *testing.T) {
	tasks := make(map[string]*Task)
	for i := range 256 {
		id := fmt.Sprintf("resource-%d", i)
		tasks[id] = &Task{ID: id, Duration: 1, EF: 1, Assignments: []Assignment{{Resource: id, Units: 1}}}
	}
	allocated := func(horizon int) uint64 {
		tasks["unassigned"] = &Task{ID: "unassigned", Duration: 1, ES: float64(horizon - 1), EF: float64(horizon)}
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if got := detectOverallocations(tasks, nil); len(got) != 0 {
			t.Fatalf("unexpected breaches: %v", got)
		}
		runtime.ReadMemStats(&after)
		return after.TotalAlloc - before.TotalAlloc
	}
	short, long := allocated(1), allocated(18_000)
	// Allow one reusable horizon buffer and generous process noise. The old
	// matrix needs roughly 35 MiB for the same 256 occupied resource-days.
	if long > short+2<<20 {
		t.Fatalf("extending only the unassigned horizon raised allocated bytes from %d to %d", short, long)
	}
}

// At a capacity of 2³⁰, two half-ULP contributions can change
// whether a full-day breach is reported, depending on their summation order.
func TestResourceDayDemandPreservesAdditionOrder(t *testing.T) {
	entries := []overallocationEntry{
		{task: resTask("A", 1, 0, 1, resAssign("r", 0x1p30)), demandOrder: 2},
		{task: resTask("B", 1, 0, 1, resAssign("r", 0x1p-23)), demandOrder: 0},
		{task: resTask("C", 1, 0, 1, resAssign("r", 0x1p-23)), demandOrder: 1},
	}
	runs := []overallocationRun{{start: 0, end: 1, entry: 0}, {start: 0, end: 1, entry: 1}, {start: 0, end: 1, entry: 2}}
	demand := make([]float64, 1)
	addResourceDayDemand(demand, "r", runs, entries)
	if got, want := demand[0], 0x1p30+0x1p-22; got != want {
		t.Fatalf("demand = %g, want %g", got, want)
	}
}

// A schedule of decades can overbook a resource on every day. Keeping a record
// for each day took gigabytes to open such a chart (MI-12).
func TestOverbookedDaysAreNotKept(t *testing.T) {
	const days = 18_000
	tasks := map[string]*Task{}
	for i := range 20 {
		id := fmt.Sprintf("T%d", i)
		tasks[id] = &Task{ID: id, Duration: days, EF: days - float64(i%2)/2, Assignments: []Assignment{{Resource: "crew", Units: 1}}}
	}
	for name, found := range map[string]func(*int) func(Overallocation){
		"flags only": func(n *int) func(Overallocation) { *n = days; return nil },
		"each day": func(n *int) func(Overallocation) {
			return func(o Overallocation) {
				if len(o.TaskIDs) == 20 {
					*n++
				}
			}
		},
	} {
		n := 0
		visit := found(&n)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		DetectOverallocations(tasks, ResourceCapacityPlan{}, visit)
		runtime.ReadMemStats(&after)
		if n != days || !tasks["T7"].Overallocated {
			t.Errorf("%s: %d days and flag %v, want %d and true", name, n, tasks["T7"].Overallocated, days)
		}
		// A number for each day is 144 kB. A list of the tasks of each day
		// would be 5.8 MB.
		if got := after.TotalAlloc - before.TotalAlloc; got > 1<<20 {
			t.Errorf("%s: allocated %d bytes, want at most 1 MiB", name, got)
		}
	}
}
