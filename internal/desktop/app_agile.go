// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"fmt"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
)

// =========================================================
// Agile Pack (V2.x — Kanban / Sprints / DORA)
// =========================================================
//
// All methods below build an agile.Store on demand, scoped to the
// currently-open project. Callers MUST have a project open;
// otherwise an "agile: no project" error is returned.

func (a *App) agileStore() (*agile.Store, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("agile: no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	return agile.NewStore(d.Conn, p.ID), nil
}

// AgileEnabled reports whether the Software-Dev Pack is active for the
// open project. The value is read from settings on each project open and
// cached in agile.PackEnabled for cheap in-process checks.
func (a *App) AgileEnabled() (bool, error) {
	d := a.requireDB()
	if d == nil {
		return agile.PackEnabled.Load(), nil
	}
	s, err := d.GetSettings()
	if err != nil {
		return agile.PackEnabled.Load(), fmt.Errorf("AgileEnabled: %w", err)
	}
	agile.PackEnabled.Store(s.AgileEnabled)
	return s.AgileEnabled, nil
}

// SetAgileEnabled persists the Software-Dev Pack toggle to the project
// settings and updates the in-process cache.
func (a *App) SetAgileEnabled(enabled bool) error {
	// The flag belongs to the open project's settings; without one there is
	// nothing to set, and the process-wide flag is left alone.
	d := a.requireDB()
	if d == nil {
		return errors.New("agile: no project open")
	}
	if err := d.ChangeSettings(func(s *db.UserSettings) { s.AgileEnabled = enabled }); err != nil {
		return fmt.Errorf("SetAgileEnabled: %w", err)
	}
	agile.PackEnabled.Store(enabled)
	return nil
}

// EnsureDefaultBoard returns (and creates if missing) the default
// Kanban board for the open project, along with its seeded columns.
// BoardWithColumns is the single-object result of EnsureDefaultBoard.
// Returned as one struct (not multiple values) so the Wails bridge marshals
// it to a JS object with named fields, which the frontend reads as
// `res.board` / `res.columns` instead of destructuring an array.
type BoardWithColumns struct {
	Board   agile.Board    `json:"board"`
	Columns []agile.Column `json:"columns"`
}

func (a *App) EnsureDefaultBoard() (BoardWithColumns, error) {
	s, err := a.agileStore()
	if err != nil {
		return BoardWithColumns{}, err
	}
	b, err := s.EnsureDefaultBoard()
	if err != nil {
		return BoardWithColumns{}, err
	}
	cols, err := s.ListColumns(b.ID)
	if err != nil {
		return BoardWithColumns{}, err
	}
	return BoardWithColumns{Board: b, Columns: cols}, nil
}

// SaveColumn upserts a column on the project's board (rename, change WIP,
// reorder, or add); agile.Store.SaveColumn validates it. It returns the
// column as stored, so a caller learns a new column's ID.
// base is the column as it was opened, and nil for a new one; a save from an
// older state is refused with db.ErrRecordChanged.
func (a *App) SaveColumn(c agile.Column, base *agile.Column) (agile.Column, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.Column{}, err
	}
	if c.ID == "" {
		return s.SaveColumn(c)
	}
	if base == nil {
		base = &agile.Column{} // matches no stored column, so the save is refused
	}
	return s.UpdateColumn(c, *base)
}

// DeleteColumn removes an empty column the user added; built-in columns
// and columns that still hold work items are refused (agile.Store.DeleteColumn).
func (a *App) DeleteColumn(id string) error {
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	return s.DeleteColumn(id)
}

// SaveWorkItem inserts or updates a work item.
func (a *App) SaveWorkItem(wi agile.WorkItem) (agile.WorkItem, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.WorkItem{}, err
	}
	if wi.ID != "" {
		return s.UpdateWorkItem(wi)
	}
	return s.SaveWorkItem(wi)
}

// GetWorkItem fetches one by ID.
func (a *App) GetWorkItem(id string) (agile.WorkItem, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.WorkItem{}, err
	}
	return s.GetWorkItem(id)
}

// ListWorkItems returns the project's work items, optionally
// filtered by sprintID, state (column ID), and assignee. Pass
// empty strings to disable a filter.
func (a *App) ListWorkItems(sprintID, state, assignee string) ([]agile.WorkItem, error) {
	s, err := a.agileStore()
	if err != nil {
		return nil, err
	}
	return s.ListWorkItems(sprintID, state, assignee)
}

// DeleteWorkItem removes a work item.
func (a *App) DeleteWorkItem(id string) error {
	if a.requireDB() == nil {
		return errors.New("no project open")
	}
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	actor := "unknown"
	if u := a.requireUser(); u != nil {
		actor = u.Username
	}
	return s.DeleteWorkItem(id, db.AuditAction{Actor: actor, Action: "delete_work_item", TargetID: id})
}

