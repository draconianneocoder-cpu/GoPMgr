// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
	"gopmgr/internal/debug"
	"gopmgr/internal/documents"
	"gopmgr/internal/exportfs"
	"gopmgr/internal/signing"
)

// =========================================================
// V1 settings (kept for compat with the V1 Settings panel)
// =========================================================

func (a *App) GetSettings() (db.UserSettings, error) {
	d := a.requireDB()
	if d == nil {
		return db.UserSettings{}, errors.New("no project open")
	}
	return d.GetSettings()
}

// SaveSettings stores the project's export and signing settings, opened as
// base, and returns all settings as stored. A save from an older state is
// refused with db.ErrRecordChanged. The document font and the Software-Dev
// Pack switch are left as stored: SetDefaultFont and SetAgileEnabled set them.
func (a *App) SaveSettings(s, base db.UserSettings) (db.UserSettings, error) {
	d := a.requireDB()
	if d == nil {
		return db.UserSettings{}, errors.New("no project open")
	}
	if s.TimestampEnabled && s.SignatureMethod != db.SignatureMethodPAdES {
		return db.UserSettings{}, errors.New("RFC 3161 timestamping is available only for PAdES signatures")
	}
	if _, err := signing.PrepareTimestamp(timestampConfigForSettings(s)); err != nil {
		return db.UserSettings{}, fmt.Errorf("validate PAdES timestamp settings: %w", err)
	}
	return d.UpdateSettings(s, base)
}

// timestampConfigForSettings is the single mapping from the persisted project
// model into the signing domain. Keeping it here prevents UI, validation, and
// export code from gradually assigning different meanings to the same fields.
func timestampConfigForSettings(s db.UserSettings) signing.TimestampConfig {
	return signing.TimestampConfig{
		Enabled:           s.TimestampEnabled,
		Endpoint:          s.TSAEndpoint,
		PolicyOID:         s.TSAPolicyOID,
		TrustRootCertPath: s.TSARootCertPath,
	}
}

func (a *App) ResetProjectSettings() (db.UserSettings, error) {
	d := a.requireDB()
	if d == nil {
		return db.UserSettings{}, errors.New("no project open")
	}
	defaults := db.DefaultUserSettings()
	if err := d.SaveSettings(defaults); err != nil {
		return db.UserSettings{}, err
	}
	agile.PackEnabled.Store(defaults.AgileEnabled)
	documents.UseFont(nil, "")
	return defaults, nil
}

type auditVerificationReportFile struct {
	ProjectID            string `json:"project_id"`
	GeneratedAtUTC       string `json:"generated_at_utc"`
	CheckedEvents        int    `json:"checked_events"`
	Valid                bool   `json:"valid"`
	FirstInvalidSequence int64  `json:"first_invalid_sequence,omitempty"`
	FirstInvalidEventID  string `json:"first_invalid_event_id,omitempty"`
	FirstInvalidReason   string `json:"first_invalid_reason,omitempty"`
	TerminalEventHash    string `json:"terminal_event_hash,omitempty"`
}

type auditRepairEvidenceEventFile struct {
	ID                    string `json:"id"`
	ProjectID             string `json:"project_id"`
	SequenceNumber        int64  `json:"sequence_number"`
	PreviousEventHash     string `json:"previous_event_hash"`
	EventHash             string `json:"event_hash"`
	EventType             string `json:"event_type"`
	EntityType            string `json:"entity_type"`
	EntityID              string `json:"entity_id"`
	BeforeCanonicalJSON   string `json:"before_canonical_json"`
	AfterCanonicalJSON    string `json:"after_canonical_json"`
	UserID                string `json:"user_id"`
	SessionID             string `json:"session_id"`
	TimestampUTC          string `json:"timestamp_utc"`
	SignatureStatus       string `json:"signature_status"`
	SignatureBlobOptional string `json:"signature_blob_optional,omitempty"`
	SignatureBlobLength   int    `json:"signature_blob_length"`
}

type auditRepairEvidenceFile struct {
	ProjectID      string                      `json:"project_id"`
	GeneratedAtUTC string                      `json:"generated_at_utc"`
	Verification   auditVerificationReportFile `json:"verification"`
}

// ExportAuditVerificationReport writes a private JSON artifact describing
// the current project's tamper-evident audit-chain verification result.
func (a *App) ExportAuditVerificationReport() (string, error) {
	d := a.requireDB()
	u := a.requireUser()
	if d == nil || u == nil {
		return "", errors.New("not signed in or no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return "", err
	}
	verification, err := d.VerifyAuditChain(proj.ID)
	if err != nil {
		return "", err
	}
	report := auditVerificationReportFile{
		ProjectID:            verification.ProjectID,
		GeneratedAtUTC:       time.Now().UTC().Format(time.RFC3339Nano),
		CheckedEvents:        verification.CheckedEvents,
		Valid:                verification.Valid,
		FirstInvalidSequence: verification.FirstInvalidSequence,
		FirstInvalidEventID:  verification.FirstInvalidEventID,
		FirstInvalidReason:   verification.FirstInvalidReason,
		TerminalEventHash:    verification.TerminalEventHash,
	}
	bytes, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return "", err
	}
	path, err := a.selectExportDestination(
		filepath.Join(u.DataDir, "exports"),
		fmt.Sprintf("%s-audit-verification-%s.json", sanitizeFilename(proj.Name), time.Now().UTC().Format("20060102-150405")),
		".json", "Export audit verification report",
	)
	if err != nil {
		return "", err
	}
	if err := writeNewPrivateExport(path, bytes); err != nil {
		return "", err
	}
	return path, nil
}

