// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"gopmgr/internal/charts"
	"gopmgr/internal/db"
)

func TestChartAppMethodsRejectForeignProjectRowsInSameFile(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Open Project")

	app.mu.RLock()
	d := app.db
	app.mu.RUnlock()
	openProject, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if _, err := d.Conn.Exec(`UPDATE project SET start_date = '2026-01-05' WHERE id = ?`, openProject.ID); err != nil {
		t.Fatalf("set open-project start date: %v", err)
	}
	if _, err := d.Conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "prj-foreign", "Foreign Project"); err != nil {
		t.Fatalf("seed foreign project row: %v", err)
	}

	seedForeignChart := func(t *testing.T, suffix string) db.Chart {
		t.Helper()
		chart, err := d.SaveChart(db.Chart{
			ID:        "chart-foreign-" + suffix,
			ProjectID: "prj-foreign",
			Kind:      string(charts.KindCPM),
			Title:     "Foreign Chart",
			Data:      `{}`,
			Config:    `{}`,
		})
		if err != nil {
			t.Fatalf("seed foreign chart: %v", err)
		}
		return chart
	}

	cases := []struct {
		name string
		call func(db.Chart) error
	}{
		{"GetChart", func(c db.Chart) error { _, err := app.GetChart(c.ID); return err }},
		{"SaveChart", func(c db.Chart) error { _, err := app.SaveChart(c); return err }},
		{"LayoutChart", func(c db.Chart) error { _, err := app.LayoutChart(c.ID); return err }},
		{"SetScheduleBaseline", func(c db.Chart) error { _, err := app.SetScheduleBaseline(c.ID, "x"); return err }},
		{"ListScheduleBaselines", func(c db.Chart) error { _, err := app.ListScheduleBaselines(c.ID); return err }},
		{"CountScheduleBaselines", func(c db.Chart) error { _, err := app.CountScheduleBaselines(c.ID); return err }},
		{"ListScheduleBaselineSummaries", func(c db.Chart) error { _, err := app.ListScheduleBaselineSummaries(c.ID); return err }},
		{"CompareScheduleBaseline", func(c db.Chart) error { _, err := app.CompareScheduleBaseline(c.ID, ""); return err }},
		{"ComputeScheduleEVM", func(c db.Chart) error { _, err := app.ComputeScheduleEVM(c.ID, ""); return err }},
		{"RunChartMonteCarlo", func(c db.Chart) error { _, err := app.RunChartMonteCarlo(c.ID, 10, 1); return err }},
		{"ExportChartMonteCarloRiskReport", func(c db.Chart) error {
			_, err := app.ExportChartMonteCarloRiskReport(c.ID, 10, 1)
			return err
		}},
		{"LevelChartResources", func(c db.Chart) error { _, err := app.LevelChartResources(c.ID, "", false, false); return err }},
		{"PreviewSplitLeveling", func(c db.Chart) error { _, err := app.PreviewSplitLeveling(c.ID); return err }},
		{"GenerateResourceHistogram", func(c db.Chart) error { _, err := app.GenerateResourceHistogram(c.ID); return err }},
	}

	for i, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			foreign := seedForeignChart(t, fmt.Sprintf("%02d", i))
			if err := tc.call(foreign); !errors.Is(err, db.ErrNoChart) {
				t.Fatalf("%s(foreign chart) error = %v, want db.ErrNoChart", tc.name, err)
			}
			if _, err := d.GetChart(foreign.ID); err != nil {
				t.Fatalf("%s mutated or deleted foreign chart: %v", tc.name, err)
			}
		})
	}

	own, err := app.SaveChart(db.Chart{Kind: "cpm", Title: "Open chart", Data: `{"nodes":[],"edges":[]}`})
	if err != nil {
		t.Fatal(err)
	}
	summaries, err := app.ListChartSummaries("cpm")
	if err != nil || len(summaries) != 1 || summaries[0].ID != own.ID || summaries[0].Title != "Open chart" {
		t.Fatalf("open project summaries = %+v, %v", summaries, err)
	}
	full, err := app.GetChart(own.ID)
	if err != nil || full.Data != `{"nodes":[],"edges":[]}` {
		t.Fatalf("chart payload after summary read = %q, %v", full.Data, err)
	}

	foreign := seedForeignChart(t, "delete")
	if err := app.DeleteChart(foreign.ID); err != nil {
		t.Fatalf("DeleteChart(foreign chart) error = %v, want nil no-op", err)
	}
	if _, err := d.GetChart(foreign.ID); err != nil {
		t.Fatalf("DeleteChart mutated or deleted foreign chart: %v", err)
	}
	if err := app.DeleteChart("chart-missing"); err != nil {
		t.Fatalf("DeleteChart(missing chart) error = %v, want nil no-op", err)
	}
}

func TestSaveChartBindsNewChartToOpenProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Open Project")

	app.mu.RLock()
	d := app.db
	app.mu.RUnlock()
	openProject, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if _, err := d.Conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "prj-foreign", "Foreign Project"); err != nil {
		t.Fatalf("seed foreign project row: %v", err)
	}

	saved, err := app.SaveChart(db.Chart{
		ProjectID: "prj-foreign",
		Kind:      string(charts.KindLine),
		Title:     "Owned Chart",
		Data:      `{}`,
		Config:    `{}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	if saved.ProjectID != openProject.ID {
		t.Fatalf("SaveChart ProjectID = %q, want open project %q", saved.ProjectID, openProject.ID)
	}
}

func TestScheduleBaselineAppMethodsRejectForeignOrWrongChartBaseline(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Open Project")

	app.mu.RLock()
	d := app.db
	app.mu.RUnlock()
	openProject, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if _, err := d.Conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "prj-foreign", "Foreign Project"); err != nil {
		t.Fatalf("seed foreign project row: %v", err)
	}

	chartA, err := d.SaveChart(db.Chart{ProjectID: openProject.ID, Kind: string(charts.KindCPM), Data: `{}`, Config: `{}`})
	if err != nil {
		t.Fatalf("seed chart A: %v", err)
	}
	chartB, err := d.SaveChart(db.Chart{ProjectID: openProject.ID, Kind: string(charts.KindCPM), Data: `{}`, Config: `{}`})
	if err != nil {
		t.Fatalf("seed chart B: %v", err)
	}
	foreign, err := d.SaveBaseline(db.Baseline{ProjectID: "prj-foreign", ChartID: chartA.ID, Data: `{}`})
	if err != nil {
		t.Fatalf("seed foreign baseline: %v", err)
	}
	wrongChart, err := d.SaveBaseline(db.Baseline{ProjectID: openProject.ID, ChartID: chartB.ID, Data: `{}`})
	if err != nil {
		t.Fatalf("seed wrong-chart baseline: %v", err)
	}

	if err := app.DeleteScheduleBaseline(foreign.ID); err != nil {
		t.Fatalf("DeleteScheduleBaseline(foreign) error = %v, want nil no-op", err)
	}
	if listed, err := app.ListScheduleBaselines(chartA.ID); err != nil {
		t.Fatalf("ListScheduleBaselines: %v", err)
	} else if len(listed) != 0 {
		t.Fatalf("ListScheduleBaselines exposed foreign baseline: %+v", listed)
	}
	if count, err := app.CountScheduleBaselines(chartA.ID); err != nil || count != 0 {
		t.Fatalf("CountScheduleBaselines returned %d, %v for a foreign baseline", count, err)
	}
	if listed, err := app.ListScheduleBaselineSummaries(chartA.ID); err != nil || len(listed) != 0 {
		t.Fatalf("ListScheduleBaselineSummaries returned %+v, %v for a foreign baseline", listed, err)
	}
	if compared, err := app.CompareScheduleBaseline(chartA.ID, ""); err != nil {
		t.Fatalf("CompareScheduleBaseline(newest): %v", err)
	} else if len(compared) != 0 {
		t.Fatalf("CompareScheduleBaseline(newest) used foreign baseline: %+v", compared)
	}
	if _, err := app.CompareScheduleBaseline(chartA.ID, foreign.ID); !errors.Is(err, db.ErrNoBaseline) {
		t.Fatalf("CompareScheduleBaseline(foreign) error = %v, want db.ErrNoBaseline", err)
	}
	if _, err := app.CompareScheduleBaseline(chartA.ID, wrongChart.ID); !errors.Is(err, db.ErrNoBaseline) {
		t.Fatalf("CompareScheduleBaseline(wrong chart) error = %v, want db.ErrNoBaseline", err)
	}
	if _, err := d.GetBaseline(foreign.ID); err != nil {
		t.Fatalf("foreign baseline was mutated or deleted: %v", err)
	}
	if err := app.DeleteScheduleBaseline("baseline-missing"); err != nil {
		t.Fatalf("DeleteScheduleBaseline(missing) error = %v, want nil no-op", err)
	}
}

// A chart save refused as stale (REL-04) says what happened in words the
// editors show, and still matches db.ErrChartChanged. The frontend opens
// its reload-or-overwrite prompt on "changed in another window"
// (CHART_CHANGED_TEXT in frontend/src/lib/chart-conflict.svelte.ts).
func TestSaveChartReportsAChangeMadeElsewhere(t *testing.T) {
	t.Parallel()
	app, _, c := newResourceTestApp(t)
	first, second := c, c
	first.Title = "First window"
	if _, err := app.SaveChart(first); err != nil {
		t.Fatalf("first save: %v", err)
	}
	second.Title = "Second window"
	_, err := app.SaveChart(second)
	if !errors.Is(err, db.ErrChartChanged) || !strings.Contains(err.Error(), "changed in another window") {
		t.Fatalf("stale save = %v, want the changed-in-another-window message", err)
	}
}

// A chart rebuilt by the app itself, such as by levelling, can be overtaken
// by the open editor's own save, so its refusal does not blame another
// window (PR #278 review).
func TestChartUpdateResultDoesNotBlameAnotherWindow(t *testing.T) {
	t.Parallel()
	_, err := chartUpdateResult(db.Chart{}, &db.ChartChangedError{Based: 1, Stored: 2})
	if !errors.Is(err, db.ErrChartChanged) || strings.Contains(err.Error(), "another window") ||
		!strings.Contains(err.Error(), "try again") {
		t.Fatalf("overtaken update = %v, want the try-again message", err)
	}
	other := errors.New("disk full")
	if _, err := chartUpdateResult(db.Chart{}, other); err != other { //nolint:errorlint // asserts the error is passed through as the same value
		t.Fatalf("other error = %v, want it unchanged", err)
	}
}

// The reload-or-overwrite prompt recognises a chart deleted since it was
// opened by "chart not found" (isNotFound in
// frontend/src/lib/chart-conflict.svelte.ts): reading it, and saving it
// from an editor still open, both report it, and the save does not create
// the chart again.
func TestDeletedChartIsReportedAsNotFound(t *testing.T) {
	t.Parallel()
	app, d, c := newResourceTestApp(t)
	if err := d.DeleteChart(c.ID); err != nil {
		t.Fatalf("DeleteChart: %v", err)
	}
	// Exact text: the frontend matches it exactly (NOT_FOUND_TEXT), because
	// other errors, such as db.ErrNoScenarioChart, contain the same words.
	const notFound = "db: chart not found"
	if _, err := app.GetChart(c.ID); err == nil || err.Error() != notFound {
		t.Fatalf("GetChart(deleted) = %v, want %q", err, notFound)
	}
	c.Title = "Still open elsewhere"
	if _, err := app.SaveChart(c); err == nil || err.Error() != notFound {
		t.Fatalf("SaveChart(deleted) = %v, want %q", err, notFound)
	}
	if _, err := d.GetChart(c.ID); !errors.Is(err, db.ErrNoChart) {
		t.Fatalf("chart after the refused save: %v, want db.ErrNoChart", err)
	}
}
