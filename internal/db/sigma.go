// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"time"

	"gopmgr/internal/recordid"
	"gopmgr/internal/sigma/domain"
)

func decodeSigmaJSON(label string, data []byte, dst any) error {
	if err := json.Unmarshal(data, dst); err != nil {
		return fmt.Errorf("sigma %s decode: %w", label, err)
	}
	return nil
}

// saveSigmaSection stores next as one section of a Six Sigma project and
// returns it as stored. base is the section as it was opened; when the stored
// one differs from it, another save came first, nothing is written and the
// error is ErrRecordChanged. read and write run in one transaction. key
// leaves out what does not belong to a section's content.
func saveSigmaSection[T any](d *Database, what string, next, base T,
	read func(rowStore) (T, error), write func(rowStore, T) error, key func(T) T,
) (T, error) {
	var none T
	tx, err := d.Conn.Begin()
	if err != nil {
		return none, fmt.Errorf("begin sigma %s save: %w", what, err)
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := read(tx)
	if err != nil {
		return none, err
	}
	current, err := SameContent(key(base), key(stored))
	if err != nil {
		return none, err
	}
	if !current {
		same, err := SameContent(key(next), key(stored))
		if err != nil {
			return none, err
		}
		if same {
			return stored, nil
		}
		return none, RecordChanged(what)
	}
	if err := write(tx, next); err != nil {
		return none, err
	}
	saved, err := read(tx)
	if err != nil {
		return none, err
	}
	if err := tx.Commit(); err != nil {
		return none, fmt.Errorf("commit sigma %s save: %w", what, err)
	}
	return saved, nil
}

// SigmaCreateProject inserts a Sigma project, generating p.ID if empty
// (mirroring SaveChart/UpsertProject), and returns the row as stored.
func (d *Database) SigmaCreateProject(p domain.Project) (domain.Project, error) {
	if p.ID == "" {
		id, err := recordid.New("sigma")
		if err != nil {
			return domain.Project{}, fmt.Errorf("generate sigma project id: %w", err)
		}
		p.ID = id
	}
	_, err := d.Conn.Exec(
		`INSERT INTO sigma_projects (id, project_id, title, description, belt_level, phase, status, sponsor, process_owner, belt_lead)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.GopmgrProjectID, p.Title, p.Description, p.BeltLevel, p.Phase, p.Status, p.Sponsor, p.ProcessOwner, p.BeltLead,
	)
	if err != nil {
		return domain.Project{}, err
	}
	return p, nil
}

func (d *Database) SigmaGetProject(id string) (*domain.Project, error) {
	row := d.Conn.QueryRow(
		`SELECT id, project_id, title, description, belt_level, phase, status, sponsor, process_owner, belt_lead, created_at, updated_at
		 FROM sigma_projects WHERE id = ?`,
		id,
	)
	var p domain.Project
	var created, updated string
	err := row.Scan(&p.ID, &p.GopmgrProjectID, &p.Title, &p.Description, &p.BeltLevel, &p.Phase, &p.Status, &p.Sponsor, &p.ProcessOwner, &p.BeltLead, &created, &updated)
	if err != nil {
		return nil, err
	}
	p.CreatedAt, _ = time.Parse(time.RFC3339, created)
	p.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return &p, nil
}

func (d *Database) SigmaListProjects(gopmgrProjectID string) ([]domain.Project, error) {
	rows, err := d.Conn.Query(
		`SELECT id, project_id, title, description, belt_level, phase, status, sponsor, process_owner, belt_lead, created_at, updated_at
		 FROM sigma_projects WHERE project_id = ? ORDER BY updated_at DESC`, // timestamp-order-guard-exempt: updated_at is DB-managed via strftime('%f'), which SQLite guarantees zero-pads to a fixed 3-digit fraction -- structurally immune to the trimmed-width hazard by construction, unlike Go's time.Format(time.RFC3339Nano). See timestampRetrofitTargets' doc comment in timestamps.go.
		gopmgrProjectID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []domain.Project
	for rows.Next() {
		var p domain.Project
		var created, updated string
		if err := rows.Scan(&p.ID, &p.GopmgrProjectID, &p.Title, &p.Description, &p.BeltLevel, &p.Phase, &p.Status, &p.Sponsor, &p.ProcessOwner, &p.BeltLead, &created, &updated); err != nil {
			return nil, err
		}
		p.CreatedAt, _ = time.Parse(time.RFC3339, created)
		p.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
		out = append(out, p)
	}
	// A mid-iteration error ends the loop silently; without this check a
	// truncated project list would be returned as if complete.
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

// SigmaSaveCharter stores a charter opened as base.
func (d *Database) SigmaSaveCharter(c, base domain.Charter) (domain.Charter, error) {
	return saveSigmaSection(d, "charter", c, base,
		func(q rowStore) (domain.Charter, error) { return readCharter(q, c.ProjectID) },
		writeCharter,
		func(c domain.Charter) domain.Charter {
			c.ID, c.ProjectID, c.UpdatedAt = "", "", time.Time{}
			return c
		})
}

func writeCharter(q rowStore, c domain.Charter) error {
	scopeIn, err := json.Marshal(c.ScopeIn)
	if err != nil {
		return fmt.Errorf("sigma charter scope_in encode: %w", err)
	}
	scopeOut, err := json.Marshal(c.ScopeOut)
	if err != nil {
		return fmt.Errorf("sigma charter scope_out encode: %w", err)
	}
	ctqs, err := json.Marshal(c.CTQs)
	if err != nil {
		return fmt.Errorf("sigma charter ctqs encode: %w", err)
	}

	_, err = q.Exec(
		`INSERT INTO sigma_charters (id, project_id, problem_statement, business_case, goal_statement, scope_in, scope_out, ctqs, sponsor)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			problem_statement = excluded.problem_statement,
			business_case = excluded.business_case,
			goal_statement = excluded.goal_statement,
			scope_in = excluded.scope_in,
			scope_out = excluded.scope_out,
			ctqs = excluded.ctqs,
			sponsor = excluded.sponsor,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		c.ID, c.ProjectID, c.ProblemStatement, c.BusinessCase, c.GoalStatement, scopeIn, scopeOut, ctqs, c.Sponsor,
	)
	return err
}

func (d *Database) SigmaGetCharter(projectID string) (*domain.Charter, error) {
	c, err := readCharter(d.Conn, projectID)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

func readCharter(q rowStore, projectID string) (domain.Charter, error) {
	row := q.QueryRow(
		`SELECT id, project_id, problem_statement, business_case, goal_statement, scope_in, scope_out, ctqs, sponsor, updated_at
		 FROM sigma_charters WHERE project_id = ?`,
		projectID,
	)
	var c domain.Charter
	var scopeIn, scopeOut, ctqs []byte
	var updated string
	err := row.Scan(&c.ID, &c.ProjectID, &c.ProblemStatement, &c.BusinessCase, &c.GoalStatement, &scopeIn, &scopeOut, &ctqs, &c.Sponsor, &updated)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.Charter{ProjectID: projectID}, nil
		}
		return domain.Charter{}, err
	}
	if err := decodeSigmaJSON("charter scope_in", scopeIn, &c.ScopeIn); err != nil {
		return domain.Charter{}, err
	}
	if err := decodeSigmaJSON("charter scope_out", scopeOut, &c.ScopeOut); err != nil {
		return domain.Charter{}, err
	}
	if err := decodeSigmaJSON("charter ctqs", ctqs, &c.CTQs); err != nil {
		return domain.Charter{}, err
	}
	c.UpdatedAt, _ = time.Parse(time.RFC3339, updated)
	return c, nil
}

