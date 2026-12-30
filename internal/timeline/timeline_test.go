// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package timeline

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
)

func TestBuildOrdersAndAnnotatesAllEntryKinds(t *testing.T) {
	project := db.Project{
		ID:        "p1",
		Name:      "Apollo",
		StartDate: "2026-01-01",
		EndDate:   "2026-06-30",
	}
	sprints := []agile.Sprint{
		{ID: "s1", Name: "Sprint 1", StartDate: "2026-02-01", EndDate: "2026-02-14", Goal: "foundation"},
		{ID: "s2", Name: "Sprint 2", StartDate: "2026-03-01T09:00:00Z", EndDate: ""},
	}
	deploys := []agile.Deployment{
		{ID: "d1", Version: "v1.0", TS: time.Date(2026, 2, 10, 12, 0, 0, 0, time.UTC), Successful: true, Notes: "ok"},
		{ID: "d2", Version: "v2.0", TS: time.Date(2026, 4, 1, 12, 0, 0, 0, time.UTC), Successful: false},
	}
	milestones := []Milestone{
		{ID: "doc1-0", Name: "Kickoff", Date: "2026-01-10", Source: "charter"},
		{ID: "chart1-0", Name: "Beta", Date: "2026-05-01T08:30:00.123456789Z", Source: "chart"},
	}

	got := Build(project, sprints, deploys, milestones)
	wantKinds := []EntryKind{
		KindProjectStart, // 2026-01-01
		KindMilestone,    // 2026-01-10 (charter)
		KindSprintStart,  // 2026-02-01 (with EndDate)
		KindDeployment,   // 2026-02-10 (v1.0)
		KindSprintEnd,    // 2026-02-14
		KindSprintStart,  // 2026-03-01T09:00:00Z (no EndDate)
		KindDeployment,   // 2026-04-01 (v2.0 failed)
		KindMilestone,    // 2026-05-01T... (chart, RFC3339Nano)
		KindProjectEnd,   // 2026-06-30
	}
	if len(got) != len(wantKinds) {
		t.Fatalf("len(Build) = %d, want %d: %+v", len(got), len(wantKinds), got)
	}
	for i, wantKind := range wantKinds {
		if got[i].Kind != wantKind {
			t.Fatalf("entry[%d].Kind = %q, want %q", i, got[i].Kind, wantKind)
		}
		if i > 0 && got[i].Date.Before(got[i-1].Date) {
			t.Fatalf("entry[%d] (%v) sorted before entry[%d] (%v)", i, got[i].Date, i-1, got[i-1].Date)
		}
	}

	if !got[0].Editable || got[0].EditField != "start_date" || !got[8].Editable || got[8].EditField != "end_date" {
		t.Errorf("project boundaries must be editable: start=%+v end=%+v", got[0], got[8])
	}
	if got[1].Editable || got[1].MilestoneSource != "charter" || got[7].Editable || got[7].MilestoneSource != "chart" {
		t.Errorf("milestones must stay non-editable and preserve source: [1]=%+v [7]=%+v", got[1], got[7])
	}
	if !got[2].Editable || got[2].EditField != "start_date" || got[2].SourceID != "s1" ||
		!got[4].Editable || got[4].EditField != "end_date" || got[4].SourceID != "s1" {
		t.Errorf("sprint boundaries must be editable and name their sprint: start=%+v end=%+v", got[2], got[4])
	}
	if got[1].Title != "Kickoff" || got[1].SourceID != "doc1-0" {
		t.Errorf("milestone title and source ID = %q, %q", got[1].Title, got[1].SourceID)
	}
	if got[2].EndDate == nil || got[5].EndDate != nil {
		t.Errorf("sprint EndDate presence mismatch: s1=%v s2=%v", got[2].EndDate, got[5].EndDate)
	}
	if got[3].Title != "Deploy v1.0" || got[6].Title != "Deploy v2.0 (failed)" {
		t.Errorf("deployment titles = %q, %q", got[3].Title, got[6].Title)
	}
}

func TestBuildSkipsMissingAndInvalidDates(t *testing.T) {
	got := Build(
		db.Project{ID: "p1", StartDate: "", EndDate: "not-a-date"},
		[]agile.Sprint{{ID: "s1", StartDate: "", EndDate: "garbage"}},
		[]agile.Deployment{{ID: "d1", Version: "v0.1"}}, // zero TS
		[]Milestone{
			{ID: "m1", Name: "Empty", Date: ""},
			{ID: "m2", Name: "Invalid", Date: "not-a-date"},
		},
	)
	if len(got) != 0 {
		t.Fatalf("expected 0 entries for empty/invalid/zero dates, got %+v", got)
	}
}

func TestEntryJSONEndDateOmission(t *testing.T) {
	entries := Build(
		db.Project{ID: "p1", Name: "Testing", EndDate: "2026-08-31"},
		[]agile.Sprint{{ID: "s1", Name: "Sprint 1", StartDate: "2026-02-01", EndDate: "2026-02-14"}},
		nil,
		nil,
	)
	if len(entries) != 3 {
		t.Fatalf("want 3 entries (sprint_start, sprint_end, project_end), got %+v", entries)
	}

	sprintStartJSON, err := json.Marshal(entries[0])
	if err != nil {
		t.Fatalf("marshal sprint_start: %v", err)
	}
	if !strings.Contains(string(sprintStartJSON), `"end_date":"2026-02-14`) {
		t.Errorf("sprint_start with real EndDate must serialize end_date, got %s", sprintStartJSON)
	}

	pointEventJSON, err := json.Marshal(entries[2])
	if err != nil {
		t.Fatalf("marshal project_end: %v", err)
	}
	if strings.Contains(string(pointEventJSON), `"end_date":`) {
		t.Errorf("point event must omit end_date, got %s", pointEventJSON)
	}
}
