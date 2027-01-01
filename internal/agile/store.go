// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package agile

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"gopmgr/internal/db"
)

// Store wraps a *sql.DB and provides CRUD over the agile_* tables.
// The *sql.DB itself comes from the caller's *db.Database.
type Store struct {
	Conn      *sql.DB
	ProjectID string
}

// NewStore binds an agile Store to a database connection and a
// project. ProjectID is required for every read/write because the
// agile tables are project-scoped.
func NewStore(conn *sql.DB, projectID string) *Store {
	return &Store{Conn: conn, ProjectID: projectID}
}

// ----- Boards -----

// EnsureDefaultBoard returns the project's default board, creating
// one (with the standard 4-column layout) if none exists yet.
func (s *Store) EnsureDefaultBoard() (Board, error) {
	var b Board
	var (
		created, updated string
		isDefault        int
	)
	err := s.Conn.QueryRow(
		`SELECT id, project_id, name, is_default, created_at, updated_at
		 FROM agile_boards WHERE project_id = ? AND is_default = 1 LIMIT 1`,
		s.ProjectID,
	).Scan(&b.ID, &b.ProjectID, &b.Name, &isDefault, &created, &updated)

	if err == nil {
		b.IsDefault = isDefault != 0
		b.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
		b.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
		if err := ensureDefaultColumns(s.Conn, b.ID); err != nil {
			return Board{}, err
		}
		return b, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return Board{}, err
	}

	// Seed.
	boardID, err := NewBoardID()
	if err != nil {
		return Board{}, fmt.Errorf("generate board id: %w", err)
	}
	b = Board{
		ID:        boardID,
		ProjectID: s.ProjectID,
		Name:      "Main board",
		IsDefault: true,
	}
	tx, err := s.Conn.Begin()
	if err != nil {
		return Board{}, err
	}
	defer func() { _ = tx.Rollback() }()

	// Another request may have created the board since the read above; the
	// columns below belong only to a board this one creates.
	res, err := tx.Exec(
		`INSERT INTO agile_boards (id, project_id, name, is_default)
		 SELECT ?, ?, ?, 1
		 WHERE NOT EXISTS (SELECT 1 FROM agile_boards WHERE project_id = ? AND is_default = 1)`,
		b.ID, b.ProjectID, b.Name, b.ProjectID,
	)
	if err != nil {
		return Board{}, err
	}
	inserted, err := res.RowsAffected()
	if err != nil {
		return Board{}, err
	}
	if inserted == 1 {
		if err := ensureDefaultColumns(tx, b.ID); err != nil {
			return Board{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return Board{}, err
	}
	return s.EnsureDefaultBoard()
}

type columnExecutor interface {
	Exec(query string, args ...interface{}) (sql.Result, error)
}

func ensureDefaultColumns(exec columnExecutor, boardID string) error {
	for _, c := range DefaultColumns(boardID) {
		if _, err := exec.Exec(
			`INSERT INTO agile_columns (id, board_id, name, order_idx, wip_limit)
			 VALUES (?, ?, ?, ?, ?)
			 ON CONFLICT(id) DO NOTHING`,
			c.ID, c.BoardID, c.Name, c.OrderIdx, c.WIPLimit,
		); err != nil {
			return err
		}
	}
	return nil
}

// ListColumns returns every column on the given board, ordered by
// order_idx. A board of another project has no columns here.
func (s *Store) ListColumns(boardID string) ([]Column, error) {
	rows, err := s.Conn.Query(
		`SELECT id, board_id, name, order_idx, wip_limit
		 FROM agile_columns
		 WHERE board_id = ? AND board_id IN (SELECT id FROM agile_boards WHERE project_id = ?)
		 ORDER BY order_idx ASC`,
		boardID, s.ProjectID,
	)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Column
	for rows.Next() {
		var c Column
		if err := rows.Scan(&c.ID, &c.BoardID, &c.Name, &c.OrderIdx, &c.WIPLimit); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ErrGeneratedIDCollision means a newly generated ID already names a stored
// record. The upsert's guard never lets a generated ID update a row, so the
// create is refused and nothing is written. With 74 random bits for each
// millisecond this points to a broken entropy source, so it is not retried.
var ErrGeneratedIDCollision = errors.New("generated ID is already in use; nothing was saved")

// createOr returns ErrGeneratedIDCollision for a create under a generated ID
// and notFound otherwise: the error requireOneRow reports when the upsert's
// guard left no row written.
func createOr(generated bool, notFound error) error {
	if generated {
		return ErrGeneratedIDCollision
	}
	return notFound
}

// Column errors. The texts are shown to the user by the Kanban board's
// column manager.
var (
	ErrColumnName       = errors.New("Give the column a name.")
	ErrColumnWIPLimit   = errors.New("A WIP limit can't be negative. Use 0 for no limit.")
	ErrColumnNotOnBoard = errors.New("agile: column is not on this project's board")
	ErrBuiltInColumn    = errors.New("The built-in columns To Do, In Progress, Review, and Done can be renamed but not deleted.")
)

// ColumnNotEmptyError refuses deleting a column that still holds work
// items; their state would name a column that no longer exists.
type ColumnNotEmptyError struct {
	Items int
}

func (e *ColumnNotEmptyError) Error() string {
	if e.Items == 1 {
		return "Move the 1 work item out of this column before deleting it."
	}
	return fmt.Sprintf("Move the %d work items out of this column before deleting it.", e.Items)
}

// isBuiltInColumn reports whether id is one of DefaultColumns. Those are
// restored by EnsureDefaultBoard whenever they are missing, and "done"
// stamps closed_at for DORA lead times, so they can be renamed but never
// deleted.
func isBuiltInColumn(id string) bool {
	for _, c := range DefaultColumns("") {
		if c.ID == id {
			return true
		}
	}
	return false
}

// SaveColumn upserts one column: renames it, changes its WIP limit, or
// moves it. The board must belong to this store's project, and an existing
// column cannot move to another board. It returns the column as stored:
// with its new ID when created, and its name trimmed.
// It does not ask which stored state c was made from; saves of an existing
// column from a screen use UpdateColumn.
func (s *Store) SaveColumn(c Column) (Column, error) {
	return s.saveColumn(c, nil)
}

// UpdateColumn saves a stored column that was opened as base.
// db.ErrRecordChanged means that it has been changed since.
func (s *Store) UpdateColumn(c, base Column) (Column, error) {
	return s.saveColumn(c, &base)
}

func (s *Store) saveColumn(c Column, base *Column) (Column, error) {
	// A create under a generated ID must not update an existing row (BL-2):
	// the upsert's guard below binds !generated.
	generated := c.ID == ""
	if generated {
		id, err := NewColumnID()
		if err != nil {
			return Column{}, fmt.Errorf("generate column id: %w", err)
		}
		c.ID = id
	}
	c.Name = strings.TrimSpace(c.Name)
	if c.Name == "" {
		return Column{}, ErrColumnName
	}
	if c.WIPLimit < 0 {
		return Column{}, ErrColumnWIPLimit
	}
	tx, err := s.Conn.Begin()
	if err != nil {
		return Column{}, err
	}
	defer func() { _ = tx.Rollback() }()
	var owned int
	if err := tx.QueryRow(
		`SELECT COUNT(*) FROM agile_boards WHERE id = ? AND project_id = ?`, c.BoardID, s.ProjectID,
	).Scan(&owned); err != nil {
		return Column{}, err
	}
	if owned == 0 {
		return Column{}, ErrColumnNotOnBoard
	}
	if base != nil {
		stored := Column{ID: c.ID, BoardID: c.BoardID}
		err := tx.QueryRow(`SELECT name, order_idx, wip_limit FROM agile_columns WHERE id = ? AND board_id = ?`, c.ID, c.BoardID).
			Scan(&stored.Name, &stored.OrderIdx, &stored.WIPLimit)
		if errors.Is(err, sql.ErrNoRows) {
			return Column{}, db.RecordDeleted("board column", ErrColumnNotOnBoard)
		}
		if err != nil {
			return Column{}, err
		}
		if c == stored {
			return stored, nil
		}
		if *base != stored {
			return Column{}, db.RecordChanged("board column")
		}
	}
	res, err := tx.Exec(`
		INSERT INTO agile_columns (id, board_id, name, order_idx, wip_limit)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name      = excluded.name,
			order_idx = excluded.order_idx,
			wip_limit = excluded.wip_limit
		WHERE agile_columns.board_id = excluded.board_id AND ?
	`, c.ID, c.BoardID, c.Name, c.OrderIdx, c.WIPLimit, !generated)
	if err != nil {
		return Column{}, err
	}
	if err := requireOneRow(res, createOr(generated, ErrColumnNotOnBoard)); err != nil {
		return Column{}, err
	}
	if err := tx.Commit(); err != nil {
		return Column{}, err
	}
	return c, nil
}

// DeleteColumn removes an empty column the user added. Built-in columns
// are refused (ErrBuiltInColumn), and so is a column that still holds work
// items (*ColumnNotEmptyError): the emptiness check and the delete are one
// statement, so a card moved in meanwhile cannot be left without a column.
// Deleting a column that does not exist is a no-op.
func (s *Store) DeleteColumn(id string) error {
	if isBuiltInColumn(id) {
		return ErrBuiltInColumn
	}
	res, err := s.Conn.Exec(`
		DELETE FROM agile_columns
		WHERE id = ?
		  AND board_id IN (SELECT id FROM agile_boards WHERE project_id = ?)
		  AND NOT EXISTS (SELECT 1 FROM agile_work_items WHERE project_id = ? AND state = ?)`,
		id, s.ProjectID, s.ProjectID, id)
	if err != nil {
		return err
	}
	// Not tested: RowsAffected cannot fail on the SQLite driver.
	if n, err := res.RowsAffected(); err != nil || n > 0 {
		return err
	}
	var items int
	// Not tested: the DELETE just ran on this connection, so this count
	// fails only on an I/O error, with no portable injection point.
	if err := s.Conn.QueryRow(
		`SELECT COUNT(*) FROM agile_work_items WHERE project_id = ? AND state = ?`, s.ProjectID, id,
	).Scan(&items); err != nil {
		return err
	}
	if items > 0 {
		return &ColumnNotEmptyError{Items: items}
	}
	return nil
}

// ----- Work items -----

// ErrNoWorkItem indicates a missing work item.
var ErrNoWorkItem = errors.New("agile: work item not found")

// The store accepts only the values the GUI offers. The columns are plain
// TEXT, so without these checks a caller could store a type, priority or
// sprint status that the board, filters and metrics do not recognize.
var (
	ErrWorkItemType     = errors.New("agile: unsupported work item type")
	ErrWorkItemPriority = errors.New("agile: unsupported work item priority")
	ErrSprintStatus     = errors.New("agile: unsupported sprint status")
)

const workItemColumns = `
	SELECT id, project_id, type, title, description, state, points,
	       assignee, sprint_id, priority, order_idx,
	       created_at, updated_at, closed_at
	FROM agile_work_items `

const workItemByIDQuery = workItemColumns + `WHERE id = ? AND project_id = ?`

// SaveWorkItem inserts or updates a work item. If `wi.State` is
// "done" and `wi.ClosedAt` is zero, the current time is stamped on
// closed_at so DORA can compute lead times. The write and readback are atomic;
// success is returned only after commit, and a readback failure rolls back.
// It does not ask which stored state wi was made from; saves of an existing
// item from a screen use UpdateWorkItem.
func (s *Store) SaveWorkItem(wi WorkItem) (WorkItem, error) {
	return s.saveWorkItem(wi, false)
}

// UpdateWorkItem saves a stored work item, made from the state that
// wi.UpdatedAt names. db.ErrRecordChanged means that it has been saved or
// moved since. The item keeps its stored place in its column or the backlog,
// and its closing time while it stays done: moves and the store decide those.
func (s *Store) UpdateWorkItem(wi WorkItem) (WorkItem, error) {
	return s.saveWorkItem(wi, true)
}

func (s *Store) saveWorkItem(wi WorkItem, checked bool) (WorkItem, error) {
	// A create under a generated ID must not update an existing row (BL-2):
	// the upsert's guard below binds !generated.
	generated := wi.ID == ""
	if generated {
		id, err := NewWorkItemID()
		if err != nil {
			return WorkItem{}, fmt.Errorf("generate work item id: %w", err)
		}
		wi.ID = id
	}
	// The store's project always wins: a caller cannot create or rewrite a
	// work item under another project.
	wi.ProjectID = s.ProjectID
	if wi.Type == "" {
		wi.Type = WorkItemStory
	}
	if wi.Priority == "" {
		wi.Priority = PrioMedium
	}
	if wi.State == "" {
		wi.State = "backlog"
	}
	// State is not checked: it names a board column, and columns can be added.
	if !wi.Type.Valid() {
		return WorkItem{}, fmt.Errorf("%w: %q", ErrWorkItemType, wi.Type)
	}
	if !wi.Priority.Valid() {
		return WorkItem{}, fmt.Errorf("%w: %q", ErrWorkItemPriority, wi.Priority)
	}

	tx, err := s.Conn.Begin()
	if err != nil {
		return WorkItem{}, fmt.Errorf("begin work item save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := scanWorkItem(tx.QueryRow(workItemByIDQuery, wi.ID, s.ProjectID))
	if err != nil && !errors.Is(err, ErrNoWorkItem) {
		return WorkItem{}, fmt.Errorf("read stored work item: %w", err)
	}
	if checked {
		if err != nil {
			return WorkItem{}, db.RecordDeleted("work item", ErrNoWorkItem)
		}
		wi.OrderIdx, wi.ClosedAt = stored.OrderIdx, time.Time{}
		if stored.State == "done" && wi.State == "done" {
			wi.ClosedAt = stored.ClosedAt
		}
		sent := wi
		sent.CreatedAt, sent.UpdatedAt = stored.CreatedAt, stored.UpdatedAt
		unchanged, err := db.CheckRevision("work item", wi.UpdatedAt.Format(time.RFC3339Nano), stored.UpdatedAt.Format(time.RFC3339Nano), sent, stored)
		if err != nil {
			return WorkItem{}, err
		}
		if unchanged {
			return stored, nil
		}
	}
	closedAt := ""
	if wi.State == "done" {
		if wi.ClosedAt.IsZero() {
			wi.ClosedAt = time.Now().UTC()
		}
		closedAt = wi.ClosedAt.Format(time.RFC3339Nano)
	}
	now := db.TimestampAfter(stored.UpdatedAt.Format(time.RFC3339Nano))
	res, err := tx.Exec(`
		INSERT INTO agile_work_items
			(id, project_id, type, title, description, state, points,
			 assignee, sprint_id, priority, order_idx,
			 created_at, updated_at, closed_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			type        = excluded.type,
			title       = excluded.title,
			description = excluded.description,
			state       = excluded.state,
			points      = excluded.points,
			assignee    = excluded.assignee,
			sprint_id   = excluded.sprint_id,
			priority    = excluded.priority,
			order_idx   = excluded.order_idx,
			updated_at  = excluded.updated_at,
			closed_at   = excluded.closed_at
		WHERE agile_work_items.project_id = excluded.project_id AND ?
	`,
		wi.ID, wi.ProjectID, string(wi.Type), wi.Title, wi.Description,
		wi.State, wi.Points, wi.Assignee, wi.SprintID, string(wi.Priority),
		wi.OrderIdx, now, now, closedAt, !generated,
	)
	if err != nil {
		return WorkItem{}, fmt.Errorf("write work item: %w", err)
	}
	if err := requireOneRow(res, createOr(generated, ErrNoWorkItem)); err != nil {
		return WorkItem{}, err
	}
	saved, err := scanWorkItem(tx.QueryRow(workItemByIDQuery, wi.ID, s.ProjectID))
	if err != nil {
		return WorkItem{}, fmt.Errorf("read saved work item: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return WorkItem{}, fmt.Errorf("commit work item save: %w", err)
	}
	return saved, nil
}

// GetWorkItem fetches one of this project's work items by ID; an item
// belonging to another project is ErrNoWorkItem.
func (s *Store) GetWorkItem(id string) (WorkItem, error) {
	row := s.Conn.QueryRow(workItemByIDQuery, id, s.ProjectID)
	return scanWorkItem(row)
}

// ListWorkItems returns every item for the configured project. Pass
// non-empty filters to constrain by sprint, state, or assignee.
func (s *Store) ListWorkItems(sprintID, state, assignee string) ([]WorkItem, error) {
	q := workItemColumns + `WHERE project_id = ?`
	args := []interface{}{s.ProjectID}
	if sprintID != "" {
		q += ` AND sprint_id = ?`
		args = append(args, sprintID)
	}
	if state != "" {
		q += ` AND state = ?`
		args = append(args, state)
	}
	if assignee != "" {
		q += ` AND assignee = ?`
		args = append(args, assignee)
	}
	q += ` ORDER BY order_idx ASC, created_at ASC`
	return scanWorkItems(s.Conn.Query(q, args...))
}

func scanWorkItems(rows *sql.Rows, err error) ([]WorkItem, error) {
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []WorkItem
	for rows.Next() {
		wi, err := scanWorkItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, wi)
	}
	return out, rows.Err()
}

// DeleteWorkItem removes one of this project's work items and adds actions to
// the plain audit log in the same transaction. An ID that is not one of them
// is a no-op, and is not logged.
func (s *Store) DeleteWorkItem(id string, actions ...db.AuditAction) error {
	tx, err := s.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	res, err := tx.Exec(`DELETE FROM agile_work_items WHERE id = ? AND project_id = ?`, id, s.ProjectID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 0 {
		return err
	}
	for _, action := range actions {
		if err := db.LogActionTx(tx, action); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// MoveWorkItem updates state + order in one statement. Used by the
// Kanban drag-and-drop handler. `closed_at` is set when an item enters the
// "done" column, kept while it stays there and cleared when it leaves, as in
// SaveWorkItem. ErrNoWorkItem means that the project has no such item.
func (s *Store) MoveWorkItem(id, newState string, newOrder int) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := s.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := scanWorkItem(tx.QueryRow(workItemByIDQuery, id, s.ProjectID))
	if err != nil {
		return err
	}
	if _, err := tx.Exec(`
		UPDATE agile_work_items
		SET state = ?, order_idx = ?, updated_at = ?,
		    closed_at = CASE WHEN ? <> 'done' THEN ''
		                     WHEN state = 'done' AND closed_at <> '' THEN closed_at
		                     ELSE ? END
		WHERE id = ? AND project_id = ?
	`, newState, newOrder, workItemStampAfter(stored), newState, now, id, s.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

// workItemStampAfter is the updated_at of a change to the stored item.
func workItemStampAfter(stored WorkItem) string {
	return db.TimestampAfter(stored.UpdatedAt.Format(time.RFC3339Nano))
}

// AssignWorkItemSprint puts an item in a sprint, or in none for "", and
// changes nothing else. ErrNoSprint means that the sprint is gone.
func (s *Store) AssignWorkItemSprint(id, sprintID string) (WorkItem, error) {
	tx, err := s.Conn.Begin()
	if err != nil {
		return WorkItem{}, err
	}
	defer func() { _ = tx.Rollback() }()
	stored, err := scanWorkItem(tx.QueryRow(workItemByIDQuery, id, s.ProjectID))
	if err != nil {
		return WorkItem{}, err
	}
	if sprintID != "" {
		if _, err := scanSprint(tx.QueryRow(sprintByIDQuery, sprintID, s.ProjectID)); err != nil {
			return WorkItem{}, err
		}
	}
	if stored.SprintID == sprintID {
		return stored, nil
	}
	if err := setWorkItemSprintTx(tx, stored, sprintID); err != nil {
		return WorkItem{}, err
	}
	saved, err := scanWorkItem(tx.QueryRow(workItemByIDQuery, id, s.ProjectID))
	if err != nil {
		return WorkItem{}, err
	}
	if err := tx.Commit(); err != nil {
		return WorkItem{}, err
	}
	return saved, nil
}

func setWorkItemSprintTx(tx *sql.Tx, stored WorkItem, sprintID string) error {
	_, err := tx.Exec(`UPDATE agile_work_items SET sprint_id = ?, updated_at = ? WHERE id = ? AND project_id = ?`,
		sprintID, workItemStampAfter(stored), stored.ID, stored.ProjectID)
	return err
}

// ReorderWorkItems numbers the items in the order given. Nothing else of an
// item changes, so its updated_at stays. An ID that is gone is skipped.
func (s *Store) ReorderWorkItems(ids []string) error {
	tx, err := s.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for i, id := range ids {
		if _, err := tx.Exec(`UPDATE agile_work_items SET order_idx = ? WHERE id = ? AND project_id = ?`, i, id, s.ProjectID); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// WIPCountByColumn returns the number of items currently in each
// column, keyed by column ID. The Kanban GUI uses this to show WIP
// breach indicators on columns whose count exceeds their limit.
func (s *Store) WIPCountByColumn() (map[string]int, error) {
	rows, err := s.Conn.Query(`
		SELECT state, COUNT(*) FROM agile_work_items
		WHERE project_id = ? GROUP BY state`, s.ProjectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	out := make(map[string]int)
	for rows.Next() {
		var state string
		var n int
		if err := rows.Scan(&state, &n); err != nil {
			return nil, err
		}
		out[state] = n
	}
	return out, rows.Err()
}

func scanWorkItem(row interface {
	Scan(...interface{}) error
}) (WorkItem, error) {
	var (
		wi                       WorkItem
		typeStr, prio            string
		created, updated, closed string
	)
	err := row.Scan(
		&wi.ID, &wi.ProjectID, &typeStr, &wi.Title, &wi.Description,
		&wi.State, &wi.Points, &wi.Assignee, &wi.SprintID, &prio, &wi.OrderIdx,
		&created, &updated, &closed,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return WorkItem{}, ErrNoWorkItem
	}
	if err != nil {
		return WorkItem{}, err
	}
	wi.Type = WorkItemType(typeStr)
	wi.Priority = Priority(prio)
	wi.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	wi.UpdatedAt, _ = time.Parse(time.RFC3339Nano, updated)
	if closed != "" {
		wi.ClosedAt, _ = time.Parse(time.RFC3339Nano, closed)
	}
	return wi, nil
}

// ----- Sprints -----

// ErrNoSprint indicates a missing sprint.
var ErrNoSprint = errors.New("agile: sprint not found")

const sprintByIDQuery = `
	SELECT id, project_id, name, goal, status,
	       start_date, end_date, capacity, created_at
	FROM agile_sprints WHERE id = ? AND project_id = ?`

// SaveSprint upserts a sprint with the status given. ActivateSprint and
// CompleteSprint change the status of a stored sprint.
// The write and scoped readback are atomic; success follows commit.
// It does not ask which stored state sp was made from; saves of an existing
// sprint from a screen use UpdateSprint.
func (s *Store) SaveSprint(sp Sprint) (Sprint, error) {
	return s.saveSprint(sp, nil)
}

// UpdateSprint saves a stored sprint that was opened as base.
// db.ErrRecordChanged means that it has been changed since. The sprint keeps
// its stored status, which has its own controls.
func (s *Store) UpdateSprint(sp, base Sprint) (Sprint, error) {
	return s.saveSprint(sp, &base)
}

func (s *Store) saveSprint(sp Sprint, base *Sprint) (Sprint, error) {
	// A create under a generated ID must not update an existing row (BL-2):
	// the upsert's guard below binds !generated.
	generated := sp.ID == ""
	if generated {
		id, err := NewSprintID()
		if err != nil {
			return Sprint{}, fmt.Errorf("generate sprint id: %w", err)
		}
		sp.ID = id
	}
	sp.ProjectID = s.ProjectID // a caller cannot write another project's sprint
	if sp.Status == "" {
		sp.Status = SprintPlanning
	}
	if !sp.Status.Valid() {
		return Sprint{}, fmt.Errorf("%w: %q", ErrSprintStatus, sp.Status)
	}
	tx, err := s.Conn.Begin()
	if err != nil {
		return Sprint{}, fmt.Errorf("begin sprint save: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if base != nil {
		stored, err := scanSprint(tx.QueryRow(sprintByIDQuery, sp.ID, s.ProjectID))
		if errors.Is(err, ErrNoSprint) {
			return Sprint{}, db.RecordDeleted("sprint", ErrNoSprint)
		}
		if err != nil {
			return Sprint{}, fmt.Errorf("read stored sprint: %w", err)
		}
		sp.Status, sp.CreatedAt = stored.Status, stored.CreatedAt
		opened := *base
		opened.ProjectID, opened.Status, opened.CreatedAt = stored.ProjectID, stored.Status, stored.CreatedAt
		if sp == stored {
			return stored, nil
		}
		if opened != stored {
			return Sprint{}, db.RecordChanged("sprint")
		}
	}
	res, err := tx.Exec(`
		INSERT INTO agile_sprints
			(id, project_id, name, goal, status, start_date, end_date, capacity)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			name       = excluded.name,
			goal       = excluded.goal,
			status     = excluded.status,
			start_date = excluded.start_date,
			end_date   = excluded.end_date,
			capacity   = excluded.capacity
		WHERE agile_sprints.project_id = excluded.project_id AND ?
	`,
		sp.ID, sp.ProjectID, sp.Name, sp.Goal, string(sp.Status),
		sp.StartDate, sp.EndDate, sp.Capacity, !generated,
	)
	if err != nil {
		return Sprint{}, fmt.Errorf("write sprint: %w", err)
	}
	if err := requireOneRow(res, createOr(generated, ErrNoSprint)); err != nil {
		return Sprint{}, err
	}
	saved, err := scanSprint(tx.QueryRow(sprintByIDQuery, sp.ID, s.ProjectID))
	if err != nil {
		return Sprint{}, fmt.Errorf("read saved sprint: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return Sprint{}, fmt.Errorf("commit sprint save: %w", err)
	}
	return saved, nil
}

// GetSprint fetches one of this project's sprints by ID; a sprint of
// another project is ErrNoSprint.
func (s *Store) GetSprint(id string) (Sprint, error) {
	row := s.Conn.QueryRow(sprintByIDQuery, id, s.ProjectID)
	return scanSprint(row)
}

// ListSprints returns every sprint for the project, newest first.
func (s *Store) ListSprints() ([]Sprint, error) {
	rows, err := s.Conn.Query(`
		SELECT id, project_id, name, goal, status,
		       start_date, end_date, capacity, created_at
		FROM agile_sprints WHERE project_id = ? ORDER BY created_at DESC`,
		s.ProjectID)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Sprint
	for rows.Next() {
		sp, err := scanSprint(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sp)
	}
	return out, rows.Err()
}

// ErrSprintComplete refuses to start a sprint that was completed.
var ErrSprintComplete = errors.New("this sprint is already complete, so it was not activated")

// ActivateSprint makes a sprint the project's active one and completes any
// other that is active. Nothing else of a sprint changes.
func (s *Store) ActivateSprint(id string) (Sprint, error) {
	return s.changeSprint(id, func(tx *sql.Tx, sp *Sprint) error {
		if sp.Status == SprintComplete {
			return ErrSprintComplete
		}
		if _, err := tx.Exec(`UPDATE agile_sprints SET status = ? WHERE project_id = ? AND id <> ? AND status = ?`,
			string(SprintComplete), s.ProjectID, id, string(SprintActive)); err != nil {
			return err
		}
		sp.Status = SprintActive
		return nil
	})
}

// CompleteSprint completes a sprint and changes nothing else of it.
func (s *Store) CompleteSprint(id string) (Sprint, error) {
	return s.changeSprint(id, func(_ *sql.Tx, sp *Sprint) error {
		sp.Status = SprintComplete
		return nil
	})
}

// MoveSprintDates changes a sprint's start and end date and nothing else.
// move gets the stored dates and returns the new ones, or why they are
// refused; it runs inside the transaction and must do no I/O.
func (s *Store) MoveSprintDates(id string, move func(start, end string) (string, string, error)) error {
	_, err := s.changeSprint(id, func(_ *sql.Tx, sp *Sprint) (err error) {
		sp.StartDate, sp.EndDate, err = move(sp.StartDate, sp.EndDate)
		return err
	})
	return err
}

// changeSprint reads a sprint, applies change to its status or dates and
// stores those, in one transaction.
func (s *Store) changeSprint(id string, change func(*sql.Tx, *Sprint) error) (Sprint, error) {
	tx, err := s.Conn.Begin()
	if err != nil {
		return Sprint{}, err
	}
	defer func() { _ = tx.Rollback() }()
	sp, err := scanSprint(tx.QueryRow(sprintByIDQuery, id, s.ProjectID))
	if err != nil {
		return Sprint{}, err
	}
	if err := change(tx, &sp); err != nil {
		return Sprint{}, err
	}
	if _, err := tx.Exec(`UPDATE agile_sprints SET status = ?, start_date = ?, end_date = ? WHERE id = ? AND project_id = ?`,
		string(sp.Status), sp.StartDate, sp.EndDate, id, s.ProjectID); err != nil {
		return Sprint{}, err
	}
	if err := tx.Commit(); err != nil {
		return Sprint{}, err
	}
	return sp, nil
}

// DeleteSprint removes a sprint and clears the sprint_id on any
// work items that referenced it (those items return to the backlog
// conceptually; their state column is preserved).
func (s *Store) DeleteSprint(id string) error {
	tx, err := s.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }() // no-op if Commit succeeds

	// The items get a new updated_at: an editor opened before this would
	// otherwise write the deleted sprint's ID back.
	items, err := scanWorkItems(tx.Query(workItemColumns+`WHERE project_id = ? AND sprint_id = ?`, s.ProjectID, id))
	if err != nil {
		return err
	}
	for _, item := range items {
		if err := setWorkItemSprintTx(tx, item, ""); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(`DELETE FROM agile_sprints WHERE id = ? AND project_id = ?`, id, s.ProjectID); err != nil {
		return err
	}
	return tx.Commit()
}

func scanSprint(row interface {
	Scan(...interface{}) error
}) (Sprint, error) {
	var (
		sp      Sprint
		status  string
		created string
	)
	err := row.Scan(
		&sp.ID, &sp.ProjectID, &sp.Name, &sp.Goal, &status,
		&sp.StartDate, &sp.EndDate, &sp.Capacity, &created,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Sprint{}, ErrNoSprint
	}
	if err != nil {
		return Sprint{}, err
	}
	sp.Status = SprintStatus(status)
	sp.CreatedAt, _ = time.Parse(time.RFC3339Nano, created)
	return sp, nil
}

// ----- Deployments -----

// SaveDeployment upserts a deployment record. DORA metrics derive
// from this table — every push to production should produce one row.
func (s *Store) SaveDeployment(d Deployment) (Deployment, error) {
	// A create under a generated ID must not update an existing row (BL-2):
	// the upsert's guard below binds !generated.
	generated := d.ID == ""
	if generated {
		id, err := NewDeploymentID()
		if err != nil {
			return Deployment{}, fmt.Errorf("generate deployment id: %w", err)
		}
		d.ID = id
	}
	d.ProjectID = s.ProjectID // a caller cannot write another project's deployment
	if d.TS.IsZero() {
		d.TS = time.Now().UTC()
	}
	successful := 0
	if d.Successful {
		successful = 1
	}
	res, err := s.Conn.Exec(`
		INSERT INTO agile_deployments
			(id, project_id, ts, version, successful,
			 lead_time_hours, restore_time_hours, notes)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			ts                 = excluded.ts,
			version            = excluded.version,
			successful         = excluded.successful,
			lead_time_hours    = excluded.lead_time_hours,
			restore_time_hours = excluded.restore_time_hours,
			notes              = excluded.notes
		WHERE agile_deployments.project_id = excluded.project_id AND ?
	`,
		d.ID, d.ProjectID, d.TS.Format(time.RFC3339Nano), d.Version, successful,
		d.LeadTimeHours, d.RestoreTimeHours, d.Notes, !generated,
	)
	if err != nil {
		return Deployment{}, err
	}
	if err := requireOneRow(res, createOr(generated, ErrNoDeployment)); err != nil {
		return Deployment{}, err
	}
	return d, nil
}

// ListDeployments returns deployments in a time window, newest first.
// Pass zero values for `since` to get all deployments.
func (s *Store) ListDeployments(since time.Time) ([]Deployment, error) {
	var (
		rows *sql.Rows
		err  error
	)
	if since.IsZero() {
		rows, err = s.Conn.Query(`
			SELECT id, project_id, ts, version, successful,
			       lead_time_hours, restore_time_hours, notes
			FROM agile_deployments WHERE project_id = ?
			ORDER BY ts DESC`, s.ProjectID)
	} else {
		rows, err = s.Conn.Query(`
			SELECT id, project_id, ts, version, successful,
			       lead_time_hours, restore_time_hours, notes
			FROM agile_deployments
			WHERE project_id = ? AND ts >= ?
			ORDER BY ts DESC`,
			s.ProjectID, since.Format(time.RFC3339Nano),
		)
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Deployment
	for rows.Next() {
		var (
			d          Deployment
			ts         string
			successful int
		)
		if err := rows.Scan(
			&d.ID, &d.ProjectID, &ts, &d.Version, &successful,
			&d.LeadTimeHours, &d.RestoreTimeHours, &d.Notes,
		); err != nil {
			return nil, err
		}
		d.TS, _ = time.Parse(time.RFC3339Nano, ts)
		d.Successful = successful != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// ErrNoDeployment is returned when a save names a deployment that belongs
// to another project.
var ErrNoDeployment = errors.New("agile: deployment not found")

// DeleteDeployment removes one of this project's deployment records. An ID
// that is not one of them is a no-op.
func (s *Store) DeleteDeployment(id string) error {
	_, err := s.Conn.Exec(`DELETE FROM agile_deployments WHERE id = ? AND project_id = ?`, id, s.ProjectID)
	return err
}

// requireOneRow turns an upsert that changed no row into notFound: the ID
// exists but belongs to another project (or, for columns, another board),
// so the upsert's DO UPDATE ... WHERE guard skipped it.
func requireOneRow(res sql.Result, notFound error) error {
	// Not tested: RowsAffected cannot fail on the SQLite driver.
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return notFound
	}
	return nil
}
