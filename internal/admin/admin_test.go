// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package admin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"gopmgr/internal/db"
	"gopmgr/internal/debug"
)

func newAdminTestDB(t *testing.T) *db.Database {
	t.Helper()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "admin.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})
	return d
}

func TestNewService_ReturnsNonNil(t *testing.T) {
	d := newAdminTestDB(t)
	s := NewService(d)
	if s == nil {
		t.Fatal("NewService returned nil")
		return
	}
	if s.DB != d {
		t.Error("NewService did not store the provided Database")
	}
}

// The absence-check in TestSecureArchiveRemovesArchiveWhenCreatedAuditLogFails
// below globs for "GoPMgr_Archive_*.pmba" but only ever asserts zero
// matches, on a path where SecureArchive is expected to fail and clean up
// after itself. It never exercises the success path, so nothing today
// positively pins the "GoPMgr_Archive_" prefix the way root_dir_test.go,
// project_path_confinement_test.go, and backup_test.go pin the other
// persistence-boundary literals. This test closes that gap by asserting the
// literal against a real archive SecureArchive wrote.
//
// Renamed 2026-08-04 from "PMForge_Archive_" to "GoPMgr_Archive_" alongside
// workflow.go's SecureArchive: this prefix is generated fresh on every call
// and nothing reads it back, so — unlike the other frozen literals — it was
// a pure rename with no dual-read compatibility to preserve.
func TestSecureArchiveUsesGoPMgrArchivePrefix(t *testing.T) {
	d := newAdminTestDB(t)
	workDir := t.TempDir()
	t.Chdir(workDir)

	s := NewService(d)
	backupPath, err := s.SecureArchive(d.Path, false)
	if err != nil {
		t.Fatalf("SecureArchive: %v", err)
	}

	if got := filepath.Base(backupPath); !strings.HasPrefix(got, "GoPMgr_Archive_") {
		t.Fatalf("archive filename = %q, want prefix %q", got, "GoPMgr_Archive_")
	}
}

// TestSecureArchive_PropagatesSettingsLoadError forces GetSettings to
// fail by closing the DB first. db.Database.Close is safe to call
// twice (confirmed directly: sql.DB.Close is idempotent), so this
// doesn't conflict with newAdminTestDB's own t.Cleanup(d.Close).
func TestSecureArchive_PropagatesSettingsLoadError(t *testing.T) {
	d := newAdminTestDB(t)
	if err := d.Close(); err != nil {
		t.Fatalf("close db: %v", err)
	}

	s := NewService(d)
	if _, err := s.SecureArchive(d.Path, false); err == nil || !strings.Contains(err.Error(), "ARCHIVE_SETTINGS_LOAD_FAILED") {
		t.Fatalf("SecureArchive() error = %v, want ARCHIVE_SETTINGS_LOAD_FAILED", err)
	}
}

