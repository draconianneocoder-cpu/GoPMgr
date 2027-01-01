// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

// oddText holds what JSON escapes, what it does not, and bytes that are not
// valid UTF-8.
const oddText = "<b>&\"\\\n\x00\u2028\ufffd\xff\xe2\x82é😀"

// storedForm is the text the audit history has always held for a record: its
// JSON, decoded and encoded again, which puts the names in order.
func storedForm(t *testing.T, record any) string {
	t.Helper()
	data, err := json.Marshal(record)
	if err != nil {
		t.Fatal(err)
	}
	var fields any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	if data, err = json.Marshal(fields); err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// checkLastEvent compares the newest event of a type, and checks the chain.
func checkLastEvent(t *testing.T, d *Database, projectID, eventType, before, after string) {
	t.Helper()
	var gotBefore, gotAfter string
	if err := d.Conn.QueryRow(`
		SELECT before_canonical_json, after_canonical_json FROM audit_events
		WHERE project_id = ? AND event_type = ? ORDER BY sequence_number DESC LIMIT 1
	`, projectID, eventType).Scan(&gotBefore, &gotAfter); err != nil {
		t.Fatalf("%s: %v", eventType, err)
	}
	if gotBefore != before {
		t.Errorf("%s before:\n got %q\nwant %q", eventType, gotBefore, before)
	}
	if gotAfter != after {
		t.Errorf("%s after:\n got %q\nwant %q", eventType, gotAfter, after)
	}
	if report, err := d.VerifyAuditChain(projectID); err != nil || !report.Valid {
		t.Errorf("%s: audit chain = %+v, %v", eventType, report, err)
	}
}

// What a save returns is what is stored, and the audit history holds it in the
// same form as before, or older histories and new ones could not be compared.
func TestChartSavesReturnAndRecordWhatIsStored(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Records"})
	if err != nil {
		t.Fatal(err)
	}
	stored := func(id string) Chart {
		t.Helper()
		c, err := d.GetChart(id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	first, err := d.SaveChart(Chart{
		ProjectID: project.ID, Kind: "swot", Title: oddText, Data: oddText, Config: oddText, TemplateID: oddText,
		CreatedAt: "never", UpdatedAt: "never",
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(first.ID); first != got {
		t.Fatalf("created chart:\nreturned %+v\n  stored %+v", first, got)
	}
	checkLastEvent(t, d, project.ID, "chart.create", "null", storedForm(t, first))

	// A chart stays in its project and keeps its creation time, whatever the
	// caller sends.
	change := first
	change.ProjectID, change.CreatedAt, change.UpdatedAt = "another", "never", "never"
	change.Data, change.Config = `{"items":[1]}`, ""
	second, err := d.SaveChart(change)
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(first.ID); second != got || got.ProjectID != project.ID || got.CreatedAt != first.CreatedAt {
		t.Fatalf("updated chart:\nreturned %+v\n  stored %+v", second, got)
	}
	checkLastEvent(t, d, project.ID, "chart.update", storedForm(t, first), storedForm(t, second))

	if err := d.DeleteChart(first.ID); err != nil {
		t.Fatal(err)
	}
	checkLastEvent(t, d, project.ID, "chart.delete", storedForm(t, second), "null")
}

// The stored text, written out by hand.
func TestChartAuditTextKnownAnswer(t *testing.T) {
	got, err := chartAuditText(Chart{
		ID: "c1", ProjectID: "p1", Kind: "swot", Title: "A & B", Data: `{"x":"<1>"}`, Config: "{}",
		CreatedAt: "2026-12-28T10:00:00.000000000Z", UpdatedAt: "2026-12-28T11:00:00.000000000Z", Version: 12,
	})
	want := `{"config":"{}","created_at":"2026-12-28T10:00:00.000000000Z","data":"{\"x\":\"\u003c1\u003e\"}",` +
		`"id":"c1","kind":"swot","project_id":"p1","template_id":"","title":"A \u0026 B",` +
		`"updated_at":"2026-12-28T11:00:00.000000000Z","version":12}`
	if err != nil || string(got) != want {
		t.Fatalf("got  %s, %v\nwant %s", got, err, want)
	}
}

func TestBaselineSavesReturnAndRecordWhatIsStored(t *testing.T) {
	d := newBackupTestDB(t)
	chart := versionedChart(t, d)
	saved, err := d.SaveBaseline(Baseline{ProjectID: chart.ProjectID, ChartID: chart.ID, Name: oddText, Data: oddText})
	if err != nil {
		t.Fatal(err)
	}
	stored, err := d.GetBaseline(saved.ID)
	if err != nil || !reflect.DeepEqual(saved, stored) {
		t.Fatalf("baseline:\nreturned %+v\n  stored %+v, %v", saved, stored, err)
	}
	checkLastEvent(t, d, chart.ProjectID, "baseline.create", "null", storedForm(t, stored))
	if err := d.DeleteBaseline(saved.ID); err != nil {
		t.Fatal(err)
	}
	checkLastEvent(t, d, chart.ProjectID, "baseline.delete", storedForm(t, stored), "null")
}

func TestScenarioChartSavesReturnAndRecordWhatIsStored(t *testing.T) {
	d := newBackupTestDB(t)
	chart := versionedChart(t, d)
	base, err := d.SaveBaseline(Baseline{ProjectID: chart.ProjectID, ChartID: chart.ID, Name: "B", Data: oddText})
	if err != nil {
		t.Fatal(err)
	}
	scenario, err := d.SaveScenario(Scenario{ProjectID: chart.ProjectID, Name: "S"})
	if err != nil {
		t.Fatal(err)
	}
	stored := func(id string) ScenarioChart {
		t.Helper()
		c, err := d.GetScenarioChart(id)
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	branched, err := d.BranchScenarioChart(scenario.ID, chart.ID, base.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := stored(branched.ID); branched != got {
		t.Fatalf("branched chart:\nreturned %+v\n  stored %+v", branched, got)
	}
	checkLastEvent(t, d, chart.ProjectID, "scenario_chart.create", "null", storedForm(t, branched))

	// Only the title, data and configuration can change.
	saved, err := d.SaveScenarioChart(ScenarioChart{
		ID: branched.ID, ScenarioID: "x", ProjectID: "x", SourceChartID: "x", SourceBaselineID: "x", Kind: "x",
		Title: " " + oddText, Data: oddText, BaselineData: "x", CreatedAt: "never", UpdatedAt: branched.UpdatedAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	got := stored(branched.ID)
	if saved != got || got.ProjectID != chart.ProjectID || got.BaselineData != oddText || got.CreatedAt != branched.CreatedAt {
		t.Fatalf("saved scenario chart:\nreturned %+v\n  stored %+v", saved, got)
	}
	checkLastEvent(t, d, chart.ProjectID, "scenario_chart.update", storedForm(t, branched), storedForm(t, saved))

	// The approval names the baseline by the hash of the same text.
	promoted, err := d.PromoteScenarioChartToBaseline(saved, "Promoted", `{"a":{"id":"a"}}`)
	if err != nil {
		t.Fatal(err)
	}
	var approval string
	if err := d.Conn.QueryRow(`
		SELECT after_canonical_json FROM audit_events WHERE event_type = 'baseline.approval_checkpoint'
	`).Scan(&approval); err != nil {
		t.Fatal(err)
	}
	hash := sha256.Sum256([]byte(storedForm(t, promoted)))
	if want := `"payload_hash":"` + hex.EncodeToString(hash[:]) + `"`; !strings.Contains(approval, want) {
		t.Errorf("approval = %s, want %s", approval, want)
	}
}

// A save holds the project's write lock and the largest chart, so it must not
// decode the chart again only to put it into the audit history.
func TestSaveChartDoesNotDecodeTheChart(t *testing.T) {
	const size = 8 << 20
	d := newBackupTestDB(t)
	chart := versionedChart(t, d)
	chart.Data = `{"a":"` + strings.Repeat(`x`, size) + `"}`
	chart, err := d.SaveChart(chart)
	if err != nil {
		t.Fatal(err)
	}
	chart.Data = `{"b":"` + strings.Repeat(`x`, size) + `"}`
	var start, end runtime.MemStats
	runtime.ReadMemStats(&start)
	if _, err := d.SaveChart(chart); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&end)
	// Reading the chart back and decoding both versions allocated 192 MiB. It is
	// 88 MiB without.
	if got := end.TotalAlloc - start.TotalAlloc; got > 16*size {
		t.Fatalf("saving a chart of %d MiB allocated %d MiB, want at most %d", size>>20, got>>20, 16*size>>20)
	}
}
