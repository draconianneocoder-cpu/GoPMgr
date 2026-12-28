// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// Every stored chain depends on these bytes: a hash computed another way would
// report old projects as tampered with. The expected values come from a
// separate Python program that follows the written rules, not from this code.
func TestEventHashKnownAnswers(t *testing.T) {
	first := AuditEvent{
		ProjectID: "project-1", SequenceNumber: 1,
		EventType: "create", EntityType: "chart", EntityID: "chart-1",
		BeforeCanonicalJSON: "null", AfterCanonicalJSON: `{"a":1,"b":2}`,
		UserID: "user-1", SessionID: "session-1",
		TimestampUTC: "2026-01-05T08:00:00.000000000Z", SignatureStatus: "unsigned",
	}
	const firstHash = "a64038b7fc3bf18c49efd4a3776129c20aaea7603428d17cadb6419c60c57657"
	// Every kind of character that JSON escapes, and text of several blocks in
	// which characters cross the block ends.
	second := AuditEvent{
		ProjectID: "p<1>", SequenceNumber: 2, PreviousEventHash: firstHash,
		EventType: "update", EntityType: "chart", EntityID: `c"\`,
		BeforeCanonicalJSON: "{\"t\":\"<b>&\\\"q\\\" \x01\b\f\n\r\t\x7f é€😀\u2028\u2029\"}",
		AfterCanonicalJSON:  strings.Repeat(`€"`, 40000),
		UserID:              "zoë", SessionID: "s&2",
		TimestampUTC: "2026-01-05T08:00:01.000000000Z", SignatureStatus: "signed", SignatureBlobOptional: "sig\n",
	}
	if got := eventHash(first); got != firstHash {
		t.Errorf("first event = %s, want %s", got, firstHash)
	}
	if got, want := eventHash(second), "0894c75c74bd3c34aa9300aadae74b603c1a49670d381f8a0b6085781e1bea5a"; got != want {
		t.Errorf("second event = %s, want %s", got, want)
	}
}

// wholeEventHash is the original implementation: one JSON document in memory.
func wholeEventHash(event AuditEvent) string {
	payload, _ := json.Marshal(struct {
		ProjectID             string `json:"project_id"`
		SequenceNumber        int64  `json:"sequence_number"`
		PreviousEventHash     string `json:"previous_event_hash"`
		EventType             string `json:"event_type"`
		EntityType            string `json:"entity_type"`
		EntityID              string `json:"entity_id"`
		BeforeCanonicalJSON   string `json:"before_canonical_json"`
		AfterCanonicalJSON    string `json:"after_canonical_json"`
		UserID                string `json:"user_id"`
		SessionID             string `json:"session_id"`
		TimestampUTC          string `json:"timestamp_utc"`
		SignatureStatus       string `json:"signature_status"`
		SignatureBlobOptional string `json:"signature_blob_optional"`
	}{
		event.ProjectID, event.SequenceNumber, event.PreviousEventHash, event.EventType, event.EntityType,
		event.EntityID, event.BeforeCanonicalJSON, event.AfterCanonicalJSON, event.UserID, event.SessionID,
		event.TimestampUTC, event.SignatureStatus, event.SignatureBlobOptional,
	})
	sum := sha256.Sum256(append([]byte(event.PreviousEventHash), payload...))
	return hex.EncodeToString(sum[:])
}

// The hash is computed in blocks. A character or an invalid byte sequence at
// a block's end must come out as it does when the text is encoded whole.
func TestEventHashDoesNotDependOnWhereBlocksEnd(t *testing.T) {
	for _, text := range []string{
		"a", `"`, "<", "\b", "é", "€", "😀", "\u2028",
		"\xff", "\x80", "\xe2\x82", "\xf0\x9f\x98", "\xed\xa0\x80", "\x80\x80\x80\x80\x80", "é\x80€\xf0😀",
	} {
		for before := auditHashBlock - 9; before <= auditHashBlock+1; before++ {
			// The second copy crosses the end of a later block.
			s := strings.Repeat("x", before) + text + strings.Repeat("y", auditHashBlock-len(text)) + text
			event := AuditEvent{PreviousEventHash: "previous", SequenceNumber: 7, AfterCanonicalJSON: s}
			if got, want := eventHash(event), wholeEventHash(event); got != want {
				t.Errorf("%q after %d bytes: hash %s, want %s", text, before, got, want)
			}
		}
	}
}

// Hashing must not need memory for the event's text: a save hashes the whole
// chart twice, before and after, while it holds the project's write lock.
func TestEventHashDoesNotCopyTheEvent(t *testing.T) {
	const size = 16 << 20
	text := strings.Repeat(`"name":`, size/7)
	event := AuditEvent{BeforeCanonicalJSON: text, AfterCanonicalJSON: text}
	var start, end runtime.MemStats
	runtime.ReadMemStats(&start)
	eventHash(event)
	runtime.ReadMemStats(&end)
	// Encoding both texts whole allocated 231 MiB. In blocks it is almost
	// nothing, or 33 MiB with the race detector, which empties buffer pools.
	if got := end.TotalAlloc - start.TotalAlloc; got > 3*size {
		t.Fatalf("hashing two texts of %d MiB allocated %d MiB, want at most %d", size>>20, got>>20, 3*size>>20)
	}
}
