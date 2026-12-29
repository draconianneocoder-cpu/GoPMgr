// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"database/sql/driver"
	"encoding/csv"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode/utf8"

	"gopmgr/internal/debug"
	"gopmgr/internal/exportfs"
	"gopmgr/internal/exportsafe"
	"gopmgr/internal/recordid"
)

// LogAction writes a row to audit_log using SQLite's strftime() default
// for the timestamp (millisecond-precision UTC). This is the function
// the signature-event and admin workflows call.
func (db *Database) LogAction(actor, action, targetID, details string) error {
	return logAction(db.Conn, AuditAction{actor, action, targetID, details})
}

// AuditAction is one row of the plain audit log.
type AuditAction struct{ Actor, Action, TargetID, Details string }

// LogActionTx adds a row to the plain audit log inside the caller's
// transaction, so that a change and its row are stored together or not at all.
func LogActionTx(tx *sql.Tx, a AuditAction) error { return logAction(tx, a) }

func logAction(conn interface {
	Exec(query string, args ...any) (sql.Result, error)
}, a AuditAction) error {
	_, err := conn.Exec(
		`INSERT INTO audit_log(actor, action, target_id, details) VALUES (?, ?, ?, ?)`,
		a.Actor, a.Action, a.TargetID, a.Details,
	)
	if err != nil {
		// Re-wrap so callers can attribute audit-log failures via
		// debug.Report(err). Returning a plain error is also acceptable.
		return debug.Wrap(err, "AUDIT_LOG_WRITE_FAILED").ToError()
	}
	return nil
}

// AuditEventInput is the caller-supplied content for one
// tamper-evident audit event. JSON fields may be empty, in which case
// they canonicalise to JSON null.
type AuditEventInput struct {
	ProjectID             string
	EventType             string
	EntityType            string
	EntityID              string
	BeforeJSON            string
	AfterJSON             string
	UserID                string
	SessionID             string
	SignatureStatus       string
	SignatureBlobOptional string
}

// AuditEvent is one persisted hash-chain audit event.
type AuditEvent struct {
	ID                    string
	ProjectID             string
	SequenceNumber        int64
	PreviousEventHash     string
	EventHash             string
	EventType             string
	EntityType            string
	EntityID              string
	BeforeCanonicalJSON   string
	AfterCanonicalJSON    string
	UserID                string
	SessionID             string
	TimestampUTC          string
	SignatureStatus       string
	SignatureBlobOptional string
}

// AuditVerification reports whether a project's audit_events hash
// chain is intact.
type AuditVerification struct {
	ProjectID            string
	CheckedEvents        int
	Valid                bool
	FirstInvalidSequence int64
	FirstInvalidEventID  string
	FirstInvalidReason   string
	TerminalEventHash    string
}

// AppendAuditEvent canonicalises and appends one project audit event,
// chaining it to the previous event hash for that project, and adds actions to
// the plain log. All of it is on the disk when AppendAuditEvent returns, or
// none of it is written, so a caller may then release a signed file.
func (db *Database) AppendAuditEvent(in AuditEventInput, actions ...AuditAction) (AuditEvent, error) {
	ctx := context.Background()
	conn, err := db.Conn.Conn(ctx)
	if err != nil {
		return AuditEvent{}, err
	}
	defer func() { _ = conn.Close() }()
	undo, err := syncCommits(ctx, conn)
	if err != nil {
		return AuditEvent{}, err
	}
	defer undo()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return AuditEvent{}, err
	}
	// This also runs on a panic: undo and Close wait for an open transaction.
	defer func() { _ = tx.Rollback() }()

	event, err := appendAuditEventTx(tx, in)
	if err != nil {
		return AuditEvent{}, err
	}
	for _, action := range actions {
		if err := logAction(tx, action); err != nil {
			return AuditEvent{}, err
		}
	}
	if err := tx.Commit(); err != nil {
		return AuditEvent{}, err
	}
	return event, nil
}

