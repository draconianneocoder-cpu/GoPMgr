// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package main

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"gopmgr/internal/schedaudit"
	"gopmgr/spikes/adr010-s0-baseline/ps00"
)

// A fast wrong answer is a failure, not a sample (OWN-10 §3). These checks
// run after the timed call and compare the App's result with the oracle.

// verifyLayout checks a Gantt layout body ({"layout": dag.GanttLayout,
// "doc": ...}, see charts.wrapWithAnnotated): one row per task with the
// oracle's working-day offsets, the spine and only the spine critical, the
// horizon, and the oracle's overallocated tasks flagged.
func verifyLayout(body []byte, fx ps00.Fixture, exp ps00.Expected) error {
	var wrapped struct {
		Layout json.RawMessage `json:"layout"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return fmt.Errorf("layout body: %w", err)
	}
	if len(wrapped.Layout) == 0 {
		return fmt.Errorf("layout body has no \"layout\" member")
	}
	var layout struct {
		Rows []struct {
			ID            string  `json:"id"`
			ES            float64 `json:"es"`
			EF            float64 `json:"ef"`
			IsCritical    bool    `json:"is_critical"`
			Overallocated bool    `json:"overallocated"`
			StartDate     string  `json:"start_date"`
		} `json:"rows"`
		Horizon  float64 `json:"horizon"`
		Anchored bool    `json:"anchored"`
	}
	if err := json.Unmarshal(wrapped.Layout, &layout); err != nil {
		return fmt.Errorf("gantt layout: %w", err)
	}
	var m ps00.Mismatch
	if len(layout.Rows) != len(fx.Tasks) {
		m.Add("%d rows, want %d", len(layout.Rows), len(fx.Tasks))
	}
	if !layout.Anchored {
		m.Add("layout is not anchored to the project start")
	}
	if !ps00.Close(layout.Horizon, exp.Horizon) {
		m.Add("horizon %v, want %v", layout.Horizon, exp.Horizon)
	}
	seen := make(map[string]bool, len(layout.Rows))
	for _, r := range layout.Rows {
		if seen[r.ID] {
			m.Add("row %s repeated", r.ID)
		}
		seen[r.ID] = true
		es, ok := exp.ES[r.ID]
		if !ok {
			m.Add("row %s is not a fixture task", r.ID)
			continue
		}
		if !ps00.Close(r.ES, es) || !ps00.Close(r.EF, exp.EF[r.ID]) {
			m.Add("%s ES/EF %v/%v, want %v/%v", r.ID, r.ES, r.EF, es, exp.EF[r.ID])
		}
		if r.IsCritical != exp.Critical[r.ID] {
			m.Add("%s critical %v, want %v", r.ID, r.IsCritical, exp.Critical[r.ID])
		}
		if _, want := exp.Overallocated[r.ID]; r.Overallocated != want {
			m.Add("%s overallocated %v, want %v", r.ID, r.Overallocated, want)
		}
		if r.StartDate == "" {
			m.Add("%s has no start date", r.ID)
		}
	}
	return m.Err()
}

// verifyAudit checks the rules whose findings the fixture determines by
// construction: SQ-01 and SQ-02 from its links, SQ-16 from the oracle's
// overloads (task and resources), and no findings for dangling links,
// cycles or leads, which the fixture cannot contain.
func verifyAudit(res schedaudit.Result, exp ps00.Expected) error {
	var m ps00.Mismatch
	noPred, noSucc := map[string]bool{}, map[string]bool{}
	over := map[string][]string{}
	for _, f := range res.Findings {
		switch f.Rule {
		case schedaudit.MissingPredecessor:
			noPred[f.TaskID] = true
		case schedaudit.MissingSuccessor:
			noSucc[f.TaskID] = true
		case schedaudit.Overallocation:
			list := strings.TrimPrefix(f.Observed, "over capacity: ")
			rs := strings.Split(list, ", ")
			sort.Strings(rs)
			over[f.TaskID] = rs
		case schedaudit.DanglingReference, schedaudit.DependencyCycle, schedaudit.Lead:
			m.Add("unexpected %s finding on %q", f.Rule, f.TaskID)
		}
	}
	for _, s := range res.Rules {
		switch s.Rule {
		case schedaudit.MissingPredecessor, schedaudit.MissingSuccessor, schedaudit.Overallocation:
			if !s.Evaluated {
				m.Add("%s not evaluated: %s", s.Rule, s.Reason)
			}
		}
	}
	compareSet(&m, "SQ-01", noPred, exp.NoPredecessor)
	compareSet(&m, "SQ-02", noSucc, exp.NoSuccessor)
	if len(over) != len(exp.Overallocated) {
		m.Add("SQ-16 reports %d tasks, want %d", len(over), len(exp.Overallocated))
	}
	for id, want := range exp.Overallocated {
		if got := over[id]; !reflect.DeepEqual(got, want) {
			m.Add("SQ-16 %s resources %v, want %v", id, got, want)
		}
	}
	for id := range over {
		if _, ok := exp.Overallocated[id]; !ok {
			m.Add("SQ-16 reports %s, which the oracle does not", id)
		}
	}
	return m.Err()
}

func compareSet(m *ps00.Mismatch, rule string, got, want map[string]bool) {
	for id := range want {
		if !got[id] {
			m.Add("%s misses %s", rule, id)
		}
	}
	for id := range got {
		if !want[id] {
			m.Add("%s reports %s, which the oracle does not", rule, id)
		}
	}
}
