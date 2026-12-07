// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package admin implements the Administrative Pack workflows: document
// control, secure archiving, and signature-event logging.
package admin

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/debug"
)

// Service is the entry point for admin-pack workflows. Construct one
// per project using NewService.
type Service struct {
	DB *db.Database
}

// NewService binds an admin service to a database handle.
func NewService(d *db.Database) *Service { return &Service{DB: d} }

// SecureArchive creates a .pmba bundle next to the project file and
// returns its path.
//
// The project's signing certificate file is a PKCS#12 bundle holding the
// private signing key. It goes into the archive only when
// includeSigningCert is true, which the caller sets only on the user's
// explicit request (owner decision 2026-11-11); a restore never needs it,
// because restore clears the signing settings. When it is included, the
// audit record says so.
func (s *Service) SecureArchive(projectPath string, includeSigningCert bool) (string, error) {
	settings, err := s.DB.GetSettings()
	if err != nil {
		return "", debug.Wrap(err, "ARCHIVE_SETTINGS_LOAD_FAILED").ToError()
	}

	timestamp := time.Now().UTC().Format("20060102-150405")
	// "GoPMgr_Archive_" (renamed 2026-08-04 from "PMForge_Archive_") is
	// generated fresh on every call and nothing reads it back — unlike
	// .pmforge/the PMForge data-root directory/project.pmforge, which name
	// state that already exists on disk and need compatibility handling,
	// this prefix was a pure branding rename with no old files to keep
	// opening. A user's backups folder may now contain both
	// "PMForge_Archive_*" (pre-rename) and "GoPMgr_Archive_*" (post-rename)
	// files; both are just archives named by creation time, so this is
	// cosmetic, not a compatibility break.
	backupName := filepath.Join(filepath.Dir(projectPath), fmt.Sprintf("GoPMgr_Archive_%s.pmba", timestamp))

	certs := []string{}
	if includeSigningCert && settings.CertPath != "" {
		certs = append(certs, settings.CertPath)
	}

	if err := s.DB.CreateArchivalBundle(backupName, certs); err != nil {
		report := debug.Wrap(err, "ARCHIVAL_BUNDLE_ERROR")
		_ = s.DB.LogAction("System", "ARCHIVE_FAILED", projectPath, report.Message)
		// %w on report.ToError(), not %s on report.Message: preserves the
		// structured report through errors.As/debug.Report so it can reach
		// GenerateBugReport's diagnostics section. The visible string is
		// unchanged — report.ToError().Error() is report.Message.
		return "", fmt.Errorf("security backup failed: %w", report.ToError())
	}

	detail := backupName
	if len(certs) > 0 {
		detail += " (signing certificate included)"
	}
	if err := s.DB.LogAction("System", "ARCHIVE_CREATED", projectPath, detail); err != nil {
		// removeErr's branch is accepted as untested, not merely
		// uncovered: unlink permission is governed by the parent
		// directory, and making that directory non-writable would also
		// block CreateArchivalBundle above from creating backupName in
		// the first place, so no single directory permission reaches
		// this line without also short-circuiting the test before it
		// gets here.
		if removeErr := os.Remove(backupName); removeErr != nil && !os.IsNotExist(removeErr) {
			return "", fmt.Errorf("archive audit failed: %w; remove unaudited archive: %v", err, removeErr) //nolint:errorlint // the removal failure is reported, not wrapped: callers match the audit error
		}
		return "", fmt.Errorf("archive audit failed: %w", err)
	}
	return backupName, nil
}

// LogSignatureEvent records the outcome of a digital-signature attempt
// against a document. Never fails the caller: it has no return value,
// and audit-write failures are logged (via debug.Wrap) rather than
// propagated, since signature outcomes must not fail the caller's
// broader workflow just because the audit write failed.
func (s *Service) LogSignatureEvent(docID string, success bool, err error) {
	status := "SUCCESS"
	details := "Digital signature applied successfully."
	if !success {
		status = "FAILED"
		details = fmt.Sprintf("Signature failed: %v", err)
		debug.Wrap(err, "PDF_SIGNATURE_ERROR") // logs to the persistent log file as a side effect
	}
	_ = s.DB.LogAction("System", "SIGNATURE_EVENT", docID, fmt.Sprintf("[%s] %s", status, details))
	s.logSignatureCheckpoint(docID, status, details)
}

// LogDocumentSignatureOutcome records a concrete signature status in the
// tamper-evident audit trail. It is used for non-PAdES signature modes such as
// detached GnuPG signatures where the signature artifact is a sidecar file.
func (s *Service) LogDocumentSignatureOutcome(docID, signatureStatus, details, signatureBlob string) {
	if signatureStatus == "" {
		signatureStatus = "unsigned"
	}
	if details == "" {
		details = "Document signature outcome recorded."
	}
	_ = s.DB.LogAction("System", "SIGNATURE_EVENT", docID, fmt.Sprintf("[%s] %s", signatureStatus, details))
	s.logSignatureCheckpointWithStatus(docID, signatureStatus, details, signatureBlob)
}

func (s *Service) logSignatureCheckpoint(docID, status, details string) {
	signatureStatus := "signed"
	if status != "SUCCESS" {
		signatureStatus = "failed"
	}
	s.logSignatureCheckpointWithStatus(docID, signatureStatus, details, "")
}

func (s *Service) logSignatureCheckpointWithStatus(docID, signatureStatus, details, signatureBlob string) {
	doc, err := s.DB.GetDocument(docID)
	if err != nil {
		debug.Wrap(err, "SIGNATURE_AUDIT_DOCUMENT_LOOKUP_FAILED")
		return
	}
	// All three fields are plain strings, and json.Marshal on a struct of
	// only string fields cannot fail (invalid UTF-8 is replaced, not
	// rejected) — this is safe to leave unchecked only as long as every
	// field stays a string; a future field of type any/map[string]any
	// would reintroduce a real error path here.
	payload, _ := json.Marshal(struct {
		DocumentID string `json:"document_id"`
		Status     string `json:"status"`
		Details    string `json:"details"`
	}{
		DocumentID: docID,
		Status:     signatureStatus,
		Details:    details,
	})
	if _, err := s.DB.AppendAuditEvent(db.AuditEventInput{
		ProjectID:             doc.ProjectID,
		EventType:             "document.signature",
		EntityType:            "document",
		EntityID:              doc.ID,
		AfterJSON:             string(payload),
		SignatureStatus:       signatureStatus,
		SignatureBlobOptional: signatureBlob,
	}); err != nil {
		debug.Wrap(err, "SIGNATURE_AUDIT_EVENT_FAILED")
	}
}
