// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"gopmgr/internal/crypto"
)

// The escrow error returns and refusals that the database fault sweeps
// (escrow_fault_test.go) cannot reach: crypto and entropy failures, rows
// written outside GoPMgr, and outcomes an operation handles itself.

// escrowSurvivor is what must still work after a refused operation: key, the
// administrator key as it was before, opens username's sealed DEK, and
// holder, when named, can still open key from their own grant.
type escrowSurvivor struct {
	key      *EscrowSession
	username string
	dek      []byte
	holder   string
	holDEK   []byte
}

// survivorStore is a store where alice holds the administrator key and bob's
// DEK is sealed to it and his personal key attested by it.
func survivorStore(t *testing.T) (*Store, escrowSurvivor) {
	t.Helper()
	store, aliceDEK := escrowStore(t)
	key := openEscrow(t, store, "alice", aliceDEK)
	bobDEK := addUser(t, store, "bob", key)
	return store, escrowSurvivor{key: key, username: "bob", dek: bobDEK, holder: "alice", holDEK: aliceDEK}
}

func (s escrowSurvivor) check(t *testing.T, store *Store) {
	t.Helper()
	if s.key == nil {
		return // no administrator key existed before the operation
	}
	got, err := openSealedDEK(store, s.key, s.username)
	if err != nil || !slices.Equal(got, s.dek) {
		t.Errorf("the old key no longer opens %s's DEK: %v", s.username, err)
	}
	if s.holder != "" {
		if id := openEscrow(t, store, s.holder, s.holDEK).id; id != s.key.id {
			t.Errorf("%s's grant opens key %s, want the old key %s", s.holder, id, s.key.id)
		}
	}
}

// escrowRefusal is an operation that must fail and commit nothing.
type escrowRefusal struct {
	name    string
	arrange func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor)
	check   func(t *testing.T, err error)
}

func (tc escrowRefusal) run(t *testing.T, beforeOp func(t *testing.T)) {
	t.Helper()
	store, op, survivor := tc.arrange(t)
	before := escrowFaultState(t, store)
	if beforeOp != nil {
		beforeOp(t)
	}
	tc.check(t, op(store))
	after := escrowFaultState(t, store)
	for name, want := range before {
		if !reflect.DeepEqual(after[name], want) {
			t.Errorf("a refused operation changed persisted %s", name)
		}
	}
	survivor.check(t, store)
}

func wantIs(target error) func(*testing.T, error) {
	return func(t *testing.T, err error) {
		t.Helper()
		if !errors.Is(err, target) {
			t.Fatalf("got %v, want %v", err, target)
		}
	}
}

// wantUnnamed is for errors the standard library gives no sentinel or type:
// the error must contain every part, and must not be one of this package's
// or crypto's sentinels standing in for it.
func wantUnnamed(parts ...string) func(*testing.T, error) {
	return func(t *testing.T, err error) {
		t.Helper()
		for _, part := range parts {
			if err == nil || !strings.Contains(err.Error(), part) {
				t.Fatalf("got %v, want an error containing %q", err, part)
			}
		}
		for _, sentinel := range []error{
			ErrNoEscrowGrant, ErrEscrowMismatch, ErrPersonalKeyNotAttested, ErrNoPersonalKey,
			ErrStandbyChanged, ErrHoldsEscrowKey, ErrKeyStillHeld, crypto.ErrBadDEK, crypto.ErrEscrowOpen,
		} {
			if errors.Is(err, sentinel) {
				t.Errorf("got %v, which is %v", err, sentinel)
			}
		}
	}
}

func signInAlice(s escrowSurvivor) func(*Store) error {
	return func(store *Store) error { return store.EnrollAdminSession(s.holder, s.holDEK) }
}

func replaceKey(s escrowSurvivor) func(*Store) error {
	return func(store *Store) error {
		_, err := store.ReplaceEscrowKey(s.holder, s.holDEK, "")
		return err
	}
}

// nullUsernameRow is a store holding a row of table with a NULL username,
// which its TEXT PRIMARY KEY and foreign key both allow, though GoPMgr never
// writes one.
func nullUsernameRow(insert string, op func(escrowSurvivor) func(*Store) error) func(*testing.T) (*Store, func(*Store) error, escrowSurvivor) {
	return func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
		t.Helper()
		store, survivor := survivorStore(t)
		mustExec(t, store, insert, survivor.key.id)
		return store, op(survivor), survivor
	}
}

const (
	insertNullPersonalKey = `INSERT INTO personal_keys (username, public_key, wrapped_private_key, attestation, attested_escrow_key_id, created_at)
		VALUES (NULL, x'00', x'00', x'00', ?, '')`
	insertNullSealedDEK = `INSERT INTO sealed_deks (username, escrow_key_id, sealed, sealed_at) VALUES (NULL, ?, x'00', '')`
)

