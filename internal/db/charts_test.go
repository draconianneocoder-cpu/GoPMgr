// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

// setChartUpdatedAt gives a chart a chosen update time, in both columns that
// hold it. Two saves in a row can read the same clock value (they did on
// Windows), and ListCharts does not define the order of a tie.
func setChartUpdatedAt(t *testing.T, d *Database, id, updatedAt string) {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, updatedAt)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec(`UPDATE charts SET updated_at = ?, updated_at_unixnano = ? WHERE id = ?`, updatedAt, at.UnixNano(), id); err != nil {
		t.Fatalf("set updated_at for %s: %v", id, err)
	}
}

func TestListCharts_OrdersByMostRecentlyUpdatedDescending(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Charts"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	oldest, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Oldest"})
	if err != nil {
		t.Fatalf("SaveChart oldest: %v", err)
	}
	middle, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Middle"})
	if err != nil {
		t.Fatalf("SaveChart middle: %v", err)
	}
	newest, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Newest"})
	if err != nil {
		t.Fatalf("SaveChart newest: %v", err)
	}
	// Clearly-ordered fractional timestamps, all within the same second,
	// deliberately avoiding the whole-second-vs-fractional edge case
	// pinned separately below.
	setChartUpdatedAt(t, d, oldest.ID, "2026-01-01T10:00:00.1Z")
	setChartUpdatedAt(t, d, middle.ID, "2026-01-01T10:00:00.5Z")
	setChartUpdatedAt(t, d, newest.ID, "2026-01-01T10:00:00.9Z")

	got, err := storedCharts(d, project.ID, "")
	if err != nil {
		t.Fatalf("storedCharts: %v", err)
	}
	if len(got) != 3 {
		t.Fatalf("storedCharts returned %d charts, want 3", len(got))
	}
	wantOrder := []string{"Newest", "Middle", "Oldest"}
	for i, want := range wantOrder {
		if got[i].Title != want {
			t.Errorf("ListCharts order[%d] = %q, want %q (full order: %v)", i, got[i].Title, want,
				[]string{got[0].Title, got[1].Title, got[2].Title})
		}
	}
}

// TestListCharts_WholeSecondTimestampSortsByTime keeps the order from going
// back to the text column, where "10:00:00Z" sorts after "10:00:00.5Z".
func TestListCharts_WholeSecondTimestampSortsByTime(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Charts"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	wholeSecond, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "ExactSecond"})
	if err != nil {
		t.Fatalf("SaveChart wholeSecond: %v", err)
	}
	halfSecondLater, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "HalfSecondLater"})
	if err != nil {
		t.Fatalf("SaveChart halfSecondLater: %v", err)
	}
	setChartUpdatedAt(t, d, wholeSecond.ID, "2026-01-01T10:00:00Z")
	setChartUpdatedAt(t, d, halfSecondLater.ID, "2026-01-01T10:00:00.5Z")

	got, err := storedCharts(d, project.ID, "")
	if err != nil {
		t.Fatalf("storedCharts: %v", err)
	}
	if len(got) != 2 {
		t.Fatalf("storedCharts returned %d charts, want 2", len(got))
	}
	if got[0].Title != "HalfSecondLater" || got[1].Title != "ExactSecond" {
		t.Errorf("ListCharts returned %q, %q; want HalfSecondLater, then ExactSecond", got[0].Title, got[1].Title)
	}
}

