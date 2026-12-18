// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// This fixture exercises the ADR-011 wire shape without exposing a new
// writer to normal project operations.
func compactAuditFixture(projectID string) (AuditEventInput, error) {
	type change struct {
		EntityType string `json:"entity_type"`
		EntityID   string `json:"entity_id"`
		Field      string `json:"field"`
		Before     string `json:"before"`
		After      string `json:"after"`
	}
	const generationID = "generation-1"
	payload := struct {
		Version          string   `json:"audit_payload_version"`
		CommandID        string   `json:"command_id"`
		GenerationID     string   `json:"generation_id"`
		ExpectedRevision int64    `json:"expected_revision,string"`
		NewRevision      int64    `json:"new_revision,string"`
		Operation        string   `json:"operation"`
		Changes          []change `json:"changes"`
	}{
		Version: "1", CommandID: "command-1", GenerationID: generationID,
		ExpectedRevision: 9007199254740992, NewRevision: 9007199254740993,
		Operation: "task.patch",
		Changes: []change{{
			EntityType: "activity", EntityID: "task-1", Field: "budgeted_cost_hundredths",
			Before: "1250", After: "1251",
		}},
	}
	body, err := json.Marshal(payload)
	return AuditEventInput{
		ProjectID: projectID, EventType: "schedule.command",
		EntityType: "schedule_generation", EntityID: generationID, AfterJSON: string(body),
	}, err
}

