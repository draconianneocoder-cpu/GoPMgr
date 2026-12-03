// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"math/rand/v2"
	"slices"
	"sort"
	"testing"
)

// denseDetectOverallocationsWithPlan keeps the pre-KRN-04 detection traversal
// from f919cd8b as a reference for fractional and split schedules.
func denseDetectOverallocationsWithPlan(tasks map[string]*Task, plan ResourceCapacityPlan) []Overallocation {
	for _, t := range tasks {
		t.Overallocated = false
	}

	usage := ResourceUsage(tasks)
	entries := overallocationEntries(tasks)
	runs := denseMembershipRuns(entries, usage)

	resources := make([]string, 0, len(usage))
	for r := range usage {
		resources = append(resources, r)
	}
	sort.Strings(resources)

	var out []Overallocation
	members := newOverallocationMembers(len(entries))
	sweep := &instantSweep{entries: entries, plan: plan, workDays: map[int][]int{}}
	for _, r := range resources {
		members.start(runs[r])
		sweep.startResource(r)
		for day, demand := range usage[r] {
			members.advanceTo(day)
			if len(members.active) == 0 {
				continue
			}
			participants, capacity, breach := sweep.day(day, demand, members)
			if !breach {
				continue
			}
			record := Overallocation{Resource: r, Day: day, Demand: demand, Capacity: capacity}
			for _, i := range participants {
				record.TaskIDs = append(record.TaskIDs, entries[i].task.ID)
				entries[i].task.Overallocated = true
			}
			out = append(out, record)
		}
	}
	return out
}

func denseMembershipRuns(entries []overallocationEntry, usage map[string][]float64) map[string][]overallocationRun {
	runs := make(map[string][]overallocationRun, len(usage))
	for i, e := range entries {
		var resources []string
		for _, a := range e.task.Assignments {
			if _, ok := usage[a.Resource]; ok && !slices.Contains(resources, a.Resource) {
				resources = append(resources, a.Resource)
			}
		}
		for _, r := range resources {
			for _, run := range occupiedRuns(e.task, len(usage[r])) {
				runs[r] = append(runs[r], overallocationRun{start: run[0], end: run[1], entry: i})
			}
		}
	}
	return runs
}

// partDay moves some tasks of a generated case part-way into a day and
// gives some part-day durations, which the generator leaves out because
// its frozen reference rounds to whole days; this reference does not.
func partDay(rng *rand.Rand, tasks map[string]*Task) {
	keys := sortedTaskKeys(tasks)
	for _, k := range keys {
		t := tasks[k]
		switch rng.IntN(4) {
		case 0:
			t.ES += pickFrom(rng, 0.125, 0.5, 0.75)
		case 1:
			t.Duration = pickFrom(rng, 0.25, 0.5, 1.5, 2.25)
		}
		t.EF = t.ES + t.Duration
	}
}

func TestDetectionMatchesDenseProfiles(t *testing.T) {
	for _, seed := range []uint64{4, 20261202, 0xbeef} {
		rng := rand.New(rand.NewPCG(seed, 17)) // #nosec G404 -- reproducible test data, not security
		for i := range 600 {
			input, plan := generateOverallocationCase(rng)
			if i%2 == 1 {
				partDay(rng, input)
			}
			got, want := cloneTaskMap(input), cloneTaskMap(input)
			gotRecords := DetectOverallocationsWithPlan(got, plan)
			wantRecords := denseDetectOverallocationsWithPlan(want, plan)
			if diff := overallocationDiff(gotRecords, wantRecords); diff != "" {
				t.Fatalf("seed %d case %d: records differ from the dense detector:%s\ninput:\n%s", seed, i, diff, describeOverallocationCase(input, plan))
			}
			for _, key := range sortedTaskKeys(input) {
				if got[key].Overallocated != want[key].Overallocated {
					t.Fatalf("seed %d case %d: key %q Overallocated %v, dense %v\ninput:\n%s", seed, i, key, got[key].Overallocated, want[key].Overallocated, describeOverallocationCase(input, plan))
				}
			}
		}
	}
}
