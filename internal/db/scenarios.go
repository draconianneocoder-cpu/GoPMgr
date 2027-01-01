// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"gopmgr/internal/recordid"
)

// Scenario is a project-local what-if branch descriptor. The first
// slice stores metadata and active selection only; later slices attach
// isolated schedule/baseline partitions to this stable ID.
type Scenario struct {
	ID               string `json:"id"`
	ProjectID        string `json:"project_id"`
	Name             string `json:"name"`
	SourceBaselineID string `json:"source_baseline_id"`
	Description      string `json:"description"`
	IsActive         bool   `json:"is_active"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// ScenarioChart is an isolated chart/baseline copy owned by a what-if
// scenario. Data and Config start as a copy of the source chart; later
// slices can mutate them without changing the live chart.
type ScenarioChart struct {
	ID               string `json:"id"`
	ScenarioID       string `json:"scenario_id"`
	ProjectID        string `json:"project_id"`
	SourceChartID    string `json:"source_chart_id"`
	SourceBaselineID string `json:"source_baseline_id"`
	Kind             string `json:"kind"`
	Title            string `json:"title"`
	Data             string `json:"data"`
	Config           string `json:"config"`
	BaselineData     string `json:"baseline_data"`
	CreatedAt        string `json:"created_at"`
	UpdatedAt        string `json:"updated_at"`
}

// ScenarioChartSummary is what a list of scenario charts shows. It leaves out
// the chart and the baseline, which can take many megabytes each.
type ScenarioChartSummary struct {
	ID               string `json:"id"`
	ScenarioID       string `json:"scenario_id"`
	SourceBaselineID string `json:"source_baseline_id"`
	Kind             string `json:"kind"`
	Title            string `json:"title"`
}

// ErrNoScenario is returned when GetScenario can't find the requested ID.
var ErrNoScenario = errors.New("db: scenario not found")

// ErrNoScenarioChart is returned when GetScenarioChart can't find the
// requested ID.
var ErrNoScenarioChart = errors.New("db: scenario chart not found")

// SaveScenario inserts or updates scenario metadata. When s.IsActive is
// true, any other active scenario for the same project is deactivated in
// the same transaction. It does not ask which stored state s was made from;
// saves of an existing scenario from a screen use UpdateScenario.
func (db *Database) SaveScenario(s Scenario) (Scenario, error) {
	return db.saveScenario(s, false)
}

// UpdateScenario saves a stored scenario, made from the state that
// s.UpdatedAt names. ErrRecordChanged means that it has been saved since.
func (db *Database) UpdateScenario(s Scenario) (Scenario, error) {
	return db.saveScenario(s, true)
}

func (db *Database) saveScenario(s Scenario, checked bool) (Scenario, error) {
	if s.ProjectID == "" {
		return Scenario{}, errors.New("scenario: project_id is required")
	}
	if s.Name == "" {
		return Scenario{}, errors.New("scenario: name is required")
	}
	// generated records whether this save creates a record under a new ID;
	// such a create must not update an existing record (BL-2).
	generated := s.ID == ""
	if generated {
		id, err := recordid.New("scn")
		if err != nil {
			return Scenario{}, fmt.Errorf("generate scenario id: %w", err)
		}
		s.ID = id
	}
	active := 0
	if s.IsActive {
		active = 1
	}

	tx, err := db.Conn.Begin()
	if err != nil {
		return Scenario{}, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getScenarioTx(tx, s.ID)
	isCreate := false
	if errors.Is(err, ErrNoScenario) {
		isCreate = true
	} else if err != nil {
		return Scenario{}, err
	}
	if generated && !isCreate {
		return Scenario{}, ErrGeneratedIDCollision
	}
	if checked {
		if isCreate || before.ProjectID != s.ProjectID {
			return Scenario{}, RecordDeleted("scenario", ErrNoScenario)
		}
		sent := s
		sent.CreatedAt, sent.UpdatedAt = before.CreatedAt, before.UpdatedAt
		unchanged, err := CheckRevision("scenario", s.UpdatedAt, before.UpdatedAt, sent, before)
		if err != nil {
			return Scenario{}, err
		}
		if unchanged {
			return before, nil
		}
	}
	now := timestampAfter(before.UpdatedAt)

	var deactivated []Scenario
	if s.IsActive {
		deactivated, err = listActiveScenariosExceptTx(tx, s.ProjectID, s.ID)
		if err != nil {
			return Scenario{}, err
		}
		for _, other := range deactivated {
			at := timestampAfter(other.UpdatedAt)
			if _, err = tx.Exec(
				`UPDATE scenarios SET is_active = 0, updated_at = ?, updated_at_unixnano = ? WHERE id = ?`,
				at.text, at.unixNano, other.ID,
			); err != nil {
				return Scenario{}, err
			}
		}
	}
	_, err = tx.Exec(`
		INSERT INTO scenarios (
			id, project_id, name, source_baseline_id, description,
			is_active, created_at, updated_at, created_at_unixnano, updated_at_unixnano
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			project_id         = excluded.project_id,
			name               = excluded.name,
			source_baseline_id = excluded.source_baseline_id,
			description        = excluded.description,
			is_active          = excluded.is_active,
			updated_at         = excluded.updated_at,
			updated_at_unixnano = excluded.updated_at_unixnano
	`, s.ID, s.ProjectID, s.Name, s.SourceBaselineID, s.Description, active, now.text, now.text, now.unixNano, now.unixNano)
	if err != nil {
		return Scenario{}, err
	}
	after, err := getScenarioTx(tx, s.ID)
	if err != nil {
		return Scenario{}, err
	}
	for _, changed := range deactivated {
		deactivatedAfter, err := getScenarioTx(tx, changed.ID)
		if err != nil {
			return Scenario{}, err
		}
		beforeJSON, err := scenarioAuditJSON(changed)
		if err != nil {
			return Scenario{}, err
		}
		afterJSON, err := scenarioAuditJSON(deactivatedAfter)
		if err != nil {
			return Scenario{}, err
		}
		if _, err = appendAuditEventTx(tx, AuditEventInput{
			ProjectID:  deactivatedAfter.ProjectID,
			EventType:  "scenario.update",
			EntityType: "scenario",
			EntityID:   deactivatedAfter.ID,
			BeforeJSON: beforeJSON,
			AfterJSON:  afterJSON,
		}); err != nil {
			return Scenario{}, err
		}
	}
	beforeJSON := ""
	eventType := "scenario.create"
	if !isCreate {
		beforeJSON, err = scenarioAuditJSON(before)
		if err != nil {
			return Scenario{}, err
		}
		eventType = "scenario.update"
	}
	afterJSON, err := scenarioAuditJSON(after)
	if err != nil {
		return Scenario{}, err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  after.ProjectID,
		EventType:  eventType,
		EntityType: "scenario",
		EntityID:   after.ID,
		BeforeJSON: beforeJSON,
		AfterJSON:  afterJSON,
	}); err != nil {
		return Scenario{}, err
	}
	if err = tx.Commit(); err != nil {
		return Scenario{}, err
	}
	return after, nil
}

// GetScenario fetches one scenario by ID.
func (db *Database) GetScenario(id string) (Scenario, error) {
	row := db.Conn.QueryRow(`
		SELECT id, project_id, name, source_baseline_id, description,
		       is_active, created_at, updated_at
		FROM scenarios
		WHERE id = ?
	`, id)
	return scanScenario(row)
}

// ListScenarios returns project scenarios in active-first, newest-first
// order so the current branch is easy to surface in UI layers.
func (db *Database) ListScenarios(projectID string) ([]Scenario, error) {
	rows, err := db.Conn.Query(`
		SELECT id, project_id, name, source_baseline_id, description,
		       is_active, created_at, updated_at
		FROM scenarios
		WHERE project_id = ?
		ORDER BY is_active DESC, created_at_unixnano DESC, name ASC
	`, projectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Scenario
	for rows.Next() {
		s, err := scanScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteScenario removes scenario metadata. Later scenario-partitioned
// rows should reference scenarios with ON DELETE CASCADE.
func (db *Database) DeleteScenario(id string) error {
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getScenarioTx(tx, id)
	if errors.Is(err, ErrNoScenario) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM scenarios WHERE id = ?`, id); err != nil {
		return err
	}
	beforeJSON, err := scenarioAuditJSON(before)
	if err != nil {
		return err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  before.ProjectID,
		EventType:  "scenario.delete",
		EntityType: "scenario",
		EntityID:   before.ID,
		BeforeJSON: beforeJSON,
	}); err != nil {
		return err
	}
	return tx.Commit()
}

