// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"errors"
	"strings"
	"testing"
)

func TestScenariosTableExists(t *testing.T) {
	d := newBackupTestDB(t)

	cols, err := d.columnSet("scenarios")
	if err != nil {
		t.Fatalf("columnSet scenarios: %v", err)
	}
	for _, name := range []string{"id", "project_id", "name", "source_baseline_id", "description", "is_active", "created_at", "updated_at"} {
		if _, ok := cols[name]; !ok {
			t.Fatalf("scenarios.%s column missing", name)
		}
	}
}

func TestScenarioChartsTableExists(t *testing.T) {
	d := newBackupTestDB(t)

	cols, err := d.columnSet("scenario_charts")
	if err != nil {
		t.Fatalf("columnSet scenario_charts: %v", err)
	}
	for _, name := range []string{"id", "scenario_id", "project_id", "source_chart_id", "source_baseline_id", "kind", "title", "data", "config", "baseline_data", "created_at", "updated_at"} {
		if _, ok := cols[name]; !ok {
			t.Fatalf("scenario_charts.%s column missing", name)
		}
	}
}

func TestScenarioCRUDAndActiveSelection(t *testing.T) {
	d := newBackupTestDB(t)
	p, err := d.UpsertProject(Project{Name: "Scenario Plan"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	base, err := d.SaveScenario(Scenario{
		ProjectID:        p.ID,
		Name:             "Accelerated procurement",
		SourceBaselineID: "baseline_123",
		Description:      "Pull long-lead equipment earlier.",
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("SaveScenario base: %v", err)
	}
	if base.ID == "" {
		t.Fatal("SaveScenario did not assign an ID")
	}
	if base.CreatedAt == "" || base.UpdatedAt == "" {
		t.Fatalf("timestamps not populated: %+v", base)
	}
	if !base.IsActive {
		t.Fatalf("base scenario is_active = false, want true")
	}

	second, err := d.SaveScenario(Scenario{
		ProjectID:   p.ID,
		Name:        "Staffing delay",
		Description: "Delay field mobilization.",
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("SaveScenario second: %v", err)
	}
	if !second.IsActive {
		t.Fatalf("second scenario is_active = false, want true")
	}

	got, err := d.GetScenario(base.ID)
	if err != nil {
		t.Fatalf("GetScenario base: %v", err)
	}
	if got.IsActive {
		t.Fatalf("base scenario remained active after selecting second: %+v", got)
	}

	list, err := d.ListScenarios(p.ID)
	if err != nil {
		t.Fatalf("ListScenarios: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("ListScenarios length = %d, want 2", len(list))
	}
	activeCount := 0
	for _, s := range list {
		if s.IsActive {
			activeCount++
		}
	}
	if activeCount != 1 {
		t.Fatalf("active scenario count = %d, want 1: %+v", activeCount, list)
	}

	second.Name = "Staffing delay - revised"
	second.IsActive = false
	updated, err := d.SaveScenario(second)
	if err != nil {
		t.Fatalf("SaveScenario update: %v", err)
	}
	if updated.Name != "Staffing delay - revised" || updated.IsActive {
		t.Fatalf("updated scenario mismatch: %+v", updated)
	}

	if err := d.DeleteScenario(base.ID); err != nil {
		t.Fatalf("DeleteScenario: %v", err)
	}
	list, err = d.ListScenarios(p.ID)
	if err != nil {
		t.Fatalf("ListScenarios after delete: %v", err)
	}
	if len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("after delete list = %+v, want second only", list)
	}
}

func TestBranchScenarioChartCopiesChartAndBaselineData(t *testing.T) {
	d := newBackupTestDB(t)
	p, err := d.UpsertProject(Project{Name: "Scenario Branch Plan"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	chart, err := d.SaveChart(Chart{
		ProjectID: p.ID,
		Kind:      "cpm",
		Title:     "Master CPM",
		Data:      `{"nodes":[{"id":"a","label":"A"}],"edges":[]}`,
		Config:    `{"scale":"workday"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	baseline, err := d.SaveBaseline(Baseline{
		ProjectID: p.ID,
		ChartID:   chart.ID,
		Name:      "Approved baseline",
		Data:      `{"a":{"early_start":0,"early_finish":5}}`,
	})
	if err != nil {
		t.Fatalf("SaveBaseline: %v", err)
	}
	scenario, err := d.SaveScenario(Scenario{
		ProjectID:        p.ID,
		Name:             "Accelerated procurement",
		SourceBaselineID: baseline.ID,
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}

	branched, err := d.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}
	if branched.ID == "" {
		t.Fatal("BranchScenarioChart did not assign an ID")
	}
	if branched.ScenarioID != scenario.ID || branched.ProjectID != p.ID {
		t.Fatalf("scenario chart scope mismatch: %+v", branched)
	}
	if branched.SourceChartID != chart.ID || branched.SourceBaselineID != baseline.ID {
		t.Fatalf("source references mismatch: %+v", branched)
	}
	if branched.Data != chart.Data || branched.Config != chart.Config {
		t.Fatalf("chart copy mismatch: %+v", branched)
	}
	if branched.BaselineData != baseline.Data {
		t.Fatalf("baseline_data = %q, want %q", branched.BaselineData, baseline.Data)
	}

	chart.Data = `{"nodes":[{"id":"a","label":"Changed"}],"edges":[]}`
	if _, err := d.SaveChart(chart); err != nil {
		t.Fatalf("SaveChart live update: %v", err)
	}
	got, err := d.GetScenarioChart(branched.ID)
	if err != nil {
		t.Fatalf("GetScenarioChart: %v", err)
	}
	if got.Data == chart.Data {
		t.Fatalf("scenario chart was not isolated from live chart update: %+v", got)
	}

	list, err := d.ListScenarioCharts(scenario.ID)
	if err != nil {
		t.Fatalf("ListScenarioCharts: %v", err)
	}
	want := ScenarioChartSummary{ID: branched.ID, ScenarioID: scenario.ID, SourceBaselineID: baseline.ID, Kind: "cpm", Title: chart.Title}
	if len(list) != 1 || list[0] != want {
		t.Fatalf("ListScenarioCharts = %+v, want %+v", list, want)
	}
}

// Each update writes the copy and its baseline into the audit history twice.
func TestSaveScenarioChartDoesNotRecordAnUnchangedCopy(t *testing.T) {
	d := newBackupTestDB(t)
	chart := versionedChart(t, d)
	scenario, err := d.SaveScenario(Scenario{ProjectID: chart.ProjectID, Name: "S"})
	if err != nil {
		t.Fatal(err)
	}
	copied, err := d.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	// What the window sends: no baseline, and spaces that a save drops.
	again := ScenarioChart{ID: copied.ID, Title: " " + copied.Title, Data: copied.Data + "\n", Config: copied.Config}
	got, err := d.SaveScenarioChart(again)
	if err != nil || got != copied {
		t.Fatalf("unchanged save = %+v, %v; want %+v", got, err, copied)
	}
	assertAuditEventTypes(t, d, chart.ProjectID, "scenario_chart", []string{"scenario_chart.create"})

	for _, edit := range []func(*ScenarioChart){
		func(c *ScenarioChart) { c.Title = "Other" },
		func(c *ScenarioChart) { c.Data = `{"nodes":[{"id":"b"}]}` },
		func(c *ScenarioChart) { c.Config = `{"other":1}` },
	} {
		edit(&again)
		again.UpdatedAt = got.UpdatedAt
		if got, err = d.SaveScenarioChart(again); err != nil {
			t.Fatal(err)
		}
		if stored, err := d.GetScenarioChart(copied.ID); err != nil || stored != got {
			t.Fatalf("stored = %+v, %v; want %+v", stored, err, got)
		}
	}
	assertAuditEventTypes(t, d, chart.ProjectID, "scenario_chart", []string{
		"scenario_chart.create", "scenario_chart.update", "scenario_chart.update", "scenario_chart.update",
	})
}

func TestPromoteScenarioChartToBaselineCreatesNamedBaseline(t *testing.T) {
	d := newBackupTestDB(t)
	p, err := d.UpsertProject(Project{Name: "Scenario Promotion Plan"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	chart, err := d.SaveChart(Chart{
		ProjectID: p.ID,
		Kind:      "cpm",
		Title:     "Promotion CPM",
		Data:      `{"tasks":{"a":{"title":"A","duration":4}}}`,
		Config:    `{"scale":"workday"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	scenario, err := d.SaveScenario(Scenario{
		ProjectID: p.ID,
		Name:      "Approved acceleration",
		IsActive:  true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	branched, err := d.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}

	const schedule = `{"a":{"id":"a"}}`
	promoted, err := d.PromoteScenarioChartToBaseline(branched, "Approved scenario baseline", schedule)
	if err != nil {
		t.Fatalf("PromoteScenarioChartToBaseline: %v", err)
	}
	if promoted.ProjectID != p.ID || promoted.ChartID != chart.ID {
		t.Fatalf("promoted baseline scope mismatch: %+v", promoted)
	}
	if promoted.Name != "Approved scenario baseline" {
		t.Fatalf("promoted baseline name = %q", promoted.Name)
	}
	if promoted.Data != schedule {
		t.Fatalf("promoted baseline data = %q, want the schedule %q", promoted.Data, schedule)
	}

	got, err := d.GetBaseline(promoted.ID)
	if err != nil {
		t.Fatalf("GetBaseline promoted: %v", err)
	}
	if got.ID != promoted.ID || got.Data != schedule {
		t.Fatalf("stored promoted baseline mismatch: %+v", got)
	}

	if _, err := d.PromoteScenarioChartToBaseline(branched, " ", schedule); err == nil {
		t.Fatal("PromoteScenarioChartToBaseline accepted a blank name")
	}

	// The schedule was computed from an older version of the copy.
	edited := branched
	edited.Data = `{"tasks":{"a":{"title":"A","duration":9}}}`
	if _, err := d.SaveScenarioChart(edited); err != nil {
		t.Fatal(err)
	}
	if _, err := d.PromoteScenarioChartToBaseline(branched, "Outdated", schedule); !errors.Is(err, ErrScenarioChartChanged) {
		t.Fatalf("promoting a schedule of an older copy = %v, want ErrScenarioChartChanged", err)
	}
	if n, err := d.CountBaselines(p.ID, chart.ID); err != nil || n != 1 {
		t.Fatalf("baselines = %d, %v; want only the first promotion", n, err)
	}
}

func TestSaveScenarioChartUpdatesIsolatedCopyOnly(t *testing.T) {
	d := newBackupTestDB(t)
	p, err := d.UpsertProject(Project{Name: "Scenario Editing Plan"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	chart, err := d.SaveChart(Chart{
		ProjectID: p.ID,
		Kind:      "cpm",
		Title:     "Live CPM",
		Data:      `{"nodes":[{"id":"a","label":"Live","duration":2}],"edges":[]}`,
		Config:    `{"view":"live"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	scenario, err := d.SaveScenario(Scenario{
		ProjectID: p.ID,
		Name:      "Edited scenario",
		IsActive:  true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	branched, err := d.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}

	branched.Title = "Edited scenario CPM"
	branched.Data = `{"nodes":[{"id":"a","label":"Scenario","duration":5}],"edges":[]}`
	branched.Config = `{"view":"scenario"}`
	saved, err := d.SaveScenarioChart(branched)
	if err != nil {
		t.Fatalf("SaveScenarioChart: %v", err)
	}
	if saved.Title != branched.Title || saved.Data != branched.Data || saved.Config != branched.Config {
		t.Fatalf("saved scenario chart mismatch: %+v", saved)
	}
	if saved.ProjectID != p.ID || saved.SourceChartID != chart.ID || saved.Kind != chart.Kind {
		t.Fatalf("save changed immutable scenario chart fields: %+v", saved)
	}

	live, err := d.GetChart(chart.ID)
	if err != nil {
		t.Fatalf("GetChart live: %v", err)
	}
	if live.Data == saved.Data || live.Config == saved.Config || live.Title == saved.Title {
		t.Fatalf("scenario edit mutated live chart: live=%+v scenario=%+v", live, saved)
	}
}

// A scenario's source baseline belongs to one chart. A copy of any other chart
// was refused for it, although the person had chosen no baseline.
func TestScenarioSourceBaselineIsOnlyForItsOwnChart(t *testing.T) {
	d := newBackupTestDB(t)
	chart := versionedChart(t, d)
	other, err := d.SaveChart(Chart{ProjectID: chart.ProjectID, Kind: "cpm", Title: "Other", Data: `{"nodes":[]}`})
	if err != nil {
		t.Fatal(err)
	}
	baseline, err := d.SaveBaseline(Baseline{ProjectID: chart.ProjectID, ChartID: chart.ID, Name: "Approved", Data: `{"a":{"id":"a"}}`})
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := d.SaveScenario(Scenario{ProjectID: chart.ProjectID, Name: "S", SourceBaselineID: baseline.ID})
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, chartID, baselineID, baselineData string }{
		{"the baseline's chart", chart.ID, baseline.ID, baseline.Data},
		{"another chart", other.ID, "", "{}"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			copied, err := d.BranchScenarioChart(scenario.ID, tc.chartID, "")
			if err != nil {
				t.Fatal(err)
			}
			stored, err := d.GetScenarioChart(copied.ID)
			if err != nil || stored.SourceBaselineID != tc.baselineID || stored.BaselineData != tc.baselineData {
				t.Fatalf("stored copy = %+v, %v; want baseline %q with data %s", stored, err, tc.baselineID, tc.baselineData)
			}
		})
	}

	// Older versions stored any text that was typed, and deleting a chart deletes
	// its baselines.
	t.Run("a baseline that no longer exists", func(t *testing.T) {
		scenario.SourceBaselineID = "typed by hand"
		if _, err := d.SaveScenario(scenario); err != nil {
			t.Fatal(err)
		}
		_, err := d.BranchScenarioChart(scenario.ID, chart.ID, "")
		if !errors.Is(err, ErrNoBaseline) || !strings.Contains(err.Error(), "choose another source baseline, or none, for the scenario") {
			t.Fatalf("copy with a missing source baseline: err = %v, want the way out", err)
		}
	})
}