// An unchanged chart is not a new revision. Opening an editor and running a
// schedule audit both save the chart they just read; that save must not move
// updated_at (the audit's revision) or append chart.update.
func TestSaveChartDoesNotReviseAnUnchangedChart(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Unchanged chart"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	original, err := d.SaveChart(Chart{
		ProjectID: project.ID,
		Kind:      "cpm",
		Title:     "Plan",
		Data:      `{"nodes":[]}`,
		Config:    `{"kept":true}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	eventsBefore := chartAuditEventCount(t, d, project.ID)
	chainBefore, err := d.VerifyAuditChain(project.ID)
	if err != nil {
		t.Fatalf("VerifyAuditChain: %v", err)
	}

	again, err := d.SaveChart(Chart{
		ID:         original.ID,
		ProjectID:  original.ProjectID,
		Kind:       original.Kind,
		Title:      original.Title,
		Data:       original.Data,
		Config:     original.Config,
		TemplateID: original.TemplateID,
	})
	if err != nil {
		t.Fatalf("SaveChart unchanged: %v", err)
	}
	if !reflect.DeepEqual(again, original) {
		t.Fatalf("unchanged save = %+v, want %+v", again, original)
	}
	if got := chartAuditEventCount(t, d, project.ID); got != eventsBefore {
		t.Fatalf("chart audit events = %d, want %d", got, eventsBefore)
	}
	report, err := d.VerifyAuditChain(project.ID)
	if err != nil {
		t.Fatalf("VerifyAuditChain: %v", err)
	}
	if !report.Valid || report.CheckedEvents != chainBefore.CheckedEvents {
		t.Fatalf("verification = %+v, want valid with %d events", report, chainBefore.CheckedEvents)
	}

	renamed, err := d.SaveChart(Chart{
		ID:         original.ID,
		ProjectID:  original.ProjectID,
		Kind:       original.Kind,
		Title:      "Plan renamed",
		Data:       original.Data,
		Config:     original.Config,
		TemplateID: original.TemplateID,
		Version:    original.Version,
	})
	if err != nil {
		t.Fatalf("SaveChart rename: %v", err)
	}
	if renamed.Title != "Plan renamed" || renamed.Version != original.Version+1 {
		t.Fatalf("renamed chart = %+v, want a new revision (version %d) titled Plan renamed", renamed, original.Version+1)
	}
	if got := chartAuditEventCount(t, d, project.ID); got != eventsBefore+1 {
		t.Fatalf("chart audit events after rename = %d, want %d", got, eventsBefore+1)
	}

	storedEmpty, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Empty"})
	if err != nil {
		t.Fatalf("SaveChart empty: %v", err)
	}
	if storedEmpty.Data != "{}" || storedEmpty.Config != "{}" {
		t.Fatalf("empty chart stored data %q config %q, want {}", storedEmpty.Data, storedEmpty.Config)
	}
	emptyEvents := chartAuditEventCount(t, d, project.ID)
	resaved, err := d.SaveChart(Chart{
		ID:        storedEmpty.ID,
		ProjectID: storedEmpty.ProjectID,
		Kind:      storedEmpty.Kind,
		Title:     storedEmpty.Title,
	})
	if err != nil {
		t.Fatalf("SaveChart empty again: %v", err)
	}
	if !reflect.DeepEqual(resaved, storedEmpty) {
		t.Fatalf("empty resave = %+v, want %+v", resaved, storedEmpty)
	}
	if got := chartAuditEventCount(t, d, project.ID); got != emptyEvents {
		t.Fatalf("chart audit events after empty resave = %d, want %d", got, emptyEvents)
	}
}

func chartAuditEventCount(t *testing.T, d *Database, projectID string) int {
	t.Helper()
	var n int
	if err := d.Conn.QueryRow(
		`SELECT COUNT(*) FROM audit_events WHERE project_id = ? AND entity_type = 'chart'`,
		projectID,
	).Scan(&n); err != nil {
		t.Fatalf("count chart audit events: %v", err)
	}
	return n
}

func TestChartExtentMeasuresWithoutLoading(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Extents"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	const all = 1 << 20
	for _, tc := range []struct {
		name, data   string
		countUpTo    int64
		nodes, edges int
		taskDays     int64
	}{
		{"counted", `{"nodes":[{"id":"Ä"},{"id":"b"},{"id":"c"}],"edges":[{"from":"b","to":"c"}]}`, all, 3, 1, 0},
		{"at the size to count", `{"nodes":[{}]}`, 14, 1, 0, 0},
		{"past the size to count", `{"nodes":[{}]}`, 13, 0, 0, 0},
		{"no lists", `{"nodes":7}`, all, 0, 0, 0},
		{"not JSON", `{"nodes":[`, all, 0, 0, 0},
		// Work of 10 days can touch 11 calendar days, for each resource.
		{"task days", `{"nodes":[{"duration":10,"assignments":[{"resource":"a"},{"resource":"b"}]},{"duration":0.5,"assignments":[{"resource":"a"}]}]}`, all, 2, 0, 23},
		{"a duration no schedule accepts", `{"nodes":[{"duration":1e300,"assignments":[{}]}]}`, all, 1, 0, 100_001},
		{"tasks that book nothing", `{"nodes":[{"duration":10},{"duration":0,"assignments":[{}]},{"duration":-4,"assignments":[{}]}]}`, all, 3, 0, 0},
		{"tasks that cannot be read", `{"nodes":[7,null,{"duration":"x","assignments":[{}]},{"duration":null,"assignments":4}]}`, all, 4, 0, 0},
	} {
		c, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: tc.name, Data: tc.data})
		if err != nil {
			t.Fatalf("%s: SaveChart: %v", tc.name, err)
		}
		got, err := d.ChartExtent(c.ID, tc.countUpTo)
		want := ChartExtent{Bytes: int64(len(tc.data)), Nodes: tc.nodes, Edges: tc.edges, TaskDays: tc.taskDays}
		if err != nil || got != want {
			t.Errorf("%s: %+v, %v; want %+v", tc.name, got, err, want)
		}
	}
	if _, err := d.ChartExtent("missing", all); !errors.Is(err, ErrNoChart) {
		t.Errorf("missing chart: %v, want ErrNoChart", err)
	}
}

// A histogram is refreshed in place, so its record must be found by what its
// configuration says, the newest first, and never in another project.
func TestFindChartByConfig(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Mine"})
	if err != nil {
		t.Fatal(err)
	}
	var newest Chart
	for _, c := range []Chart{
		{ProjectID: project.ID, Kind: "bar", Config: `{"of":"a"}`},
		{ProjectID: project.ID, Kind: "bar", Config: `{"of":"a"}`},
		{ProjectID: project.ID, Kind: "bar", Config: `{"of":"b"}`},
		{ProjectID: project.ID, Kind: "line", Config: `{"of":"a"}`},
	} {
		c.Title, c.Data = "Chart", "{}"
		saved, err := d.SaveChart(c)
		if err != nil {
			t.Fatal(err)
		}
		if c.Kind == "bar" && c.Config == `{"of":"a"}` {
			newest = saved
		}
	}
	// Windows can give saves this close together one time, so the stored charts
	// get times of their own. The save that follows makes the oldest the newest.
	if _, err := d.Conn.Exec(`UPDATE charts SET updated_at_unixnano = CASE id WHEN ? THEN 1 ELSE 2 END`, newest.ID); err != nil {
		t.Fatal(err)
	}
	newest.Title = "Renamed"
	if newest, err = d.SaveChart(newest); err != nil {
		t.Fatal(err)
	}
	id, version, err := d.FindChartByConfig(project.ID, "bar", `{"of":"a"}`)
	if err != nil || id != newest.ID || version != newest.Version {
		t.Errorf("found %q version %d, %v; want %q version %d", id, version, err, newest.ID, newest.Version)
	}
	for _, other := range [][3]string{{project.ID, "bar", `{"of":"c"}`}, {project.ID, "gantt", `{"of":"a"}`}, {"theirs", "bar", `{"of":"a"}`}} {
		if id, _, err := d.FindChartByConfig(other[0], other[1], other[2]); !errors.Is(err, ErrNoChart) {
			t.Errorf("%v: found %q, %v; want ErrNoChart", other, id, err)
		}
	}
}

func TestListChartSummariesKeepProjectKindAndTimestampOrder(t *testing.T) {
	for _, numeric := range []bool{true, false} {
		name := "current timestamps"
		if !numeric {
			name = "legacy timestamps"
		}
		t.Run(name, func(t *testing.T) {
			d := newBackupTestDB(t)
			d.Conn.SetMaxOpenConns(1)
			// The nullable payload models a row whose metadata is readable
			// even when a full chart cannot be loaded.
			if _, err := d.Conn.Exec(`CREATE TEMP TABLE charts (
				id TEXT, project_id TEXT, kind TEXT, title TEXT, updated_at TEXT,
				data TEXT, config TEXT, template_id TEXT, created_at TEXT
			)`); err != nil {
				t.Fatal(err)
			}
			if _, err := d.Conn.Exec(`INSERT INTO charts VALUES
				('old', 'mine', 'cpm', 'Old', '2026-01-01T10:00:00Z', '{}', '{}', '', ''),
				('new', 'mine', 'cpm', 'New', '2026-01-01T10:00:00.5Z', NULL, '{}', '', ''),
				('other-kind', 'mine', 'gantt', 'Other kind', '2026-01-01T10:00:01Z', '{}', '{}', '', ''),
				('other-project', 'theirs', 'cpm', 'Other project', '2026-01-01T10:00:02Z', '{}', '{}', '', '')`); err != nil {
				t.Fatal(err)
			}
			if numeric {
				if _, err := d.Conn.Exec(`ALTER TABLE charts ADD COLUMN updated_at_unixnano INTEGER`); err != nil {
					t.Fatal(err)
				}
				setChartUpdatedAt(t, d, "old", "2026-01-01T10:00:00Z")
				setChartUpdatedAt(t, d, "new", "2026-01-01T10:00:00.5Z")
				setChartUpdatedAt(t, d, "other-kind", "2026-01-01T10:00:01Z")
				setChartUpdatedAt(t, d, "other-project", "2026-01-01T10:00:02Z")
			}
			want := []ChartSummary{
				{ID: "new", Title: "New", Kind: "cpm", UpdatedAt: "2026-01-01T10:00:00.5Z"},
				{ID: "old", Title: "Old", Kind: "cpm", UpdatedAt: "2026-01-01T10:00:00Z"},
			}
			got, err := d.ListChartSummaries("mine", "cpm")
			if err != nil || !reflect.DeepEqual(got, want) {
				t.Fatalf("filtered summaries = %+v, %v; want %+v", got, err, want)
			}
			all, err := d.ListChartSummaries("mine", "")
			if err != nil || len(all) != 3 || all[0].ID != "other-kind" || !reflect.DeepEqual(all[1:], want) {
				t.Fatalf("unfiltered project summaries = %+v, %v", all, err)
			}
			if _, err := storedCharts(d, "mine", "cpm"); err == nil {
				t.Fatal("fixture's NULL chart data unexpectedly scanned as a full chart")
			}
		})
	}
}

// storedCharts loads every chart of a project, the last updated first.
func storedCharts(d *Database, projectID, kind string) ([]Chart, error) {
	summaries, err := d.ListChartSummaries(projectID, kind)
	if err != nil {
		return nil, err
	}
	var out []Chart
	for _, s := range summaries {
		c, err := d.GetChart(s.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}
