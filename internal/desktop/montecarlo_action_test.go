// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/kernel"
	"gopmgr/internal/users"
)

func nearMonteCarlo(t *testing.T, label string, got, want float64) {
	t.Helper()
	if math.Abs(got-want) > 1e-9 {
		t.Fatalf("%s = %v, want %v", label, got, want)
	}
}

func newMonteCarloTestApp(t *testing.T) (*App, *db.Database, db.Chart) {
	t.Helper()

	d, err := db.InitDB(filepath.Join(t.TempDir(), "montecarlo.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	proj, err := d.UpsertProject(db.Project{
		ID:        "project-1",
		Name:      "Monte Carlo Test",
		StartDate: "2026-06-01",
	})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}

	chart, err := d.SaveChart(db.Chart{
		ProjectID: proj.ID,
		Kind:      "cpm",
		Title:     "Risk Schedule",
		Data: `{
			"nodes": [
				{
					"id": "A",
					"label": "Design",
					"duration": 2,
					"duration_estimate": {
						"optimistic": 1,
						"most_likely": 2,
						"pessimistic": 4,
						"distribution": "triangular"
					}
				},
				{
					"id": "B",
					"label": "Build",
					"duration": 3,
					"duration_estimate": {
						"optimistic": 2,
						"most_likely": 3,
						"pessimistic": 6,
						"distribution": "beta-pert"
					}
				}
			],
			"edges": [{"from":"A","to":"B"}]
		}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	dataDir := t.TempDir()
	return &App{
		db:   d,
		user: &users.Account{Username: "alice", DataDir: dataDir},
	}, d, chart
}

func TestRunChartMonteCarloReturnsRiskMetrics(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)

	result, err := app.RunChartMonteCarlo(chart.ID, 200, 4)
	if err != nil {
		t.Fatalf("RunChartMonteCarlo: %v", err)
	}
	if !result.Valid {
		t.Fatalf("RunChartMonteCarlo invalid: %s", result.Error)
	}
	if result.Iterations != 200 {
		t.Fatalf("Iterations = %d, want 200", result.Iterations)
	}
	if result.P50 <= 0 || result.P80 < result.P50 || result.P90 < result.P80 {
		t.Fatalf("invalid percentile ordering: P50=%v P80=%v P90=%v", result.P50, result.P80, result.P90)
	}
	if result.P90 <= 5 {
		t.Fatalf("P90 = %v, want estimate-driven finish above deterministic 5d", result.P90)
	}
	if len(result.FinishCDF) != 21 {
		t.Fatalf("FinishCDF points = %d, want 21", len(result.FinishCDF))
	}
	if result.FinishCDF[0].Probability != 0 || result.FinishCDF[len(result.FinishCDF)-1].Probability != 1 {
		t.Fatalf("FinishCDF endpoints = %+v / %+v, want probability 0 / 1", result.FinishCDF[0], result.FinishCDF[len(result.FinishCDF)-1])
	}
	if got := result.CriticalPathFrequency["A"]; got != 1 {
		t.Fatalf("A critical frequency = %v, want 1", got)
	}
	if got := result.CriticalPathFrequency["B"]; got != 1 {
		t.Fatalf("B critical frequency = %v, want 1", got)
	}
	if got := result.DurationPercentiles["A"]; got[0] <= 0 || got[1] < got[0] || got[2] < got[1] {
		t.Fatalf("A duration percentiles not ordered: %v", got)
	} else if got[2] <= 2 {
		t.Fatalf("A P90 duration = %v, want estimate-driven value above deterministic 2d", got[2])
	}
}

func TestRunChartMonteCarloIsWorkerStable(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)

	serial, err := app.RunChartMonteCarlo(chart.ID, 150, 1)
	if err != nil {
		t.Fatalf("RunChartMonteCarlo serial: %v", err)
	}
	parallel, err := app.RunChartMonteCarlo(chart.ID, 150, 6)
	if err != nil {
		t.Fatalf("RunChartMonteCarlo parallel: %v", err)
	}

	nearMonteCarlo(t, "P50", parallel.P50, serial.P50)
	nearMonteCarlo(t, "P80", parallel.P80, serial.P80)
	nearMonteCarlo(t, "P90", parallel.P90, serial.P90)
}

func TestRunChartMonteCarloRejectsNonCPMChart(t *testing.T) {
	t.Parallel()
	app, d, _ := newMonteCarloTestApp(t)
	chart, err := d.SaveChart(db.Chart{
		ProjectID: "project-1",
		Kind:      "wbs",
		Title:     "Wrong Kind",
		Data:      `{"nodes":[],"edges":[]}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	if _, err := app.RunChartMonteCarlo(chart.ID, 50, 1); err == nil {
		t.Fatal("RunChartMonteCarlo accepted a non-CPM chart")
	}
}

func TestExportChartMonteCarloRiskReportWritesPrivatePDF(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)

	outPath, err := app.ExportChartMonteCarloRiskReport(chart.ID, 200, 3)
	if err != nil {
		t.Fatalf("ExportChartMonteCarloRiskReport: %v", err)
	}
	if !strings.HasSuffix(outPath, ".pdf") {
		t.Fatalf("report path = %q, want .pdf", outPath)
	}
	if filepath.Base(outPath) == ".pdf" {
		t.Fatalf("report path has no filename: %q", outPath)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat report: %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("report mode = %v, want 0600", got)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if !bytes.HasPrefix(raw, []byte("%PDF-")) {
		t.Fatalf("exported report is not PDF")
	}
	if !bytes.Contains(raw, []byte("<pdfaid:part>2</pdfaid:part>")) {
		t.Fatalf("exported report missing PDF/A metadata")
	}
}

// Each simulated run schedules as the chart does (owner decision
// 2026-11-21). With no estimates every run uses the stored durations, so
// every percentile is the scheduled finish (working-day index, project
// starting Monday 2026-06-01):
//   - SNET: A (2 days) then B (1 day) with SNET Thursday 06-04 (3): B runs
//     3 to 4, finish 4 (3 if the constraint were ignored).
//   - levelled start: C (1 day) with levelled start Friday 06-05 (4):
//     finish 5 (1 if ignored).
//   - no project start: constraints are not applied, as in the schedule:
//     the SNET chart finishes at 3.
func TestRunChartMonteCarloSchedulesAsTheChart(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name, start, data string
		want              float64
	}{
		{"SNET", "2026-06-01", `{"nodes":[{"id":"A","label":"A","duration":2},
			{"id":"B","label":"B","duration":1,"constraint":"SNET","constraint_date":"2026-06-04"}],
			"edges":[{"from":"A","to":"B"}]}`, 4},
		{"levelled start", "2026-06-01", `{"nodes":[{"id":"C","label":"C","duration":1,"level_start":"2026-06-05"}],"edges":[]}`, 5},
		{"no project start", "", `{"nodes":[{"id":"A","label":"A","duration":2},
			{"id":"B","label":"B","duration":1,"constraint":"SNET","constraint_date":"2026-06-04"}],
			"edges":[{"from":"A","to":"B"}]}`, 3},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app, d, _ := newMonteCarloTestApp(t)
			if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Monte Carlo Test", StartDate: tc.start}); err != nil {
				t.Fatalf("UpsertProject: %v", err)
			}
			c, err := d.SaveChart(db.Chart{ProjectID: "project-1", Kind: "cpm", Title: tc.name, Data: tc.data})
			if err != nil {
				t.Fatalf("SaveChart: %v", err)
			}
			result, err := app.RunChartMonteCarlo(c.ID, 50, 2)
			if err != nil {
				t.Fatalf("RunChartMonteCarlo: %v", err)
			}
			nearMonteCarlo(t, "P50", result.P50, tc.want)
			nearMonteCarlo(t, "P90", result.P90, tc.want)
		})
	}
}

