// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/rfc3161"
	"gopmgr/internal/signing"
)

// mustOpenProject is a test helper that creates a project and opens it so
// that a.db is non-nil.  It returns the path of the project file.
func mustOpenProject(t *testing.T, app *App, name string) string {
	t.Helper()
	acceptNoRecoveryCodes(t, app)
	pf, err := app.CreateProject(name, "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if _, err := app.OpenProject(pf.Path); err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	return pf.Path
}

// auditCount queries the audit_log table in the currently-open project DB and
// returns the number of rows matching the given action and targetID.
func auditCount(t *testing.T, app *App, action, targetID string) int {
	t.Helper()
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()
	var n int
	if err := conn.QueryRow(
		`SELECT COUNT(*) FROM audit_log WHERE action = ? AND target_id = ?`,
		action, targetID,
	).Scan(&n); err != nil {
		t.Fatalf("audit_log query: %v", err)
	}
	return n
}

func auditEventSignatureStatus(t *testing.T, app *App, projectID, docID string) string {
	t.Helper()
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()
	var status string
	if err := conn.QueryRow(
		`SELECT signature_status
		 FROM audit_events
		 WHERE project_id = ? AND entity_type = 'document' AND entity_id = ? AND event_type = 'document.signature'
		 ORDER BY sequence_number DESC
		 LIMIT 1`,
		projectID,
		docID,
	).Scan(&status); err != nil {
		t.Fatalf("signature audit event query: %v", err)
	}
	return status
}

func combinedReportSignatureEvent(t *testing.T, app *App, projectID, reportID string) (string, string) {
	t.Helper()
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()
	var status, payload string
	if err := conn.QueryRow(
		`SELECT signature_status, after_canonical_json
		 FROM audit_events
		 WHERE project_id = ? AND entity_type = 'combined_report' AND entity_id = ? AND event_type = 'combined_report.signature'
		 ORDER BY sequence_number DESC
		 LIMIT 1`,
		projectID,
		reportID,
	).Scan(&status, &payload); err != nil {
		t.Fatalf("combined report signature audit event query: %v", err)
	}
	return status, payload
}

func TestCombinedReportCheckpointIDIsStableAndOrderSensitive(t *testing.T) {
	t.Parallel()
	sections := []documents.ReportSection{
		{DocumentID: "doc-a", Title: "A", Description: "First"},
		{DocumentID: "doc-b", Title: "B", Description: "Second"},
	}

	first := combinedReportCheckpointID("project-1", "Monthly Pack", "June", sections)
	second := combinedReportCheckpointID("project-1", "Monthly Pack", "June", append([]documents.ReportSection(nil), sections...))
	if first == "" || first != second {
		t.Fatalf("stable ID mismatch: first=%q second=%q", first, second)
	}

	reordered := []documents.ReportSection{sections[1], sections[0]}
	if got := combinedReportCheckpointID("project-1", "Monthly Pack", "June", reordered); got == first {
		t.Fatalf("reordered sections produced same checkpoint ID %q", got)
	}
	if got := combinedReportCheckpointID("project-2", "Monthly Pack", "June", sections); got == first {
		t.Fatalf("different project produced same checkpoint ID %q", got)
	}
}

func TestPAdESAuditOutcomeDistinguishesBaselineAndTimestampTrust(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name       string
		result     signing.PAdESResult
		wantStatus string
		wantDetail string
	}{
		{
			name:       "baseline B",
			result:     signing.PAdESResult{Format: signing.PAdESBaselineB},
			wantStatus: "pades_b_signed",
			wantDetail: "without RFC 3161",
		},
		{
			name: "baseline T without configured root",
			result: signing.PAdESResult{
				Format:               signing.PAdESBaselineT,
				TrustStatus:          rfc3161.TrustNotEvaluated,
				TimestampGeneratedAt: time.Date(2026, time.July, 25, 18, 0, 0, 0, time.UTC),
			},
			wantStatus: "pades_t_not_evaluated",
			wantDetail: "no TSA trust root",
		},
		{
			name: "baseline T with verified root",
			result: signing.PAdESResult{
				Format:               signing.PAdESBaselineT,
				TrustStatus:          rfc3161.TrustVerified,
				TimestampGeneratedAt: time.Date(2026, time.July, 25, 18, 0, 0, 0, time.UTC),
			},
			wantStatus: "pades_t_verified",
			wantDetail: "trust verified",
		},
	}

	for _, tt := range tests {
		tt := tt
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			status, detail := padesAuditOutcome(tt.result)
			if status != tt.wantStatus || !strings.Contains(detail, tt.wantDetail) {
				t.Fatalf(
					"padesAuditOutcome() = (%q, %q), want status %q and detail containing %q",
					status,
					detail,
					tt.wantStatus,
					tt.wantDetail,
				)
			}
		})
	}
}

