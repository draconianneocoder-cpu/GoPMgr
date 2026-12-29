// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"errors"
	"fmt"
	"sort"

	"gopmgr/internal/recordid"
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
	// pre-existing on-disk values the same way. The lists sort by the
	// integer columns beside these.
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
	// Version counts the chart's saved revisions, from 1. A save of an
	// existing chart names the version it was based on and is refused
	// with ErrChartChanged if another save came first (REL-04). 0 on a
	// read of a file from before chart versions.
	Version int64 `json:"version"`
}

// CheckChartProject validates chart ownership without reading the chart body.
func (db *Database) CheckChartProject(projectID, chartID string) error {
	var exists int
	err := db.Conn.QueryRow(
		`SELECT 1 FROM charts WHERE id = ? AND project_id = ?`, chartID, projectID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrNoChart
	}
	return err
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
		id, err := recordid.New("chart")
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
	// after is what this transaction stored. The write leaves an existing
	// chart's project and creation time as they were.
	after := c
	after.CreatedAt, after.UpdatedAt, after.Version = now.text, now.text, 1
	if !isCreate {
		after.ProjectID, after.CreatedAt, after.Version = before.ProjectID, before.CreatedAt, before.Version+1
	}
	var beforeText canonicalText
	eventType := "chart.create"
	if !isCreate {
		beforeText, err = chartAuditText(before)
		if err != nil {
			return Chart{}, err
		}
		eventType = "chart.update"
	}
	afterText, err := chartAuditText(after)
	if err != nil {
		return Chart{}, err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  after.ProjectID,
		EventType:  eventType,
		EntityType: "chart",
		EntityID:   after.ID,
	}, beforeText, afterText); err != nil {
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

// ChartExtent is how large a chart is. All but Bytes are 0 if they were not
// counted.
type ChartExtent struct {
	Bytes        int64 // of Data
	Nodes, Edges int
	// TaskDays is an upper bound on the days that tasks book resources for:
	// each task's days, at most 100,001, once for each of its assignments. A
	// few long tasks can hold more of them than a large chart.
	TaskDays int64
}

// ChartExtent measures a chart without loading it, so that a caller can
// refuse one too large to load. SQLite reads the whole of Data to count what
// it holds, so a chart of more than countUpTo bytes is not counted, nor is
// one whose Data is not JSON. The counts can differ from what decoding
// the chart gives: Go also takes a list named "Nodes" for the nodes.
func (db *Database) ChartExtent(id string, countUpTo int64) (ChartExtent, error) {
	var e ChartExtent
	err := db.Conn.QueryRow(`
		SELECT octet_length(c.data),
			COALESCE(json_array_length(k.counted, '$.nodes'), 0),
			COALESCE(json_array_length(k.counted, '$.edges'), 0),
			COALESCE((
				SELECT SUM((MIN(CAST(json_extract(n.value, '$.duration') AS INTEGER), 100000) + 1) * json_array_length(n.value, '$.assignments'))
				FROM json_each(k.counted, '$.nodes') AS n
				WHERE n.type = 'object' AND CAST(json_extract(n.value, '$.duration') AS REAL) > 0
			), 0)
		FROM charts AS c, (
			SELECT CASE WHEN octet_length(data) <= ?1 AND json_valid(data) THEN data END AS counted
			FROM charts WHERE id = ?2
		) AS k
		WHERE c.id = ?2
	`, countUpTo, id).Scan(&e.Bytes, &e.Nodes, &e.Edges, &e.TaskDays)
	if errors.Is(err, sql.ErrNoRows) {
		return ChartExtent{}, ErrNoChart
	}
	return e, err
}

// FindChartByConfig returns the ID and version of the newest chart of a kind
// whose Config is exactly config, without loading any chart.
func (db *Database) FindChartByConfig(projectID, kind, config string) (id string, version int64, err error) {
	err = db.Conn.QueryRow(`
		SELECT id, version FROM charts
		WHERE project_id = ? AND kind = ? AND config = ?
		ORDER BY updated_at_unixnano DESC LIMIT 1
	`, projectID, kind, config).Scan(&id, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return "", 0, ErrNoChart
	}
	return id, version, err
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
	columns := "id, project_id, kind, title, data, config, template_id, created_at, updated_at, " + version
	_, numericOrder := present["updated_at_unixnano"]
	rows, err := db.queryChartList(projectID, kind, columns, numericOrder)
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

// ChartSummary contains the fields used to identify, display and open a chart.
type ChartSummary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Kind      string `json:"kind"`
	UpdatedAt string `json:"updated_at"`
}

// ListChartSummaries uses the same project, kind and ordering contract as
// ListCharts without reading chart documents or configuration.
func (db *Database) ListChartSummaries(projectID, kind string) ([]ChartSummary, error) {
	present, err := db.columnSet("charts")
	if err != nil || len(present) == 0 {
		return nil, err
	}
	_, numericOrder := present["updated_at_unixnano"]
	rows, err := db.queryChartList(projectID, kind, "id, title, kind, updated_at", numericOrder)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ChartSummary
	for rows.Next() {
		var summary ChartSummary
		if err := rows.Scan(&summary.ID, &summary.Title, &summary.Kind, &summary.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, summary)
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

// NewestChartID returns the ID of the chart that ListCharts puts first,
// without loading any, or ErrNoChart.
func (db *Database) NewestChartID(projectID, kind string) (string, error) {
	summaries, err := db.ListChartSummaries(projectID, kind)
	if err != nil {
		return "", err
	}
	if len(summaries) > 0 {
		return summaries[0].ID, nil
	}
	// A table that cannot hold a chart is damaged, not empty.
	present, err := db.columnSet("charts")
	if err != nil {
		return "", err
	}
	if _, ok := present["data"]; !ok && len(present) > 0 {
		return "", errors.New("the charts table has no data column")
	}
	return "", ErrNoChart
}

// columns comes only from the caller's fixed projection.
func (db *Database) queryChartList(projectID, kind, columns string, numericOrder bool) (*sql.Rows, error) {
	query := "SELECT " + columns + " FROM charts WHERE project_id = ?"
	args := []any{projectID}
	if kind != "" {
		query += " AND kind = ?"
		args = append(args, kind)
	}
	if numericOrder {
		query += " ORDER BY updated_at_unixnano DESC"
	}
	return db.Conn.Query(query, args...)
}

// DeleteChart removes a chart by ID and adds actions to the plain audit log in
// the same transaction. An unknown ID is a no-op, and is not logged.
func (db *Database) DeleteChart(id string, actions ...AuditAction) error {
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
	beforeText, err := chartAuditText(before)
	if err != nil {
		return err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  before.ProjectID,
		EventType:  "chart.delete",
		EntityType: "chart",
		EntityID:   before.ID,
	}, beforeText, ""); err != nil {
		return err
	}
	for _, action := range actions {
		if err := logAction(tx, action); err != nil {
			return err
		}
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

// chartAuditText is the chart's JSON as canonical text.
func chartAuditText(c Chart) (canonicalText, error) {
	return canonicalRecord(map[string]any{
		"id": c.ID, "project_id": c.ProjectID, "kind": c.Kind, "title": c.Title, "data": c.Data, "config": c.Config,
		"template_id": c.TemplateID, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt, "version": c.Version,
	})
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