// syncCommits makes every commit on conn reach the disk before it returns.
// Without it, a power loss can take back the last commits. macOS also needs
// fullfsync, which empties the drive's own cache. undo restores the faster
// settings of the other connections (withConnPragmas) before conn returns to
// the pool.
func syncCommits(ctx context.Context, conn *sql.Conn) (undo func(), err error) {
	undo = func() {
		if err := setSync(ctx, conn, 1, 0); err != nil {
			// The commit stands. ErrBadConn makes database/sql close conn.
			_ = conn.Raw(func(any) error { return driver.ErrBadConn })
		}
	}
	if err := setSync(ctx, conn, 2, 1); err != nil {
		undo()
		return nil, fmt.Errorf("make commits durable: %w", err)
	}
	return undo, nil
}

// setSync reads the settings back, because SQLite can ignore a pragma without
// an error.
func setSync(ctx context.Context, conn *sql.Conn, synchronous, fullfsync int) error {
	if _, err := conn.ExecContext(ctx, fmt.Sprintf("PRAGMA synchronous = %d; PRAGMA fullfsync = %d", synchronous, fullfsync)); err != nil {
		return err
	}
	var gotSynchronous, gotFullfsync int
	if err := conn.QueryRowContext(ctx, "SELECT s.synchronous, f.fullfsync FROM pragma_synchronous s, pragma_fullfsync f").
		Scan(&gotSynchronous, &gotFullfsync); err != nil {
		return err
	}
	if gotSynchronous != synchronous || gotFullfsync != fullfsync {
		return fmt.Errorf("synchronous and fullfsync are %d and %d, not %d and %d", gotSynchronous, gotFullfsync, synchronous, fullfsync)
	}
	return nil
}

func appendAuditEventTx(tx *sql.Tx, in AuditEventInput) (AuditEvent, error) {
	before, err := canonicalJSON(in.BeforeJSON)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("canonical before json: %w", err)
	}
	after, err := canonicalJSON(in.AfterJSON)
	if err != nil {
		return AuditEvent{}, fmt.Errorf("canonical after json: %w", err)
	}
	return appendRecordEventTx(tx, in, before, after)
}

