// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"
)

// versionedChart saves a new chart and returns it.
func versionedChart(t *testing.T, d *Database) Chart {
	t.Helper()
	project, err := d.UpsertProject(Project{Name: "Versioned charts"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	c, err := d.SaveChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Plan", Data: `{"nodes":[]}`})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	return c
}

func TestSaveChartCountsVersions(t *testing.T) {
	d := newBackupTestDB(t)
	c := versionedChart(t, d)
	if c.Version != 1 {
		t.Fatalf("new chart version = %d, want 1", c.Version)
	}
	c.Title = "Plan 2"
	next, err := d.SaveChart(c)
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	if next.Version != 2 {
		t.Fatalf("saved version = %d, want 2", next.Version)
	}
	got, err := d.GetChart(c.ID)
	if err != nil || got.Version != 2 {
		t.Fatalf("GetChart = version %d, %v; want 2", got.Version, err)
	}
	listed, err := storedCharts(d, c.ProjectID, "")
	if err != nil || len(listed) != 1 || listed[0].Version != 2 {
		t.Fatalf("storedCharts = %+v, %v; want one chart at version 2", listed, err)
	}
}

// A save made from an older version than the one stored is refused and
// writes nothing, so it cannot replace a newer save.
func TestSaveChartRefusesAnOlderVersion(t *testing.T) {
	d := newBackupTestDB(t)
	c := versionedChart(t, d)
	first, second := c, c
	first.Title = "From the first window"
	if _, err := d.SaveChart(first); err != nil {
		t.Fatalf("first save: %v", err)
	}
	events := chartAuditEventCount(t, d, c.ProjectID)
	second.Title = "From the second window"
	_, err := d.SaveChart(second)
	var changed *ChartChangedError
	if !errors.Is(err, ErrChartChanged) || !errors.As(err, &changed) || changed.Stored != 2 {
		t.Fatalf("stale save = %v, want ErrChartChanged naming stored version 2", err)
	}
	got, err := d.GetChart(c.ID)
	if err != nil || got.Title != "From the first window" || got.Version != 2 {
		t.Fatalf("stored chart = %q v%d, %v; want the first window's save", got.Title, got.Version, err)
	}
	if n := chartAuditEventCount(t, d, c.ProjectID); n != events {
		t.Fatalf("a refused save recorded %d audit events", n-events)
	}
	// A save based on the stored version goes through.
	second.Version = got.Version
	if saved, err := d.SaveChart(second); err != nil || saved.Version != 3 {
		t.Fatalf("save from the stored version = v%d, %v; want v3", saved.Version, err)
	}
}

// Saving what is already stored is not a new revision, whatever version it
// was based on.
// A chart deleted since an editor opened it is not created again by that
// editor's next save: the save names the version it was based on, and no
// version is stored any more (REL-04).
func TestSaveChartDoesNotRecreateADeletedChart(t *testing.T) {
	d := newBackupTestDB(t)
	c := versionedChart(t, d)
	if err := d.DeleteChart(c.ID); err != nil {
		t.Fatalf("DeleteChart: %v", err)
	}
	stale := c
	stale.Title = "Edited in a window still open"
	_, err := d.SaveChart(stale)
	var changed *ChartChangedError
	if !errors.As(err, &changed) || changed.Based != c.Version || changed.Stored != 0 {
		t.Fatalf("save of a deleted chart = %v, want ChartChangedError{Based: %d, Stored: 0}", err, c.Version)
	}
	if _, err := d.GetChart(c.ID); !errors.Is(err, ErrNoChart) {
		t.Fatalf("GetChart after the refused save = %v, want ErrNoChart", err)
	}
}

func TestSaveChartAcceptsUnchangedContentFromAnOlderVersion(t *testing.T) {
	d := newBackupTestDB(t)
	c := versionedChart(t, d)
	edited := c
	edited.Title = "Edited"
	stored, err := d.SaveChart(edited)
	if err != nil {
		t.Fatal(err)
	}
	stale := stored
	stale.Version = c.Version
	got, err := d.SaveChart(stale)
	if err != nil || got.Version != stored.Version {
		t.Fatalf("unchanged save from v%d = v%d, %v; want the stored chart", c.Version, got.Version, err)
	}
}

// A chart another connection is saving when this save starts is reported as
// changed, not as a database error, and is kept.
func TestSaveChartRefusesAChangeMadeDuringTheSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "race.pmforge")
	d, err := InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	other, err := InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	c := versionedChart(t, d)

	mine := c
	mine.Title = "Saved here"
	err = saveBehindWrite(t, other, 200*time.Millisecond, func(tx *sql.Tx) error {
		_, err := tx.Exec(`UPDATE charts SET title = 'Saved elsewhere', version = version + 1 WHERE id = ?`, c.ID)
		return err
	}, func() error {
		_, err := d.SaveChart(mine)
		return err
	})
	if !errors.Is(err, ErrChartChanged) {
		t.Fatalf("save across another connection's save = %v, want ErrChartChanged", err)
	}
	got, err := d.GetChart(c.ID)
	if err != nil || got.Title != "Saved elsewhere" || got.Version != 2 {
		t.Fatalf("stored chart = %q v%d, %v; want the other connection's save", got.Title, got.Version, err)
	}
}