func TestEscrowRefusalsCommitNothing(t *testing.T) {
	t.Parallel()
	// The column and the cause: either alone fits other failures.
	nullScan := wantUnnamed(`name "username"`, "converting NULL to string is unsupported")
	for _, tc := range []escrowRefusal{
		{
			// The stored personal key does not open with a short DEK, so it
			// is deleted before wrapping its replacement fails.
			name: "short DEK at enrollment",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				return store, func(store *Store) error { return store.EnrollSession("bob", s.dek[:16]) }, s
			},
			check: wantIs(crypto.ErrBadDEK),
		},
		{
			// Pinning the new key fails after the old key is retired and
			// every sealed DEK removed.
			name: "short DEK making a new key",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				mustExec(t, store, `DELETE FROM escrow_grants`)
				aliceDEK := s.holDEK
				s.holder = ""
				return store, func(store *Store) error {
					_, err := store.CreateNewEscrowKey("alice", aliceDEK[:16], newKeyReason)
					return err
				}, s
			},
			check: wantIs(crypto.ErrBadDEK),
		},
		{
			name: "stored personal private key of the wrong length",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				wrapped, err := crypto.WrapPersonalKey(s.dek, "bob", []byte("short"))
				if err != nil {
					t.Fatalf("WrapPersonalKey: %v", err)
				}
				mustExec(t, store, `UPDATE personal_keys SET wrapped_private_key = ? WHERE username = 'bob'`, wrapped)
				return store, func(store *Store) error { return store.EnrollSession("bob", s.dek) }, s
			},
			check: wantUnnamed("invalid private key size"),
		},
		{
			// A pin of a key that does not exist, written with foreign keys
			// off before the first key is made, leaves nothing to grant to.
			name: "orphan pin before the first key",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store := openTestStore(t)
				_, dek, err := store.CreateAccountWithKey("", "alice", "Alice", statusPassword, true, nil)
				if err != nil {
					t.Fatalf("create alice: %v", err)
				}
				// One connection, since the pragma is per connection. The
				// closure returns it even when a statement fails the test.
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
				return store, func(store *Store) error { return store.EnrollAdminSession("alice", dek) }, escrowSurvivor{}
			},
			check: wantIs(ErrNoPersonalKey),
		},
		{name: "NULL personal key row at sign-in", arrange: nullUsernameRow(insertNullPersonalKey, signInAlice), check: nullScan},
		{name: "NULL personal key row at replacement", arrange: nullUsernameRow(insertNullPersonalKey, replaceKey), check: nullScan},
		{name: "NULL sealed DEK row at sign-in", arrange: nullUsernameRow(insertNullSealedDEK, signInAlice), check: nullScan},
		{name: "NULL sealed DEK row at replacement", arrange: nullUsernameRow(insertNullSealedDEK, replaceKey), check: nullScan},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			tc.run(t, nil)
		})
	}
}

// An entropy failure is returned and commits nothing. Not parallel: it
// replaces crypto/rand.Reader.
func TestEscrowEntropyFailuresCommitNothing(t *testing.T) {
	// at names the read that failed, so a failure elsewhere does not pass.
	at := func(wrap string) func(*testing.T, error) {
		return func(t *testing.T, err error) {
			t.Helper()
			if !errors.Is(err, errInjectedRandFailure) || !strings.Contains(err.Error(), wrap) {
				t.Fatalf("got %v, want the injected failure at %q", err, wrap)
			}
		}
	}
	for _, tc := range []escrowRefusal{
		{
			name: "first key",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store := openTestStore(t)
				_, dek, err := store.CreateAccountWithKey("", "alice", "Alice", statusPassword, true, nil)
				if err != nil {
					t.Fatalf("create alice: %v", err)
				}
				return store, func(store *Store) error { return store.EnrollAdminSession("alice", dek) }, escrowSurvivor{}
			},
			check: at("crypto: escrow key id:"),
		},
		{
			name: "replacement key",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				return store, replaceKey(s), s
			},
			check: at("crypto: escrow key id:"),
		},
		{
			name: "new key",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				mustExec(t, store, `DELETE FROM escrow_grants`)
				aliceDEK := s.holDEK
				s.holder = ""
				return store, func(store *Store) error {
					_, err := store.CreateNewEscrowKey("alice", aliceDEK, newKeyReason)
					return err
				}, s
			},
			check: at("crypto: escrow key id:"),
		},
		{
			name: "personal key nonce",
			arrange: func(t *testing.T) (*Store, func(*Store) error, escrowSurvivor) {
				store, s := survivorStore(t)
				mustExec(t, store, `DELETE FROM personal_keys WHERE username = 'bob'`)
				return store, func(store *Store) error { return store.EnrollSession("bob", s.dek) }, s
			},
			check: at("crypto: personal key nonce:"),
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.run(t, func(t *testing.T) { withRecoveryRandReaderFailingAtCall(t, 1) })
		})
	}
}

