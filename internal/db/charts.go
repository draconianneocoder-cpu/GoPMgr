// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"gopmgr/internal/sqlitedriver"
)

// Chart is one entry in the unified `charts` table. The semantic
// validity of (Kind, Data, Config) is the caller's responsibility —
// the database treats Data and Config as opaque JSON text.
type Chart struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Data       string `json:"data"`   // JSON string
	Config     string `json:"config"` // JSON string
	TemplateID string `json:"template_id"`
	// CreatedAt/UpdatedAt are fixed-width RFC3339 strings (see
	// timestampLayout in timestamps.go), server-managed. They are
	// strings rather than time.Time so the Wails bridge can round-trip
	// records whose timestamps are empty (new records) without failing
	// to unmarshal "" into time.Time. Plain time.RFC3339Nano's
	// lexicographic ordering does NOT stay chronological in general (a
	// trimmed or omitted fraction sorts incorrectly against one that IS
	// present in the same second) -- timestampLayout's fixed nine-digit
	// fraction closes that hazard for every write through this package,
	// and a retrofit (see retrofitTimestampFormat) normalizes
	// pre-existing on-disk values the same way. See
	// TestListCharts_WholeSecondTimestampDoesNotPanicOrDropRows and its
	// documents.go equivalent for the residual, narrower case this
	// doesn't cover: a value written directly via SQL (bypassing
	// SaveChart) between one Migrate() call and the next read.
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Version counts the chart's saved revisions, from 1. A save of an
	// existing chart names the version it was based on and is refused
	// with ErrChartChanged if another save came first (REL-04). 0 on a
	// read of a file from before chart versions.
	Version int64 `json:"version"`
}

// ErrNoChart is returned when GetChart can't find the requested ID.
var ErrNoChart = errors.New("db: chart not found")

// ErrChartChanged is returned when a chart save is based on an older
// version than the one stored: another save came first, and this one
// would replace it. Nothing is written.
var ErrChartChanged = errors.New("db: the chart was changed by another save")

// ChartChangedError is ErrChartChanged with the version now stored.
type ChartChangedError struct {
	Based, Stored int64
}

func (e *ChartChangedError) Error() string {
	return fmt.Sprintf("%v (saved from version %d; version %d is stored)", ErrChartChanged, e.Based, e.Stored)
}

func (e *ChartChangedError) Unwrap() error { return ErrChartChanged }

// beforeChartWrite runs in SaveChart after the stored chart is read and
// before it is written. Tests replace it to save the chart from another
// connection in between.
var beforeChartWrite = func() {}

// chartSaveAttempts bounds SaveChart's retries after another connection
// wrote between its read and its write.
const chartSaveAttempts = 3

// SaveChart inserts or updates a chart. If c.ID is empty, it's set to
// a new ID; the resulting Chart is returned.
func (db *Database) SaveChart(c Chart) (Chart, error) {
	return db.saveChart(c, nil)
}

type importedChartSave struct {
	adoptedStartDate string
	matchesProject   func(Project) bool
}

var errImportedScheduleChanged = errors.New("the project start or work calendar changed while importing; try again")

// SaveImportedCPMChart creates a CPM chart and optionally adopts a start date
// in one transaction. matchesProject compares the current project to the
// prepared scheduling inputs. It must do no I/O or take any locks.
func (db *Database) SaveImportedCPMChart(c Chart, adoptedStartDate string, matchesProject func(Project) bool) (Chart, error) {
	if c.ProjectID == "" || c.ID != "" || c.Version != 0 || c.Kind != "cpm" || matchesProject == nil {
		return Chart{}, errors.New("an import requires a new CPM chart and a project check")
	}
	return db.saveChart(c, &importedChartSave{adoptedStartDate: adoptedStartDate, matchesProject: matchesProject})
}

