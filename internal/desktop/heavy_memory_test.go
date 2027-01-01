// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"testing"

	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/sysmem"
)

// Each large task is refused before it reads what it works on: this chart
// and this file cannot be decoded, so an answer about their contents would
// show that they were read. Nothing is written, the turn is free again, and
// saving needs no permission.
func TestLargeTasksAreRefusedBeforeTheyLoad(t *testing.T) {
	app, d, chart, _ := heavyTestApp(t)
	unreadable, err := d.SaveChart(db.Chart{ProjectID: chart.ProjectID, Kind: "cpm", Title: "Unreadable", Data: `{"nodes":[{"id":1}]}`})
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "broken.xml")
	if err := os.WriteFile(path, []byte(`<Project><Tasks><Task><UID>1</UID></Task>`), 0o600); err != nil {
		t.Fatal(err)
	}
	useMemory(t, sysmem.Info{Total: 400}, nil)
	for name, tc := range heavyCalls(app, unreadable.ID, path) {
		if tc.kind == heavyMeasurement && !capacitySupported {
			continue // refused because there is nothing to measure
		}
		err := tc.call()
		if err == nil || !strings.HasPrefix(err.Error(), heavyRefusal[tc.kind].outcome+": it needs about ") ||
			!strings.Contains(err.Error(), "on this computer") {
			t.Errorf("%s: err = %v, want a refusal about memory", name, err)
		}
		if _, err := app.SaveChart(chart); err != nil {
			t.Errorf("%s: saving after the refusal: %v", name, err)
		}
		chart, err = d.GetChart(chart.ID)
		if err != nil {
			t.Fatal(err)
		}
	}
	if entries, err := os.ReadDir(filepath.Join(app.user.DataDir, "exports")); err == nil && len(entries) > 0 {
		t.Errorf("refused tasks wrote %d files", len(entries))
	}
	if charts, err := storedCharts(d, chart.ProjectID, ""); err != nil || len(charts) != 2 {
		t.Errorf("refused tasks left %d charts, want the 2 before them (%v)", len(charts), err)
	}
	next, err := app.startHeavy(heavyReport, 0, app.heavyScope(), nil, nil)
	if err != nil {
		t.Fatalf("the next large task: %v", err)
	}
	next.leave()
}

