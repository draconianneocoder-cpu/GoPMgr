// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"strings"
	"testing"

	"gopmgr/internal/charts/itemid"
	"gopmgr/internal/db"
)

func TestScenarioAppMethodsScopeToOpenProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Bridge Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}

	saved, err := app.SaveScenario(db.Scenario{
		ProjectID:        "wrong-project",
		Name:             "Accelerate vendor award",
		SourceBaselineID: "baseline_123",
		Description:      "Pull procurement into the first month.",
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	if saved.ProjectID != project.ID {
		t.Fatalf("SaveScenario project_id = %q, want open project %q", saved.ProjectID, project.ID)
	}
	if !saved.IsActive {
		t.Fatal("saved scenario is not active")
	}

	second, err := app.SaveScenario(db.Scenario{
		Name:        "Delay mobilization",
		Description: "Field start slips by two weeks.",
		IsActive:    true,
	})
	if err != nil {
		t.Fatalf("SaveScenario second: %v", err)
	}
	if second.ProjectID != project.ID {
		t.Fatalf("second scenario project_id = %q, want open project %q", second.ProjectID, project.ID)
	}

	got, err := app.GetScenario(saved.ID)
	if err != nil {
		t.Fatalf("GetScenario: %v", err)
	}
	if got.IsActive {
		t.Fatalf("first scenario remained active after activating second: %+v", got)
	}

	list, err := app.ListScenarios()
	if err != nil {
		t.Fatalf("ListScenarios: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("ListScenarios length = %d, want 2", len(list))
	}
	if !list[0].IsActive || list[0].ID != second.ID {
		t.Fatalf("active scenario not first: %+v", list)
	}

	if err := app.DeleteScenario(saved.ID); err != nil {
		t.Fatalf("DeleteScenario: %v", err)
	}
	list, err = app.ListScenarios()
	if err != nil {
		t.Fatalf("ListScenarios after delete: %v", err)
	}
	if len(list) != 1 || list[0].ID != second.ID {
		t.Fatalf("after delete list = %+v, want second scenario only", list)
	}
}

func TestScenarioChartAppMethodsCopyScheduleData(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Chart Bridge Plan")

	chart, err := app.SaveChart(db.Chart{
		Kind:   "cpm",
		Title:  "Scenario Source CPM",
		Data:   `{"nodes":[{"id":"a","label":"A"}],"edges":[]}`,
		Config: `{"view":"network"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	baseline, err := app.SetScheduleBaseline(chart.ID, "Approved")
	if err != nil {
		t.Fatalf("SetScheduleBaseline: %v", err)
	}
	scenario, err := app.SaveScenario(db.Scenario{
		Name:             "Scenario copy",
		SourceBaselineID: baseline.ID,
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}

	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}
	if copied.ScenarioID != scenario.ID || copied.SourceChartID != chart.ID {
		t.Fatalf("copied scenario chart references mismatch: %+v", copied)
	}
	if copied.BaselineData == "" || copied.BaselineData == "{}" {
		t.Fatalf("baseline_data was not copied: %+v", copied)
	}

	list, err := app.ListScenarioCharts(scenario.ID)
	if err != nil {
		t.Fatalf("ListScenarioCharts: %v", err)
	}
	if len(list) != 1 || list[0].ID != copied.ID {
		t.Fatalf("ListScenarioCharts = %+v, want copied chart", list)
	}
}

// A promoted copy becomes the newest baseline of its source chart, so the
// editor compares the chart with it, and a later copy can start from it.
func TestPromotedScenarioIsComparedLikeAnyBaseline(t *testing.T) {
	t.Parallel()
	app, chart, scenario := scenarioWithSource(t, "cpm", `{"nodes":[{"id":"a","label":"A","duration":2}],"edges":[]}`)
	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatal(err)
	}
	copied.Data = `{"nodes":[{"id":"a","label":"A","duration":5}],"edges":[]}`
	if copied, err = app.SaveScenarioChart(copied); err != nil {
		t.Fatal(err)
	}
	promoted, err := app.PromoteScenarioChartToBaseline(copied.ID, "Approved scenario")
	if err != nil {
		t.Fatalf("PromoteScenarioChartToBaseline: %v", err)
	}
	if promoted.ChartID != chart.ID || promoted.Name != "Approved scenario" {
		t.Fatalf("promoted baseline mismatch: %+v", promoted)
	}

	// The chart takes 2 days and the approved scenario 5.
	variances, err := app.CompareScheduleBaseline(chart.ID, "")
	if err != nil || variances["a"].FinishVarDays != -3 {
		t.Fatalf("chart against the promoted scenario = %+v, %v; want a finish 3 days earlier", variances, err)
	}
	next, err := app.BranchScenarioChart(scenario.ID, chart.ID, promoted.ID)
	if err != nil {
		t.Fatal(err)
	}
	variances, err = app.CompareScenarioChart(next.ID)
	if err != nil || variances["a"].FinishVarDays != -3 {
		t.Fatalf("new copy against the promoted scenario = %+v, %v; want a finish 3 days earlier", variances, err)
	}
}

func TestOnlyASchedulePromotesToABaseline(t *testing.T) {
	t.Parallel()
	for _, source := range []struct{ name, kind, data string }{
		{"no tasks", "cpm", `{"nodes":[],"edges":[]}`},
		{"not a schedule", "workflow", `{"nodes":[{"id":"a","label":"A"}],"edges":[]}`},
	} {
		t.Run(source.name, func(t *testing.T) {
			t.Parallel()
			app, chart, scenario := scenarioWithSource(t, source.kind, source.data)
			copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := app.PromoteScenarioChartToBaseline(copied.ID, "Approved"); err == nil {
				t.Error("promoted")
			}
			if n, err := app.CountScheduleBaselines(chart.ID); err != nil || n != 0 {
				t.Errorf("baselines after the refusal = %d, %v; want none", n, err)
			}
		})
	}
}

// Until 2026-12-29 a promotion stored the copy's chart instead of its
// schedule. Such a baseline cannot be compared, and the message says what to do.
func TestABaselinePromotedByAnEarlierVersionSaysWhatToDo(t *testing.T) {
	t.Parallel()
	app, chart, scenario := scenarioWithSource(t, "cpm", `{"nodes":[{"id":"a","label":"A","duration":2}],"edges":[]}`)
	old, err := app.requireDB().SaveBaseline(db.Baseline{ProjectID: chart.ProjectID, ChartID: chart.ID, Name: "Approved scenario", Data: chart.Data})
	if err != nil {
		t.Fatal(err)
	}
	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, old.ID)
	if err != nil {
		t.Fatal(err)
	}
	const cause = "it was promoted from a scenario by an earlier version of GoPMgr, which did not store the schedule"
	_, err = app.CompareScheduleBaseline(chart.ID, "")
	if want := `the baseline "Approved scenario" cannot be compared: ` + cause + "; delete it and promote the scenario copy again"; err == nil || err.Error() != want {
		t.Errorf("chart: %v, want %s", err, want)
	}
	_, err = app.CompareScenarioChart(copied.ID)
	if want := "this copy's baseline cannot be compared: " + cause + "; promote that scenario again and make a new copy with the new baseline"; err == nil || err.Error() != want {
		t.Errorf("copy: %v, want %s", err, want)
	}
}

// scenarioWithSource opens a project that holds one chart and one scenario.
func scenarioWithSource(t *testing.T, kind, data string) (*App, db.Chart, db.Scenario) {
	t.Helper()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Plan")
	chart, err := app.SaveChart(db.Chart{Kind: kind, Title: "Source", Data: data})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	scenario, err := app.SaveScenario(db.Scenario{Name: "Scenario"})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	return app, chart, scenario
}

func TestScenarioChartAppMethodsCompareToCopiedBaseline(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Comparison Bridge Plan")

	chart, err := app.SaveChart(db.Chart{
		Kind:   "cpm",
		Title:  "Scenario Comparison Source CPM",
		Data:   `{"nodes":[{"id":"a","label":"A","duration":2}],"edges":[]}`,
		Config: `{"view":"network"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart initial: %v", err)
	}
	baseline, err := app.SetScheduleBaseline(chart.ID, "Approved")
	if err != nil {
		t.Fatalf("SetScheduleBaseline: %v", err)
	}
	chart.Data = `{"nodes":[{"id":"a","label":"A","duration":4}],"edges":[]}`
	if _, err := app.SaveChart(chart); err != nil {
		t.Fatalf("SaveChart changed: %v", err)
	}
	scenario, err := app.SaveScenario(db.Scenario{
		Name:             "Scenario comparison",
		SourceBaselineID: baseline.ID,
		IsActive:         true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}

	variances, err := app.CompareScenarioChart(copied.ID)
	if err != nil {
		t.Fatalf("CompareScenarioChart: %v", err)
	}
	a, ok := variances["a"]
	if !ok {
		t.Fatalf("variance for task a missing: %+v", variances)
	}
	if a.FinishVarDays != 2 {
		t.Fatalf("FinishVarDays = %v, want 2", a.FinishVarDays)
	}
}

func TestScenarioChartAppMethodsSaveIsolatedCopy(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Editing Bridge Plan")

	chart, err := app.SaveChart(db.Chart{
		Kind:   "cpm",
		Title:  "Live Editing Source CPM",
		Data:   `{"nodes":[{"id":"a","label":"Live","duration":2}],"edges":[]}`,
		Config: `{"view":"live"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	scenario, err := app.SaveScenario(db.Scenario{
		Name:     "Scenario editing",
		IsActive: true,
	})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart: %v", err)
	}
	copied.Title = "Scenario edited CPM"
	copied.Data = `{"nodes":[{"id":"a","label":"Scenario","duration":5}],"edges":[]}`
	copied.Config = `{"view":"scenario"}`

	saved, err := app.SaveScenarioChart(copied)
	if err != nil {
		t.Fatalf("SaveScenarioChart: %v", err)
	}
	if saved.Title != copied.Title || saved.Data != copied.Data || saved.Config != copied.Config {
		t.Fatalf("saved scenario chart mismatch: %+v", saved)
	}

	// The copy is edited as JSON, so a save is checked as a chart's is.
	for name, data := range map[string]string{
		"a repeated task ID":    `{"nodes":[{"id":"a","label":"Dig","duration":5},{"id":"a","label":"Pour","duration":1}],"edges":[]}`,
		"text that is not JSON": `{"nodes":[`,
		"tasks in a circle":     `{"nodes":[{"id":"a","duration":1},{"id":"b","duration":1}],"edges":[{"from":"a","to":"b"},{"from":"b","to":"a"}]}`,
	} {
		broken := saved
		broken.Data = data
		_, err := app.SaveScenarioChart(broken)
		if err == nil || strings.Contains(name, "repeated") && !errors.Is(err, itemid.ErrRepeated) {
			t.Errorf("saving %s: %v, want a refusal", name, err)
		}
		if kept, err := app.GetScenarioChart(saved.ID); err != nil || kept.Data != copied.Data {
			t.Errorf("stored copy after %s = %q, %v; want the last good edit", name, kept.Data, err)
		}
	}

	live, err := app.GetChart(chart.ID)
	if err != nil {
		t.Fatalf("GetChart live: %v", err)
	}
	if live.Data == saved.Data || live.Config == saved.Config || live.Title == saved.Title {
		t.Fatalf("scenario edit mutated live chart: live=%+v scenario=%+v", live, saved)
	}
}

func TestScenarioChartAppMethodsGetScenarioChartScopesToOpenProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Editor Scope A")
	chart, err := app.SaveChart(db.Chart{
		Kind:   "cpm",
		Title:  "Scenario Editor Source A",
		Data:   `{"nodes":[{"id":"a","label":"A","duration":2}],"edges":[]}`,
		Config: `{"view":"a"}`,
	})
	if err != nil {
		t.Fatalf("SaveChart A: %v", err)
	}
	scenario, err := app.SaveScenario(db.Scenario{Name: "Scenario A", IsActive: true})
	if err != nil {
		t.Fatalf("SaveScenario A: %v", err)
	}
	copied, err := app.BranchScenarioChart(scenario.ID, chart.ID, "")
	if err != nil {
		t.Fatalf("BranchScenarioChart A: %v", err)
	}
	got, err := app.GetScenarioChart(copied.ID)
	if err != nil {
		t.Fatalf("GetScenarioChart A: %v", err)
	}
	if got.ID != copied.ID || got.ProjectID != copied.ProjectID {
		t.Fatalf("GetScenarioChart returned wrong copy: %+v", got)
	}

	mustOpenProject(t, app, "Scenario Editor Scope B")
	if _, err := app.GetScenarioChart(copied.ID); err == nil {
		t.Fatal("GetScenarioChart returned a scenario chart outside the open project")
	}
}

// No editor repairs a scenario's copy, so a chart that repeats a task ID is
// repaired before it is copied.
func TestBranchScenarioChartRefusesARepeatedTaskID(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Scenario Repeat Plan")
	project, err := app.requireDB().GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	// Stored below the App, as an earlier version could.
	chart, err := app.requireDB().SaveChart(db.Chart{ProjectID: project.ID, Kind: "cpm", Title: "Delivery plan",
		Data: `{"nodes":[{"id":"a","label":"Dig","duration":2},{"id":"a","label":"Pour","duration":1}],"edges":[]}`})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	const want = `"Dig" and "Pour" have the same internal ID; open the chart to give each its own`
	if _, err := loadCurrentProjectSchedule(app.requireDB(), project.ID); err == nil || !strings.HasSuffix(err.Error(), want) {
		t.Fatalf("loadCurrentProjectSchedule error = %v, want suffix %q", err, want)
	}
	scenario, err := app.SaveScenario(db.Scenario{Name: "What if", IsActive: true})
	if err != nil {
		t.Fatalf("SaveScenario: %v", err)
	}
	if _, err := app.BranchScenarioChart(scenario.ID, chart.ID, ""); err == nil || err.Error() != `chart "Delivery plan": `+want {
		t.Fatalf("BranchScenarioChart error = %v, want %q", err, want)
	}
	if copies, err := app.ListScenarioCharts(scenario.ID); err != nil || len(copies) != 0 {
		t.Fatalf("copies = %v, %v; want none", copies, err)
	}
}