func (db *Database) saveChart(c Chart, imported *importedChartSave) (Chart, error) {
	if protectedWBSPayload(c.Kind, c.Data) {
		return Chart{}, ErrWBSProtected
	}
	// generated records whether this save creates a record under a new ID;
	// such a create must not update an existing record (BL-2).
	generated := c.ID == ""
	if generated {
		id, err := newID("chart")
		if err != nil {
			return Chart{}, fmt.Errorf("generate chart id: %w", err)
		}
		c.ID = id
	}
	if c.Data == "" {
		c.Data = "{}"
	}
	if c.Config == "" {
		c.Config = "{}"
	}
	for attempt := 0; ; attempt++ {
		saved, err := db.saveChartTx(c, generated, imported)
		if sqlitedriver.IsBusySnapshot(err) && attempt+1 < chartSaveAttempts {
			// Another connection wrote after this attempt read; read again,
			// so a save based on what it replaced is refused as changed.
			continue
		}
		return saved, err
	}
}

// saveChartTx is one attempt of SaveChart.
func (db *Database) saveChartTx(c Chart, generated bool, imported *importedChartSave) (Chart, error) {
	now := captureTimestamp()

	tx, err := db.Conn.Begin()
	if err != nil {
		return Chart{}, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getChartTx(tx, c.ID)
	isCreate := false
	if errors.Is(err, ErrNoChart) {
		isCreate = true
	} else if err != nil {
		return Chart{}, err
	}
	if generated && !isCreate {
		err = ErrGeneratedIDCollision
		return Chart{}, err
	}
	// A save based on a stored version whose chart is gone was opened before
	// the chart was deleted; creating it again would undo the deletion.
	// App.SaveChart checks the chart exists first; this also covers a delete
	// between that check and this transaction.
	if isCreate && c.Version > 0 {
		return Chart{}, &ChartChangedError{Based: c.Version, Stored: 0}
	}
	if !isCreate {
		protected, checkErr := protectedWBSChartTx(tx, before)
		if checkErr != nil {
			return Chart{}, checkErr
		}
		if protected {
			return Chart{}, ErrWBSProtected
		}
		// Same stored content is not a new revision, whatever version it
		// was based on. updated_at is that revision.
		if before.ProjectID == c.ProjectID &&
			before.Kind == c.Kind &&
			before.Title == c.Title &&
			before.Data == c.Data &&
			before.Config == c.Config &&
			before.TemplateID == c.TemplateID {
			return before, nil
		}
		if c.Version != before.Version {
			return Chart{}, &ChartChangedError{Based: c.Version, Stored: before.Version}
		}
	}
	var project Project
	if imported != nil {
		project, err = getProjectByIDTx(tx, c.ProjectID)
		if errors.Is(err, ErrNoProject) {
			return Chart{}, errImportedScheduleChanged
		}
		if err != nil {
			return Chart{}, err
		}
		if !imported.matchesProject(project) {
			return Chart{}, errImportedScheduleChanged
		}
	}
	beforeChartWrite()
	if imported != nil && imported.adoptedStartDate != "" {
		if err := adoptImportedStartDate(tx, project, imported.adoptedStartDate, now); err != nil {
			return Chart{}, err
		}
	}

	// The version condition is part of the write, so a save based on a
	// version another save has replaced writes nothing.
	res, err := tx.Exec(`
		INSERT INTO charts (id, project_id, kind, title, data, config, template_id, created_at, updated_at, created_at_unixnano, updated_at_unixnano, version)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1)
		ON CONFLICT(id) DO UPDATE SET
			kind                = excluded.kind,
			title               = excluded.title,
			data                = excluded.data,
			config              = excluded.config,
			template_id         = excluded.template_id,
			updated_at          = excluded.updated_at,
			updated_at_unixnano = excluded.updated_at_unixnano,
			version             = charts.version + 1
		WHERE charts.version = ?
	`,
		c.ID, c.ProjectID, c.Kind, c.Title, c.Data, c.Config, c.TemplateID, now.text, now.text, now.unixNano, now.unixNano, c.Version,
	)
	if err != nil {
		return Chart{}, err
	}
	if n, err := res.RowsAffected(); err != nil {
		return Chart{}, err
	} else if n != 1 {
		stored, err := getChartTx(tx, c.ID)
		if err != nil {
			return Chart{}, err
		}
		return Chart{}, &ChartChangedError{Based: c.Version, Stored: stored.Version}
	}
	after, err := getChartTx(tx, c.ID)
	if err != nil {
		return Chart{}, err
	}
	beforeJSON := ""
	eventType := "chart.create"
	if !isCreate {
		beforeJSON, err = chartAuditJSON(before)
		if err != nil {
			return Chart{}, err
		}
		eventType = "chart.update"
	}
	afterJSON, err := chartAuditJSON(after)
	if err != nil {
		return Chart{}, err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  after.ProjectID,
		EventType:  eventType,
		EntityType: "chart",
		EntityID:   after.ID,
		BeforeJSON: beforeJSON,
		AfterJSON:  afterJSON,
	}); err != nil {
		return Chart{}, err
	}
	if err = tx.Commit(); err != nil {
		return Chart{}, err
	}
	return after, nil
}