// MoveWorkItem is the Kanban drag-and-drop hook: change a work
// item's state (= destination column ID) and its order within that
// column atomically.
func (a *App) MoveWorkItem(id, newState string, newOrder int) error {
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	return s.MoveWorkItem(id, newState, newOrder)
}

// AssignWorkItemSprint puts a work item in a sprint, or in none for "", and
// changes nothing else of it.
func (a *App) AssignWorkItemSprint(id, sprintID string) (agile.WorkItem, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.WorkItem{}, err
	}
	return s.AssignWorkItemSprint(id, sprintID)
}

// ReorderWorkItems numbers work items in the order given and changes nothing
// else of them.
func (a *App) ReorderWorkItems(ids []string) error {
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	return s.ReorderWorkItems(ids)
}

// WIPCounts returns the current count of work items per column,
// for the WIP-breach indicators on the Kanban board.
func (a *App) WIPCounts() (map[string]int, error) {
	s, err := a.agileStore()
	if err != nil {
		return nil, err
	}
	return s.WIPCountByColumn()
}

// SaveSprint adds a sprint, or saves the one that was opened as base; a save
// from an older state is refused with db.ErrRecordChanged. The status of a
// stored sprint changes only through ActivateSprint and CompleteSprint.
func (a *App) SaveSprint(sp agile.Sprint, base *agile.Sprint) (agile.Sprint, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.Sprint{}, err
	}
	if sp.ID == "" {
		return s.SaveSprint(sp)
	}
	if base == nil {
		base = &agile.Sprint{} // matches no stored sprint, so the save is refused
	}
	return s.UpdateSprint(sp, *base)
}

// ActivateSprint makes a sprint the active one and completes any other that
// is active.
func (a *App) ActivateSprint(id string) (agile.Sprint, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.Sprint{}, err
	}
	return s.ActivateSprint(id)
}

// CompleteSprint completes a sprint.
func (a *App) CompleteSprint(id string) (agile.Sprint, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.Sprint{}, err
	}
	return s.CompleteSprint(id)
}

// ListSprints returns every sprint for the open project.
func (a *App) ListSprints() ([]agile.Sprint, error) {
	s, err := a.agileStore()
	if err != nil {
		return nil, err
	}
	return s.ListSprints()
}

// DeleteSprint removes a sprint and unlinks its work items
// (transactionally).
func (a *App) DeleteSprint(id string) error {
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	return s.DeleteSprint(id)
}

// SaveDeployment upserts a deployment record (feeds DORA metrics).
func (a *App) SaveDeployment(d agile.Deployment) (agile.Deployment, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.Deployment{}, err
	}
	return s.SaveDeployment(d)
}

// ListDeployments returns deployments newer than `sinceISO` (RFC3339
// timestamp). Pass "" for all deployments.
func (a *App) ListDeployments(sinceISO string) ([]agile.Deployment, error) {
	s, err := a.agileStore()
	if err != nil {
		return nil, err
	}
	var since time.Time
	if sinceISO != "" {
		if t, err := time.Parse(time.RFC3339, sinceISO); err == nil {
			since = t
		}
	}
	return s.ListDeployments(since)
}

// DeleteDeployment removes a deployment record.
func (a *App) DeleteDeployment(id string) error {
	s, err := a.agileStore()
	if err != nil {
		return err
	}
	return s.DeleteDeployment(id)
}

// =========================================================
// (back to existing Agile methods)
// =========================================================

// ComputeDORA runs the four DORA metrics over the last `windowDays`
// of deployments. windowDays <= 0 defaults to 30.
func (a *App) ComputeDORA(windowDays int) (agile.DORAResult, error) {
	s, err := a.agileStore()
	if err != nil {
		return agile.DORAResult{}, err
	}
	// Apply the same windowDays<=0-means-30 default agile.ComputeDORA
	// applies internally BEFORE computing `since`. Passing the raw
	// (possibly <= 0) value here would fetch deployments since "now"
	// while agile.ComputeDORA classified them as if it were a full
	// 30-day window -- the fetch and the classification would silently
	// disagree, under-reporting every metric for a windowDays <= 0 call.
	if windowDays <= 0 {
		windowDays = 30
	}
	// Capture `now` once and pass it through to agile.ComputeDORA rather
	// than letting it call time.Now() again internally: two separate
	// calls would make its `from` cutoff strictly later than the one used
	// for the fetch below (by however long ListDeployments took), so a
	// deployment landing in that sliver would be fetched but then
	// filtered out -- the same class of fetch/classification mismatch
	// this function already exists to prevent, just far smaller.
	now := time.Now().UTC()
	since := now.AddDate(0, 0, -windowDays)
	deploys, err := s.ListDeployments(since)
	if err != nil {
		return agile.DORAResult{}, err
	}
	return agile.ComputeDORA(deploys, windowDays, now), nil
}
