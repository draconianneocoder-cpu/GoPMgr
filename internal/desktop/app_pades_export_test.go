// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"context"
	"crypto"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/rsa"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"errors"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/digitorus/timestamp"

	pmcrypto "gopmgr/internal/crypto"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/rfc3161"
	"gopmgr/internal/signing"
)

var (
	appTestTSPolicyOID       = asn1.ObjectIdentifier{1, 3, 6, 1, 4, 1, 55555, 26}
	appTestTSExtendedKeyOID  = asn1.ObjectIdentifier{2, 5, 29, 37}
	appTestTimestampUsageOID = asn1.ObjectIdentifier{1, 3, 6, 1, 5, 5, 7, 3, 8}
)

type appTimestampRequesterFunc func(context.Context, string, []byte) (rfc3161.Token, error)

func (f appTimestampRequesterFunc) Timestamp(
	ctx context.Context,
	endpoint string,
	imprint []byte,
) (rfc3161.Token, error) {
	return f(ctx, endpoint, imprint)
}

func TestExportDocumentPDFSignedWithRuntimeWritesVerifiedPAdEST(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Verified Timestamp Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	doc, err := app.NewDocument("charter_word", "Verified Timestamp Charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}

	generatedAt := time.Now().UTC().Truncate(time.Second)
	outputPath, err := app.exportDocumentPDFSignedWithRuntime(
		doc.ID,
		"test-signer.p12",
		"test-password",
		newAppPAdESTestRuntime(t, rfc3161.TrustVerified, generatedAt),
	)
	if err != nil {
		t.Fatalf("exportDocumentPDFSignedWithRuntime: %v", err)
	}
	assertAppPAdESTPDF(t, outputPath)
	if got := auditEventSignatureStatus(t, app, project.ID, doc.ID); got != "pades_t_verified" {
		t.Fatalf("signature_status = %q, want pades_t_verified", got)
	}
	requireSignatureArtifact(t, app, doc.ID, filepath.Base(outputPath))
}

// requireSignatureArtifact checks that the audit trail names a document's
// signed file, but not the user's folder.
func requireSignatureArtifact(t *testing.T, app *App, docID, want string) {
	t.Helper()
	var got string
	if err := app.requireDB().Conn.QueryRow(`SELECT COALESCE(signature_blob_optional, '') FROM audit_events
		WHERE event_type = 'document.signature' AND entity_id = ?`, docID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Errorf("audit trail names the signed file %q, want %q", got, want)
	}
}

func TestExportCombinedReportSignedWithRuntimeWritesUnevaluatedPAdEST(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Unevaluated Timestamp Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	doc, err := app.NewDocument("charter_word", "Unevaluated Timestamp Charter")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}
	sections := []documents.ReportSection{{
		DocumentID:  doc.ID,
		Title:       doc.Title,
		Description: "Executive approval section",
	}}
	reportTitle := "Timestamped Governance Pack"
	subtitle := "Prerelease Fixture"
	reportID := combinedReportCheckpointID(project.ID, reportTitle, subtitle, sections)

	generatedAt := time.Now().UTC().Truncate(time.Second)
	outputPath, err := app.exportCombinedReportSignedWithRuntime(
		reportTitle,
		subtitle,
		sections,
		"test-signer.p12",
		"test-password",
		newAppPAdESTestRuntime(t, rfc3161.TrustNotEvaluated, generatedAt),
	)
	if err != nil {
		t.Fatalf("exportCombinedReportSignedWithRuntime: %v", err)
	}
	assertAppPAdESTPDF(t, outputPath)
	status, payload := combinedReportSignatureEvent(t, app, project.ID, reportID)
	if status != "pades_t_not_evaluated" {
		t.Fatalf("signature_status = %q, want pades_t_not_evaluated", status)
	}
	if !strings.Contains(payload, `"output_path":"`+filepath.Base(outputPath)+`"`) {
		t.Fatalf("combined report signature payload = %s, want output artifact %q", payload, filepath.Base(outputPath))
	}
	if strings.Contains(payload, filepath.Dir(outputPath)) {
		t.Fatalf("combined report signature payload leaks output directory: %s", payload)
	}
}