// TestSecureArchive_PropagatesCertBundlingError covers two branches in
// one test: settings.CertPath != "" (a saved cert path is included in
// the archive) and CreateArchivalBundle's own error path, forced the
// same way internal/db/backup_test.go's
// TestCreateArchivalBundleDoesNotPublishPartialArchiveOnBundleFailure
// does -- point CertPath at a directory, which os.ReadFile (used to
// read the cert bytes) rejects.
func TestSecureArchive_PropagatesCertBundlingError(t *testing.T) {
	d := newAdminTestDB(t)
	workDir := t.TempDir()
	t.Chdir(workDir)

	certDir := filepath.Join(workDir, "not-a-cert-file")
	if err := os.Mkdir(certDir, 0o700); err != nil {
		t.Fatalf("mkdir cert path: %v", err)
	}
	if err := d.SaveSettings(db.UserSettings{CertPath: certDir}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	s := NewService(d)
	if _, err := s.SecureArchive(d.Path, true); err == nil || !strings.Contains(err.Error(), "security backup failed") {
		t.Fatalf("SecureArchive() error = %v, want cert bundling failure", err)
	}
}

// TestSecureArchive_CertBundlingError_PreservesStructuredReport pins the
// %w-not-%s fix in workflow.go's ARCHIVAL_BUNDLE_ERROR branch: before that
// fix, this error was rebuilt via fmt.Errorf("...: %s", report.Message),
// which discards the Unwrap chain and makes debug.Report(err) return
// false for the one branch that covers every debug.Wrap call site inside
// CreateArchivalBundle (internal/db/backup.go). Same failure injection as
// TestSecureArchive_PropagatesCertBundlingError above; this test adds the
// debug.Report assertion that test doesn't make.
func TestSecureArchive_CertBundlingError_PreservesStructuredReport(t *testing.T) {
	d := newAdminTestDB(t)
	workDir := t.TempDir()
	t.Chdir(workDir)

	certDir := filepath.Join(workDir, "not-a-cert-file")
	if err := os.Mkdir(certDir, 0o700); err != nil {
		t.Fatalf("mkdir cert path: %v", err)
	}
	if err := d.SaveSettings(db.UserSettings{CertPath: certDir}); err != nil {
		t.Fatalf("SaveSettings: %v", err)
	}

	s := NewService(d)
	_, err := s.SecureArchive(d.Path, true)
	if err == nil {
		t.Fatal("SecureArchive: want a cert bundling error, got nil")
	}

	report, ok := debug.Report(err)
	if !ok {
		t.Fatal("debug.Report(err) returned false: the structured ErrorReport did not survive workflow.go's error rewrap")
	}
	if report.Context != "ARCHIVAL_BUNDLE_ERROR" {
		t.Errorf("Context: got %q, want %q", report.Context, "ARCHIVAL_BUNDLE_ERROR")
	}
	if report.Stack == "" {
		t.Error("Stack: got empty, want a captured stack trace")
	}
}

func TestSecureArchiveRemovesArchiveWhenCreatedAuditLogFails(t *testing.T) {
	d := newAdminTestDB(t)
	workDir := t.TempDir()
	t.Chdir(workDir)

	_, err := d.Conn.Exec(`
		CREATE TRIGGER block_archive_created_audit
		BEFORE INSERT ON audit_log
		WHEN NEW.action = 'ARCHIVE_CREATED'
		BEGIN
			SELECT RAISE(ABORT, 'archive audit unavailable');
		END;
	`)
	if err != nil {
		t.Fatalf("create audit trigger: %v", err)
	}

	s := NewService(d)
	if _, err := s.SecureArchive(d.Path, false); err == nil || !strings.Contains(err.Error(), "AUDIT_LOG_WRITE_FAILED") {
		t.Fatalf("SecureArchive error = %v, want audit write failure", err)
	}

	matches, err := filepath.Glob(filepath.Join(workDir, "GoPMgr_Archive_*.pmba"))
	if err != nil {
		t.Fatalf("glob archive output: %v", err)
	}
	if len(matches) != 0 {
		t.Fatalf("unaudited archive was left behind: %v", matches)
	}
}

// RecordSignature decides whether a signed file may be released, so a refusal by
// either log must reach the caller.
func TestRecordSignature(t *testing.T) {
	for _, tc := range []struct {
		name, refuse   string
		events, logged []string
	}{
		{"recorded", "", []string{"gpg_signed charter.pdf.asc Signature created."}, []string{"[gpg_signed] Signature created."}},
		{"trail refuses", "audit_events", nil, nil},
		{"log refuses", "audit_log", nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, doc := newSignedDocument(t)
			if tc.refuse != "" {
				refuseInserts(t, d, tc.refuse)
			}
			err := NewService(d).RecordSignature(doc.ID, "gpg_signed", "Signature created.", "charter.pdf.asc")
			if (err != nil) != (tc.refuse != "") {
				t.Errorf("RecordSignature = %v, refused by %q", err, tc.refuse)
			}
			requireSignatureRows(t, d, doc, tc.events, tc.logged)
		})
	}
	t.Run("unknown document", func(t *testing.T) {
		d, _ := newSignedDocument(t)
		if err := NewService(d).RecordSignature("missing", "gpg_signed", "Signature created.", ""); err == nil {
			t.Error("signature of an unknown document was recorded")
		}
	})
}

func TestLogSignatureFailure(t *testing.T) {
	event, logged := []string{"failed  Signature failed: certificate rejected"}, []string{"[FAILED] Signature failed: certificate rejected"}
	for _, tc := range []struct {
		name, refuse   string
		events, logged []string
	}{
		{"recorded", "", event, logged},
		// Each log keeps the failure when the other refuses it.
		{"trail refuses", "audit_events", nil, logged},
		{"log refuses", "audit_log", event, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, doc := newSignedDocument(t)
			if tc.refuse != "" {
				refuseInserts(t, d, tc.refuse)
			}
			NewService(d).LogSignatureFailure(doc.ID, errors.New("certificate rejected"))
			requireSignatureRows(t, d, doc, tc.events, tc.logged)
		})
	}
}

func refuseInserts(t *testing.T, d *db.Database, table string) {
	t.Helper()
	if _, err := d.Conn.Exec("CREATE TRIGGER refuse BEFORE INSERT ON " + table +
		" BEGIN SELECT RAISE(ABORT, 'fixture refusal'); END"); err != nil {
		t.Fatal(err)
	}
}