// BranchScenarioChart copies a live chart and optional baseline into an
// isolated scenario partition. If baselineID is empty, the scenario's
// SourceBaselineID is used, unless that baseline belongs to another chart: it
// was not chosen for this copy, which then has no baseline.
func (db *Database) BranchScenarioChart(scenarioID, chartID, baselineID string) (ScenarioChart, error) {
	scenario, err := db.GetScenario(scenarioID)
	if err != nil {
		return ScenarioChart{}, err
	}
	chart, err := db.GetChart(chartID)
	if err != nil {
		return ScenarioChart{}, err
	}
	if chart.ProjectID != scenario.ProjectID {
		return ScenarioChart{}, errors.New("scenario chart: source chart is outside scenario project")
	}
	inherited := baselineID == ""
	if inherited {
		baselineID = scenario.SourceBaselineID
	}
	baselineData := "{}"
	if baselineID != "" {
		baseline, err := db.GetBaseline(baselineID)
		if inherited && errors.Is(err, ErrNoBaseline) {
			return ScenarioChart{}, fmt.Errorf("scenario chart: %w; choose another source baseline, or none, for the scenario first", err)
		}
		if err != nil {
			return ScenarioChart{}, err
		}
		if baseline.ProjectID != scenario.ProjectID {
			return ScenarioChart{}, errors.New("scenario chart: source baseline is outside scenario project")
		}
		switch {
		case baseline.ChartID == chart.ID:
			baselineData = baseline.Data
		case inherited:
			baselineID = ""
		default:
			return ScenarioChart{}, errors.New("scenario chart: source baseline does not match chart")
		}
	}
	id, err := recordid.New("schart")
	if err != nil {
		return ScenarioChart{}, fmt.Errorf("generate scenario chart id: %w", err)
	}
	now := captureTimestamp()
	tx, err := db.Conn.Begin()
	if err != nil {
		return ScenarioChart{}, err
	}
	defer func() { _ = tx.Rollback() }()

	_, err = tx.Exec(`
		INSERT INTO scenario_charts (
			id, scenario_id, project_id, source_chart_id, source_baseline_id,
			kind, title, data, config, baseline_data, created_at, updated_at,
			created_at_unixnano, updated_at_unixnano
		)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	`, id, scenario.ID, scenario.ProjectID, chart.ID, baselineID,
		chart.Kind, chart.Title, chart.Data, chart.Config, baselineData, now.text, now.text, now.unixNano, now.unixNano)
	if err != nil {
		return ScenarioChart{}, err
	}
	branched := ScenarioChart{
		ID: id, ScenarioID: scenario.ID, ProjectID: scenario.ProjectID, SourceChartID: chart.ID, SourceBaselineID: baselineID,
		Kind: chart.Kind, Title: chart.Title, Data: chart.Data, Config: chart.Config, BaselineData: baselineData,
		CreatedAt: now.text, UpdatedAt: now.text,
	}
	afterText, err := scenarioChartAuditText(branched)
	if err != nil {
		return ScenarioChart{}, err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  branched.ProjectID,
		EventType:  "scenario_chart.create",
		EntityType: "scenario_chart",
		EntityID:   branched.ID,
	}, "", afterText); err != nil {
		return ScenarioChart{}, err
	}
	if err = tx.Commit(); err != nil {
		return ScenarioChart{}, err
	}
	return branched, nil
}