// openSignedReportProject returns an app with one document's report to sign.
func openSignedReportProject(t *testing.T) (app *App, sections []documents.ReportSection, projectID, reportID string) {
	t.Helper()
	app = newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatal(err)
	}
	mustOpenProject(t, app, "Signed Report Plan")
	project, err := app.GetProjectMeta()
	if err != nil {
		t.Fatal(err)
	}
	doc, err := app.NewDocument("charter_word", "Charter")
	if err != nil {
		t.Fatal(err)
	}
	sections = []documents.ReportSection{{DocumentID: doc.ID, Title: doc.Title}}
	return app, sections, project.ID, combinedReportCheckpointID(project.ID, "Pack", "", sections)
}

func exportedFiles(t *testing.T, app *App) []string {
	t.Helper()
	entries, err := os.ReadDir(filepath.Join(app.requireUser().DataDir, "exports"))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	var names []string
	for _, entry := range entries {
		names = append(names, entry.Name())
	}
	return names
}

// signatureStatuses returns what the audit trail says of a report or document.
func signatureStatuses(t *testing.T, app *App, entityID string) []string {
	t.Helper()
	rows, err := app.requireDB().Conn.Query(`SELECT signature_status FROM audit_events
		WHERE event_type LIKE '%.signature' AND entity_id = ? ORDER BY sequence_number`, entityID)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var statuses []string
	for rows.Next() {
		var status string
		if err := rows.Scan(&status); err != nil {
			t.Fatal(err)
		}
		statuses = append(statuses, status)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return statuses
}

// Owner decision 2026-12-22: a signed combined report must not exist without
// its audit entry, so the entry comes first.
func TestSignedCombinedReportIsNotReleasedWithoutItsAuditEntry(t *testing.T) {
	block := func(t *testing.T, app *App) {
		t.Helper()
		if _, err := app.requireDB().Conn.Exec(`CREATE TRIGGER block_report_signature BEFORE INSERT ON audit_events
			WHEN NEW.event_type = 'combined_report.signature' AND NEW.signature_status <> 'failed'
			BEGIN SELECT RAISE(ABORT, 'fixture audit refusal'); END`); err != nil {
			t.Fatal(err)
		}
	}
	t.Run("PAdES", func(t *testing.T) {
		app, sections, _, reportID := openSignedReportProject(t)
		block(t, app)
		path, err := app.exportCombinedReportSignedWithRuntime("Pack", "", sections, "test-signer.p12", "test-password",
			newAppPAdESTestRuntime(t, rfc3161.TrustVerified, time.Now().UTC().Truncate(time.Second)))
		if err == nil || !strings.Contains(err.Error(), "report was not saved") || !strings.Contains(err.Error(), "fixture audit refusal") {
			t.Errorf("export = %q, %v, want the refused audit entry", path, err)
		}
		if files := exportedFiles(t, app); len(files) != 0 {
			t.Errorf("files without an audit entry: %q", files)
		}
		if got := signatureStatuses(t, app, reportID); !slices.Equal(got, []string{"failed"}) {
			t.Errorf("signature statuses = %q, want only the failure", got)
		}
	})
	t.Run("GnuPG", func(t *testing.T) {
		if runtime.GOOS == "windows" {
			t.Skip("Unix executable fixture")
		}
		app, sections, _, reportID := openSignedReportProject(t)
		block(t, app)
		useFixtureGnuPG(t)
		result, err := app.ExportCombinedReportGnuPG("Pack", "", sections, "fixture-key")
		files := exportedFiles(t, app)
		// The PDF is complete, only unsigned, so it stays and the user is told.
		if len(files) != 2 || !strings.HasSuffix(files[0], ".pdf") || files[1] != files[0]+".manifest.json" {
			t.Fatalf("files = %q, want the unsigned PDF and its manifest", files)
		}
		if err == nil || !strings.Contains(err.Error(), files[0]+" was saved without a signature") || !strings.Contains(err.Error(), "fixture audit refusal") {
			t.Errorf("export = %+v, %v, want the refused audit entry", result, err)
		}
		if got := signatureStatuses(t, app, reportID); !slices.Equal(got, []string{"failed"}) {
			t.Errorf("signature statuses = %q, want only the failure", got)
		}
	})
}

// The entry can turn out to be wrong when a file cannot be written after it.
// The log must then end with the failure, and name the signed report only if
// it was written.
func TestSignedCombinedReportThatCannotBeWrittenEndsAsFailed(t *testing.T) {
	const other = "other program's file"
	for _, tc := range []struct {
		name, taken string
		signed      bool
	}{
		{"report", "", false},
		{"manifest", ".manifest.json", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, sections, projectID, reportID := openSignedReportProject(t)
			exports := filepath.Join(app.requireUser().DataDir, "exports")
			signing := signingWhileNameIsTaken(t, exports, "Pack", tc.taken, other)
			path, err := app.exportCombinedReportSignedWithRuntime("Pack", "", sections, "test-signer.p12", "test-password", signing)
			if !errors.Is(err, ErrExportDestinationExists) {
				t.Fatalf("export = %q, %v, want %v", path, err, ErrExportDestinationExists)
			}
			var written string
			for _, name := range exportedFiles(t, app) {
				if got, err := os.ReadFile(filepath.Join(exports, name)); err != nil {
					t.Fatal(err)
				} else if string(got) != other {
					written += name
				}
			}
			if got := written != "" && !strings.HasSuffix(written, ".manifest.json"); got != tc.signed {
				t.Fatalf("files that GoPMgr wrote = %q, want a signed report: %v", written, tc.signed)
			}
			if got := signatureStatuses(t, app, reportID); !slices.Equal(got, []string{"pades_t_verified", "failed"}) {
				t.Fatalf("signature statuses = %q, want the signature and then the failure", got)
			}
			_, payload := combinedReportSignatureEvent(t, app, projectID, reportID)
			if named := strings.Contains(payload, `"output_path"`); named != tc.signed || !strings.Contains(payload, written) {
				t.Fatalf("failure entry = %s, want the file %q", payload, written)
			}
		})
	}
}

