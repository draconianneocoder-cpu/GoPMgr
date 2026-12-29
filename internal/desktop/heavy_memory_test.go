// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"runtime"
	"strings"
	"testing"

	"gopmgr/internal/db"
)

// A project can hold many schedules and histograms. An export reads the
// newest schedule and a histogram its own, so neither may load the others:
// the memory they need is estimated from the one chart.
func TestLargeTasksLoadOnlyTheChartsTheyUse(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	const large = 24 << 20
	padding := `{"nodes":[],"edges":[],"note":"` + strings.Repeat("x", large) + `"}`
	for _, kind := range []string{"cpm", "bar"} {
		if _, err := d.SaveChart(db.Chart{ProjectID: chart.ProjectID, Kind: kind, Title: "Large", Data: padding}); err != nil {
			t.Fatal(err)
		}
	}
	chart, err := d.GetChart(chart.ID)
	if err != nil {
		t.Fatal(err)
	}
	chart.Data = strings.Replace(chart.Data, `"duration"`, `"assignments":[{"resource":"crew"}],"duration"`, 1)
	if chart, err = d.SaveChart(chart); err != nil { // now the newest
		t.Fatal(err)
	}
	for name, run := range map[string]func() error{
		"schedule": func() error {
			tasks, err := loadCurrentProjectSchedule(d, chart.ProjectID)
			if err == nil && len(tasks) != 2 {
				t.Errorf("loaded %d tasks, want the newest chart's 2", len(tasks))
			}
			return err
		},
		"histogram": func() error { _, err := app.GenerateResourceHistogram(chart.ID); return err },
	} {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		if err := run(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		runtime.ReadMemStats(&after)
		if allocated := after.TotalAlloc - before.TotalAlloc; allocated > large/2 {
			t.Errorf("%s: allocated %d bytes beside a %d-byte chart it does not use", name, allocated, large)
		}
	}
}
