// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"slices"
	"strings"
	"testing"
)

// The history of a project written by the code of v1.1.0-alpha.1 with Go's
// older JSON encoder. The fourth event names a signature file whose path is not
// valid UTF-8, which that encoder writes differently (REL-53).
var olderChain = []AuditEvent{
	{
		ID: "audit_6ee2d246", ProjectID: "prj_c49c3b17", SequenceNumber: 1,
		PreviousEventHash: "",
		EventHash:         "af94a4f5288bbd7e6808ba09ab22b5ef41496fd25abec3449b9e02f830a64c99",
		EventType:         "project.create", EntityType: "project", EntityID: "prj_c49c3b17",
		BeforeCanonicalJSON: `null`,
		AfterCanonicalJSON:  "{\"budget\":0,\"country_code\":\"US\",\"created_at\":\"2026-12-28T22:08:12.293987Z\",\"description\":\"\",\"end_date\":\"\",\"id\":\"prj_c49c3b17\",\"industry\":\"\",\"methodology\":\"\",\"name\":\"Old \\u003cb\\u003e\\u0026\\u2028 é\uFFFD\",\"owner\":\"\",\"phase\":\"\",\"start_date\":\"\",\"status\":\"\",\"sub_category\":\"\",\"time_zone\":\"America/New_York\",\"updated_at\":\"2026-12-28T22:08:12.293987Z\"}",
		TimestampUTC:        "2026-12-28T22:08:12.29427Z", SignatureStatus: "unsigned",
	},
	{
		ID: "audit_4f541661", ProjectID: "prj_c49c3b17", SequenceNumber: 2,
		PreviousEventHash: "af94a4f5288bbd7e6808ba09ab22b5ef41496fd25abec3449b9e02f830a64c99",
		EventHash:         "aec53e91873a0cb235af51b090b51148e673a206c4b4e5cc892ec0059fb9cf91",
		EventType:         "chart.create", EntityType: "chart", EntityID: "chart_a3cdb033",
		BeforeCanonicalJSON: `null`,
		AfterCanonicalJSON:  `{"config":"{}","created_at":"2026-12-28T22:08:12.294382Z","data":"{\"nodes\":[{\"id\":\"a\",\"title\":\"\u003cé€😀\u003e\"}],\"edges\":[]}","id":"chart_a3cdb033","kind":"cpm","project_id":"prj_c49c3b17","template_id":"","title":"Plan \"1\"","updated_at":"2026-12-28T22:08:12.294382Z"}`,
		TimestampUTC:        "2026-12-28T22:08:12.294469Z", SignatureStatus: "unsigned",
	},
	{
		ID: "audit_091cf280", ProjectID: "prj_c49c3b17", SequenceNumber: 3,
		PreviousEventHash: "aec53e91873a0cb235af51b090b51148e673a206c4b4e5cc892ec0059fb9cf91",
		EventHash:         "d92fdae653f41f66a42f1d0d06db5bc93d246ae6914b428ef1b8be455fc4eb33",
		EventType:         "chart.update", EntityType: "chart", EntityID: "chart_a3cdb033",
		BeforeCanonicalJSON: `{"config":"{}","created_at":"2026-12-28T22:08:12.294382Z","data":"{\"nodes\":[{\"id\":\"a\",\"title\":\"\u003cé€😀\u003e\"}],\"edges\":[]}","id":"chart_a3cdb033","kind":"cpm","project_id":"prj_c49c3b17","template_id":"","title":"Plan \"1\"","updated_at":"2026-12-28T22:08:12.294382Z"}`,
		AfterCanonicalJSON:  `{"config":"{}","created_at":"2026-12-28T22:08:12.294382Z","data":"{\"nodes\":[{\"id\":\"a\",\"title\":\"\u003cé€😀\u003e\"}],\"edges\":[]}","id":"chart_a3cdb033","kind":"cpm","project_id":"prj_c49c3b17","template_id":"","title":"Plan 2","updated_at":"2026-12-28T22:08:12.294549Z"}`,
		TimestampUTC:        "2026-12-28T22:08:12.29461Z", SignatureStatus: "unsigned",
	},
	{
		ID: "audit_7615da14", ProjectID: "prj_c49c3b17", SequenceNumber: 4,
		PreviousEventHash: "d92fdae653f41f66a42f1d0d06db5bc93d246ae6914b428ef1b8be455fc4eb33",
		EventHash:         "a942a234a8fb95058ac3b582cee5212f42bff62347c3d088a510bd4c385381c8",
		EventType:         "document.signature", EntityType: "document", EntityID: "doc-1",
		BeforeCanonicalJSON: `null`,
		AfterCanonicalJSON:  `{"document_id":"doc-1"}`,
		TimestampUTC:        "2026-12-28T22:08:12.294708Z", SignatureStatus: "gpg_signed",
		SignatureBlobOptional: "/srv/Pläne\uFFFD/caf\xe9\xe2\x82.pdf.asc",
	},
	{
		ID: "audit_ced7409c", ProjectID: "prj_c49c3b17", SequenceNumber: 5,
		PreviousEventHash: "a942a234a8fb95058ac3b582cee5212f42bff62347c3d088a510bd4c385381c8",
		EventHash:         "2d2102c9f59894b153e793c15f35458181ccbe826ce83db6c0c6c5a3f99ebb6f",
		EventType:         "chart.update", EntityType: "chart", EntityID: "chart_a3cdb033",
		BeforeCanonicalJSON: `{"config":"{}","created_at":"2026-12-28T22:08:12.294382Z","data":"{\"nodes\":[{\"id\":\"a\",\"title\":\"\u003cé€😀\u003e\"}],\"edges\":[]}","id":"chart_a3cdb033","kind":"cpm","project_id":"prj_c49c3b17","template_id":"","title":"Plan 2","updated_at":"2026-12-28T22:08:12.294549Z"}`,
		AfterCanonicalJSON:  `{"config":"{}","created_at":"2026-12-28T22:08:12.294382Z","data":"{\"nodes\":[{\"id\":\"a\",\"title\":\"\u003cé€😀\u003e\"}],\"edges\":[]}","id":"chart_a3cdb033","kind":"cpm","project_id":"prj_c49c3b17","template_id":"","title":"Plan 3","updated_at":"2026-12-28T22:08:12.294775Z"}`,
		TimestampUTC:        "2026-12-28T22:08:12.294823Z", SignatureStatus: "unsigned",
	},
}