// 1 GB is kept free for saving, but a small task runs with less free (owner
// decision 2026-12-29). Each of these is a schedule of two tasks.
func TestSmallTasksRunWhenLittleMemoryIsFree(t *testing.T) {
	app, _, chart, path := heavyTestApp(t)
	useMemory(t, sysmem.Info{Total: 64 * gib, Available: 1, AvailableKnown: true}, nil)
	for name, tc := range heavyCalls(app, chart.ID, path) {
		if name == "ExportCombinedReportGnuPG" || tc.kind == heavyMeasurement {
			continue // would run gpg; imports 10,000 tasks, which is not small
		}
		if err := tc.call(); err != nil && strings.Contains(err.Error(), "MB of memory") {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// makeChartsOlder sets the times of the stored charts back, so that the next
// one saved is the newest. Windows can give two saves in a row the same time.
func makeChartsOlder(t *testing.T, d *db.Database) {
	t.Helper()
	if _, err := d.Conn.Exec(`UPDATE charts SET updated_at_unixnano = updated_at_unixnano - 60000000000`); err != nil {
		t.Fatal(err)
	}
}

// What a task needs must include every chart it loads, not only the one that
// was asked for, and no chart that it does not load.
func TestLargeTasksCountTheChartsTheyLoad(t *testing.T) {
	app, d, small := newMonteCarloTestApp(t)
	save := func(kind, title string) db.Chart {
		t.Helper()
		c, err := d.SaveChart(db.Chart{ProjectID: small.ProjectID, Kind: kind, Title: title,
			Data: `{"nodes":[],"edges":[],"note":"` + strings.Repeat("x", 4<<20) + `"}`})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	sectionFor := func(chartID string) documents.ReportSection {
		t.Helper()
		doc, err := app.NewDocument("schedule", "Schedule")
		if err != nil {
			t.Fatal(err)
		}
		doc.Content = strings.Replace(doc.Content, `"schedule_ref":""`, fmt.Sprintf(`"schedule_ref":%q`, chartID), 1)
		if !strings.Contains(doc.Content, chartID) {
			t.Fatalf("the document does not link the chart: %s", doc.Content)
		}
		if doc, err = app.SaveDocument(doc); err != nil {
			t.Fatal(err)
		}
		return documents.ReportSection{DocumentID: doc.ID}
	}
	gantt, bar := save("gantt", "Large Gantt"), save("bar", "Large bars")
	long, err := d.SaveChart(db.Chart{ProjectID: small.ProjectID, Kind: "bar", Title: "Long tasks",
		Data: `{"nodes":[` + strings.TrimSuffix(strings.Repeat(`{"duration":10000,"assignments":[{"resource":"r"}]},`, 100), ",") + `]}`})
	if err != nil {
		t.Fatal(err)
	}
	missing := sectionFor(small.ID)
	missing.DocumentID = "deleted"
	project, err := d.GetProject()
	if err != nil {
		t.Fatal(err)
	}
	withStart := func(date string, then func() error) error {
		t.Helper()
		project.StartDate = date
		if project, err = d.UpsertProject(project); err != nil {
			t.Fatal(err)
		}
		return then()
	}

	// The newest chart is a small one, so a check of only the first passes.
	makeChartsOlder(t, d)
	small.Title += "."
	if small, err = d.SaveChart(small); err != nil {
		t.Fatal(err)
	}

	// Room for a task on the small chart, and for one of 4 MiB at 3 bytes for
	// each, but not at 9 or more.
	l := memoryLimit{allowed: 25_000_000, now: 25_000_000}
	for _, tc := range []struct {
		name    string
		err     error
		refused bool
	}{
		{"calendar with a large Gantt chart", withStart("2026-06-01", func() error { return l.admitCalendar(d) }), true},
		{"calendar without a start date reads no chart", withStart("", func() error { return l.admitCalendar(d) }), false},
		{"schedule export, the newest schedule is small", l.admitScheduleExport(d), false},
		{"audit of 100 tasks that book a resource for a million days", l.admitChart(d, heavyScheduleAudit, auditCost, long.ID), true},
		{"report on a small chart", l.admitReport(d, heavyReport, []documents.ReportSection{sectionFor(small.ID)}), false},
		{"report on a large chart", l.admitReport(d, heavyReport, []documents.ReportSection{sectionFor(bar.ID)}), true},
		{"check of a report on a large chart, which is not kept", l.admitReport(d, heavyReportCheck, []documents.ReportSection{sectionFor(bar.ID)}), false},
		{"report that audits a large chart", l.admitReport(d, heavyReport, []documents.ReportSection{{ScheduleAudit: &documents.ScheduleAuditSection{ChartID: gantt.ID}}}), true},
		{"report without its document or chart, which it reports itself", l.admitReport(d, heavyReport, []documents.ReportSection{missing, sectionFor("deleted")}), false},
	} {
		if (tc.err != nil) != tc.refused {
			t.Errorf("%s: %v, want a refusal: %v", tc.name, tc.err, tc.refused)
		}
	}
	makeChartsOlder(t, d)
	save("cpm", "Large and newest")
	if err := l.admitScheduleExport(d); err == nil {
		t.Error("an export of a large newest schedule was admitted")
	}

	// Two charts that fit one at a time do not fit in one report. A chart that
	// two sections link is held once.
	one := []documents.ReportSection{sectionFor(bar.ID)}
	need, err := memoryLimit{now: 1 << 40}.chartMemory(d, reportChartCost, bar.ID)
	if err != nil {
		t.Fatal(err)
	}
	l = memoryLimit{allowed: workBase + need + need/2, now: workBase + need + need/2}
	if err := l.admitReport(d, heavyReport, append(one, sectionFor(bar.ID))); err != nil {
		t.Errorf("one chart in two sections: %v", err)
	}
	if err := l.admitReport(d, heavyReport, append(one, sectionFor(gantt.ID))); err == nil {
		t.Error("a report on two large charts was admitted with room for one and a half")
	}
}

// A few hundred tasks can ask for a histogram of millions of values: one for
// each resource on each day. That is known once they are scheduled, before
// any value exists, and how long the values are as text once they do.
func TestHistogramIsRefusedBeforeItsValuesAreBuilt(t *testing.T) {
	app, d, chart := newMonteCarloTestApp(t)
	var nodes []string
	for i := range 200 {
		nodes = append(nodes, fmt.Sprintf(`{"id":"T%d","duration":10000,"assignments":[{"resource":"r%d","units":0.1},{"resource":"r%d","units":0.7}]}`, i, i, i))
	}
	chart.Data = `{"nodes":[` + strings.Join(nodes, ",") + `],"edges":[]}`
	chart, err := d.SaveChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	// 2 × 200 × 10,000 values are 32 MB, and at least 112 MB with their text.
	// Each use is 0.7999999999999999, which makes that some 580 MB.
	for _, tc := range []struct {
		allowed, most uint64
		refused       bool
	}{{100_000_000, 10 << 20, true}, {400_000_000, 60 << 20, true}, {700_000_000, 1 << 40, false}} {
		useMemory(t, sysmem.Info{Total: 4 * tc.allowed}, nil)
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := app.GenerateResourceHistogram(chart.ID)
		runtime.ReadMemStats(&after)
		if (err != nil) != tc.refused || (tc.refused && !strings.Contains(err.Error(), "memory")) {
			t.Errorf("%d MB allowed: err = %v, want a refusal about memory: %v", tc.allowed/1_000_000, err, tc.refused)
		}
		if got := after.TotalAlloc - before.TotalAlloc; got > tc.most {
			t.Errorf("%d MB allowed: allocated %d bytes, want at most %d", tc.allowed/1_000_000, got, tc.most)
		}
	}
}

// A change that makes a task use more memory than its estimate would let it
// past the limit unseen. The estimate is taken from the refusal and compared
// with the highest reading of a run. The Go heap is only part of what the
// process uses, so this finds a large change and not a small one.
func TestEstimatesCoverWhatLargeTasksUse(t *testing.T) {
	app, d, _, _ := heavyTestApp(t)
	useMemory(t, sysmem.Info{Total: 64 * gib}, nil)
	// The heap that is read includes what is not collected yet, which depends
	// on what other tests left. Collecting early keeps that small.
	t.Cleanup(func(percent int) func() {
		return func() { debug.SetGCPercent(percent) }
	}(debug.SetGCPercent(10)))
	path := filepath.Join(t.TempDir(), "schedule.xml")
	if err := os.WriteFile(path, synthMSPDI(3000), 0o600); err != nil {
		t.Fatal(err)
	}
	makeChartsOlder(t, d)
	chart, err := importMSPDIInto(d, synthMSPDI(3000), capacityImportOptions, mspdiLimits(""))
	if err != nil {
		t.Fatal(err)
	}
	about := regexp.MustCompile(`needs about (\d+) MB`)
	for name, tc := range heavyCalls(app, chart.ID, path) {
		if name == "ExportCombinedReportGnuPG" || name == "ExportCombinedReportSigned" {
			continue // make the same report, then run gpg or need a certificate
		}
		switch tc.kind {
		case heavySimulation, heavyRiskReport, heavyMeasurement: // have tests of their own
			continue
		case heavyTableImport: // not a data file
			continue
		}
		useMemory(t, sysmem.Info{Total: 4 * 20_000_000}, nil)
		refusal := tc.call()
		if refusal == nil || about.FindStringSubmatch(refusal.Error()) == nil {
			t.Errorf("%s: err = %v, want a refusal with its estimate", name, refusal)
			continue
		}
		estimate, err := strconv.ParseUint(about.FindStringSubmatch(refusal.Error())[1], 10, 64)
		if err != nil {
			t.Fatal(err)
		}
		useMemory(t, sysmem.Info{Total: 64 * gib}, nil)
		peak, _, err := measurePeak(tc.call)
		if err != nil && strings.Contains(err.Error(), "MB of memory") {
			t.Errorf("%s: %v", name, err)
		}
		if peak > estimate*1_000_000 {
			t.Errorf("%s: used %d MB of heap, estimated at %d MB", name, peak/1_000_000, estimate)
		}
		t.Logf("%s: %d MB of heap, estimated at %d MB", name, peak/1_000_000, estimate)
	}
}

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

// A section may fit by itself but exceed what earlier sections left.
func TestReportChecksRemainingBytesBeforeLoading(t *testing.T) {
	_, d, chart := newMonteCarloTestApp(t)
	section := func(content string) documents.ReportSection {
		t.Helper()
		doc, err := d.SaveDocument(db.Document{ProjectID: chart.ProjectID, Kind: "schedule", Title: "Schedule", Content: content})
		if err != nil {
			t.Fatal(err)
		}
		return documents.ReportSection{DocumentID: doc.ID}
	}
	small := section("{}")
	content := `{"note":"` + strings.Repeat("é", 2<<20) + `"}`
	sections := []documents.ReportSection{small, small, section(content)}
	for _, tc := range []struct {
		kind    heavyKind
		perByte uint64
		outcome string
	}{
		{heavyReportCheck, 3, "the report was not checked"},
		{heavyReport, 16, "the report was not made"},
	} {
		fit := uint64(10_000_000) + (4+uint64(len(content)))*tc.perByte
		l := memoryLimit{allowed: fit, now: fit}
		if err := l.admitReport(d, tc.kind, sections); err != nil {
			t.Errorf("%s exact fit: %v", tc.kind, err)
		}
		l.now--
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		err := l.admitReport(d, tc.kind, sections)
		runtime.ReadMemStats(&after)
		if err == nil || !strings.HasPrefix(err.Error(), tc.outcome) {
			t.Errorf("%s one byte short: %v", tc.kind, err)
		}
		if n := after.TotalAlloc - before.TotalAlloc; n > 2<<20 {
			t.Errorf("%s allocated %d bytes to refuse a 4 MiB document", tc.kind, n)
		}
	}
}

// A report with long burndown and cumulative flow charts took up to fifteen
// times its estimate, which is made from the bytes, tasks and links of a
// schedule.
func TestReportEstimateCoversLongStatisticsCharts(t *testing.T) {
	app, d, small, _ := heavyTestApp(t)
	useMemory(t, sysmem.Info{Total: 64 * gib}, nil)
	t.Cleanup(func(percent int) func() {
		return func() { debug.SetGCPercent(percent) }
	}(debug.SetGCPercent(10)))
	numbers := func(n int, value func(i int) int) string {
		all := make([]string, n)
		for i := range all {
			all[i] = strconv.Itoa(value(i))
		}
		return "[" + strings.Join(all, ",") + "]"
	}
	check := func(field string, chart db.Chart) {
		t.Helper()
		chart.ProjectID, chart.Title = small.ProjectID, field
		chart, err := d.SaveChart(chart)
		if err != nil {
			t.Fatal(err)
		}
		doc, err := app.NewDocument("status_report", "Status")
		if err != nil {
			t.Fatal(err)
		}
		doc.Content = fmt.Sprintf(`{%q:%q}`, field, chart.ID)
		if doc, err = app.SaveDocument(doc); err != nil {
			t.Fatal(err)
		}
		need, err := memoryLimit{now: 1 << 40}.chartMemory(d, reportChartCost, chart.ID)
		if err != nil {
			t.Fatal(err)
		}
		peak, _, err := measurePeak(func() error {
			_, err := app.ExportCombinedReport(doc.ID, "", []documents.ReportSection{{DocumentID: doc.ID}})
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
		if peak > need+workBase {
			t.Errorf("%s: used %d MB of heap, estimated at %d MB", field, peak/1_000_000, (need+workBase)/1_000_000)
		}
		t.Logf("%s: %d MB of heap, estimated at %d MB", field, peak/1_000_000, (need+workBase)/1_000_000)
	}
	// From about 3,000 days on, a point shares its place with others.
	for _, n := range []int{2_900, 50_000} {
		days, counts := numbers(n, func(i int) int { return i + 1 }), numbers(n, func(i int) int { return i % 9 })
		check("burndown_ref", db.Chart{Kind: "burndown", Data: `{"days":` + days + `,"remaining":` + days + `}`})
		check("cumulative_flow_ref", db.Chart{Kind: "cumulative_flow", Data: `{"days":` + days + `,"states":{"a":` + counts + `,"b":` + counts + `,"c":` + counts + `,"d":` + counts + `}}`})
	}
}