// GetChart fetches a chart by ID.
func (db *Database) GetChart(id string) (Chart, error) {
	version, err := db.chartVersionColumn()
	if err != nil {
		return Chart{}, err
	}
	row := db.Conn.QueryRow(`
		SELECT id, project_id, kind, title, data, config, template_id, created_at, updated_at, `+version+`
		FROM charts WHERE id = ?
	`, id)
	return scanChart(row)
}

// chartVersionColumn is the SELECT expression for a chart's version: the
// column, or 0 on a read-only open of a file from before chart versions.
func (db *Database) chartVersionColumn() (string, error) {
	present, err := db.columnSet("charts")
	if err != nil {
		return "", err
	}
	if _, ok := present["version"]; ok {
		return "version", nil
	}
	return "0", nil
}

// ListCharts returns every chart belonging to a project, ordered by
// updated_at descending. Pass kind == "" to list all kinds.
func (db *Database) ListCharts(projectID, kind string) ([]Chart, error) {
	present, err := db.columnSet("charts")
	if err != nil || len(present) == 0 {
		return nil, err
	}
	version := "0"
	if _, ok := present["version"]; ok {
		version = "version"
	}
	query := `SELECT id, project_id, kind, title, data, config, template_id, created_at, updated_at, ` + version + ` FROM charts WHERE project_id = ?`
	args := []any{projectID}
	if kind != "" {
		query += " AND kind = ?"
		args = append(args, kind)
	}
	_, numericOrder := present["updated_at_unixnano"]
	if numericOrder {
		query += " ORDER BY updated_at_unixnano DESC"
	}
	rows, err := db.Conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Chart
	for rows.Next() {
		c, err := scanChart(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if !numericOrder {
		sort.SliceStable(out, func(i, j int) bool {
			return legacyTimestampUnixNano(out[i].UpdatedAt) > legacyTimestampUnixNano(out[j].UpdatedAt)
		})
	}
	return out, nil
}

// DeleteChart removes a chart by ID.
func (db *Database) DeleteChart(id string) error {
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getChartTx(tx, id)
	if errors.Is(err, ErrNoChart) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	protected, checkErr := protectedWBSChartTx(tx, before)
	if checkErr != nil {
		return checkErr
	}
	if protected {
		return ErrWBSProtected
	}
	if _, err = tx.Exec(`DELETE FROM charts WHERE id = ?`, id); err != nil {
		return err
	}
	beforeJSON, err := chartAuditJSON(before)
	if err != nil {
		return err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  before.ProjectID,
		EventType:  "chart.delete",
		EntityType: "chart",
		EntityID:   before.ID,
		BeforeJSON: beforeJSON,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

func getChartTx(tx *sql.Tx, id string) (Chart, error) {
	// Callers run inside a write transaction (saves, scenario promotion and
	// the WBS store, which creates its own tables), so the file is writable
	// and migrated and has the column.
	row := tx.QueryRow(`
		SELECT id, project_id, kind, title, data, config, template_id, created_at, updated_at, version
		FROM charts WHERE id = ?
	`, id)
	return scanChart(row)
}

func chartAuditJSON(c Chart) (string, error) {
	data, err := json.Marshal(c)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func scanChart(row interface {
	Scan(dest ...interface{}) error
}) (Chart, error) {
	var (
		c                Chart
		created, updated string
	)
	err := row.Scan(
		&c.ID, &c.ProjectID, &c.Kind, &c.Title, &c.Data, &c.Config, &c.TemplateID, &created, &updated, &c.Version,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Chart{}, ErrNoChart
	}
	if err != nil {
		return Chart{}, err
	}
	c.CreatedAt = created
	c.UpdatedAt = updated
	return c, nil
}
