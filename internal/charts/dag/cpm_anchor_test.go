// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package dag

import (
	"testing"
	"time"

	"gopmgr/internal/kernel"
)

func weekdaysOnly(t time.Time) bool {
	wd := t.Weekday()
	return wd != time.Saturday && wd != time.Sunday
}

// defaultPlan is the capacity plan for one unit of every resource.
var defaultPlan = kernel.ResourceCapacityPlan{DefaultCapacity: 1}

func TestLayoutCPMScheduled_WritesRealDates(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(2.0)},
		{ID: "B", Label: "B", Duration: new(3.0)},
	}
	doc := LayeredDocument{
		Nodes: nodes,
		Edges: []LayeredEdge{{From: "A", To: "B"}},
	}
	// Friday 2026-06-05; weekend skipped.
	start := time.Date(2026, 6, 5, 0, 0, 0, 0, time.UTC)
	if _, err := LayoutCPMScheduledWithPlan(doc, start, weekdaysOnly, defaultPlan); err != nil {
		t.Fatalf("LayoutCPMScheduledWithPlan: %v", err)
	}

	want := [][2]string{
		{"2026-06-05", "2026-06-08"}, // A: Fri + Mon
		{"2026-06-09", "2026-06-11"}, // B: Tue..Thu
	}
	for i, n := range doc.Nodes {
		if n.StartDate != want[i][0] || n.FinishDate != want[i][1] {
			t.Errorf("%s: got (%s, %s), want (%s, %s)",
				n.ID, n.StartDate, n.FinishDate, want[i][0], want[i][1])
		}
	}
}

func TestLayoutCPMScheduled_HonoursConstraintsAndDates(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(1.0)},
		{ID: "B", Label: "B", Duration: new(2.0),
			Constraint: "snet", ConstraintDate: "2026-06-04"},
		{ID: "C", Label: "C", Duration: new(4.0),
			Constraint: "MFO", ConstraintDate: "2026-06-02"},
		// KRN-01: the mapper passes MSO, FNET and SNLT through as well.
		{ID: "D", Label: "D", Duration: new(1.0),
			Constraint: "mso", ConstraintDate: "2026-06-04"},
		{ID: "E", Label: "E", Duration: new(2.0),
			Constraint: "FNET", ConstraintDate: "2026-06-05"},
		{ID: "F", Label: "F", Duration: new(2.0),
			Constraint: "SNLT", ConstraintDate: "2026-06-01"},
		// KRN-01 b: a date the kernel cannot read is reported, not hidden.
		{ID: "G", Label: "G", Duration: new(1.0),
			Constraint: "FNLT", ConstraintDate: "2026-13-40"},
	}
	doc := LayeredDocument{
		Nodes: nodes,
		Edges: []LayeredEdge{
			{From: "A", To: "B"},
			{From: "A", To: "C"},
			{From: "A", To: "D"},
			{From: "A", To: "F"},
		},
	}

	// Monday 2026-06-01.
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := LayoutCPMScheduledWithPlan(doc, start, weekdaysOnly, defaultPlan); err != nil {
		t.Fatalf("LayoutCPMScheduledWithPlan: %v", err)
	}

	// B: SNET Thursday (case-insensitive "snet") beats link ES=1.
	if nodes[1].StartDate != "2026-06-04" {
		t.Errorf("B.StartDate = %s, want 2026-06-04 (SNET)", nodes[1].StartDate)
	}
	if nodes[1].ConstraintViolated {
		t.Error("B's satisfiable SNET must not be flagged")
	}
	// C: 4 days after A cannot finish on Tuesday — violation flagged.
	if !nodes[2].ConstraintViolated {
		t.Error("C's impossible MFO must set ConstraintViolated")
	}
	// D: MSO Thursday ("mso") starts Thursday although A allows Tuesday.
	if nodes[3].StartDate != "2026-06-04" || nodes[3].ConstraintViolated {
		t.Errorf("D = %s, violated %v; want start 2026-06-04 (MSO), not flagged", nodes[3].StartDate, nodes[3].ConstraintViolated)
	}
	// E: FNET Friday holds a 2-day task to Thursday..Friday.
	if nodes[4].StartDate != "2026-06-04" || nodes[4].FinishDate != "2026-06-05" {
		t.Errorf("E = %s..%s, want 2026-06-04..2026-06-05 (FNET)", nodes[4].StartDate, nodes[4].FinishDate)
	}
	// F: after A it cannot start by Monday (SNLT): flagged.
	if !nodes[5].ConstraintViolated {
		t.Error("F's missed SNLT must set ConstraintViolated")
	}
	// G: the invalid date leaves the constraint out of force, and the node
	// says why; applied constraints carry no reason.
	if nodes[6].ConstraintUnapplied != "invalid_date" {
		t.Errorf("G.ConstraintUnapplied = %q, want invalid_date", nodes[6].ConstraintUnapplied)
	}
	if nodes[1].ConstraintUnapplied != "" {
		t.Errorf("B.ConstraintUnapplied = %q, want none", nodes[1].ConstraintUnapplied)
	}
}