// TestCloneOpenProject_DataSurvivesSnapshot verifies that data committed to
// the open project is present in the clone.  This is the correctness invariant
// of the WAL fix: VACUUM INTO produces a fully-checkpointed snapshot, so any
// chart saved before the clone must be readable in it.  A raw copyFile could
// miss data that was committed to the WAL but not yet checkpointed to the main
// file.
func TestCloneOpenProject_DataSurvivesSnapshot(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	srcPath := mustOpenProject(t, app, "Source Plan")

	// Commit a chart to the open project (this write goes into the WAL).
	chart, err := app.SaveChart(db.Chart{Kind: "wbs", Title: "Snapshot WBS"})
	if err != nil {
		t.Fatalf("SaveChart before clone: %v", err)
	}

	// Clone while the project is open, so the chart is still in the WAL.
	clone, err := app.CloneProject(srcPath)
	if err != nil {
		t.Fatalf("CloneProject (open project): %v", err)
	}
	if clone.Path == srcPath {
		t.Fatal("clone path equals source path")
	}
	if clone.Name != "Source Plan copy" {
		t.Fatalf("clone name = %q, want %q", clone.Name, "Source Plan copy")
	}

	// Open the clone as the active project and verify the chart is present.
	// If the clone missed WAL data, ListChartSummaries would return empty here.
	if _, err := app.OpenProject(clone.Path); err != nil {
		t.Fatalf("OpenProject on clone: %v", err)
	}
	charts, err := app.ListChartSummaries("")
	if err != nil {
		t.Fatalf("ListChartSummaries in clone: %v", err)
	}
	found := false
	for _, c := range charts {
		if c.ID == chart.ID && c.Title == chart.Title {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("chart %q (id %s) not found in clone; charts = %v", chart.Title, chart.ID, charts)
	}
}

// saveAllTheTime opens the project at path a second time, as another running
// copy of GoPMgr would, and saves small changes until the test ends. Every
// save gives the first and the last row the same version, so a copy in which
// they differ holds parts of two states. The rows between them make the file
// large enough for several saves to end while it is copied.
func saveAllTheTime(t *testing.T, path string, dek []byte) {
	t.Helper()
	writer, err := db.InitEncryptedDB(path, dek)
	if err != nil {
		t.Fatalf("open the project a second time: %v", err)
	}
	if _, err := writer.Conn.Exec(`CREATE TABLE state (id INTEGER PRIMARY KEY, version INTEGER, filler BLOB);
		WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 1000)
		INSERT INTO state SELECT i, 0, zeroblob(20000) FROM n`); err != nil {
		t.Fatalf("fill the project: %v", err)
	}
	stop, stopped := make(chan struct{}), make(chan error, 1)
	go func() {
		for {
			select {
			case <-stop:
				stopped <- nil
				return
			case <-time.After(3 * time.Millisecond):
			}
			if _, err := writer.Conn.Exec(`UPDATE state SET version = version + 1 WHERE id IN (1, 1000)`); err != nil {
				stopped <- err
				return
			}
			// Moves the saved pages from the -wal file into the project file.
			if _, err := writer.Conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
				stopped <- err
				return
			}
		}
	}()
	t.Cleanup(func() {
		close(stop)
		if err := <-stopped; err != nil {
			t.Errorf("save: %v", err)
		}
		_ = writer.Close()
	})
}