// signingWhileNameIsTaken lets another program take the export's name after
// GoPMgr found it free. The name holds the second in which the export began.
func signingWhileNameIsTaken(t *testing.T, exports, title, suffix, content string) padesExportRuntime {
	t.Helper()
	begin := time.Now().UTC()
	signing := newAppPAdESTestRuntime(t, rfc3161.TrustVerified, begin.Truncate(time.Second))
	load := signing.loadCertificate
	signing.loadCertificate = func(path, password string) (*pmcrypto.Signer, error) {
		for at := begin; !at.After(time.Now().Add(time.Second)); at = at.Add(time.Second) {
			name := sanitizeFilename(title) + "-" + at.Format("20060102-150405") + "-signed.pdf" + suffix
			if err := os.WriteFile(filepath.Join(exports, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		return load(path, password)
	}
	return signing
}

// Owner decision 2026-12-22: the rule for combined reports holds for single
// documents too. A document's signature goes into two logs, and a refusal by
// either must hold the signed file back.
func TestSignedDocumentIsNotReleasedWithoutItsAuditEntry(t *testing.T) {
	for _, refused := range []struct{ log, when string }{
		{"audit_events", "NEW.event_type = 'document.signature' AND NEW.signature_status <> 'failed'"},
		{"audit_log", "NEW.action = 'SIGNATURE_EVENT' AND NEW.details NOT LIKE '[FAILED]%'"},
	} {
		open := func(t *testing.T) (*App, string) {
			app, sections, _, _ := openSignedReportProject(t)
			if _, err := app.requireDB().Conn.Exec("CREATE TRIGGER refuse_signature BEFORE INSERT ON " + refused.log +
				" WHEN " + refused.when + " BEGIN SELECT RAISE(ABORT, 'fixture audit refusal'); END"); err != nil {
				t.Fatal(err)
			}
			return app, sections[0].DocumentID
		}
		t.Run("PAdES/"+refused.log, func(t *testing.T) {
			app, docID := open(t)
			path, err := app.exportDocumentPDFSignedWithRuntime(docID, "test-signer.p12", "test-password",
				newAppPAdESTestRuntime(t, rfc3161.TrustVerified, time.Now().UTC().Truncate(time.Second)))
			if err == nil || !strings.Contains(err.Error(), "document was not saved") || !strings.Contains(err.Error(), "fixture audit refusal") {
				t.Errorf("export = %q, %v, want the refused audit entry", path, err)
			}
			if files := exportedFiles(t, app); len(files) != 0 {
				t.Errorf("files without an audit entry: %q", files)
			}
			if got := signatureStatuses(t, app, docID); !slices.Equal(got, []string{"failed"}) {
				t.Errorf("signature statuses = %q, want only the failure", got)
			}
		})
		t.Run("GnuPG/"+refused.log, func(t *testing.T) {
			if runtime.GOOS == "windows" {
				t.Skip("Unix executable fixture")
			}
			app, docID := open(t)
			useFixtureGnuPG(t)
			result, err := app.ExportDocumentPDFGnuPG(docID, "fixture-key")
			files := exportedFiles(t, app)
			if len(files) != 1 || !strings.HasSuffix(files[0], ".pdf") {
				t.Fatalf("files = %q, want only the unsigned PDF", files)
			}
			if err == nil || !strings.Contains(err.Error(), files[0]+" was saved without a signature") || !strings.Contains(err.Error(), "fixture audit refusal") {
				t.Errorf("export = %+v, %v, want the refused audit entry", result, err)
			}
			if got := signatureStatuses(t, app, docID); !slices.Equal(got, []string{"failed"}) {
				t.Errorf("signature statuses = %q, want only the failure", got)
			}
		})
	}
}

func TestSignedDocumentThatCannotBeWrittenEndsAsFailed(t *testing.T) {
	app, sections, _, _ := openSignedReportProject(t)
	docID := sections[0].DocumentID
	exports := filepath.Join(app.requireUser().DataDir, "exports")
	path, err := app.exportDocumentPDFSignedWithRuntime(docID, "test-signer.p12", "test-password",
		signingWhileNameIsTaken(t, exports, "Charter", "", "other program's file"))
	if !errors.Is(err, ErrExportDestinationExists) {
		t.Fatalf("export = %q, %v, want %v", path, err, ErrExportDestinationExists)
	}
	if got := signatureStatuses(t, app, docID); !slices.Equal(got, []string{"pades_t_verified", "failed"}) {
		t.Errorf("signature statuses = %q, want the signature and then the failure", got)
	}
}

func newAppPAdESTestRuntime(
	t *testing.T,
	trustStatus rfc3161.TrustStatus,
	generatedAt time.Time,
) padesExportRuntime {
	t.Helper()

	signer := newAppPAdESTestSigner(t)
	requester := appTimestampRequesterFunc(func(
		_ context.Context,
		endpoint string,
		imprint []byte,
	) (rfc3161.Token, error) {
		if endpoint != "https://tsa.example.test/timestamp" {
			t.Fatalf("timestamp endpoint = %q", endpoint)
		}
		return rfc3161.Token{
			DER:         newAppPAdESTestTimestampToken(t, imprint, generatedAt),
			GeneratedAt: generatedAt,
			PolicyOID:   appTestTSPolicyOID,
			TrustStatus: trustStatus,
		}, nil
	})
	return padesExportRuntime{
		loadCertificate: func(path, password string) (*pmcrypto.Signer, error) {
			if path != "test-signer.p12" || password != "test-password" {
				t.Fatalf("certificate loader received path %q and password %q", path, password)
			}
			return signer, nil
		},
		prepareTimestamp: func(database *db.Database) (*signing.PreparedTimestamp, error) {
			if database == nil {
				t.Fatal("timestamp preparer received a nil project database")
			}
			return &signing.PreparedTimestamp{
				Endpoint:  "https://tsa.example.test/timestamp",
				Requester: requester,
			}, nil
		},
	}
}

func assertAppPAdESTPDF(t *testing.T, outputPath string) {
	t.Helper()

	pdfBytes, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatalf("read signed PDF: %v", err)
	}
	for _, marker := range [][]byte{
		[]byte("/Type /Sig"),
		[]byte("/ByteRange ["),
		[]byte("/SubFilter /ETSI.CAdES.detached"),
		// id-aa-signatureTimeStampToken proves the PDF contains Baseline T CMS,
		// rather than trusting the audit status alone.
		[]byte("060b2a864886f70d010910020e"),
	} {
		if !bytes.Contains(pdfBytes, marker) {
			t.Fatalf("signed PDF does not contain %q", marker)
		}
	}
	if bytes.Contains(pdfBytes, []byte("%%GoPMgrCMSSignature:")) {
		t.Fatal("signed PDF contains the retired comment-marker signature")
	}
	info, err := os.Stat(outputPath)
	if err != nil {
		t.Fatalf("stat signed PDF: %v", err)
	}
	if got := info.Mode().Perm(); runtime.GOOS != "windows" && got != 0o600 {
		t.Fatalf("signed PDF permissions = %v, want 0600", got)
	}
}

func newAppPAdESTestSigner(t *testing.T) *pmcrypto.Signer {
	t.Helper()

	privateKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("generate signing key: %v", err)
	}
	now := time.Now().UTC()
	template := &x509.Certificate{
		SerialNumber: big.NewInt(now.UnixNano()),
		Subject:      pkix.Name{CommonName: "GoPMgr Application Export Test"},
		NotBefore:    now.Add(-time.Hour),
		NotAfter:     now.Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
	}
	certificateDER, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		&privateKey.PublicKey,
		privateKey,
	)
	if err != nil {
		t.Fatalf("create signing certificate: %v", err)
	}
	certificate, err := x509.ParseCertificate(certificateDER)
	if err != nil {
		t.Fatalf("parse signing certificate: %v", err)
	}
	return &pmcrypto.Signer{Cert: certificate, PrivateKey: privateKey}
}