func TestLayoutCPM_FlagsOverallocatedNodes(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(2.0),
			Assignments: []kernel.Assignment{{Resource: "alice"}}},
		{ID: "B", Label: "B", Duration: new(1.0),
			Assignments: []kernel.Assignment{{Resource: "alice"}}},
		{ID: "C", Label: "C", Duration: new(1.0)},
	}
	doc := LayeredDocument{Nodes: nodes}
	if _, err := LayoutCPM(doc); err != nil {
		t.Fatalf("LayoutCPM: %v", err)
	}

	// A and B run in parallel on alice (capacity 1): both flagged.
	if !nodes[0].Overallocated || !nodes[1].Overallocated {
		t.Error("A and B must be flagged overallocated")
	}
	if nodes[2].Overallocated {
		t.Error("C has no assignments and must not be flagged")
	}
}

func TestLayoutCPMScheduledWithPlan_FlagsCalendarUnavailableDay(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(1.0),
			Assignments: []kernel.Assignment{{Resource: "alice"}}},
	}
	doc := LayeredDocument{Nodes: nodes}
	plan := kernel.ResourceCapacityPlan{
		DefaultCapacity: 1,
		Calendars: map[string]kernel.ResourceCalendar{
			"alice": {
				Resource: "alice",
				Overrides: map[int]float64{
					0: 0,
				},
			},
		},
	}

	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	if _, err := LayoutCPMScheduledWithPlan(doc, start, weekdaysOnly, plan); err != nil {
		t.Fatalf("LayoutCPMScheduledWithPlan: %v", err)
	}

	if !nodes[0].Overallocated {
		t.Fatal("task on a zero-capacity resource-calendar day must be flagged")
	}
}

func TestLayoutCPM_PlainPathIgnoresDateConstraints(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(1.0),
			Constraint: "SNET", ConstraintDate: "2026-06-04"},
		{ID: "B", Label: "B", Duration: new(1.0), Constraint: "ALAP"},
	}
	doc := LayeredDocument{Nodes: nodes}
	if _, err := LayoutCPM(doc); err != nil {
		t.Fatalf("LayoutCPM: %v", err)
	}
	if nodes[0].ES != 0 {
		t.Errorf("un-anchored LayoutCPM must ignore SNET; ES = %v", nodes[0].ES)
	}
	// Without a project start the dated constraint is marked as not
	// applied for that reason; ALAP needs no date and is not marked.
	if nodes[0].ConstraintUnapplied != "no_start" || nodes[1].ConstraintUnapplied != "" {
		t.Errorf("unapplied = %q, %q; want no_start, none", nodes[0].ConstraintUnapplied, nodes[1].ConstraintUnapplied)
	}

	// The Gantt view carries the same reason on its row.
	gantt, err := LayoutGantt(LayeredDocument{Nodes: []LayeredNode{{ID: "A", Label: "A", Duration: new(1.0), Constraint: "MSO", ConstraintDate: "2026-06-04"}}})
	if err != nil {
		t.Fatalf("LayoutGantt: %v", err)
	}
	if got := gantt.Rows[0].ConstraintUnapplied; got != "no_start" {
		t.Errorf("Gantt row unapplied = %q, want no_start", got)
	}
}
