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

// RecordSignature adds the signature of a document to both audit logs. A signed
// file may be released only after it succeeds. artifact is the name of the
// signed file, or of its separate signature file.
func (s *Service) RecordSignature(docID, status, details, artifact string) error {
	// The tamper-evident trail comes first, so that the plain log never names
	// a signature that is missing there.
	if err := s.appendSignatureEvent(docID, status, details, artifact); err != nil {
		return err
	}
	return s.DB.LogAction("System", "SIGNATURE_EVENT", docID, fmt.Sprintf("[%s] %s", status, details))
}

// LogSignatureFailure records that a document was not signed, or that its
// signed file was not written. There is nothing to hold back here, so a
// refused entry is only reported to the application log.
func (s *Service) LogSignatureFailure(docID string, cause error) {
	debug.Wrap(cause, "PDF_SIGNATURE_ERROR") // Logs as a side effect.
	details := fmt.Sprintf("Signature failed: %v", cause)
	if err := s.appendSignatureEvent(docID, "failed", details, ""); err != nil {
		debug.Wrap(err, "SIGNATURE_AUDIT_EVENT_FAILED")
	}
	_ = s.DB.LogAction("System", "SIGNATURE_EVENT", docID, "[FAILED] "+details) // It logs its own errors.
}

func (s *Service) appendSignatureEvent(docID, status, details, artifact string) error {
	doc, err := s.DB.GetDocument(docID)
	if err != nil {
		return err
	}
	payload, err := json.Marshal(struct {
		DocumentID string `json:"document_id"`
		Status     string `json:"status"`
		Details    string `json:"details"`
	}{docID, status, details})
	if err != nil {
		return err
	}
	_, err = s.DB.AppendAuditEvent(db.AuditEventInput{
		ProjectID:             doc.ProjectID,
		EventType:             "document.signature",
		EntityType:            "document",
		EntityID:              doc.ID,
		AfterJSON:             string(payload),
		SignatureStatus:       status,
		SignatureBlobOptional: artifact,
	})
	return err
}