// SigmaAdvancePhase moves a project from one phase to another. It is refused
// as ErrRecordChanged when the project is no longer in from, so that a screen
// still showing an earlier phase cannot move the project back.
func (d *Database) SigmaAdvancePhase(projectID string, from, to domain.Phase) error {
	res, err := d.Conn.Exec(
		`UPDATE sigma_projects SET phase = ?, updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ? AND phase = ?`,
		to, projectID, from,
	)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 0 {
		return err
	}
	return RecordChanged("project's phase")
}

// SigmaSaveFishbone stores a fishbone diagram opened as base.
func (d *Database) SigmaSaveFishbone(projectID string, fb, base domain.FishboneData) (domain.FishboneData, error) {
	return saveSigmaSection(d, "fishbone diagram", fb, base,
		func(q rowStore) (domain.FishboneData, error) { return readFishbone(q, projectID) },
		func(q rowStore, fb domain.FishboneData) error { return writeFishbone(q, projectID, fb) },
		func(fb domain.FishboneData) domain.FishboneData { return fb })
}

func writeFishbone(q rowStore, projectID string, fb domain.FishboneData) error {
	dataJSON, err := json.Marshal(fb)
	if err != nil {
		return fmt.Errorf("sigma fishbone encode: %w", err)
	}
	_, err = q.Exec(
		`INSERT INTO sigma_fishbones (id, project_id, problem_statement, data_json)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			problem_statement = excluded.problem_statement,
			data_json = excluded.data_json,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		"fishbone-"+projectID, projectID, fb.ProblemStatement, dataJSON,
	)
	return err
}

func (d *Database) SigmaGetFishbone(projectID string) (*domain.FishboneData, error) {
	fb, err := readFishbone(d.Conn, projectID)
	if err != nil {
		return nil, err
	}
	return &fb, nil
}

func readFishbone(q rowStore, projectID string) (domain.FishboneData, error) {
	row := q.QueryRow(
		`SELECT problem_statement, data_json FROM sigma_fishbones WHERE project_id = ?`,
		projectID,
	)
	var fb domain.FishboneData
	var dataJSON []byte
	var ps string
	err := row.Scan(&ps, &dataJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.FishboneData{
				Branches: []domain.FishboneBranch{
					{Category: "Man"}, {Category: "Machine"}, {Category: "Method"},
					{Category: "Material"}, {Category: "Measurement"}, {Category: "Environment"},
				},
			}, nil
		}
		return domain.FishboneData{}, err
	}
	if err := json.Unmarshal(dataJSON, &fb); err != nil {
		var branches []domain.FishboneBranch
		if legacyErr := json.Unmarshal(dataJSON, &branches); legacyErr != nil {
			return domain.FishboneData{}, fmt.Errorf("sigma fishbone decode: %w", err)
		}
		fb.Branches = branches
	}
	if fb.ProblemStatement == "" {
		fb.ProblemStatement = ps
	}
	return fb, nil
}

// SigmaSaveSolutions stores the solution list opened as base. Every row gets an ID.
func (d *Database) SigmaSaveSolutions(projectID string, solutions, base []domain.Solution) ([]domain.Solution, error) {
	assignRowIDs("sol", projectID, len(solutions), func(i int) *string { return &solutions[i].ID })
	return saveSigmaSection(d, "solution list", solutions, base,
		func(q rowStore) ([]domain.Solution, error) { return readSolutions(q, projectID) },
		func(q rowStore, solutions []domain.Solution) error { return writeSolutions(q, projectID, solutions) },
		func(solutions []domain.Solution) []domain.Solution { return solutions })
}

func writeSolutions(q rowStore, projectID string, solutions []domain.Solution) error {
	dataJSON, err := json.Marshal(solutions)
	if err != nil {
		return fmt.Errorf("sigma solutions encode: %w", err)
	}
	_, err = q.Exec(
		`INSERT INTO sigma_solutions (id, project_id, data_json)
		 VALUES (?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			data_json = excluded.data_json,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		"solutions-"+projectID, projectID, dataJSON,
	)
	return err
}

func (d *Database) SigmaGetSolutions(projectID string) ([]domain.Solution, error) {
	return readSolutions(d.Conn, projectID)
}

func readSolutions(q rowStore, projectID string) ([]domain.Solution, error) {
	row := q.QueryRow(
		`SELECT data_json FROM sigma_solutions WHERE project_id = ?`,
		projectID,
	)
	var dataJSON []byte
	err := row.Scan(&dataJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return []domain.Solution{}, nil
		}
		return nil, err
	}
	var solutions []domain.Solution
	if err := decodeSigmaJSON("solutions", dataJSON, &solutions); err != nil {
		return nil, err
	}
	assignRowIDs("sol", projectID, len(solutions), func(i int) *string { return &solutions[i].ID })
	return solutions, nil
}