func newSignedDocument(t *testing.T) (*db.Database, db.Document) {
	t.Helper()
	d := newAdminTestDB(t)
	project, err := d.UpsertProject(db.Project{Name: "Signature Audit"})
	if err != nil {
		t.Fatal(err)
	}
	doc, err := d.SaveDocument(db.Document{ProjectID: project.ID, Kind: "charter", Title: "Charter", Content: `{"summary":"ready"}`})
	if err != nil {
		t.Fatal(err)
	}
	return d, doc
}

func requireSignatureRows(t *testing.T, d *db.Database, doc db.Document, events, logged []string) {
	t.Helper()
	read := func(query string) (got []string) {
		rows, err := d.Conn.Query(query, doc.ID)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = rows.Close() }()
		for rows.Next() {
			var row string
			if err := rows.Scan(&row); err != nil {
				t.Fatal(err)
			}
			got = append(got, row)
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := read(`SELECT signature_status || ' ' || COALESCE(signature_blob_optional, '')
			|| ' ' || json_extract(after_canonical_json, '$.details') FROM audit_events
		WHERE entity_type = 'document' AND event_type = 'document.signature' AND entity_id = ?`); !slices.Equal(got, events) {
		t.Errorf("audit trail = %q, want %q", got, events)
	}
	if got := read(`SELECT details FROM audit_log WHERE action = 'SIGNATURE_EVENT' AND target_id = ?`); !slices.Equal(got, logged) {
		t.Errorf("audit log = %q, want %q", got, logged)
	}
	if report, err := d.VerifyAuditChain(doc.ProjectID); err != nil || !report.Valid {
		t.Errorf("audit chain = %+v, %v, want valid", report, err)
	}
}

// A backup carries the signing certificate file, which holds the private
// signing key, only when the caller asks for it (owner decision
// 2026-11-11). Both directions are checked in the archive itself, in its
// manifest and in the audit record.
func TestSecureArchiveIncludesTheSigningCertificateOnlyOnRequest(t *testing.T) {
	certBytes := []byte("stand-in PKCS#12 bytes; the bundler does not parse them")
	for _, c := range []struct {
		name    string
		include bool
	}{
		{"default leaves it out", false},
		{"opt-in adds it", true},
	} {
		t.Run(c.name, func(t *testing.T) {
			d := newAdminTestDB(t)
			certPath := filepath.Join(t.TempDir(), "signer.p12")
			if err := os.WriteFile(certPath, certBytes, 0o600); err != nil {
				t.Fatal(err)
			}
			if err := d.SaveSettings(db.UserSettings{CertPath: certPath}); err != nil {
				t.Fatalf("SaveSettings: %v", err)
			}

			backupPath, err := NewService(d).SecureArchive(d.Path, c.include)
			if err != nil {
				t.Fatalf("SecureArchive: %v", err)
			}

			archive, err := zip.OpenReader(backupPath)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = archive.Close() }()
			var certEntries []string
			var manifest struct {
				IncludedCerts []string `json:"included_certificates"`
			}
			for _, f := range archive.File {
				rc, err := f.Open()
				if err != nil {
					t.Fatal(err)
				}
				data, err := io.ReadAll(rc)
				_ = rc.Close()
				if err != nil {
					t.Fatal(err)
				}
				if bytes.Contains(data, certBytes) && !strings.HasPrefix(f.Name, "certs/") {
					t.Errorf("certificate bytes found in %s", f.Name)
				}
				switch {
				case strings.HasPrefix(f.Name, "certs/"):
					certEntries = append(certEntries, f.Name)
					if !bytes.Equal(data, certBytes) {
						t.Errorf("%s does not match the certificate file", f.Name)
					}
				case f.Name == "manifest.json":
					if err := json.Unmarshal(data, &manifest); err != nil {
						t.Fatalf("manifest: %v", err)
					}
				}
			}

			var details string
			if err := d.Conn.QueryRow(`SELECT details FROM audit_log WHERE action = 'ARCHIVE_CREATED' ORDER BY id DESC LIMIT 1`).Scan(&details); err != nil {
				t.Fatalf("query audit_log: %v", err)
			}
			noted := strings.Contains(details, "signing certificate included")

			if c.include {
				if len(certEntries) != 1 || certEntries[0] != "certs/signer.p12" || len(manifest.IncludedCerts) != 1 || !noted {
					t.Errorf("opt-in: entries %v, manifest %v, audit %q; want the certificate in all three", certEntries, manifest.IncludedCerts, details)
				}
				return
			}
			if len(certEntries) != 0 || len(manifest.IncludedCerts) != 0 || noted {
				t.Errorf("default: entries %v, manifest %v, audit %q; want no trace of the certificate", certEntries, manifest.IncludedCerts, details)
			}
		})
	}
}
