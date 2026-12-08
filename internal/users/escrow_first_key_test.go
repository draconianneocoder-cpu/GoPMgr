// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"database/sql/driver"
	"errors"
	"reflect"
	"slices"
	"testing"
)

// A pin of an escrow key that does not exist, written outside GoPMgr before
// the first key is made, stops that key being made. The refusal is recorded
// (ESC-01): sign-in still succeeds, one event is written however often it is
// tried, and the pin is left as evidence.

// orphanPinStore returns a store whose first administrator, alice, has never
// had an escrow session; tamper adds the orphan pin.
func orphanPinStore(t *testing.T, tamper bool) (*Store, []byte) {
	t.Helper()
	store := openTestStore(t)
	_, dek, err := store.CreateAccountWithKey("", "alice", "Alice", statusPassword, true, nil)
	if err != nil {
		t.Fatalf("create alice: %v", err)
	}
	t.Cleanup(func() { clear(dek) })
	if !tamper {
		return store, dek
	}
	// One connection, since the pragma is per connection. The closure
	// returns it even when a statement fails the test.
	func() {
		conn, err := store.conn.Conn(t.Context())
		if err != nil {
			t.Fatalf("take a connection: %v", err)
		}
		defer func() {
			if err := conn.Close(); err != nil {
				t.Errorf("return the connection: %v", err)
			}
		}()
		for _, stmt := range []string{
			`PRAGMA foreign_keys = off`,
			`INSERT INTO escrow_pins (username, escrow_key_id, pin) VALUES ('alice', 'ghost', x'00')`,
			`PRAGMA foreign_keys = on`,
		} {
			if _, err := conn.ExecContext(t.Context(), stmt); err != nil {
				t.Fatalf("%s: %v", stmt, err)
			}
		}
	}()
	return store, dek
}

// everyRow snapshots every table of the account file, by table name.
func everyRow(t *testing.T, store *Store) map[string][][]driver.Value {
	t.Helper()
	read := func(query string) [][]driver.Value {
		rows, err := store.conn.Query(query)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		_, values, err := readEscrowIterationRows(rows)
		if err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return values
	}
	state := map[string][][]driver.Value{}
	for _, table := range read(`SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`) {
		name, ok := table[0].(string)
		if !ok {
			t.Fatalf("table name %v is not text", table[0])
		}
		state[name] = read(`SELECT * FROM "` + name + `" ORDER BY 1, 2`)
	}
	return state
}

// withoutLastLogin returns the users rows with last_login blanked, and the
// values it held.
func withoutLastLogin(t *testing.T, store *Store, rows [][]driver.Value) (rest [][]driver.Value, stamps []driver.Value) {
	t.Helper()
	columns, err := store.usersColumns()
	if err != nil {
		t.Fatalf("users columns: %v", err)
	}
	at := slices.Index(columns, "last_login")
	if at < 0 {
		t.Fatal("users has no last_login column")
	}
	for _, row := range rows {
		row = slices.Clone(row)
		stamps = append(stamps, row[at])
		row[at] = nil
		rest = append(rest, row)
	}
	return rest, stamps
}

// otherSequences drops the history's row-id counter, which appending an
// event advances.
func otherSequences(rows [][]driver.Value) [][]driver.Value {
	return slices.DeleteFunc(slices.Clone(rows), func(row []driver.Value) bool { return row[0] == "account_events" })
}

func firstKeyRefusals(t *testing.T, store *Store) int {
	t.Helper()
	return countRows(t, store, "account_events",
		"actor = 'alice' AND username = 'alice' AND action = ? AND detail = ?", AccountEscrowKeyMismatch, firstKeyRefusedDetail)
}