// SigmaSaveControlPlan stores the control plan opened as base. Every row gets an ID.
func (d *Database) SigmaSaveControlPlan(projectID string, items, base []domain.ControlPlanItem) ([]domain.ControlPlanItem, error) {
	assignRowIDs("cp", projectID, len(items), func(i int) *string { return &items[i].ID })
	return saveSigmaSection(d, "control plan", items, base,
		func(q rowStore) ([]domain.ControlPlanItem, error) { return readControlPlan(q, projectID) },
		func(q rowStore, items []domain.ControlPlanItem) error { return writeControlPlan(q, projectID, items) },
		func(items []domain.ControlPlanItem) []domain.ControlPlanItem { return items })
}

func writeControlPlan(q rowStore, projectID string, items []domain.ControlPlanItem) error {
	dataJSON, err := json.Marshal(items)
	if err != nil {
		return fmt.Errorf("sigma control plan encode: %w", err)
	}
	_, err = q.Exec(
		`INSERT INTO sigma_control_plans (id, project_id, data_json)
		 VALUES (?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			data_json = excluded.data_json,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		"controlplan-"+projectID, projectID, dataJSON,
	)
	return err
}

func (d *Database) SigmaGetControlPlan(projectID string) ([]domain.ControlPlanItem, error) {
	return readControlPlan(d.Conn, projectID)
}

func readControlPlan(q rowStore, projectID string) ([]domain.ControlPlanItem, error) {
	row := q.QueryRow(
		`SELECT data_json FROM sigma_control_plans WHERE project_id = ?`,
		projectID,
	)
	var dataJSON []byte
	err := row.Scan(&dataJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return []domain.ControlPlanItem{}, nil
		}
		return nil, err
	}
	var items []domain.ControlPlanItem
	if err := decodeSigmaJSON("control plan", dataJSON, &items); err != nil {
		return nil, err
	}
	assignRowIDs("cp", projectID, len(items), func(i int) *string { return &items[i].ID })
	return items, nil
}

// SigmaSaveSIPOC stores the SIPOC data opened as base. Every row gets an ID.
func (d *Database) SigmaSaveSIPOC(projectID string, data, base domain.SIPOCData) (domain.SIPOCData, error) {
	assignRowIDs("sipoc", projectID, len(data.Elements), func(i int) *string { return &data.Elements[i].ID })
	return saveSigmaSection(d, "SIPOC", data, base,
		func(q rowStore) (domain.SIPOCData, error) { return readSIPOC(q, projectID) },
		func(q rowStore, data domain.SIPOCData) error { return writeSIPOC(q, projectID, data) },
		func(data domain.SIPOCData) domain.SIPOCData {
			data.ProjectID = ""
			return data
		})
}

func writeSIPOC(q rowStore, projectID string, data domain.SIPOCData) error {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sigma sipoc encode: %w", err)
	}
	_, err = q.Exec(
		`INSERT INTO sigma_sipocs (id, project_id, data_json)
		 VALUES (?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			data_json = excluded.data_json,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		"sipoc-"+projectID, projectID, dataJSON,
	)
	return err
}

func (d *Database) SigmaGetSIPOC(projectID string) (*domain.SIPOCData, error) {
	data, err := readSIPOC(d.Conn, projectID)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func readSIPOC(q rowStore, projectID string) (domain.SIPOCData, error) {
	row := q.QueryRow(
		`SELECT data_json FROM sigma_sipocs WHERE project_id = ?`,
		projectID,
	)
	var dataJSON []byte
	err := row.Scan(&dataJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.SIPOCData{ProjectID: projectID}, nil
		}
		return domain.SIPOCData{}, err
	}
	var data domain.SIPOCData
	if err := decodeSigmaJSON("sipoc", dataJSON, &data); err != nil {
		return domain.SIPOCData{}, err
	}
	data.ProjectID = projectID
	assignRowIDs("sipoc", projectID, len(data.Elements), func(i int) *string { return &data.Elements[i].ID })
	return data, nil
}

// SigmaSaveVoC stores the VoC data opened as base. Every row gets an ID.
func (d *Database) SigmaSaveVoC(projectID string, data, base domain.VoCData) (domain.VoCData, error) {
	assignRowIDs("voc", projectID, len(data.Entries), func(i int) *string { return &data.Entries[i].ID })
	return saveSigmaSection(d, "voice of the customer", data, base,
		func(q rowStore) (domain.VoCData, error) { return readVoC(q, projectID) },
		func(q rowStore, data domain.VoCData) error { return writeVoC(q, projectID, data) },
		func(data domain.VoCData) domain.VoCData {
			data.ProjectID = ""
			return data
		})
}

func writeVoC(q rowStore, projectID string, data domain.VoCData) error {
	dataJSON, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("sigma voc encode: %w", err)
	}
	_, err = q.Exec(
		`INSERT INTO sigma_voc (id, project_id, data_json)
		 VALUES (?, ?, ?)
		 ON CONFLICT(project_id) DO UPDATE SET
			data_json = excluded.data_json,
			updated_at = strftime('%Y-%m-%dT%H:%M:%fZ','now')`,
		"voc-"+projectID, projectID, dataJSON,
	)
	return err
}