// checkHoldsOneState fails unless a copy of a project that saveAllTheTime
// writes to holds one state of it.
func checkHoldsOneState(t *testing.T, copied *db.Database) {
	t.Helper()
	var first, last int
	err := copied.Conn.QueryRow(`SELECT (SELECT version FROM state WHERE id = 1), (SELECT version FROM state WHERE id = 1000)`).Scan(&first, &last)
	if err != nil || first != last {
		t.Fatalf("the copy holds the first row of save %d and the last row of save %d (%v)", first, last, err)
	}
}

// A project can still be written to while it is cloned: by a save that goes on
// after the project was closed, or by another running copy of GoPMgr.
func TestCloneHoldsOneStateOfAProjectBeingSaved(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := mustOpenProject(t, app, "Source")
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}
	dek := sessionDEK(app)
	saveAllTheTime(t, path, dek)
	for i := range 5 {
		clone, err := app.CloneProject(path)
		if err != nil {
			t.Fatalf("clone %d: %v", i+1, err)
		}
		copied, err := db.OpenEncryptedReadOnly(clone.Path, dek)
		if err != nil {
			t.Fatalf("open clone %d: %v", i+1, err)
		}
		t.Cleanup(func() { _ = copied.Close() })
		checkHoldsOneState(t, copied)
	}
}

// The -wal file can hold saved data that the project file does not have yet, so
// a clone that cannot copy it must fail, not succeed without that data.
func TestCloneFailsWhenAProjectFileCannotBeCopied(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := mustOpenProject(t, app, "Source")
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}
	projectsDir := filepath.Dir(filepath.Dir(path))
	// A folder in its place cannot be read as a file on any platform.
	if err := os.Mkdir(path+"-wal", 0o700); err != nil {
		t.Fatal(err)
	}
	if clone, err := app.CloneProject(path); err == nil {
		t.Errorf("CloneProject reported success without the -wal file: %+v", clone)
	}
	entries, err := os.ReadDir(projectsDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("the projects folder holds %d entries, want only the source: %v", len(entries), entries)
	}

	if err := os.Remove(path + "-wal"); err != nil {
		t.Fatal(err)
	}
	if _, err := app.CloneProject(path); err != nil {
		t.Errorf("CloneProject of a project without a -wal file: %v", err)
	}
}

