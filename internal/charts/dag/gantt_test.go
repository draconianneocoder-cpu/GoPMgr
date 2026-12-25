// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package dag

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"gopmgr/internal/kernel"
)

func ganttDoc() LayeredDocument {
	return LayeredDocument{
		Nodes: []LayeredNode{
			{ID: "B", Label: "Build", Duration: new(3.0), PercentComplete: 40},
			{ID: "A", Label: "Design", Duration: new(2.0)},
			{ID: "M", Label: "Ship", Duration: new(0.0)},
		},
		Edges: []LayeredEdge{
			{From: "A", To: "B", Label: "FS+1"},
			{From: "B", To: "M"},
		},
	}
}

func TestLayoutGantt(t *testing.T) {
	layout, err := LayoutGantt(ganttDoc())
	if err != nil {
		t.Fatalf("LayoutGantt: %v", err)
	}

	// Rows sorted by (ES, ID): A (0), B (3 after FS+1), M (6).
	if len(layout.Rows) != 3 {
		t.Fatalf("rows = %d, want 3", len(layout.Rows))
	}
	if layout.Rows[0].ID != "A" || layout.Rows[1].ID != "B" || layout.Rows[2].ID != "M" {
		t.Errorf("row order = %s %s %s, want A B M",
			layout.Rows[0].ID, layout.Rows[1].ID, layout.Rows[2].ID)
	}
	if layout.Rows[1].ES != 3 || layout.Rows[1].EF != 6 {
		t.Errorf("B = [%v, %v], want [3, 6] (FS+1)", layout.Rows[1].ES, layout.Rows[1].EF)
	}
	if layout.Horizon != 6 {
		t.Errorf("horizon = %v, want 6", layout.Horizon)
	}
	if !layout.Rows[2].Milestone {
		t.Error("zero-duration row must be a milestone")
	}
	if layout.Rows[1].PercentComplete != 40 {
		t.Errorf("percent lost: %v", layout.Rows[1].PercentComplete)
	}
	// Whole chain is critical.
	for _, r := range layout.Rows {
		if !r.IsCritical {
			t.Errorf("row %s should be critical", r.ID)
		}
	}
	if len(layout.Deps) != 2 || layout.Deps[0].Label != "FS+1" {
		t.Errorf("deps = %+v", layout.Deps)
	}
	if layout.Anchored {
		t.Error("plain layout must not claim anchoring")
	}
}

func TestLayoutGanttScheduled(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) // Monday
	layout, err := LayoutGanttScheduledWithPlan(ganttDoc(), start, weekdaysOnly, defaultPlan)
	if err != nil {
		t.Fatalf("LayoutGanttScheduledWithPlan: %v", err)
	}
	if !layout.Anchored {
		t.Error("scheduled layout must be anchored")
	}
	if layout.Rows[0].StartDate != "2026-06-01" {
		t.Errorf("A.StartDate = %s, want 2026-06-01", layout.Rows[0].StartDate)
	}
	// B: ES=3 (Thu), 3 days Thu+Fri+Mon.
	if layout.Rows[1].StartDate != "2026-06-04" || layout.Rows[1].FinishDate != "2026-06-08" {
		t.Errorf("B dates = %s → %s, want 2026-06-04 → 2026-06-08",
			layout.Rows[1].StartDate, layout.Rows[1].FinishDate)
	}
}