// The simulation refuses a schedule that scheduling refuses: an SNET a century
// out puts the task beyond the kernel's schedule limit
// (kernel.ErrScheduleTooLong), although every duration and lag is small.
func TestRunChartMonteCarloRefusesAScheduleBeyondTheLimit(t *testing.T) {
	t.Parallel()
	app, d, _ := newMonteCarloTestApp(t)
	c, err := d.SaveChart(db.Chart{ProjectID: "project-1", Kind: "cpm", Title: "Far", Data: `{"nodes":[
		{"id":"A","label":"A","duration":1,"constraint":"SNET","constraint_date":"2126-06-01"}],"edges":[]}`})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	if _, err := app.RunChartMonteCarlo(c.ID, 10, 1); !errors.Is(err, kernel.ErrScheduleTooLong) {
		t.Fatalf("error = %v, want kernel.ErrScheduleTooLong", err)
	}
}

// A stopped simulation or export reports that it was stopped, returns no
// numbers and writes no file.
func TestStoppedMonteCarloGivesNoResultAndNoReport(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)
	exports := filepath.Join(app.user.DataDir, "exports")

	// Another simulation has the turn, so both calls wait for it until
	// they are stopped.
	other, err := app.heavy.enter(heavySimulation, 0, context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer other.leave()
	for name, call := range map[string]func() error{
		"run": func() error {
			result, err := app.RunChartMonteCarlo(chart.ID, 200, 1)
			if result.Valid || result.P90 != 0 {
				t.Errorf("a stopped run returned %+v", result)
			}
			return err
		},
		"export": func() error {
			path, err := app.ExportChartMonteCarloRiskReport(chart.ID, 200, 1)
			if path != "" {
				t.Errorf("a stopped export returned the path %q", path)
			}
			return err
		},
	} {
		done := make(chan error, 1)
		go func() { done <- call() }()
		// The call may not be waiting yet at the first stop.
		deadline := time.After(30 * time.Second)
		var got error
		for waiting := true; waiting; {
			app.StopSimulations()
			select {
			case got = <-done:
				waiting = false
			case <-time.After(time.Millisecond):
			case <-deadline:
				t.Fatalf("%s: not stopped", name)
			}
		}
		if !errors.Is(got, errSimulationStopped) {
			t.Errorf("%s: err = %v, want %v", name, got, errSimulationStopped)
		}
	}
	if entries, err := os.ReadDir(exports); err == nil && len(entries) > 0 {
		t.Errorf("a stopped export wrote %d files", len(entries))
	}
}