func newAppPAdESTestTimestampToken(t *testing.T, imprint []byte, generatedAt time.Time) []byte {
	t.Helper()

	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatalf("generate TSA key: %v", err)
	}
	ekuValue, err := asn1.Marshal([]asn1.ObjectIdentifier{appTestTimestampUsageOID})
	if err != nil {
		t.Fatalf("marshal TSA EKU: %v", err)
	}
	wallClock := time.Now().UTC()
	notBefore := generatedAt
	notAfter := generatedAt
	if wallClock.Before(notBefore) {
		notBefore = wallClock
	}
	if wallClock.After(notAfter) {
		notAfter = wallClock
	}
	template := &x509.Certificate{
		SerialNumber: big.NewInt(generatedAt.UnixNano()),
		Subject:      pkix.Name{CommonName: "GoPMgr Application Export Test TSA"},
		// The timestamp library records the wall clock in a CMS attribute while
		// TSTInfo carries generatedAt. Deriving the test-only certificate window
		// from both prevents deterministic protocol timestamps from expiring as
		// the real calendar advances.
		NotBefore: notBefore.Add(-24 * time.Hour),
		NotAfter:  notAfter.Add(24 * time.Hour),
		KeyUsage:  x509.KeyUsageDigitalSignature,
		ExtraExtensions: []pkix.Extension{{
			Id:       appTestTSExtendedKeyOID,
			Critical: true,
			Value:    ekuValue,
		}},
	}
	certificateDER, err := x509.CreateCertificate(
		rand.Reader,
		template,
		template,
		&privateKey.PublicKey,
		privateKey,
	)
	if err != nil {
		t.Fatalf("create TSA certificate: %v", err)
	}
	certificate, err := x509.ParseCertificate(certificateDER)
	if err != nil {
		t.Fatalf("parse TSA certificate: %v", err)
	}

	responseDER, err := (&timestamp.Timestamp{
		HashAlgorithm:     crypto.SHA256,
		HashedMessage:     append([]byte(nil), imprint...),
		Time:              generatedAt,
		Policy:            appTestTSPolicyOID,
		Nonce:             big.NewInt(26),
		AddTSACertificate: true,
	}).CreateResponseWithOpts(certificate, privateKey, crypto.SHA256)
	if err != nil {
		t.Fatalf("create timestamp response: %v", err)
	}
	parsed, err := timestamp.ParseResponse(responseDER)
	if err != nil {
		t.Fatalf("parse timestamp response: %v", err)
	}
	return append([]byte(nil), parsed.RawToken...)
}