func TestImportedScheduleRechecksAfterAnotherConnectionWrites(t *testing.T) {
	for _, tc := range []struct {
		name, adoptedDate string
		edit              func(*Project)
		matches           func(Project) bool
	}{
		{"start date", "2026-07-06", func(p *Project) { p.StartDate = "2026-09-01" },
			func(p Project) bool { return p.StartDate == "" }},
		{"calendar without adoption", "", func(p *Project) { p.CountryCode = "JP" },
			func(p Project) bool { return p.CountryCode == "US" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newBackupTestDB(t)
			project, err := d.UpsertProject(Project{Name: "Import target", CountryCode: "US"})
			if err != nil {
				t.Fatal(err)
			}
			other, err := InitDB(d.Path)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = other.Close() })

			tc.edit(&project)
			err = saveBehindWrite(t, other, 200*time.Millisecond, func(tx *sql.Tx) error {
				if _, err := tx.Exec(`UPDATE project SET start_date = ?, country_code = ? WHERE id = ?`,
					project.StartDate, project.CountryCode, project.ID); err != nil {
					return err
				}
				_, err := appendAuditEventTx(tx, AuditEventInput{
					ProjectID: project.ID, EventType: "project.update", EntityType: "project", EntityID: project.ID,
				})
				return err
			}, func() error {
				_, err := d.SaveImportedCPMChart(Chart{ProjectID: project.ID, Kind: "cpm", Title: "Imported"}, tc.adoptedDate, tc.matches)
				return err
			})
			if !errors.Is(err, errImportedScheduleChanged) {
				t.Fatalf("save across another connection's edit = %v, want scheduling conflict", err)
			}
			stored, err := d.GetProject()
			if err != nil || stored.StartDate != project.StartDate || stored.CountryCode != project.CountryCode {
				t.Errorf("stored date = %q, country = %q, error %v, want the other connection's values", stored.StartDate, stored.CountryCode, err)
			}
			charts, err := storedCharts(d, project.ID, "")
			if err != nil || len(charts) != 0 {
				t.Errorf("stored charts = %d, error %v, want none", len(charts), err)
			}
			events, err := d.ListAuditEvents(project.ID)
			if err != nil || len(events) != 2 || events[1].EventType != "project.update" {
				t.Errorf("stored audit events = %d, error %v, want only creation and the concurrent edit", len(events), err)
			}
		})
	}
}

// A file from before chart versions gets the column at its next migration,
// with every chart at version 1; until then it still reads.
func TestChartVersionColumnMigration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.pmforge")
	d, err := InitDB(path)
	if err != nil {
		t.Fatal(err)
	}
	c := versionedChart(t, d)
	if _, err := d.Conn.Exec(`ALTER TABLE charts DROP COLUMN version`); err != nil {
		t.Fatalf("make a legacy file: %v", err)
	}
	legacy, err := d.GetChart(c.ID)
	if err != nil || legacy.Version != 0 {
		t.Fatalf("GetChart on a legacy file = v%d, %v; want it read with version unknown (0)", legacy.Version, err)
	}
	if listed, err := storedCharts(d, c.ProjectID, ""); err != nil || len(listed) != 1 {
		t.Fatalf("storedCharts on a legacy file = %d, %v", len(listed), err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	d, err = InitDB(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	got, err := d.GetChart(c.ID)
	if err != nil || got.Version != 1 {
		t.Fatalf("migrated chart = v%d, %v; want v1", got.Version, err)
	}
	var notNull int
	if err := d.Conn.QueryRow(`SELECT "notnull" FROM pragma_table_info('charts') WHERE name = 'version'`).Scan(&notNull); errors.Is(err, sql.ErrNoRows) || notNull != 1 {
		t.Fatalf("version column notnull = %d, %v", notNull, err)
	}
}