// A stop also ends a simulation that has started. The schedule is large
// enough for its simulation to outlast the wait for its turn many times.
func TestStoppingEndsAChartSimulationThatHasStarted(t *testing.T) {
	t.Parallel()
	app, d, chart := newMonteCarloTestApp(t)
	var nodes strings.Builder
	for i := range 2000 {
		fmt.Fprintf(&nodes, `,{"id":"N%d","label":"N","duration":2,"duration_estimate":{"optimistic":1,"most_likely":2,"pessimistic":4,"distribution":"triangular"}}`, i)
	}
	chart.Data = `{"nodes":[` + nodes.String()[1:] + `],"edges":[]}`
	if _, err := d.SaveChart(chart); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := app.RunChartMonteCarlo(chart.ID, 10000, 1)
		done <- err
	}()
	for started := false; !started; {
		app.heavy.mu.Lock()
		started = len(app.heavy.tasks) == 1
		app.heavy.mu.Unlock()
		select {
		case err := <-done:
			t.Fatalf("the simulation ended before it was stopped: %v", err)
		default:
			time.Sleep(time.Millisecond)
		}
	}
	app.StopSimulations()
	if err := <-done; !errors.Is(err, errSimulationStopped) {
		t.Fatalf("err = %v, want %v", err, errSimulationStopped)
	}
}

// Closing the window ends the application's context while calls run. A call
// that arrives afterwards must not start a simulation the window waits for.
func TestNoSimulationStartsAfterTheWindowHasClosed(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)
	closed, closeWindow := context.WithCancel(context.Background())
	closeWindow()
	app.ctx = closed
	if result, err := app.RunChartMonteCarlo(chart.ID, 200, 1); !errors.Is(err, errSimulationStopped) {
		t.Fatalf("RunChartMonteCarlo after the window closed = %+v, %v; want %v", result, err, errSimulationStopped)
	}
	// Repeated because a turn is free as well, and either could win.
	for range 1000 {
		if _, err := app.heavy.enter(heavySimulation, 0, closed, nil); !errors.Is(err, errSimulationStopped) {
			t.Fatalf("a simulation got its turn after the window closed: err = %v", err)
		}
	}
}