// appendRecordEventTx is appendAuditEventTx for texts that are canonical
// already; it does not read in.BeforeJSON and in.AfterJSON. An empty text
// means that there is no such record.
func appendRecordEventTx(tx *sql.Tx, in AuditEventInput, before, after canonicalText) (AuditEvent, error) {
	if in.ProjectID == "" {
		return AuditEvent{}, fmt.Errorf("audit event: project_id is required")
	}
	if in.EventType == "" {
		return AuditEvent{}, fmt.Errorf("audit event: event_type is required")
	}
	if in.EntityType == "" {
		return AuditEvent{}, fmt.Errorf("audit event: entity_type is required")
	}
	if before == "" {
		before = "null"
	}
	if after == "" {
		after = "null"
	}
	if in.SignatureStatus == "" {
		in.SignatureStatus = "unsigned"
	}
	id, err := recordid.New("audit")
	if err != nil {
		return AuditEvent{}, err
	}

	var previousHash string
	var previousSeq sql.NullInt64
	row := tx.QueryRow(
		`SELECT sequence_number, event_hash
		 FROM audit_events
		 WHERE project_id = ?
		 ORDER BY sequence_number DESC
		 LIMIT 1`,
		in.ProjectID,
	)
	switch scanErr := row.Scan(&previousSeq, &previousHash); scanErr {
	case nil:
	case sql.ErrNoRows:
	default:
		return AuditEvent{}, scanErr
	}
	seq := int64(1)
	if previousSeq.Valid {
		seq = previousSeq.Int64 + 1
	}

	event := AuditEvent{
		ID:                    id,
		ProjectID:             in.ProjectID,
		SequenceNumber:        seq,
		PreviousEventHash:     previousHash,
		EventType:             in.EventType,
		EntityType:            in.EntityType,
		EntityID:              in.EntityID,
		BeforeCanonicalJSON:   string(before),
		AfterCanonicalJSON:    string(after),
		UserID:                in.UserID,
		SessionID:             in.SessionID,
		TimestampUTC:          nowTimestamp(),
		SignatureStatus:       in.SignatureStatus,
		SignatureBlobOptional: in.SignatureBlobOptional,
	}
	event.EventHash = eventHash(event)

	_, err = tx.Exec(
		`INSERT INTO audit_events(
			id, project_id, sequence_number, previous_event_hash, event_hash,
			event_type, entity_type, entity_id, before_canonical_json,
			after_canonical_json, user_id, session_id, timestamp_utc,
			signature_status, signature_blob_optional
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		event.ID, event.ProjectID, event.SequenceNumber, event.PreviousEventHash,
		event.EventHash, event.EventType, event.EntityType, event.EntityID,
		event.BeforeCanonicalJSON, event.AfterCanonicalJSON, event.UserID,
		event.SessionID, event.TimestampUTC, event.SignatureStatus,
		event.SignatureBlobOptional,
	)
	if err != nil {
		return AuditEvent{}, err
	}
	return event, nil
}

// ReadAuditChain verifies the chain when audit_events exists. A file that
// predates that table has no events. That is an empty valid chain, not an
// error, and this method does not create the table. VerifyAuditChain stays
// strict for writable opens.
func (db *Database) ReadAuditChain(projectID string) (AuditVerification, error) {
	ok, err := db.tableExists("audit_events")
	if err != nil {
		return AuditVerification{}, err
	}
	if !ok {
		return AuditVerification{ProjectID: projectID, Valid: true}, nil
	}
	return db.VerifyAuditChain(projectID)
}

// VerifyAuditChain recomputes every event hash for a project and
// checks the previous-hash links and sequence continuity.
func (db *Database) VerifyAuditChain(projectID string) (AuditVerification, error) {
	report := AuditVerification{ProjectID: projectID, Valid: true}
	err := db.visitAuditEvents(projectID, func(event AuditEvent) (bool, error) {
		report = checkAuditEvent(report, event)
		return report.Valid, nil
	})
	return report, err
}

// StreamAuditEvidence publishes each raw event to writeEvent in sequence order
// from one read cursor. Verification covers the same snapshot and keeps its
// first failure while the stream continues to preserve the remaining evidence.
func (db *Database) StreamAuditEvidence(projectID string, writeEvent func(AuditEvent) error) (AuditVerification, error) {
	report := AuditVerification{ProjectID: projectID, Valid: true}
	err := db.visitAuditEvents(projectID, func(event AuditEvent) (bool, error) {
		if report.Valid {
			report = checkAuditEvent(report, event)
		}
		return true, writeEvent(event)
	})
	return report, err
}

func checkAuditEvent(report AuditVerification, event AuditEvent) AuditVerification {
	report.CheckedEvents++
	if event.SequenceNumber != int64(report.CheckedEvents) {
		return invalidAudit(report, event, "sequence gap")
	}
	if event.PreviousEventHash != report.TerminalEventHash {
		return invalidAudit(report, event, "previous hash mismatch")
	}
	if eventHash(event) != event.EventHash && !matchesOlderHash(event) {
		return invalidAudit(report, event, "event hash mismatch")
	}
	report.TerminalEventHash = event.EventHash
	return report
}

// ListAuditEvents returns the raw hash-chain events for a project in
// sequence order without repairing or normalizing damaged rows.
func (db *Database) ListAuditEvents(projectID string) ([]AuditEvent, error) {
	var events []AuditEvent
	err := db.visitAuditEvents(projectID, func(event AuditEvent) (bool, error) {
		events = append(events, event)
		return true, nil
	})
	if err != nil {
		return nil, err
	}
	return events, nil
}

func (db *Database) visitAuditEvents(projectID string, visit func(AuditEvent) (bool, error)) error {
	rows, err := db.Conn.Query(
		`SELECT id, project_id, sequence_number, previous_event_hash, event_hash,
		        event_type, entity_type, entity_id, before_canonical_json,
		        after_canonical_json, user_id, session_id, timestamp_utc,
		        signature_status, signature_blob_optional
		 FROM audit_events
		 WHERE project_id = ?
		 ORDER BY sequence_number ASC`,
		projectID,
	)
	if err != nil {
		return err
	}
	defer func() { _ = rows.Close() }()

	for rows.Next() {
		var event AuditEvent
		if err := rows.Scan(
			&event.ID, &event.ProjectID, &event.SequenceNumber,
			&event.PreviousEventHash, &event.EventHash, &event.EventType,
			&event.EntityType, &event.EntityID, &event.BeforeCanonicalJSON,
			&event.AfterCanonicalJSON, &event.UserID, &event.SessionID,
			&event.TimestampUTC, &event.SignatureStatus,
			&event.SignatureBlobOptional,
		); err != nil {
			return err
		}
		more, err := visit(event)
		if err != nil || !more {
			return err
		}
	}
	return rows.Err()
}

func invalidAudit(report AuditVerification, event AuditEvent, reason string) AuditVerification {
	report.Valid = false
	report.FirstInvalidSequence = event.SequenceNumber
	report.FirstInvalidEventID = event.ID
	report.FirstInvalidReason = reason
	return report
}

// canonicalText is JSON in the form in which the audit history stores it: as
// canonicalJSON writes it, with the names of each object in order.
type canonicalText string

// canonicalRecord gives the canonical text of a record whose fields are texts
// and numbers. Encoding a map puts its names in order, so a record that holds
// a whole chart is encoded once and never decoded.
func canonicalRecord(fields map[string]any) (canonicalText, error) {
	var text strings.Builder
	if err := json.NewEncoder(&text).Encode(fields); err != nil {
		return "", err
	}
	return canonicalText(strings.TrimSuffix(text.String(), "\n")), nil
}

func canonicalJSON(raw string) (canonicalText, error) {
	if raw == "" {
		return "null", nil
	}
	var v any
	if err := json.Unmarshal([]byte(raw), &v); err != nil {
		return "", err
	}
	out, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return canonicalText(out), nil
}

// auditText is a text of an event under its name in the hashed JSON object.
type auditText struct{ name, value string }

// auditTexts lists an event's texts in the order in which they are hashed.
// The sequence number, the only other value, follows the first.
func auditTexts(event AuditEvent) [12]auditText {
	return [12]auditText{
		{"project_id", event.ProjectID},
		{"previous_event_hash", event.PreviousEventHash},
		{"event_type", event.EventType},
		{"entity_type", event.EntityType},
		{"entity_id", event.EntityID},
		{"before_canonical_json", event.BeforeCanonicalJSON},
		{"after_canonical_json", event.AfterCanonicalJSON},
		{"user_id", event.UserID},
		{"session_id", event.SessionID},
		{"timestamp_utc", event.TimestampUTC},
		{"signature_status", event.SignatureStatus},
		{"signature_blob_optional", event.SignatureBlobOptional},
	}
}

// eventHash is the SHA-256 of the previous event's hash and this event as a
// JSON object, exactly as encoding/json writes it. Stored chains depend on
// every byte: the names, their order and the escaping.
func eventHash(event AuditEvent) string { return hashAuditEvent(event, false) }

// matchesOlderHash reports whether the event has the hash that a GoPMgr built
// before Go 1.27 gave it, where that differs. JSON then had the escape \ufffd
// for each byte that is not valid UTF-8, and now has the character U+FFFD.
// Such bytes are possible in the path of a signed file (REL-53).
func matchesOlderHash(event AuditEvent) bool {
	for _, text := range auditTexts(event) {
		if !utf8.ValidString(text.value) {
			return hashAuditEvent(event, true) == event.EventHash
		}
	}
	return false
}

// auditHashBlock is how much of a text hashAuditEvent encodes at a time.
const auditHashBlock = 32 << 10

// hashAuditEvent computes eventHash, or its older form. The texts can be whole
// charts, so they are encoded and hashed in blocks.
func hashAuditEvent(event AuditEvent, older bool) string {
	h := sha256.New() // Writing to a hash never fails.
	var block bytes.Buffer
	encoder := json.NewEncoder(&block)
	_, _ = h.Write([]byte(event.PreviousEventHash + "{"))
	for i, text := range auditTexts(event) {
		if i > 0 {
			_, _ = h.Write([]byte(","))
		}
		_, _ = fmt.Fprintf(h, `"%s":"`, text.name)
		for value := text.value; value != ""; {
			n := textBlock(value)
			if older {
				if n = validPrefix(value[:n]); n == 0 {
					_, _ = h.Write([]byte(`\ufffd`))
					value = value[1:]
					continue
				}
			}
			block.Reset()
			_ = encoder.Encode(value[:n]) // A string always encodes.
			encoded := block.Bytes()
			_, _ = h.Write(encoded[1 : len(encoded)-2]) // Without the quotes and the line break.
			value = value[n:]
		}
		_, _ = h.Write([]byte(`"`))
		if i == 0 {
			_, _ = fmt.Fprintf(h, `,"sequence_number":%d`, event.SequenceNumber)
		}
	}
	_, _ = h.Write([]byte("}"))
	return hex.EncodeToString(h.Sum(nil))
}