// A clone of a damaged project would be reported as made and could not be
// relied on, so it is refused. A file that GoPMgr cannot read at all is still
// copied, byte for byte.
func TestCloneRefusesADamagedProjectAndCopiesAnUnreadableFile(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := mustOpenProject(t, app, "Source")
	if _, err := app.db.Conn.Exec(`CREATE TABLE filler AS SELECT zeroblob(200000) AS x;
		CREATE TABLE lost (x TEXT UNIQUE)`); err != nil {
		t.Fatalf("fill the project: %v", err)
	}
	var lostPage int
	if err := app.db.Conn.QueryRow(`SELECT rootpage FROM sqlite_schema WHERE name = 'lost'`).Scan(&lostPage); err != nil {
		t.Fatal(err)
	}
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}
	projectsDir := filepath.Dir(filepath.Dir(path))
	beforeSave, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.OpenProject(path); err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if _, err := app.db.Conn.Exec(`INSERT INTO lost VALUES ('a record')`); err != nil {
		t.Fatal(err)
	}
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}
	content, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	const pageSize = 4096
	flip := func(b []byte) {
		for i := range b {
			b[i] ^= 0xff
		}
	}
	for name, damage := range map[string]func(b []byte){
		"unreadable pages, but not the one with the name": func(b []byte) { flip(b[len(b)-100000 : len(b)-99900]) },
		"every page but the first unreadable":             func(b []byte) { flip(b[pageSize:]) },
		// Every page can be read, but only the index still lists the record.
		"a page that was not written in the last save": func(b []byte) {
			at := (lostPage - 1) * pageSize
			copy(b[at:at+pageSize], beforeSave[at:])
		},
	} {
		broken := bytes.Clone(content)
		damage(broken)
		if err := os.WriteFile(path, broken, 0o600); err != nil {
			t.Fatal(err)
		}
		if clone, err := app.CloneProject(path); err == nil || !strings.Contains(err.Error(), "the project is damaged") {
			t.Errorf("%s: CloneProject = %+v, %v; want it refused as damaged", name, clone, err)
		}
		if entries, err := os.ReadDir(projectsDir); err != nil || len(entries) != 1 {
			t.Errorf("%s: the projects folder holds %v (%v), want only the source", name, entries, err)
		}
	}

	unreadable := []byte("not a database under this key, padded well past any header")
	if err := os.WriteFile(path, unreadable, 0o600); err != nil {
		t.Fatal(err)
	}
	clone, err := app.CloneProject(path)
	if err != nil {
		t.Fatalf("CloneProject of an unreadable file: %v", err)
	}
	if got, err := os.ReadFile(clone.Path); err != nil || !bytes.Equal(got, unreadable) {
		t.Errorf("the clone of an unreadable file holds %q (%v), want the same bytes", got, err)
	}
}

// TestDeleteChart_WritesAuditLog confirms that DeleteChart records a
// delete_chart entry in the audit_log.
func TestDeleteChart_WritesAuditLog(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Audit Plan")

	chart, err := app.SaveChart(db.Chart{Kind: "wbs", Title: "Audit WBS"})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	if err := app.DeleteChart(chart.ID); err != nil {
		t.Fatalf("DeleteChart: %v", err)
	}

	if n := auditCount(t, app, "delete_chart", chart.ID); n != 1 {
		t.Fatalf("audit_log delete_chart count = %d, want 1", n)
	}
}