// GetScenarioChart fetches one isolated scenario chart by ID.
func (db *Database) GetScenarioChart(id string) (ScenarioChart, error) {
	row := db.Conn.QueryRow(`
		SELECT id, scenario_id, project_id, source_chart_id, source_baseline_id,
		       kind, title, data, config, baseline_data, created_at, updated_at
		FROM scenario_charts
		WHERE id = ?
	`, id)
	return scanScenarioChart(row)
}

// ListScenarioCharts returns summaries of a scenario's charts, the last
// updated first.
func (db *Database) ListScenarioCharts(scenarioID string) ([]ScenarioChartSummary, error) {
	rows, err := db.Conn.Query(`
		SELECT id, scenario_id, source_baseline_id, kind, title
		FROM scenario_charts
		WHERE scenario_id = ?
		ORDER BY updated_at_unixnano DESC, title ASC
	`, scenarioID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []ScenarioChartSummary
	for rows.Next() {
		var c ScenarioChartSummary
		if err := rows.Scan(&c.ID, &c.ScenarioID, &c.SourceBaselineID, &c.Kind, &c.Title); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// SaveScenarioChart updates the editable fields of an isolated scenario
// chart copy, made from the state that c.UpdatedAt names.
// Project/source/baseline/kind fields remain immutable. A save that
// changes nothing is not recorded. ErrRecordChanged means that the copy has
// been saved since.
func (db *Database) SaveScenarioChart(c ScenarioChart) (ScenarioChart, error) {
	if c.ID == "" {
		return ScenarioChart{}, errors.New("scenario chart: id is required")
	}
	tx, err := db.Conn.Begin()
	if err != nil {
		return ScenarioChart{}, err
	}
	defer func() { _ = tx.Rollback() }()

	existing, err := getScenarioChartTx(tx, c.ID)
	if errors.Is(err, ErrNoScenarioChart) {
		return ScenarioChart{}, RecordDeleted("scenario chart", ErrNoScenarioChart)
	}
	if err != nil {
		return ScenarioChart{}, err
	}
	title := strings.TrimSpace(c.Title)
	if title == "" {
		title = existing.Title
	}
	data := strings.TrimSpace(c.Data)
	if data == "" {
		data = "{}"
	}
	config := strings.TrimSpace(c.Config)
	if config == "" {
		config = "{}"
	}
	if title == existing.Title && data == existing.Data && config == existing.Config {
		return existing, nil
	}
	if !sameTime(c.UpdatedAt, existing.UpdatedAt) {
		return ScenarioChart{}, RecordChanged("scenario chart")
	}
	now := timestampAfter(existing.UpdatedAt)
	if _, err = tx.Exec(`
		UPDATE scenario_charts
		SET title = ?, data = ?, config = ?, updated_at = ?, updated_at_unixnano = ?
		WHERE id = ?
	`, title, data, config, now.text, now.unixNano, c.ID); err != nil {
		return ScenarioChart{}, err
	}
	saved := existing
	saved.Title, saved.Data, saved.Config, saved.UpdatedAt = title, data, config, now.text
	beforeText, err := scenarioChartAuditText(existing)
	if err != nil {
		return ScenarioChart{}, err
	}
	afterText, err := scenarioChartAuditText(saved)
	if err != nil {
		return ScenarioChart{}, err
	}
	if _, err = appendRecordEventTx(tx, AuditEventInput{
		ProjectID:  saved.ProjectID,
		EventType:  "scenario_chart.update",
		EntityType: "scenario_chart",
		EntityID:   saved.ID,
	}, beforeText, afterText); err != nil {
		return ScenarioChart{}, err
	}
	if err = tx.Commit(); err != nil {
		return ScenarioChart{}, err
	}
	return saved, nil
}

// ErrScenarioChartChanged is returned when a scenario chart was saved between
// the read that a promotion was made from and the promotion itself.
var ErrScenarioChartChanged = errors.New("scenario promotion: the copy was changed while it was being promoted; promote it again")

// PromoteScenarioChartToBaseline stores the schedule of a scenario chart as a
// named immutable baseline of its source chart. read is the scenario chart
// that schedule was computed from.
func (db *Database) PromoteScenarioChartToBaseline(read ScenarioChart, name, schedule string) (Baseline, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return Baseline{}, errors.New("scenario promotion: baseline name is required")
	}

	tx, err := db.Conn.Begin()
	if err != nil {
		return Baseline{}, err
	}
	defer func() { _ = tx.Rollback() }()

	scenarioChart, err := getScenarioChartTx(tx, read.ID)
	if err != nil {
		return Baseline{}, err
	}
	if scenarioChart.Data != read.Data {
		return Baseline{}, ErrScenarioChartChanged
	}
	sourceChart, err := getChartTx(tx, scenarioChart.SourceChartID)
	if err != nil {
		return Baseline{}, err
	}
	if sourceChart.ProjectID != scenarioChart.ProjectID {
		return Baseline{}, errors.New("scenario promotion: source chart is outside scenario project")
	}
	baseline, baselineText, err := saveBaselineTx(tx, Baseline{
		ProjectID: scenarioChart.ProjectID,
		ChartID:   scenarioChart.SourceChartID,
		Name:      name,
		Data:      schedule,
	})
	if err != nil {
		return Baseline{}, err
	}
	if _, err = appendApprovalCheckpointTx(tx, baseline.ProjectID, "baseline", baseline.ID, "scenario_promoted_to_baseline", baselineText); err != nil {
		return Baseline{}, err
	}
	if err = tx.Commit(); err != nil {
		return Baseline{}, err
	}
	return baseline, nil
}

func scanScenario(row interface {
	Scan(...interface{}) error
}) (Scenario, error) {
	var (
		s      Scenario
		active int
	)
	err := row.Scan(
		&s.ID, &s.ProjectID, &s.Name, &s.SourceBaselineID, &s.Description,
		&active, &s.CreatedAt, &s.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Scenario{}, ErrNoScenario
	}
	if err != nil {
		return Scenario{}, err
	}
	s.IsActive = active != 0
	return s, nil
}

func getScenarioTx(tx *sql.Tx, id string) (Scenario, error) {
	return scanScenario(tx.QueryRow(`
		SELECT id, project_id, name, source_baseline_id, description,
		       is_active, created_at, updated_at
		FROM scenarios
		WHERE id = ?
	`, id))
}

func listActiveScenariosExceptTx(tx *sql.Tx, projectID, exceptID string) ([]Scenario, error) {
	rows, err := tx.Query(`
		SELECT id, project_id, name, source_baseline_id, description,
		       is_active, created_at, updated_at
		FROM scenarios
		WHERE project_id = ? AND id <> ? AND is_active <> 0
		ORDER BY created_at_unixnano ASC
	`, projectID, exceptID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Scenario
	for rows.Next() {
		s, err := scanScenario(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

func scenarioAuditJSON(s Scenario) (string, error) {
	data, err := json.Marshal(s)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func scanScenarioChart(row interface {
	Scan(...interface{}) error
}) (ScenarioChart, error) {
	var c ScenarioChart
	err := row.Scan(
		&c.ID, &c.ScenarioID, &c.ProjectID, &c.SourceChartID, &c.SourceBaselineID,
		&c.Kind, &c.Title, &c.Data, &c.Config, &c.BaselineData, &c.CreatedAt, &c.UpdatedAt,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return ScenarioChart{}, ErrNoScenarioChart
	}
	if err != nil {
		return ScenarioChart{}, err
	}
	return c, nil
}

func getScenarioChartTx(tx *sql.Tx, id string) (ScenarioChart, error) {
	return scanScenarioChart(tx.QueryRow(`
		SELECT id, scenario_id, project_id, source_chart_id, source_baseline_id,
		       kind, title, data, config, baseline_data, created_at, updated_at
		FROM scenario_charts
		WHERE id = ?
	`, id))
}

// scenarioChartAuditText is the scenario chart's JSON as canonical text.
func scenarioChartAuditText(c ScenarioChart) (canonicalText, error) {
	return canonicalRecord(map[string]any{
		"id": c.ID, "scenario_id": c.ScenarioID, "project_id": c.ProjectID, "source_chart_id": c.SourceChartID,
		"source_baseline_id": c.SourceBaselineID, "kind": c.Kind, "title": c.Title, "data": c.Data, "config": c.Config,
		"baseline_data": c.BaselineData, "created_at": c.CreatedAt, "updated_at": c.UpdatedAt,
	})
}
