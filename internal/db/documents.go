// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"sort"

	"gopmgr/internal/recordid"
)

// Document is one entry in the unified `documents` table.
//
// Version monotonically increases on every save. Status moves through
// "draft" → "review" → "approved" → "archived" but is enforced at the
// application layer; the database accepts any string so callers can
// add custom states without a migration.
type Document struct {
	ID         string `json:"id"`
	ProjectID  string `json:"project_id"`
	Kind       string `json:"kind"`
	Title      string `json:"title"`
	Content    string `json:"content"` // JSON string
	TemplateID string `json:"template_id"`
	Version    int    `json:"version"`
	Status     string `json:"status"`
	// RFC3339Nano strings (server-managed); see the note on db.Chart for why
	// these are strings rather than time.Time (Wails empty-string round-trip).
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ErrNoDocument is returned when GetDocument can't find the ID.
var ErrNoDocument = errors.New("db: document not found")

// ValidDocumentStatuses lists the canonical lifecycle values.
var ValidDocumentStatuses = []string{"draft", "review", "approved", "archived"}

// SaveDocument inserts or updates a document. On update, version is
// bumped automatically. It does not ask which stored version d was made from;
// saves from a screen use UpdateDocument.
func (db *Database) SaveDocument(d Document) (Document, error) {
	return db.saveDocument(d, false)
}

// UpdateDocument saves a stored document, made from the version that
// d.Version names. ErrRecordChanged means that another save replaced it.
func (db *Database) UpdateDocument(d Document) (Document, error) {
	return db.saveDocument(d, true)
}

func (db *Database) saveDocument(d Document, checked bool) (Document, error) {
	based := d.Version
	// generated records whether this save creates a record under a new ID;
	// such a create must not update an existing record (BL-2).
	generated := d.ID == ""
	if generated {
		id, err := recordid.New("doc")
		if err != nil {
			return Document{}, fmt.Errorf("generate document id: %w", err)
		}
		d.ID = id
	}
	if d.Content == "" {
		d.Content = "{}"
	}
	if d.Status == "" {
		d.Status = "draft"
	}
	if d.Version == 0 {
		d.Version = 1
	}

	tx, err := db.Conn.Begin()
	if err != nil {
		return Document{}, err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getDocumentTx(tx, d.ID)
	isCreate := false
	if errors.Is(err, ErrNoDocument) {
		isCreate = true
	} else if err != nil {
		return Document{}, err
	}
	if generated && !isCreate {
		return Document{}, ErrGeneratedIDCollision
	}
	if checked {
		if isCreate || before.ProjectID != d.ProjectID {
			return Document{}, RecordDeleted("document", ErrNoDocument)
		}
		if based != before.Version {
			if d.Kind == before.Kind && d.Title == before.Title && d.Content == before.Content &&
				d.TemplateID == before.TemplateID && d.Status == before.Status {
				return before, nil
			}
			return Document{}, RecordChanged("document")
		}
	}
	now := captureTimestamp()

	_, err = tx.Exec(`
		INSERT INTO documents (id, project_id, kind, title, content, template_id, version, status, created_at, updated_at, created_at_unixnano, updated_at_unixnano)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			kind                = excluded.kind,
			title               = excluded.title,
			content             = excluded.content,
			template_id         = excluded.template_id,
			version             = documents.version + 1,
			status              = excluded.status,
			updated_at          = excluded.updated_at,
			updated_at_unixnano = excluded.updated_at_unixnano
	`,
		d.ID, d.ProjectID, d.Kind, d.Title, d.Content, d.TemplateID,
		d.Version, d.Status, now.text, now.text, now.unixNano, now.unixNano,
	)
	if err != nil {
		return Document{}, err
	}
	after, err := getDocumentTx(tx, d.ID)
	if err != nil {
		return Document{}, err
	}
	beforeJSON := ""
	eventType := "document.create"
	if !isCreate {
		beforeJSON, err = documentAuditJSON(before)
		if err != nil {
			return Document{}, err
		}
		eventType = "document.update"
	}
	afterJSON, err := documentAuditJSON(after)
	if err != nil {
		return Document{}, err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  after.ProjectID,
		EventType:  eventType,
		EntityType: "document",
		EntityID:   after.ID,
		BeforeJSON: beforeJSON,
		AfterJSON:  afterJSON,
	}); err != nil {
		return Document{}, err
	}
	if after.Status == "approved" && (isCreate || before.Status != "approved") {
		approved, err := canonicalJSON(afterJSON)
		if err != nil {
			return Document{}, err
		}
		if _, err = appendApprovalCheckpointTx(tx, after.ProjectID, "document", after.ID, "document_status_approved", approved); err != nil {
			return Document{}, err
		}
	}
	if err = tx.Commit(); err != nil {
		return Document{}, err
	}
	return after, nil
}

// GetDocument fetches one document by ID.
func (db *Database) GetDocument(id string) (Document, error) {
	row := db.Conn.QueryRow(`
		SELECT id, project_id, kind, title, content, template_id, version, status, created_at, updated_at
		FROM documents WHERE id = ?
	`, id)
	return scanDocument(row)
}

// ListDocuments returns every document in a project. Pass kind == ""
// to list all kinds.
func (db *Database) ListDocuments(projectID, kind string) ([]Document, error) {
	present, err := db.columnSet("documents")
	if err != nil || len(present) == 0 {
		return nil, err
	}
	_, numericOrder := present["updated_at_unixnano"]
	rows, err := db.queryDocumentList(projectID, kind, "id, project_id, kind, title, content, template_id, version, status, created_at, updated_at", numericOrder)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []Document
	for rows.Next() {
		d, err := scanDocument(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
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

// DocumentSummary holds what a list of documents shows, and not the content.
type DocumentSummary struct {
	ID        string `json:"id"`
	Kind      string `json:"kind"`
	Title     string `json:"title"`
	Version   int    `json:"version"`
	Status    string `json:"status"`
	UpdatedAt string `json:"updated_at"`
}

// ListDocumentSummaries lists what ListDocuments does, in the same order,
// without reading the documents' content.
func (db *Database) ListDocumentSummaries(projectID, kind string) ([]DocumentSummary, error) {
	present, err := db.columnSet("documents")
	if err != nil || len(present) == 0 {
		return nil, err
	}
	_, numericOrder := present["updated_at_unixnano"]
	rows, err := db.queryDocumentList(projectID, kind, "id, kind, title, version, status, updated_at", numericOrder)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()

	var out []DocumentSummary
	for rows.Next() {
		var d DocumentSummary
		if err := rows.Scan(&d.ID, &d.Kind, &d.Title, &d.Version, &d.Status, &d.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, d)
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

// columns comes only from the caller's fixed projection.
func (db *Database) queryDocumentList(projectID, kind, columns string, numericOrder bool) (*sql.Rows, error) {
	query := "SELECT " + columns + " FROM documents WHERE project_id = ?"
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

// DeleteDocument removes a document by ID and adds actions to the plain audit
// log in the same transaction. An unknown ID is a no-op, and is not logged.
func (db *Database) DeleteDocument(id string, actions ...AuditAction) error {
	tx, err := db.Conn.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	before, err := getDocumentTx(tx, id)
	if errors.Is(err, ErrNoDocument) {
		return tx.Commit()
	}
	if err != nil {
		return err
	}
	if _, err = tx.Exec(`DELETE FROM documents WHERE id = ?`, id); err != nil {
		return err
	}
	beforeJSON, err := documentAuditJSON(before)
	if err != nil {
		return err
	}
	if _, err = appendAuditEventTx(tx, AuditEventInput{
		ProjectID:  before.ProjectID,
		EventType:  "document.delete",
		EntityType: "document",
		EntityID:   before.ID,
		BeforeJSON: beforeJSON,
	}); err != nil {
		return err
	}
	for _, action := range actions {
		if err := logAction(tx, action); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func getDocumentTx(tx *sql.Tx, id string) (Document, error) {
	row := tx.QueryRow(`
		SELECT id, project_id, kind, title, content, template_id, version, status, created_at, updated_at
		FROM documents WHERE id = ?
	`, id)
	return scanDocument(row)
}

func documentAuditJSON(d Document) (string, error) {
	data, err := json.Marshal(d)
	if err != nil {
		return "", err
	}
	return string(data), nil
}

func scanDocument(row interface {
	Scan(dest ...interface{}) error
}) (Document, error) {
	var (
		d                Document
		created, updated string
	)
	err := row.Scan(
		&d.ID, &d.ProjectID, &d.Kind, &d.Title, &d.Content, &d.TemplateID,
		&d.Version, &d.Status, &created, &updated,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Document{}, ErrNoDocument
	}
	if err != nil {
		return Document{}, err
	}
	d.CreatedAt = created
	d.UpdatedAt = updated
	return d, nil
}