// A grant whose holder pins another key is unusable: it is removed and
// recorded, that is committed, and nothing else changes.
func TestAGrantItsHolderDoesNotPinIsRemovedAndRecorded(t *testing.T) {
	t.Parallel()
	store, s := survivorStore(t)
	mustExec(t, store, `INSERT INTO escrow_keys (id, kem_id, public_key, created_at, retired_at) VALUES ('retired', 32, x'00', 'then', 'then')`)
	mustExec(t, store, `UPDATE escrow_pins SET escrow_key_id = 'retired' WHERE username = 'alice'`)
	before := escrowFaultState(t, store)

	session, err := store.OpenEscrow("alice", s.holDEK)
	if session != nil || !errors.Is(err, ErrEscrowMismatch) {
		t.Fatalf("OpenEscrow = %v, %v; want no session and ErrEscrowMismatch", session, err)
	}
	after := escrowFaultState(t, store)
	for name, want := range before {
		if name != "grants" && name != "events" && !reflect.DeepEqual(after[name], want) {
			t.Errorf("refusing the grant changed persisted %s", name)
		}
	}
	if len(after["grants"]) != 0 {
		t.Error("the unusable grant was kept")
	}
	if added := len(after["events"]) - len(before["events"]); added != 1 {
		t.Fatalf("%d events recorded, want 1", added)
	}
	if !reflect.DeepEqual(after["events"][:len(before["events"])], before["events"]) {
		t.Error("refusing the grant rewrote an earlier event")
	}
	if e := latestEvent(t, store); e.Action != AccountEscrowKeyMismatch || e.Username != "alice" {
		t.Errorf("recorded %s for %s, want the mismatch for alice", e.Action, e.Username)
	}
}

// Failing to record a refused attestation does not replace the refusal.
func TestARefusedAttestationIsReturnedWhenRecordingItFails(t *testing.T) {
	t.Parallel()
	store, s := survivorStore(t)
	markPasswordSet(t, store, "bob")
	if err := store.PromoteAdmin("alice", s.holDEK, "bob"); err != nil {
		t.Fatalf("PromoteAdmin(bob): %v", err)
	}
	_, attackerPub := attackerKeyPair(t)
	mustExec(t, store, `UPDATE personal_keys SET public_key = ? WHERE username = 'bob'`, attackerPub)
	faults := installEscrowFaults(t, store)
	before := escrowFaultState(t, store)

	const record = `INSERT INTO account_events (occurred_at, actor, username, action, detail) VALUES (?, ?, ?, ?, ?)`
	faults.arm(escrowFault{alsoFail: record})
	_, err := store.SetStandby("alice", s.holDEK, "bob", 30)
	calls := faults.disarm()

	if !errors.Is(err, ErrPersonalKeyNotAttested) {
		t.Fatalf("SetStandby = %v, want ErrPersonalKeyNotAttested", err)
	}
	if !slices.ContainsFunc(calls, func(c escrowCall) bool { return c.query == record }) {
		t.Fatal("recording the refusal was never attempted, so nothing was tested")
	}
	if after := escrowFaultState(t, store); !reflect.DeepEqual(after, before) {
		t.Error("a refused standby change was committed")
	}
}

// A named standby with no personal key cannot be granted the new key; the
// replacement still happens for the super administrator.
func TestReplacementSkipsAStandbyWithNoPersonalKey(t *testing.T) {
	t.Parallel()
	store, aliceDEK, _, _ := standbyStore(t)
	mustSetStandby(t, store, "alice", aliceDEK, "dave", 30)
	mustExec(t, store, `DELETE FROM personal_keys WHERE username = 'dave'`)
	oldID := activeKeyID(t, store)

	if _, err := store.ReplaceEscrowKey("alice", aliceDEK, "dave"); err != nil {
		t.Fatalf("ReplaceEscrowKey: %v", err)
	}
	if n := countRows(t, store, "escrow_grants", "admin_username = 'dave'"); n != 0 {
		t.Errorf("dave holds %d grants, want none", n)
	}
	if id := openEscrow(t, store, "alice", aliceDEK).id; id == oldID {
		t.Error("the key was not replaced")
	}
}

// A pending replacement is left pending, without error, by an account that
// is not the one to run it.
func TestAPendingReplacementIsLeftToTheOneWhoRunsIt(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		bobHolds bool
	}{
		{"holds no key", false},
		// Neither super administrator nor standby, with a grant left over.
		{"holds a key but may not rotate", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, aliceDEK, bobDEK := superStore(t)
			if tc.bobHolds {
				mustSetStandby(t, store, "alice", aliceDEK, "bob", 30)
				mustExec(t, store, `UPDATE super_succession SET standby = NULL`)
				openEscrow(t, store, "bob", bobDEK)
			}
			mustExec(t, store, `INSERT INTO escrow_rotation_pending (id, reason, marked_at) VALUES (1, 'test', '2026-12-08T00:00:00Z')`)
			before := escrowFaultState(t, store)

			if err := store.RunPendingRotation("bob", bobDEK); err != nil {
				t.Fatalf("RunPendingRotation: %v", err)
			}
			if after := escrowFaultState(t, store); !reflect.DeepEqual(after, before) {
				t.Error("an account that may not run the replacement changed persisted rows")
			}
		})
	}
}
