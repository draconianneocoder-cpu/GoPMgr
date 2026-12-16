// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package ps00

import (
	"reflect"
	"testing"
)

// The harness trusts these oracles to reject wrong production results, so
// each is checked here against hand-computed answers.

func TestForwardPassHandSchedule(t *testing.T) {
	tasks := []Task{
		{ID: "A", Duration: 5},
		{ID: "B", Duration: 3, Links: []Link{{Pred: "A", Type: "FS", Lag: 2}}}, // 5+2 = 7
		{ID: "C", Duration: 4, Links: []Link{{Pred: "A", Type: "SS", Lag: 1}}}, // 0+1 = 1
		{ID: "D", Duration: 2, Links: []Link{{Pred: "B", Type: "FF"}}},         // EF >= 10, so ES 8
		{ID: "E", Duration: 9, Links: []Link{{Pred: "C", Type: "FF"}}},         // EF >= 5 gives ES -4, held at 0
		{ID: "M", Milestone: true, Links: []Link{{Pred: "D"}, {Pred: "C"}}},    // max(10, 5) = 10
	}
	es, ef := ForwardPass(tasks)
	wantES := map[string]float64{"A": 0, "B": 7, "C": 1, "D": 8, "E": 0, "M": 10}
	wantEF := map[string]float64{"A": 5, "B": 10, "C": 5, "D": 10, "E": 9, "M": 10}
	if !reflect.DeepEqual(es, wantES) || !reflect.DeepEqual(ef, wantEF) {
		t.Fatalf("ES %v EF %v, want ES %v EF %v", es, ef, wantES, wantEF)
	}
}

func TestOverloadsHandCases(t *testing.T) {
	tasks := []Task{
		// R1: two halves at once fit on [0, 1.5). Q ends as S starts, so on
		// [1.5, 2) only P (0.5) and S (1) are in use: 1.5, an overload that
		// reports P and S but not Q.
		{ID: "P", Assignments: []Assignment{{"R1", 0.5}}},
		{ID: "Q", Assignments: []Assignment{{"R1", 0.5}}},
		{ID: "S", Assignments: []Assignment{{"R1", 1}}},
		// R2: back-to-back tasks touch at 3 and never overlap.
		{ID: "U", Assignments: []Assignment{{"R2", 1}}},
		{ID: "V", Assignments: []Assignment{{"R2", 1}}},
		// R3: one task assigned twice overloads on its own.
		{ID: "W", Assignments: []Assignment{{"R3", 1}, {"R3", 1}}},
		// A milestone occupies nothing.
		{ID: "Z", Assignments: []Assignment{{"R2", 1}}},
	}
	es := map[string]float64{"P": 0, "Q": 0, "S": 1.5, "U": 2, "V": 3, "W": 0, "Z": 2.5}
	ef := map[string]float64{"P": 2, "Q": 1.5, "S": 4, "U": 3, "V": 4, "W": 1, "Z": 2.5}
	got := Overloads(tasks, es, ef)
	want := map[string][]string{"P": {"R1"}, "S": {"R1"}, "W": {"R3"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Overloads = %v, want %v", got, want)
	}
}

// The spine is the only critical path by construction: no task off it can
// finish after StreamLength*(MaxDuration+MaxLag) days, and the spine ends
// at StreamLength*SpineDuration.
func TestGeneratedSpineDominates(t *testing.T) {
	for _, cohort := range Cohorts() {
		f, err := Generate(cohort, 500)
		if err != nil {
			t.Fatal(err)
		}
		exp := Oracle(f)
		if exp.Horizon != StreamLength*SpineDuration {
			t.Errorf("%s horizon %v, want %d", cohort, exp.Horizon, StreamLength*SpineDuration)
		}
		for _, task := range f.Tasks {
			if !task.Spine && exp.EF[task.ID] > StreamLength*(MaxDuration+MaxLag) {
				t.Errorf("%s: %s finishes on %v, past the off-spine bound", cohort, task.ID, exp.EF[task.ID])
			}
		}
	}
}