func TestARefusedFirstKeyIsRecordedOnceAndSignInSucceeds(t *testing.T) {
	t.Parallel()
	// Control: the same sign-in without the pin makes the key and records
	// no refusal.
	clean, _ := orphanPinStore(t, false)
	if _, _, dek, err := clean.SignIn("alice", statusPassword); err != nil {
		t.Fatalf("clean sign-in: %v", err)
	} else {
		clear(dek)
	}
	if activeKeyID(t, clean) == "" || firstKeyRefusals(t, clean) != 0 {
		t.Fatal("a clean first sign-in must make the key and record no refusal")
	}

	store, _ := orphanPinStore(t, true)
	before := everyRow(t, store)
	_, _, dek, err := store.SignIn("alice", statusPassword)
	if err != nil {
		t.Fatalf("sign-in with an orphan pin: %v", err)
	}
	clear(dek)
	after := everyRow(t, store)

	// Beyond the sign-in stamp, the refusal event is the only write.
	if len(after) != len(before) {
		t.Fatalf("the account file has %d tables, had %d", len(after), len(before))
	}
	for name, want := range before {
		if name != "users" && name != "account_events" && name != "sqlite_sequence" && !reflect.DeepEqual(after[name], want) {
			t.Errorf("sign-in changed %s", name)
		}
	}
	if !reflect.DeepEqual(otherSequences(after["sqlite_sequence"]), otherSequences(before["sqlite_sequence"])) {
		t.Error("sign-in advanced another table's row-id counter")
	}
	wantUsers, wasStamps := withoutLastLogin(t, store, before["users"])
	gotUsers, isStamps := withoutLastLogin(t, store, after["users"])
	if !reflect.DeepEqual(gotUsers, wantUsers) || reflect.DeepEqual(isStamps, wasStamps) {
		t.Error("sign-in must change the account's last_login and nothing else of it")
	}
	events := after["account_events"]
	if len(events) != len(before["account_events"])+1 ||
		!reflect.DeepEqual(events[:len(before["account_events"])], before["account_events"]) {
		t.Fatalf("want one event appended to the earlier ones, got %d after %d", len(events), len(before["account_events"]))
	}
	if firstKeyRefusals(t, store) != 1 {
		t.Fatalf("recorded %v, want the first-key refusal", eventActions(t, store))
	}

	// Every later attempt, by either entry point, keeps the first event.
	_, _, dek, err = store.SignIn("alice", statusPassword)
	if err != nil {
		t.Fatalf("second sign-in: %v", err)
	}
	defer clear(dek)
	if err := store.EnrollAdminSession("alice", dek); !errors.Is(err, ErrNoPersonalKey) {
		t.Fatalf("EnrollAdminSession = %v, want ErrNoPersonalKey", err)
	}
	if again := everyRow(t, store)["account_events"]; !reflect.DeepEqual(again, events) {
		t.Errorf("a repeated refusal changed the history: %d events, want %d", len(again), len(events))
	}
}

// The first account and a claim of the administrator role make the key
// through EnrollAdminSession, which records the refusal too.
func TestEnrollAdminSessionRecordsARefusedFirstKey(t *testing.T) {
	t.Parallel()
	store, dek := orphanPinStore(t, true)
	before := everyRow(t, store)
	if err := store.EnrollAdminSession("alice", dek); !errors.Is(err, ErrNoPersonalKey) {
		t.Fatalf("EnrollAdminSession = %v, want ErrNoPersonalKey", err)
	}
	after := everyRow(t, store)
	for name, want := range before {
		if name != "account_events" && name != "sqlite_sequence" && !reflect.DeepEqual(after[name], want) {
			t.Errorf("a refused first key changed %s", name)
		}
	}
	if !reflect.DeepEqual(otherSequences(after["sqlite_sequence"]), otherSequences(before["sqlite_sequence"])) {
		t.Error("a refused first key advanced another table's row-id counter")
	}
	if len(after["account_events"]) != len(before["account_events"])+1 || firstKeyRefusals(t, store) != 1 {
		t.Fatalf("recorded %v, want one first-key refusal", eventActions(t, store))
	}
}

// Failing to record the refusal does not fail the sign-in.
func TestSignInSucceedsWhenRecordingARefusedFirstKeyFails(t *testing.T) {
	t.Parallel()
	store, _ := orphanPinStore(t, true)
	faults := installEscrowFaults(t, store)
	faults.arm(escrowFault{alsoFail: firstKeyRefusalSeen})
	_, _, dek, err := store.SignIn("alice", statusPassword)
	calls := faults.disarm()
	if err != nil {
		t.Fatalf("sign-in: %v", err)
	}
	clear(dek)
	if !slices.ContainsFunc(calls, func(c escrowCall) bool { return c.query == firstKeyRefusalSeen }) {
		t.Fatal("recording the refusal was never attempted, so nothing was tested")
	}
	if firstKeyRefusals(t, store) != 0 {
		t.Error("a refusal was recorded though its check failed")
	}
}