// validPrefix is the length of s before its first byte that is not valid UTF-8.
func validPrefix(s string) int {
	for i, r := range s {
		if r == utf8.RuneError {
			if _, size := utf8.DecodeRuneInString(s[i:]); size == 1 {
				return i
			}
		}
	}
	return len(s)
}

// textBlock is the length of s's first block. It ends before a character that
// would cross the limit. Bytes that form no character are encoded one by one,
// so a block can end anywhere among them.
func textBlock(s string) int {
	if len(s) <= auditHashBlock {
		return len(s)
	}
	for n := auditHashBlock; n > auditHashBlock-utf8.UTFMax; n-- {
		if utf8.RuneStart(s[n]) {
			return n
		}
	}
	return auditHashBlock
}

// ExportAuditCSV dumps the audit_log table to a CSV file at the given
// path. Used by the `--export-audit` CLI flag.
func (db *Database) ExportAuditCSV(path string) error {
	destination, err := db.ResolveExportDestination(path)
	if err != nil {
		return err
	}
	return exportfs.WriteNewPrivateStream(destination, func(f *os.File) error {
		present, err := db.tableExists("audit_log")
		if err != nil {
			return err
		}
		var rows *sql.Rows
		if present {
			rows, err = db.Conn.Query(`SELECT id, ts, actor, action, target_id, details FROM audit_log ORDER BY id ASC`)
			if err != nil {
				return err
			}
			// Rows.Err reports errors at EOF. On an early return, preserve
			// the scan or write error while releasing the cursor.
			defer func() { _ = rows.Close() }()
		}

		w := csv.NewWriter(f)

		if err := w.Write([]string{"id", "ts", "actor", "action", "target_id", "details"}); err != nil {
			return err
		}

		for rows != nil && rows.Next() {
			var (
				id                                 int64
				ts, actor, action, target, details string
			)
			if err := rows.Scan(&id, &ts, &actor, &action, &target, &details); err != nil {
				return err
			}
			// actor/action/target/details carry user-controlled text (usernames,
			// project and document names), so neutralize them against formula
			// injection (CWE-1236). id and ts are app-generated.
			if err := w.Write([]string{
				fmt.Sprintf("%d", id), ts,
				exportsafe.Cell(actor), exportsafe.Cell(action),
				exportsafe.Cell(target), exportsafe.Cell(details),
			}); err != nil {
				return err
			}
		}
		if rows != nil {
			if err := rows.Err(); err != nil {
				return err
			}
		}
		w.Flush()
		return w.Error()
	})
}
