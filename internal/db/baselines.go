// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"errors"
	"fmt"
	"time"

	"gopmgr/internal/recordid"
)

// Baseline is one snapshot of a CPM chart's scheduled task map.
// Data is opaque JSON (kernel.Task keyed by task ID) — the database
// does not interpret it.
type Baseline struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	ChartID   string    `json:"chart_id"`
	Name      string    `json:"name"`
	Data      string    `json:"data"`
	CreatedAt time.Time `json:"created_at"`
}

// ErrNoBaseline is returned when GetBaseline can't find the ID.
var ErrNoBaseline = errors.New("db: baseline not found")

// SaveBaseline inserts a new baseline snapshot. Baselines are
// immutable: there is no update path, only insert and delete.
func (db *Database) SaveBaseline(b Baseline) (Baseline, error) {
	tx, err := db.Conn.Begin()
	if err != nil {
		return Baseline{}, err
	}
	defer func() { _ = tx.Rollback() }()

	saved, _, err := saveBaselineTx(tx, b)
	if err != nil {
		return Baseline{}, err
	}
	if err = tx.Commit(); err != nil {
		return Baseline{}, err
	}
	return saved, nil
}

// GetBaseline fetches a baseline by ID.
func (db *Database) GetBaseline(id string) (Baseline, error) {
	return scanBaseline(db.Conn.QueryRow(`
		SELECT id, project_id, chart_id, name, data, created_at
		FROM baselines WHERE id = ?
	`, id))
}

// ListBaselines returns every baseline for a chart, newest first.
func (db *Database) ListBaselines(chartID string) ([]Baseline, error) {
	rows, err := db.Conn.Query(`
		SELECT id, project_id, chart_id, name, data, created_at
		FROM baselines WHERE chart_id = ? ORDER BY created_at_unixnano DESC
	`, chartID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Baseline
	for rows.Next() {
		var b Baseline
		var created string
		if err := rows.Scan(&b.ID, &b.ProjectID, &b.ChartID, &b.Name, &b.Data, &created); err != nil {
			return nil, err
		}
		b.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, b)
	}
	return out, rows.Err()
}

// BaselineSummary holds the information displayed in baseline lists.
type BaselineSummary struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

// Use the same tie-break for the metadata list and the comparison default.
const ownedBaselineOrder = " ORDER BY created_at_unixnano DESC, rowid ASC"

func (db *Database) CountBaselines(projectID, chartID string) (int, error) {
	var count int
	err := db.Conn.QueryRow(
		`SELECT COUNT(*) FROM baselines WHERE project_id = ? AND chart_id = ?`, projectID, chartID,
	).Scan(&count)
	return count, err
}