const olderSignature = 3 // index of the event with the path

func verifyStoredChain(t *testing.T, events []AuditEvent) AuditVerification {
	t.Helper()
	d := newBackupTestDB(t)
	for _, e := range events {
		if _, err := d.Conn.Exec(
			`INSERT INTO audit_events(
				id, project_id, sequence_number, previous_event_hash, event_hash,
				event_type, entity_type, entity_id, before_canonical_json,
				after_canonical_json, user_id, session_id, timestamp_utc,
				signature_status, signature_blob_optional
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			e.ID, e.ProjectID, e.SequenceNumber, e.PreviousEventHash, e.EventHash,
			e.EventType, e.EntityType, e.EntityID, e.BeforeCanonicalJSON,
			e.AfterCanonicalJSON, e.UserID, e.SessionID, e.TimestampUTC,
			e.SignatureStatus, e.SignatureBlobOptional,
		); err != nil {
			t.Fatal(err)
		}
	}
	report, err := d.VerifyAuditChain(events[0].ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	return report
}

func TestVerifyAuditChainAcceptsTheOlderHashOfAPathThatIsNotUTF8(t *testing.T) {
	report := verifyStoredChain(t, olderChain)
	if !report.Valid || report.CheckedEvents != len(olderChain) {
		t.Fatalf("verification = %+v, want %d valid events", report, len(olderChain))
	}
}

func TestVerifyAuditChainStillReportsAChangeToAnOlderEvent(t *testing.T) {
	path := olderChain[olderSignature].SignatureBlobOptional
	for name, change := range map[string]func(*AuditEvent){
		"another folder":                   func(e *AuditEvent) { e.SignatureBlobOptional = strings.Replace(path, "/srv/", "/tmp/", 1) },
		"another document":                 func(e *AuditEvent) { e.EntityID = "doc-2" },
		"an invalid byte removed":          func(e *AuditEvent) { e.SignatureBlobOptional = strings.Replace(path, "\x82", "", 1) },
		"an invalid byte made a character": func(e *AuditEvent) { e.SignatureBlobOptional = strings.Replace(path, "\xe9", "\uFFFD", 1) },
		"every invalid byte made characters": func(e *AuditEvent) {
			e.SignatureBlobOptional = strings.NewReplacer("\xe9", "\uFFFD", "\xe2\x82", "\uFFFD\uFFFD").Replace(path)
		},
	} {
		events := slices.Clone(olderChain)
		change(&events[olderSignature])
		if report := verifyStoredChain(t, events); report.Valid || report.FirstInvalidSequence != 4 || report.FirstInvalidReason != "event hash mismatch" {
			t.Errorf("%s: verification = %+v, want a hash mismatch at event 4", name, report)
		}
	}
}

// New events keep the current form, and both forms are accepted. The expected
// values come from the separate Python program.
func TestAuditHashOfInvalidTextKnownAnswers(t *testing.T) {
	short := AuditEvent{
		ProjectID: "p<1>", SequenceNumber: 2,
		PreviousEventHash: "a64038b7fc3bf18c49efd4a3776129c20aaea7603428d17cadb6419c60c57657",
		EventType:         "update", EntityType: "chart", EntityID: `c"\`,
		BeforeCanonicalJSON: "{\"t\":\"<b>&\\\"q\\\" \x01\b\f\n\r\t\x7f é€😀\u2028\u2029 \xff\xe2\x82 \xed\xa0\x80\"}",
		AfterCanonicalJSON:  strings.Repeat(`€"`, 40000),
		UserID:              "zoë", SessionID: "s&2",
		TimestampUTC: "2026-01-05T08:00:01.000000000Z", SignatureStatus: "signed", SignatureBlobOptional: "sig\n",
	}
	// Invalid bytes, real U+FFFD characters and an emoji at the ends of blocks.
	long := short
	long.SequenceNumber, long.PreviousEventHash = 7, "previous"
	long.BeforeCanonicalJSON, long.AfterCanonicalJSON = "null", "null"
	long.SignatureBlobOptional = strings.Repeat("x", 32766) + "\xe9\xe2\x82\uFFFD\x80\x80" + strings.Repeat("y", 32763) + "😀\xff\uFFFD"

	for _, tc := range []struct {
		event          AuditEvent
		current, older string
	}{
		{short, "df08cc39ade9a444652606eb96341cd7bc0319c6c8e277dd22cc81346091b81c", "b868f8b50c89fbc853db0bd0fad4e8b77632be42a59a742961d84c6d81681831"},
		{long, "c4d771bccece571e116ab01f5b8d7a78cb9041463a779fdc70f0d2e6defc6488", "18c87d1d287cbf2b5cc7046ab6889fbd81c0c41f1a33ddf90e0f9d01c10e6378"},
	} {
		if got := eventHash(tc.event); got != tc.current {
			t.Errorf("event %d: hash = %s, want %s", tc.event.SequenceNumber, got, tc.current)
		}
		before := AuditVerification{Valid: true, CheckedEvents: int(tc.event.SequenceNumber) - 1, TerminalEventHash: tc.event.PreviousEventHash}
		for form, hash := range map[string]string{"current": tc.current, "older": tc.older} {
			tc.event.EventHash = hash
			if report := checkAuditEvent(before, tc.event); !report.Valid {
				t.Errorf("event %d: the %s form is refused: %s", tc.event.SequenceNumber, form, report.FirstInvalidReason)
			}
		}
	}
}