// TestLayoutGanttEmitsAbsoluteWorkSegments proves a node's task-relative
// WorkSegments become absolute (ES + offset) Gantt bar pieces, and that the
// split's finish and the horizon reach its last working day.
func TestLayoutGanttEmitsAbsoluteWorkSegments(t *testing.T) {
	doc := LayeredDocument{
		Nodes: []LayeredNode{
			// Duration 3 but split across relative days 0,2,4 (finish day 5).
			{ID: "S", Label: "S", Duration: new(3.0),
				Constraint: "SNET", ConstraintDate: "2026-06-02",
				WorkSegments: []WorkSegment{{Start: 0, End: 1}, {Start: 2, End: 3}, {Start: 4, End: 5}}},
		},
	}
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC) // Monday
	layout, err := LayoutGanttScheduledWithPlan(doc, start, weekdaysOnly, defaultPlan)
	if err != nil {
		t.Fatalf("LayoutGanttScheduledWithPlan: %v", err)
	}
	row := layout.Rows[0]
	// SNET 2026-06-02 (Tue) is offset 1, so absolute segments are ES+rel.
	wantStarts := []float64{row.ES + 0, row.ES + 2, row.ES + 4}
	if len(row.WorkSegments) != 3 {
		t.Fatalf("WorkSegments = %+v, want 3 pieces", row.WorkSegments)
	}
	for i, s := range row.WorkSegments {
		if s.Start != wantStarts[i] || s.End != wantStarts[i]+1 {
			t.Errorf("segment %d = {%.0f,%.0f}, want {%.0f,%.0f}", i, s.Start, s.End, wantStarts[i], wantStarts[i]+1)
		}
	}
	// Horizon must cover the last segment end (ES+5), not just ES+Duration.
	if layout.Horizon < row.ES+5 || row.EF != row.ES+5 {
		t.Errorf("Horizon = %.0f, EF = %.0f, want both %.0f (last split day)", layout.Horizon, row.EF, row.ES+5)
	}
}

// Split bars show what the schedule uses (2026-11-24). Segments that no
// longer fit the task, here three one-day segments on a duration edited to
// 4 after levelling, are ignored by the schedule (kernel.RebuildSplitDays),
// so the bar is one piece of 4 days, not three pieces ending on day 5.
func TestLayoutGanttDrawsOnlySegmentsTheScheduleUses(t *testing.T) {
	doc := LayeredDocument{Nodes: []LayeredNode{{ID: "S", Label: "S", Duration: new(4.0),
		WorkSegments: []WorkSegment{{Start: 0, End: 1}, {Start: 2, End: 3}, {Start: 4, End: 5}}}}}
	layout, err := LayoutGanttScheduledWithPlan(doc, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), weekdaysOnly, defaultPlan)
	if err != nil {
		t.Fatalf("LayoutGanttScheduledWithPlan: %v", err)
	}
	row := layout.Rows[0]
	if row.WorkSegments != nil || row.ES != 0 || row.EF != 4 || layout.Horizon != 4 {
		t.Errorf("row %+v, horizon %v; want one 0-4 bar with no pieces and horizon 4", row, layout.Horizon)
	}

	// Segments that fit, two days then one after a gap: consecutive
	// working days are one piece, so two pieces, not three.
	doc.Nodes[0].Duration = new(3.0)
	doc.Nodes[0].WorkSegments = []WorkSegment{{Start: 0, End: 2}, {Start: 3, End: 4}}
	layout, err = LayoutGanttScheduledWithPlan(doc, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), weekdaysOnly, defaultPlan)
	if err != nil {
		t.Fatalf("LayoutGanttScheduledWithPlan: %v", err)
	}
	if got, want := layout.Rows[0].WorkSegments, []WorkSegment{{Start: 0, End: 2}, {Start: 3, End: 4}}; !reflect.DeepEqual(got, want) {
		t.Errorf("pieces %+v, want %+v", got, want)
	}
}

func TestLayoutGanttCycle(t *testing.T) {
	doc := LayeredDocument{
		Nodes: []LayeredNode{{ID: "A", Duration: new(1.0)}, {ID: "B", Duration: new(1.0)}},
		Edges: []LayeredEdge{{From: "A", To: "B"}, {From: "B", To: "A"}},
	}
	if _, err := LayoutGantt(doc); !errors.Is(err, ErrCycle) {
		t.Errorf("err = %v, want ErrCycle", err)
	}
}

func TestLayoutGanttOverallocationFlag(t *testing.T) {
	doc := LayeredDocument{
		Nodes: []LayeredNode{
			{ID: "A", Label: "A", Duration: new(2.0),
				Assignments: []kernel.Assignment{{Resource: "alice"}}},
			{ID: "B", Label: "B", Duration: new(2.0),
				Assignments: []kernel.Assignment{{Resource: "alice"}}},
		},
	}
	layout, err := LayoutGantt(doc)
	if err != nil {
		t.Fatalf("LayoutGantt: %v", err)
	}
	for _, r := range layout.Rows {
		if !r.Overallocated {
			t.Errorf("row %s should be overallocated", r.ID)
		}
	}
}