func (d *Database) SigmaGetVoC(projectID string) (*domain.VoCData, error) {
	data, err := readVoC(d.Conn, projectID)
	if err != nil {
		return nil, err
	}
	return &data, nil
}

func readVoC(q rowStore, projectID string) (domain.VoCData, error) {
	row := q.QueryRow(
		`SELECT data_json FROM sigma_voc WHERE project_id = ?`,
		projectID,
	)
	var dataJSON []byte
	err := row.Scan(&dataJSON)
	if err != nil {
		if err == sql.ErrNoRows {
			return domain.VoCData{ProjectID: projectID}, nil
		}
		return domain.VoCData{}, err
	}
	var data domain.VoCData
	if err := decodeSigmaJSON("voc", dataJSON, &data); err != nil {
		return domain.VoCData{}, err
	}
	data.ProjectID = projectID
	assignRowIDs("voc", projectID, len(data.Entries), func(i int) *string { return &data.Entries[i].ID })
	return data, nil
}

// assignRowIDs gives every row of a tool's list an ID no other row in the
// list has (SIG-01). A row keeps its ID unless an earlier row already has it;
// a row with no ID, or a repeated one, gets the smallest
// "<prefix>-<project>-<n>" not taken. Rows used to get their list index,
// which collided after a saved row above them was deleted, and the SIPOC and
// VoC lists are keyed by ID on screen. Get applies it too, so lists already
// stored with repeated IDs read back unique and are fixed on the next save.
// Nothing refers to these IDs, so renumbering a repeat changes no meaning.
func assignRowIDs(prefix, projectID string, n int, id func(int) *string) {
	taken := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		if v := *id(i); v != "" {
			taken[v] = true
		}
	}
	kept := make(map[string]bool, n)
	next := 0
	for i := 0; i < n; i++ {
		v := id(i)
		if *v != "" && !kept[*v] {
			kept[*v] = true
			continue
		}
		for taken[fmt.Sprintf("%s-%s-%d", prefix, projectID, next)] {
			next++
		}
		*v = fmt.Sprintf("%s-%s-%d", prefix, projectID, next)
		taken[*v] = true
		kept[*v] = true
	}
}
