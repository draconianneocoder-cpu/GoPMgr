// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"errors"
	"fmt"

	"gopmgr/internal/money"
	"gopmgr/internal/recordid"
)

// StakeholderCategory enumerates the role a stakeholder plays in the
// project. Used by the GUI to filter (e.g. "show only vendors when
// composing a procurement plan") and by the budget rollup (vendors
// and contractors contribute to committed cost; team members do too
// but via their hourly rate × work-item points).
type StakeholderCategory string

const (
	StakeholderTeam     StakeholderCategory = "team"     // internal staff
	StakeholderVendor   StakeholderCategory = "vendor"   // supplier / subcontractor
	StakeholderSponsor  StakeholderCategory = "sponsor"  // budget owner
	StakeholderExternal StakeholderCategory = "external" // any other interested party
)

// Stakeholder is one entry in the project-level address book.
// Promoted from per-document strings (Charter, Stakeholder Analysis)
// to a shared project resource in V2.x so RACI rows, document fields,
// and the budget rollup can all reference the same record.
type Stakeholder struct {
	ID                      string              `json:"id"`
	ProjectID               string              `json:"project_id"`
	Name                    string              `json:"name"`
	Role                    string              `json:"role"`
	Organisation            string              `json:"organisation"`
	Email                   string              `json:"email"`
	Phone                   string              `json:"phone"`
	Category                StakeholderCategory `json:"category"`
	HourlyRate              float64             `json:"hourly_rate"`
	HourlyRateMinorUnits    int64               `json:"hourly_rate_minor_units,omitempty"`
	ContractValue           float64             `json:"contract_value"`
	ContractValueMinorUnits int64               `json:"contract_value_minor_units,omitempty"`
	// Availability is the stakeholder's resource capacity in units
	// (1.0 = full-time, 0.5 = half-time). It feeds the scheduling
	// kernel's overallocation detection and resource levelling as the
	// capacity for assignments naming this stakeholder.
	Availability float64 `json:"availability"`
	Notes        string  `json:"notes"`
	// RFC3339Nano strings (server-managed); see the note on db.Chart for why
	// these are strings rather than time.Time (Wails empty-string round-trip).
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ErrNoStakeholder is returned by GetStakeholder for unknown IDs.
var ErrNoStakeholder = errors.New("db: stakeholder not found")

// SaveStakeholder inserts or updates a stakeholder. Empty Category
// defaults to "team"; empty ID gets a fresh one.
// The write and project-scoped readback are atomic; success follows commit.
// It does not ask which stored state s was made from; saves of an existing
// stakeholder from a screen use UpdateStakeholder.
func (db *Database) SaveStakeholder(s Stakeholder) (Stakeholder, error) {
	return db.saveStakeholder(s, false)
}

// UpdateStakeholder saves a stored stakeholder, made from the state that
// s.UpdatedAt names. ErrRecordChanged means that it has been saved since.
func (db *Database) UpdateStakeholder(s Stakeholder) (Stakeholder, error) {
	return db.saveStakeholder(s, true)
}

const stakeholderByIDQuery = `
		SELECT id, project_id, name, role, organisation, email, phone,
		       category, hourly_rate, hourly_rate_minor_units,
		       contract_value, contract_value_minor_units,
		       availability, notes, created_at, updated_at
		FROM stakeholders WHERE id = ?`

func (db *Database) saveStakeholder(s Stakeholder, checked bool) (Stakeholder, error) {
	// generated records whether this save creates a record under a new ID;
	// such a create must not update an existing record (BL-2).
	generated := s.ID == ""
	if generated {
		id, err := recordid.New("stk")
		if err != nil {
			return Stakeholder{}, fmt.Errorf("generate stakeholder id: %w", err)
		}
		s.ID = id
	}
	if s.Category == "" {
		s.Category = StakeholderTeam
	}
	if s.Availability <= 0 {
		s.Availability = 1
	}
	if s.HourlyRateMinorUnits == 0 && s.HourlyRate != 0 {
		s.HourlyRateMinorUnits = money.FromMajorFloat(s.HourlyRate).MinorUnits
	}
	if s.ContractValueMinorUnits == 0 && s.ContractValue != 0 {
		s.ContractValueMinorUnits = money.FromMajorFloat(s.ContractValue).MinorUnits
	}
	s.HourlyRate = money.Amount{MinorUnits: s.HourlyRateMinorUnits}.MajorFloat()
	s.ContractValue = money.Amount{MinorUnits: s.ContractValueMinorUnits}.MajorFloat()

	tx, err := db.Conn.Begin()
	if err != nil {
		return Stakeholder{}, fmt.Errorf("begin stakeholder save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if generated {
		if err := refuseTakenIDTx(tx, `SELECT COUNT(*) FROM stakeholders WHERE id = ?`, s.ID); err != nil {
			return Stakeholder{}, err
		}
	}
	before, err := scanStakeholder(tx.QueryRow(stakeholderByIDQuery, s.ID))
	if err != nil && !errors.Is(err, ErrNoStakeholder) {
		return Stakeholder{}, fmt.Errorf("read stored stakeholder: %w", err)
	}
	if checked {
		if err != nil || before.ProjectID != s.ProjectID {
			return Stakeholder{}, RecordDeleted("stakeholder", ErrNoStakeholder)
		}
		sent := s
		sent.CreatedAt, sent.UpdatedAt = before.CreatedAt, before.UpdatedAt
		unchanged, err := CheckRevision("stakeholder", s.UpdatedAt, before.UpdatedAt, sent, before)
		if err != nil {
			return Stakeholder{}, err
		}
		if unchanged {
			return before, nil
		}
	}
	now := timestampAfter(before.UpdatedAt)
	_, err = tx.Exec(`
		INSERT INTO stakeholders (id, project_id, name, role, organisation,
			email, phone, category, hourly_rate, hourly_rate_minor_units,
			contract_value, contract_value_minor_units, availability,
			notes, created_at, updated_at, created_at_unixnano, updated_at_unixnano)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name           = excluded.name,
			role           = excluded.role,
			organisation   = excluded.organisation,
			email          = excluded.email,
			phone          = excluded.phone,
			category       = excluded.category,
			hourly_rate    = excluded.hourly_rate,
			hourly_rate_minor_units = excluded.hourly_rate_minor_units,
			contract_value = excluded.contract_value,
			contract_value_minor_units = excluded.contract_value_minor_units,
			availability   = excluded.availability,
			notes          = excluded.notes,
			updated_at     = excluded.updated_at,
			updated_at_unixnano = excluded.updated_at_unixnano
	`,
		s.ID, s.ProjectID, s.Name, s.Role, s.Organisation,
		s.Email, s.Phone, string(s.Category), s.HourlyRate, s.HourlyRateMinorUnits,
		s.ContractValue, s.ContractValueMinorUnits,
		s.Availability, s.Notes,
		now.text, now.text, now.unixNano, now.unixNano,
	)
	if err != nil {
		return Stakeholder{}, fmt.Errorf("write stakeholder: %w", err)
	}
	saved, err := scanStakeholder(tx.QueryRow(stakeholderByIDQuery+` AND project_id = ?`, s.ID, s.ProjectID))
	if err != nil {
		return Stakeholder{}, fmt.Errorf("read saved stakeholder: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Stakeholder{}, fmt.Errorf("commit stakeholder save: %w", err)
	}
	return saved, nil
}

// GetStakeholder fetches one stakeholder by ID.
func (db *Database) GetStakeholder(id string) (Stakeholder, error) {
	return scanStakeholder(db.Conn.QueryRow(stakeholderByIDQuery, id))
}

// ListStakeholders returns every stakeholder for the project. Pass
// a non-empty category to filter.
func (db *Database) ListStakeholders(projectID, category string) ([]Stakeholder, error) {
	present, err := db.columnSet("stakeholders")
	if err != nil || len(present) == 0 {
		return nil, err
	}
	columns := legacyReadColumns(present,
		"id,project_id,name,role,organisation,email,phone,category,hourly_rate,hourly_rate_minor_units,contract_value,contract_value_minor_units,availability,notes,created_at,updated_at",
		map[string]string{"hourly_rate_minor_units": "0", "contract_value_minor_units": "0", "availability": "1"})
	query := "SELECT " + columns + " FROM stakeholders WHERE project_id = ?"
	args := []any{projectID}
	if category != "" {
		query += " AND category = ?"
		args = append(args, category)
	}
	query += " ORDER BY name ASC"
	rows, err := db.Conn.Query(query, args...) // #nosec G201 -- fixed columns and migration defaults only; values are bound.
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Stakeholder
	for rows.Next() {
		s, err := scanStakeholder(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// DeleteStakeholder removes one stakeholder. References in other
// documents (string-typed) remain intact; the GUI shows them as
// "(deleted stakeholder)".
func (db *Database) DeleteStakeholder(id string) error {
	_, err := db.Conn.Exec(`DELETE FROM stakeholders WHERE id = ?`, id)
	return err
}

func scanStakeholder(row interface {
	Scan(...interface{}) error
}) (Stakeholder, error) {
	var (
		s                Stakeholder
		category         string
		created, updated string
	)
	err := row.Scan(
		&s.ID, &s.ProjectID, &s.Name, &s.Role, &s.Organisation,
		&s.Email, &s.Phone, &category, &s.HourlyRate, &s.HourlyRateMinorUnits,
		&s.ContractValue, &s.ContractValueMinorUnits, &s.Availability, &s.Notes,
		&created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Stakeholder{}, ErrNoStakeholder
	}
	if err != nil {
		return Stakeholder{}, err
	}
	s.Category = StakeholderCategory(category)
	s.CreatedAt = created
	s.UpdatedAt = updated
	if s.HourlyRateMinorUnits == 0 && s.HourlyRate != 0 {
		s.HourlyRateMinorUnits = money.FromMajorFloat(s.HourlyRate).MinorUnits
	} else {
		s.HourlyRate = money.Amount{MinorUnits: s.HourlyRateMinorUnits}.MajorFloat()
	}
	if s.ContractValueMinorUnits == 0 && s.ContractValue != 0 {
		s.ContractValueMinorUnits = money.FromMajorFloat(s.ContractValue).MinorUnits
	} else {
		s.ContractValue = money.Amount{MinorUnits: s.ContractValueMinorUnits}.MajorFloat()
	}
	return s, nil
}