func TestCompactAuditBridgeOnEncryptedLegacyCopy(t *testing.T) {
	dek := testDEK(t, 0x42)
	source := filepath.Join(t.TempDir(), "legacy.gopmgr")
	seed := openAuditBridgeFixture(t, source, dek, InitEncryptedDB)
	project, err := seed.UpsertProject(Project{Name: "Synthetic audit proof", CurrencyCode: "USD"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := seed.AppendAuditEvent(AuditEventInput{
		ProjectID: project.ID, EventType: "chart.update", EntityType: "chart",
		EntityID: "chart-1", BeforeJSON: `{"title":"Draft"}`, AfterJSON: `{"title":"Baseline"}`,
	}); err != nil {
		t.Fatal(err)
	}
	closeAuditBridgeFixture(t, seed)
	requireEncryptedHeader(t, source)
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(source + suffix); !errors.Is(err, fs.ErrNotExist) {
			t.Fatalf("closed legacy fixture has sidecar %s or stat error: %v", suffix, err)
		}
	}
	frozen, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	legacy, legacyReport := readAuditBridgeFixture(t, source, dek, project.ID)
	if len(legacy) != 2 || legacy[0].SequenceNumber != 1 || legacy[1].SequenceNumber != 2 ||
		!legacyReport.Valid || legacyReport.CheckedEvents != 2 || legacyReport.TerminalEventHash != legacy[1].EventHash {
		t.Fatalf("unexpected frozen chain: events=%+v verification=%+v", legacy, legacyReport)
	}
	const wantBody = `{"audit_payload_version":"1","changes":[{"after":"1251","before":"1250","entity_id":"task-1","entity_type":"activity","field":"budgeted_cost_hundredths"}],"command_id":"command-1","expected_revision":"9007199254740992","generation_id":"generation-1","new_revision":"9007199254740993","operation":"task.patch"}`

	t.Run("compact append survives reopen and detects legacy tampering", func(t *testing.T) {
		copyPath := filepath.Join(t.TempDir(), "mixed.gopmgr")
		if err := os.WriteFile(copyPath, frozen, 0o600); err != nil {
			t.Fatal(err)
		}
		mixed := openAuditBridgeFixture(t, copyPath, dek, InitEncryptedDB)
		input, err := compactAuditFixture(project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := mixed.AppendAuditEvent(input); err != nil {
			t.Fatal(err)
		}
		closeAuditBridgeFixture(t, mixed)
		requireEncryptedHeader(t, copyPath)
		events, report := readAuditBridgeFixture(t, copyPath, dek, project.ID)
		if len(events) != 3 || !slices.Equal(events[:2], legacy) {
			t.Fatalf("append changed the frozen legacy rows or event count: %+v", events)
		}
		got := events[2]
		if got.SequenceNumber != 3 || got.PreviousEventHash != legacyReport.TerminalEventHash ||
			got.EventType != "schedule.command" || got.EntityType != "schedule_generation" ||
			got.EntityID != "generation-1" || got.BeforeCanonicalJSON != "null" || got.AfterCanonicalJSON != wantBody {
			t.Fatalf("reopened compact event violates ADR-011: %+v", got)
		}
		if !report.Valid || report.CheckedEvents != 3 || report.TerminalEventHash != got.EventHash {
			t.Fatalf("mixed chain verification: %+v", report)
		}

		tampered := openAuditBridgeFixture(t, copyPath, dek, InitEncryptedDB)
		victim := legacy[1]
		result, err := tampered.Conn.Exec(`UPDATE audit_events SET after_canonical_json = ? WHERE id = ?`, `{"title":"Changed"}`, victim.ID)
		if err != nil {
			t.Fatal(err)
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			t.Fatalf("legacy fault affected %d rows: %v", n, err)
		}
		closeAuditBridgeFixture(t, tampered)
		_, report = readAuditBridgeFixture(t, copyPath, dek, project.ID)
		if report.Valid || report.CheckedEvents != 2 || report.FirstInvalidEventID != victim.ID ||
			report.FirstInvalidSequence != 2 || report.FirstInvalidReason != "event hash mismatch" {
			t.Fatalf("mixed chain accepted the damaged legacy row or identified the wrong fault: %+v", report)
		}
	})

	t.Run("rejected compact insert leaves the persisted tip intact", func(t *testing.T) {
		copyPath := filepath.Join(t.TempDir(), "rejected.gopmgr")
		if err := os.WriteFile(copyPath, frozen, 0o600); err != nil {
			t.Fatal(err)
		}
		rejected := openAuditBridgeFixture(t, copyPath, dek, InitEncryptedDB)
		const failure = "compact fixture insert rejected"
		if _, err := rejected.Conn.Exec(`CREATE TRIGGER reject_compact_fixture
			BEFORE INSERT ON audit_events WHEN NEW.event_type = 'schedule.command'
			BEGIN SELECT RAISE(ABORT, 'compact fixture insert rejected'); END`); err != nil {
			t.Fatal(err)
		}
		input, err := compactAuditFixture(project.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := rejected.AppendAuditEvent(input); err == nil || !strings.Contains(err.Error(), failure) {
			t.Fatalf("append error = %v, want the fixture trigger rejection", err)
		}
		closeAuditBridgeFixture(t, rejected)
		events, report := readAuditBridgeFixture(t, copyPath, dek, project.ID)
		if !slices.Equal(events, legacy) || report != legacyReport {
			t.Fatalf("rejected append changed the persisted legacy chain: events=%+v verification=%+v", events, report)
		}
	})

	current, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(current, frozen) {
		t.Fatalf("proof changed the frozen encrypted source bytes: %v", err)
	}
}

func openAuditBridgeFixture(t *testing.T, path string, dek []byte, open func(string, []byte) (*Database, error)) *Database {
	t.Helper()
	d, err := open(path, dek)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeAuditBridgeFixture(t, d) })
	return d
}

func closeAuditBridgeFixture(t *testing.T, d *Database) {
	t.Helper()
	if err := d.Close(); err != nil {
		t.Fatalf("close encrypted audit fixture: %v", err)
	}
}

func readAuditBridgeFixture(t *testing.T, path string, dek []byte, projectID string) ([]AuditEvent, AuditVerification) {
	t.Helper()
	d := openAuditBridgeFixture(t, path, dek, OpenEncryptedReadOnly)
	defer closeAuditBridgeFixture(t, d)
	events, err := d.ListAuditEvents(projectID)
	if err != nil {
		t.Fatal(err)
	}
	report, err := d.VerifyAuditChain(projectID)
	if err != nil {
		t.Fatal(err)
	}
	return events, report
}