// ExportAuditRepairEvidence preserves the current raw audit_events rows
// beside their verification result. It intentionally does not mutate or
// repair the project database.
func (a *App) ExportAuditRepairEvidence() (string, error) {
	a.mu.RLock()
	d, u, epoch := a.db, a.user, a.epoch
	a.mu.RUnlock()
	if d == nil || u == nil {
		return "", errors.New("not signed in or no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return "", err
	}
	path, err := a.selectExportDestination(
		filepath.Join(u.DataDir, "exports"),
		fmt.Sprintf("%s-audit-repair-evidence-%s.json", sanitizeFilename(proj.Name), time.Now().UTC().Format("20060102-150405")),
		".json", "Export audit repair evidence",
	)
	if err != nil {
		return "", err
	}
	checkProject := func() error {
		a.mu.RLock()
		defer a.mu.RUnlock()
		if a.epoch != epoch {
			return errSessionChanged
		}
		if a.db != d {
			return errors.New("the open project changed while this export was in progress; try again")
		}
		return nil
	}
	if err := checkProject(); err != nil {
		return "", err
	}
	if err := exportfs.WriteNewPrivateStream(path, func(f *os.File) error {
		if err := writeAuditRepairEvidence(f, d, proj.ID, time.Now().UTC()); err != nil {
			return err
		}
		return checkProject()
	}); err != nil {
		return "", err
	}
	return path, nil
}

func writeAuditRepairEvidence(w io.Writer, d *db.Database, projectID string, generatedAt time.Time) error {
	if _, err := io.WriteString(w, "{\n  \"events\": ["); err != nil {
		return err
	}
	first := true
	verification, err := d.StreamAuditEvidence(projectID, func(event db.AuditEvent) error {
		row, err := json.MarshalIndent(auditRepairEvidenceEventFile{
			ID:                    event.ID,
			ProjectID:             event.ProjectID,
			SequenceNumber:        event.SequenceNumber,
			PreviousEventHash:     event.PreviousEventHash,
			EventHash:             event.EventHash,
			EventType:             event.EventType,
			EntityType:            event.EntityType,
			EntityID:              event.EntityID,
			BeforeCanonicalJSON:   event.BeforeCanonicalJSON,
			AfterCanonicalJSON:    event.AfterCanonicalJSON,
			UserID:                event.UserID,
			SessionID:             event.SessionID,
			TimestampUTC:          event.TimestampUTC,
			SignatureStatus:       event.SignatureStatus,
			SignatureBlobOptional: event.SignatureBlobOptional,
			SignatureBlobLength:   len(event.SignatureBlobOptional),
		}, "    ", "  ")
		if err != nil {
			return err
		}
		separator := ",\n    "
		if first {
			separator = "\n    "
			first = false
		}
		if _, err := io.WriteString(w, separator); err != nil {
			return err
		}
		if _, err := w.Write(row); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return err
	}
	stamp := generatedAt.Format(time.RFC3339Nano)
	summary, err := json.MarshalIndent(auditRepairEvidenceFile{
		ProjectID:      projectID,
		GeneratedAtUTC: stamp,
		Verification: auditVerificationReportFile{
			ProjectID:            verification.ProjectID,
			GeneratedAtUTC:       stamp,
			CheckedEvents:        verification.CheckedEvents,
			Valid:                verification.Valid,
			FirstInvalidSequence: verification.FirstInvalidSequence,
			FirstInvalidEventID:  verification.FirstInvalidEventID,
			FirstInvalidReason:   verification.FirstInvalidReason,
			TerminalEventHash:    verification.TerminalEventHash,
		},
	}, "", "  ")
	if err != nil {
		return err
	}
	if !first {
		if _, err := io.WriteString(w, "\n  "); err != nil {
			return err
		}
	}
	// The summary follows the array so verification and exported rows
	// can share one cursor. JSON field names and values stay the same.
	_, err = fmt.Fprintf(w, "],%s", summary[1:])
	return err
}

// SecureArchive writes a backup of the open project next to it and returns
// the backup's path. includeSigningCert adds the project's signing
// certificate file, which holds the private signing key; the frontend
// passes true only when the user ticked that option for this backup.
func (a *App) SecureArchive(projectPath string, includeSigningCert bool) (string, error) {
	// Confine to the user's own projects folder before archiving, so the
	// backup is always written next to a project the caller actually owns.
	clean, s, err := a.projectPathFor(projectPath)
	if err != nil {
		return "", err
	}
	// The archive is of the open project, written next to clean: both must
	// belong to the session whose folder clean was confined to.
	sessionGap("secure archive")
	a.mu.RLock()
	svc := a.adminSvc
	changed := a.epoch != s.epoch
	matchesOpen := samePath(a.dbPath, clean)
	a.mu.RUnlock()
	if changed {
		return "", errSessionChanged
	}
	if svc == nil {
		return "", errors.New("no project open")
	}
	if !matchesOpen {
		return "", errors.New("project to back up is not the open project")
	}
	path, err := svc.SecureArchive(clean, includeSigningCert)
	// Capture the structured report (if any) for GenerateBugReport before
	// it collapses to a plain string on the way to the frontend.
	return path, debug.Capture(err)
}