// TestDeleteDocument_WritesAuditLog confirms that DeleteDocument records a
// delete_document entry in the audit_log.
func TestDeleteDocument_WritesAuditLog(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Audit Plan")

	doc, err := app.NewDocument("charter_word", "Audit Charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}

	if err := app.DeleteDocument(doc.ID); err != nil {
		t.Fatalf("DeleteDocument: %v", err)
	}

	if n := auditCount(t, app, "delete_document", doc.ID); n != 1 {
		t.Fatalf("audit_log delete_document count = %d, want 1", n)
	}
}

func TestExportDocumentPDFSignedFailureWritesAuditEvent(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Signature Audit Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	doc, err := app.NewDocument("charter_word", "Signature Audit Charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}

	if _, err := app.ExportDocumentPDFSigned(doc.ID, "/missing/certificate.p12", "bad-password"); err == nil {
		t.Fatal("ExportDocumentPDFSigned unexpectedly succeeded with a missing certificate")
	}

	if got := auditEventSignatureStatus(t, app, project.ID, doc.ID); got != "failed" {
		t.Fatalf("signature_status = %q, want failed", got)
	}
}

func TestExportCombinedReportSignedFailureWritesAuditEvent(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Combined Signature Audit Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	doc, err := app.NewDocument("charter_word", "Combined Signature Charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}
	sections := []documents.ReportSection{{
		DocumentID:  doc.ID,
		Title:       doc.Title,
		Description: "Executive approval section",
	}}
	reportID := combinedReportCheckpointID(project.ID, "Signed Governance Pack", "June", sections)

	if _, err := app.ExportCombinedReportSigned("Signed Governance Pack", "June", sections, "/missing/report-certificate.p12", "bad-password"); err == nil {
		t.Fatal("ExportCombinedReportSigned unexpectedly succeeded with a missing certificate")
	}

	status, payload := combinedReportSignatureEvent(t, app, project.ID, reportID)
	if status != "failed" {
		t.Fatalf("signature_status = %q, want failed", status)
	}
	if !strings.Contains(payload, `"report_id":"`+reportID+`"`) || !strings.Contains(payload, `"status":"failed"`) {
		t.Fatalf("combined report signature payload = %s, want report id and failed status", payload)
	}
	report, err := app.requireDB().VerifyAuditChain(project.ID)
	if err != nil {
		t.Fatalf("VerifyAuditChain: %v", err)
	}
	if !report.Valid {
		t.Fatalf("verification = %+v, want valid", report)
	}
}

func TestExportAuditVerificationReportWritesPrivateJSONArtifact(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Verification Report Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	if _, err := app.SaveChart(db.Chart{Kind: "wbs", Title: "Verification WBS"}); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	outPath, err := app.ExportAuditVerificationReport()
	if err != nil {
		t.Fatalf("ExportAuditVerificationReport: %v", err)
	}
	if !strings.Contains(outPath, "exports") || !strings.HasSuffix(outPath, ".json") {
		t.Fatalf("report path = %q, want JSON under exports", outPath)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat report: %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("report permissions = %v, want 0600", got)
	}
	var report struct {
		ProjectID         string `json:"project_id"`
		Valid             bool   `json:"valid"`
		CheckedEvents     int    `json:"checked_events"`
		TerminalEventHash string `json:"terminal_event_hash"`
		GeneratedAtUTC    string `json:"generated_at_utc"`
	}
	bytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	if err := json.Unmarshal(bytes, &report); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if report.ProjectID != project.ID {
		t.Fatalf("project_id = %q, want %q", report.ProjectID, project.ID)
	}
	if !report.Valid {
		t.Fatal("valid = false, want true")
	}
	if report.CheckedEvents < 2 {
		t.Fatalf("checked_events = %d, want at least 2", report.CheckedEvents)
	}
	if report.TerminalEventHash == "" {
		t.Fatal("terminal_event_hash is empty")
	}
	if report.GeneratedAtUTC == "" {
		t.Fatal("generated_at_utc is empty")
	}
}

// Without a chosen destination, even a project with unreadable audit rows
// should get the destination error instead of a failed audit scan.
func TestAuditRepairEvidenceChoosesDestinationBeforeReadingEvents(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatal(err)
	}
	mustOpenProject(t, app, "Evidence destination")
	d := app.requireDB()
	if _, err := d.Conn.Exec("UPDATE audit_events SET sequence_number = 'unreadable'"); err != nil {
		t.Fatal(err)
	}
	app.ctx = context.Background()
	if _, err := app.ExportAuditRepairEvidence(); err == nil || !strings.Contains(err.Error(), "native save dialog is not ready") {
		t.Fatalf("export error = %v, want destination error before reading damaged rows", err)
	}
}

func TestAuditRepairEvidenceDoesNotPublishAfterLateScanFailure(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatal(err)
	}
	mustOpenProject(t, app, "Evidence scan failure")
	if _, err := app.SaveChart(db.Chart{Kind: "wbs", Title: "Second event"}); err != nil {
		t.Fatal(err)
	}
	d := app.requireDB()
	if _, err := d.Conn.Exec(`UPDATE audit_events SET sequence_number = 'unreadable'
		WHERE sequence_number = (SELECT MAX(sequence_number) FROM audit_events)`); err != nil {
		t.Fatal(err)
	}
	if path, err := app.ExportAuditRepairEvidence(); path != "" || err == nil || !strings.Contains(err.Error(), "sequence_number") {
		t.Fatalf("export path = %q, error = %v; want late scan failure", path, err)
	}
	dir := filepath.Join(app.requireUser().DataDir, "exports")
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 0 {
		t.Fatalf("failed export left entries %v, error %v", entries, err)
	}
}

func TestExportAuditRepairEvidencePreservesInvalidChain(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Repair Evidence Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	if _, err := app.SaveChart(db.Chart{Kind: "wbs", Title: "Evidence WBS"}); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()
	if _, err := conn.Exec(
		`UPDATE audit_events
		 SET after_canonical_json = ?
		 WHERE project_id = ? AND sequence_number = (
		   SELECT MIN(sequence_number) FROM audit_events WHERE project_id = ?
		 )`,
		`{"tampered":true}`, project.ID, project.ID,
	); err != nil {
		t.Fatalf("tamper audit event: %v", err)
	}

	outPath, err := app.ExportAuditRepairEvidence()
	if err != nil {
		t.Fatalf("ExportAuditRepairEvidence: %v", err)
	}
	if !strings.Contains(outPath, "exports") || !strings.HasSuffix(outPath, ".json") {
		t.Fatalf("evidence path = %q, want JSON under exports", outPath)
	}
	info, err := os.Stat(outPath)
	if err != nil {
		t.Fatalf("stat evidence: %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("evidence permissions = %v, want 0600", got)
	}
	var evidence struct {
		ProjectID    string `json:"project_id"`
		GeneratedAt  string `json:"generated_at_utc"`
		Verification struct {
			Valid              bool   `json:"valid"`
			CheckedEvents      int    `json:"checked_events"`
			FirstInvalidReason string `json:"first_invalid_reason"`
		} `json:"verification"`
		Events []struct {
			SequenceNumber      int64  `json:"sequence_number"`
			AfterCanonicalJSON  string `json:"after_canonical_json"`
			SignatureStatus     string `json:"signature_status"`
			SignatureBlobLength int    `json:"signature_blob_length"`
		} `json:"events"`
	}
	bytes, err := os.ReadFile(outPath)
	if err != nil {
		t.Fatalf("read evidence: %v", err)
	}
	if err := json.Unmarshal(bytes, &evidence); err != nil {
		t.Fatalf("unmarshal evidence: %v", err)
	}
	if evidence.ProjectID != project.ID {
		t.Fatalf("project_id = %q, want %q", evidence.ProjectID, project.ID)
	}
	if evidence.GeneratedAt == "" {
		t.Fatal("generated_at_utc is empty")
	}
	if evidence.Verification.Valid {
		t.Fatal("verification.valid = true, want false")
	}
	if evidence.Verification.FirstInvalidReason != "event hash mismatch" {
		t.Fatalf("first_invalid_reason = %q, want event hash mismatch", evidence.Verification.FirstInvalidReason)
	}
	if len(evidence.Events) < 2 {
		t.Fatalf("events length = %d, want at least 2", len(evidence.Events))
	}
	if evidence.Verification.CheckedEvents != 1 || evidence.Events[0].AfterCanonicalJSON != `{"tampered":true}` {
		t.Fatalf("verification or first damaged row changed: %+v", evidence)
	}
	last := evidence.Events[len(evidence.Events)-1]
	if last.SequenceNumber != int64(len(evidence.Events)) || !strings.Contains(last.AfterCanonicalJSON, "Evidence WBS") {
		t.Fatalf("last row after the damaged event = %+v", last)
	}
}

// TestDeleteWorkItem_WritesAuditLog confirms that DeleteWorkItem records a
// delete_work_item entry in the audit_log.
func TestDeleteWorkItem_WritesAuditLog(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Audit Plan")

	if err := app.SetAgileEnabled(true); err != nil {
		t.Fatalf("SetAgileEnabled: %v", err)
	}
	bwc, err := app.EnsureDefaultBoard()
	if err != nil {
		t.Fatalf("EnsureDefaultBoard: %v", err)
	}
	defaultState := ""
	if len(bwc.Columns) > 0 {
		defaultState = bwc.Columns[0].ID
	}

	wi, err := app.SaveWorkItem(agile.WorkItem{
		Type:  agile.WorkItemStory,
		Title: "Audit Story",
		State: defaultState,
	})
	if err != nil {
		t.Fatalf("SaveWorkItem: %v", err)
	}

	if err := app.DeleteWorkItem(wi.ID); err != nil {
		t.Fatalf("DeleteWorkItem: %v", err)
	}

	if n := auditCount(t, app, "delete_work_item", wi.ID); n != 1 {
		t.Fatalf("audit_log delete_work_item count = %d, want 1", n)
	}
}

// A delete and its audit_log row are stored together: a delete that cannot be
// logged does not happen, and one that is refused or removes nothing is not logged.
func TestDeletesAndTheirAuditRowsAreStoredTogether(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Audit Plan")
	chart, err := app.SaveChart(db.Chart{Kind: "raci", Title: "Kept chart"})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	doc, err := app.NewDocument("charter_word", "Kept charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}
	if err := app.SetAgileEnabled(true); err != nil {
		t.Fatalf("SetAgileEnabled: %v", err)
	}
	board, err := app.EnsureDefaultBoard()
	if err != nil {
		t.Fatalf("EnsureDefaultBoard: %v", err)
	}
	item, err := app.SaveWorkItem(agile.WorkItem{Type: agile.WorkItemStory, Title: "Kept story", State: board.Columns[0].ID})
	if err != nil {
		t.Fatalf("SaveWorkItem: %v", err)
	}
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()

	cases := []struct {
		action, table, id string
		remove            func(string) error
	}{
		{"delete_chart", "charts", chart.ID, app.DeleteChart},
		{"delete_document", "documents", doc.ID, app.DeleteDocument},
		{"delete_work_item", "agile_work_items", item.ID, app.DeleteWorkItem},
	}
	stored := func(table, id string) int {
		t.Helper()
		var n int
		if err := conn.QueryRow("SELECT COUNT(*) FROM "+table+" WHERE id = ?", id).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		return n
	}

	if _, err := conn.Exec(`CREATE TRIGGER refuse_audit BEFORE INSERT ON audit_log
		BEGIN SELECT RAISE(ABORT, 'audit log unavailable'); END`); err != nil {
		t.Fatal(err)
	}
	for _, c := range cases {
		if err := c.remove(c.id); err == nil {
			t.Errorf("%s: no error although the delete could not be logged", c.action)
		}
		if n := stored(c.table, c.id); n != 1 {
			t.Errorf("%s: %d rows left, want 1: the record was deleted without an audit row", c.action, n)
		}
	}
	if _, err := conn.Exec(`DROP TRIGGER refuse_audit`); err != nil {
		t.Fatal(err)
	}

	if _, err := conn.Exec(`INSERT INTO charts(id, project_id, kind, title, data)
		VALUES ('protected', ?, 'wbs_v2', 'Protected WBS', '{}')`, chart.ProjectID); err != nil {
		t.Fatal(err)
	}
	if err := app.DeleteChart("protected"); !errors.Is(err, db.ErrWBSProtected) {
		t.Errorf("delete of a protected WBS chart: %v, want ErrWBSProtected", err)
	}
	if n := auditCount(t, app, "delete_chart", "protected"); n != 0 {
		t.Errorf("the refused delete wrote %d audit rows, want 0", n)
	}

	for _, c := range cases {
		if err := c.remove("no-such-id"); err != nil {
			t.Errorf("%s of an unknown ID: %v, want nil", c.action, err)
		}
		if n := auditCount(t, app, c.action, "no-such-id"); n != 0 {
			t.Errorf("%s of an unknown ID wrote %d audit rows, want 0", c.action, n)
		}
	}
}