func (db *Database) ListBaselineSummaries(projectID, chartID string) ([]BaselineSummary, error) {
	rows, err := db.Conn.Query(
		`SELECT id, name, created_at FROM baselines WHERE project_id = ? AND chart_id = ?`+ownedBaselineOrder,
		projectID, chartID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var summaries []BaselineSummary
	for rows.Next() {
		var b BaselineSummary
		var created string
		if err := rows.Scan(&b.ID, &b.Name, &created); err != nil {
			return nil, err
		}
		b.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		summaries = append(summaries, b)
	}
	return summaries, rows.Err()
}

// NewestBaseline reads only the snapshot needed for default comparison.
func (db *Database) NewestBaseline(projectID, chartID string) (Baseline, error) {
	row := db.Conn.QueryRow(`
		SELECT id, project_id, chart_id, name, data, created_at
		FROM baselines WHERE project_id = ? AND chart_id = ?`+ownedBaselineOrder+" LIMIT 1",
		projectID, chartID,
	)
	b, err := readBaseline(row)
	if errors.Is(err, sql.ErrNoRows) {
		return Baseline{}, ErrNoBaseline
	}
	return b, err
}

// BaselineInUseError refuses deleting a baseline that a scenario names as
// its source: BranchScenarioChart looks that baseline up again whenever a
// chart is branched into the scenario. Scenario charts already branched keep
// their own copy and do not block a delete. The text is shown to the user.
type BaselineInUseError struct {
	Scenario string
}

func (e *BaselineInUseError) Error() string {
	return fmt.Sprintf("The scenario %q is based on this baseline. Change its source baseline in Project Settings › Scenarios before deleting it.", e.Scenario)
}

// DeleteBaseline removes a baseline snapshot, refusing with
// *BaselineInUseError while a scenario names it as its source.
func (db *Database) DeleteBaseline(id string) error {
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getBaselineTx(tx, id)
	if errors.Is(err, ErrNoBaseline) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	var scenario string
	switch err = tx.QueryRow(
		`SELECT name FROM scenarios WHERE source_baseline_id = ? ORDER BY name LIMIT 1`, id,
	).Scan(&scenario); {
	case err == nil:
		return &BaselineInUseError{Scenario: scenario}
	case !errors.Is(err, sql.ErrNoRows):
		return err
	}
	if _, err = tx.Exec(`DELETE FROM baselines WHERE id = ?`, id); err != nil {
		return err
	}
	beforeText, err := baselineAuditText(before)
	if err != nil {
		return err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  before.ProjectID,
		EventType:  "baseline.delete",
		EntityType: "baseline",
		EntityID:   before.ID,
	}, beforeText, ""); err != nil {
		return err
	}
	return tx.Commit()
}

// saveBaselineTx stores a baseline and returns it with its canonical text.
func saveBaselineTx(tx *sql.Tx, b Baseline) (Baseline, canonicalText, error) {
	if b.ID == "" {
		id, err := recordid.New("baseline")
		if err != nil {
			return Baseline{}, "", fmt.Errorf("generate baseline id: %w", err)
		}
		b.ID = id
	}
	if b.Data == "" {
		b.Data = "{}"
	}
	now := captureTimestamp()

	if _, err := tx.Exec(`
		INSERT INTO baselines (id, project_id, chart_id, name, data, created_at, created_at_unixnano)
		VALUES (?, ?, ?, ?, ?, ?, ?)
	`, b.ID, b.ProjectID, b.ChartID, b.Name, b.Data, now.text, now.unixNano); err != nil {
		return Baseline{}, "", err
	}
	b.CreatedAt = baselineTime(now.text)
	text, err := baselineAuditText(b)
	if err != nil {
		return Baseline{}, "", err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  b.ProjectID,
		EventType:  "baseline.create",
		EntityType: "baseline",
		EntityID:   b.ID,
	}, "", text); err != nil {
		return Baseline{}, "", err
	}
	return b, text, nil
}

func getBaselineTx(tx *sql.Tx, id string) (Baseline, error) {
	return scanBaseline(tx.QueryRow(`
		SELECT id, project_id, chart_id, name, data, created_at
		FROM baselines WHERE id = ?
	`, id))
}

func scanBaseline(row *sql.Row) (Baseline, error) {
	b, err := readBaseline(row)
	if err != nil {
		return Baseline{}, ErrNoBaseline
	}
	return b, nil
}

func readBaseline(row *sql.Row) (Baseline, error) {
	var b Baseline
	var created string
	if err := row.Scan(&b.ID, &b.ProjectID, &b.ChartID, &b.Name, &b.Data, &created); err != nil {
		return Baseline{}, err
	}
	b.CreatedAt = baselineTime(created)
	return b, nil
}

// baselineTime reads a stored creation time. It is zero if that is not a time.
func baselineTime(stored string) time.Time {
	at, _ := time.Parse(time.RFC3339Nano, stored)
	return at
}

// baselineAuditText is the baseline's JSON as canonical text.
func baselineAuditText(b Baseline) (canonicalText, error) {
	return canonicalRecord(map[string]any{
		"id": b.ID, "project_id": b.ProjectID, "chart_id": b.ChartID, "name": b.Name, "data": b.Data, "created_at": b.CreatedAt,
	})
}
