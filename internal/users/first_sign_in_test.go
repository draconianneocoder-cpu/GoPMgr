// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopmgr/internal/auth"
	"gopmgr/internal/crypto"
)

// ownPassword is the password a new user chooses at their first sign-in in
// these tests; statusPassword is the one their administrator gave them.
const ownPassword = "my-own-passphrase"

func mustSetPassword(t *testing.T, store *Store, username string) bool {
	t.Helper()
	var flag int
	if err := store.conn.QueryRow(`SELECT must_set_password FROM users WHERE username = ?`, username).Scan(&flag); err != nil {
		t.Fatalf("read must_set_password of %s: %v", username, err)
	}
	return flag == 1
}

// accountKeyRows is what the first sign-in may change, read back for
// comparison.
type accountKeyRows struct {
	hash, wrap         string
	codes, sealed      int
	pin                []byte
	personalPublic     []byte
	personalWrapped    []byte
	attestation        []byte
	attestedEscrowKey  string
	grants, firstEvent int
}

func readAccountKeyRows(t *testing.T, store *Store, username string) accountKeyRows {
	t.Helper()
	var r accountKeyRows
	if err := store.conn.QueryRow(`SELECT password_hash, wrapped_dek_pw FROM users WHERE username = ?`, username).Scan(&r.hash, &r.wrap); err != nil {
		t.Fatalf("read %s: %v", username, err)
	}
	r.codes = countRows(t, store, "recovery_codes", "username = ?", username)
	r.sealed = countRows(t, store, "sealed_deks", "username = ?", username)
	r.grants = countRows(t, store, "escrow_grants", "admin_username = ?", username)
	r.firstEvent = countRows(t, store, "account_events", "username = ? AND action = ?", username, AccountFirstPasswordSet)
	_ = store.conn.QueryRow(`SELECT pin FROM escrow_pins WHERE username = ?`, username).Scan(&r.pin)
	_ = store.conn.QueryRow(`SELECT public_key, wrapped_private_key, attestation, attested_escrow_key_id FROM personal_keys WHERE username = ?`, username).
		Scan(&r.personalPublic, &r.personalWrapped, &r.attestation, &r.attestedEscrowKey)
	return r
}

func TestAnAccountCreatedByAnotherMustSetItsOwnPassword(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	addUser(t, store, "bob", session)

	if mustSetPassword(t, store, "alice") {
		t.Fatal("the first account, which made itself, must not have to set its password")
	}
	if !mustSetPassword(t, store, "bob") {
		t.Fatal("an account created by an administrator must set its own password at first sign-in")
	}
	before := lastLogin(t, store, "bob")
	for name, signIn := range map[string]func(string, string) (Account, Principal, []byte, error){
		"SignIn":         store.SignIn,
		"SignInHeadless": store.SignInHeadless,
	} {
		_, _, dek, err := signIn("bob", statusPassword)
		if !errors.Is(err, ErrMustSetPassword) {
			t.Fatalf("%s with the administrator's password: err = %v, want ErrMustSetPassword", name, err)
		}
		if dek != nil {
			t.Fatalf("%s returned a key for an account that must set its password", name)
		}
	}
	if got := lastLogin(t, store, "bob"); got != before {
		t.Fatalf("a refused first sign-in recorded a sign-in: last_login %q -> %q", before, got)
	}
	// A wrong password is refused as a wrong password, so the flag tells
	// nothing to someone who does not know the password.
	if _, _, _, err := store.SignIn("bob", "not-the-password"); !errors.Is(err, auth.ErrMismatch) {
		t.Fatalf("wrong password: err = %v, want auth.ErrMismatch", err)
	}
}

func TestFirstSignInReplacesTheFirstKey(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	oldDEK := addUser(t, store, "bob", session)
	// Codes made before the first sign-in.
	if _, err := store.IssueRecoveryCodes("bob", oldDEK); err != nil {
		t.Fatalf("issue bob's codes: %v", err)
	}
	before := readAccountKeyRows(t, store, "bob")
	if before.codes == 0 || before.sealed != 1 || before.pin == nil || before.personalPublic == nil {
		t.Fatalf("fixture: bob is not enrolled with codes: %+v", before)
	}
	oldPersonal, err := crypto.UnwrapPersonalKey(oldDEK, "bob", before.personalWrapped)
	if err != nil {
		t.Fatalf("fixture: open bob's personal key with his first key: %v", err)
	}
	defer clear(oldPersonal)

	acc, _, newDEK, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
	if err != nil {
		t.Fatalf("CompleteFirstSignIn: %v", err)
	}
	defer clear(newDEK)
	if acc.Username != "bob" {
		t.Fatalf("signed in as %q, want bob", acc.Username)
	}
	if bytes.Equal(newDEK, oldDEK) {
		t.Fatal("the first sign-in kept the first key")
	}
	if mustSetPassword(t, store, "bob") {
		t.Fatal("the flag is still set after the first sign-in")
	}
	after := readAccountKeyRows(t, store, "bob")
	if after.codes != 0 {
		t.Fatalf("%d recovery codes made before the first sign-in remain", after.codes)
	}
	if after.firstEvent != 1 {
		t.Fatalf("first_password_set events = %d, want 1", after.firstEvent)
	}
	if _, err := crypto.UnwrapKey(after.wrap, statusPassword); err == nil {
		t.Fatal("the administrator's password still unwraps the stored key")
	}

	// Only the new password signs in from now on, to the new key.
	if _, _, _, err := store.SignIn("bob", statusPassword); !errors.Is(err, auth.ErrMismatch) {
		t.Fatalf("sign-in with the administrator's password: err = %v, want auth.ErrMismatch", err)
	}
	again, err := unlockDEK(store, "bob", ownPassword)
	if err != nil {
		t.Fatalf("sign in with the new password: %v", err)
	}
	defer clear(again)
	if !bytes.Equal(again, newDEK) {
		t.Fatal("the next sign-in unlocks a different key than the first sign-in returned")
	}

	// Escrow follows the new key: sealed to the same administrator key,
	// pinned with the new key, and with a personal key the old key never
	// opened.
	sealed, err := openSealedDEK(store, session, "bob")
	if err != nil {
		t.Fatalf("open bob's sealed key: %v", err)
	}
	defer clear(sealed)
	if !bytes.Equal(sealed, newDEK) {
		t.Fatal("the sealed key is not the new key")
	}
	if ok, err := crypto.VerifyEscrowPin(newDEK, "bob", session.id, session.public, after.pin); err != nil || !ok {
		t.Fatalf("bob's pin does not verify with the new key: ok=%v err=%v", ok, err)
	}
	if bytes.Equal(after.personalPublic, before.personalPublic) {
		t.Fatal("the first personal key pair was kept")
	}
	derived, err := crypto.EscrowPublicKey(oldPersonal)
	if err != nil {
		t.Fatalf("derive old personal public key: %v", err)
	}
	if bytes.Equal(derived, after.personalPublic) {
		t.Fatal("the stored personal public key still matches the old private key")
	}
	if _, err := crypto.UnwrapPersonalKey(newDEK, "bob", after.personalWrapped); err != nil {
		t.Fatalf("the new personal key does not open with the new key: %v", err)
	}
	if len(after.attestation) != 0 || after.attestedEscrowKey != "" {
		t.Fatal("the new personal key kept the old key's attestation")
	}
	// The new pair is made on purpose, not repaired from a key that did not
	// open.
	for _, unwanted := range []string{AccountEscrowReenrolled, AccountEscrowKeyMismatch, AccountPersonalKeyRepaired} {
		if n := countRows(t, store, "account_events", "username = 'bob' AND action = ?", unwanted); n != 0 {
			t.Fatalf("the first sign-in recorded %q", unwanted)
		}
	}
}

func TestFirstSignInRemovesAGrantSealedToTheOldPersonalKey(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	addUser(t, store, "bob", session)
	mustExec(t, store, `INSERT INTO escrow_grants (admin_username, escrow_key_id, sealed, granted_at) VALUES ('bob', ?, x'00', '2026-11-30T00:00:00Z')`, session.id)

	_, _, dek, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
	if err != nil {
		t.Fatalf("CompleteFirstSignIn: %v", err)
	}
	clear(dek)
	if n := countRows(t, store, "escrow_grants", "admin_username = 'bob'"); n != 0 {
		t.Fatal("a grant sealed to the old personal key was kept")
	}
	if n := countRows(t, store, "escrow_rotation_pending", "id = 1"); n != 1 {
		t.Fatal("removing a grant the old key opened did not mark the administrator key for replacement")
	}
}

func TestFirstSignInRefusals(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name    string
		user    string
		initial string
		next    string
		setup   func(t *testing.T, store *Store)
		want    error
	}{
		{name: "wrong initial password", user: "bob", initial: "not-the-password", next: ownPassword, want: auth.ErrMismatch},
		{name: "unknown account", user: "nobody", initial: statusPassword, next: ownPassword, want: ErrNoSuchUser},
		{name: "same password", user: "bob", initial: statusPassword, next: statusPassword, want: ErrPasswordUnchanged},
		{name: "short password", user: "bob", initial: statusPassword, next: "short", want: ErrPasswordTooShort},
		{name: "not pending", user: "alice", initial: statusPassword, next: ownPassword, want: ErrFirstSignInNotPending},
		{name: "disabled", user: "bob", initial: statusPassword, next: ownPassword, want: ErrAccountDisabled,
			setup: func(t *testing.T, store *Store) {
				if err := store.SetDisabled("alice", "bob", true); err != nil {
					t.Fatalf("disable bob: %v", err)
				}
			}},
		{name: "file in account folder", user: "bob", initial: statusPassword, next: ownPassword, want: ErrAccountFolderNotEmpty,
			setup: func(t *testing.T, store *Store) {
				path := filepath.Join(store.RootDir(), "bob", "projects", "planted.gpm")
				if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
		// A project database sits in a folder of its own below projects/,
		// so the check must look inside subfolders, not only at the top.
		{name: "project database in its own folder", user: "bob", initial: statusPassword, next: ownPassword, want: ErrAccountFolderNotEmpty,
			setup: func(t *testing.T, store *Store) {
				dir := filepath.Join(store.RootDir(), "bob", "projects", "planted-project")
				if err := os.MkdirAll(dir, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "project.gopmgr"), []byte("x"), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			store, aliceDEK := escrowStore(t)
			session := openEscrow(t, store, "alice", aliceDEK)
			addUser(t, store, "bob", session)
			if tc.setup != nil {
				tc.setup(t, store)
			}
			before := readAccountKeyRows(t, store, "bob")
			_, _, dek, err := store.CompleteFirstSignIn(tc.user, tc.initial, tc.next)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if dek != nil {
				t.Fatal("a refused first sign-in returned a key")
			}
			after := readAccountKeyRows(t, store, "bob")
			if after.hash != before.hash || after.wrap != before.wrap || !bytes.Equal(after.personalPublic, before.personalPublic) ||
				!bytes.Equal(after.pin, before.pin) || after.sealed != before.sealed || after.firstEvent != 0 {
				t.Fatal("a refused first sign-in changed the account")
			}
		})
	}
}

func TestSystemSchemaStampMarksFirstSignInSupport(t *testing.T) {
	t.Parallel()
	store, _ := escrowStore(t)
	stamp, err := readSystemSchemaStamp(t.Context(), store.conn)
	if err != nil {
		t.Fatal(err)
	}
	// A build before this change would ignore must_set_password and open a
	// session before the first sign-in, so it must refuse the file.
	if stamp < 2 {
		t.Fatalf("schema stamp = %d, want at least 2", stamp)
	}
}

func TestExistingAccountsCreatedByAnAdministratorGetOneNotice(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	bobDEK := addUser(t, store, "bob", session)
	addUser(t, store, "carol", session)
	for name, dek := range map[string][]byte{"alice": aliceDEK, "bob": bobDEK} {
		if _, err := store.IssueRecoveryCodes(name, dek); err != nil {
			t.Fatal(err)
		}
	}
	// As accounts made before this change: no flag. carol has no codes;
	// alice made herself, so her codes are her own.
	mustExec(t, store, `UPDATE users SET must_set_password = 0`)
	mustExec(t, store, `DELETE FROM account_events WHERE action = ?`, AccountAdminCodesNotice)

	root := store.RootDir()
	for range 2 {
		if err := store.Close(); err != nil {
			t.Fatal(err)
		}
		var err error
		if store, err = Open(root); err != nil {
			t.Fatalf("reopen: %v", err)
		}
	}
	t.Cleanup(func() { _ = store.Close() })
	got := map[string][]string{}
	for _, name := range []string{"alice", "bob", "carol"} {
		notices, err := store.UnreadAccessNotices(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range notices {
			got[name] = append(got[name], n.Action)
		}
	}
	if !slices.Equal(got["bob"], []string{AccountAdminCodesNotice}) || len(got["alice"]) != 0 || len(got["carol"]) != 0 {
		t.Fatalf("notices = %v, want exactly one %q for bob", got, AccountAdminCodesNotice)
	}
	notices, err := store.UnreadAccessNotices("bob")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.AcknowledgeAccessNotices("bob", notices[0].ID); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if notices, _ := store.UnreadAccessNotices("bob"); len(notices) != 0 {
		t.Fatalf("notice still unread after acknowledging: %v", notices)
	}
}

// A deleted account's name can be used again. Whether an administrator
// created the account that holds the name now, and who, is told by the
// events since the deletion, not by those of the account before it.
func TestRecoveryCodeNoticeIgnoresAnEarlierAccountOfTheName(t *testing.T) {
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	for _, name := range []string{"bob", "carol", "dave"} {
		if _, err := store.IssueRecoveryCodes(name, addUser(t, store, name, session)); err != nil {
			t.Fatalf("codes for %s: %v", name, err)
		}
	}
	mustExec(t, store, `UPDATE users SET must_set_password = 0`)
	// alice created the first account of each name. bob's was told of it.
	for _, e := range [][3]string{
		{"alice", "bob", AccountAdminCodesNotice}, {"alice", "bob", AccountPurged}, {"erin", "bob", AccountCreated},
		{"alice", "carol", AccountPurged}, {"erin", "carol", AccountCreated}, {"erin", "carol", AccountPurged}, {"alice", "carol", AccountCreated},
		{"alice", "dave", AccountPurged}, {"dave", "dave", AccountCreated},
	} {
		mustExec(t, store, `INSERT INTO account_events (occurred_at, actor, username, action, detail) VALUES ('2026-09-01T00:00:00Z', ?, ?, ?, '')`,
			e[0], e[1], e[2])
	}

	root := store.RootDir()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err := Open(root)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	got := map[string]string{}
	for _, name := range []string{"bob", "carol", "dave"} {
		notices, err := store.UnreadAccessNotices(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, n := range notices {
			got[name] += n.Actor + " "
		}
	}
	// dave made his own account, so his codes are his own.
	if want := map[string]string{"bob": "erin ", "carol": "alice "}; !maps.Equal(got, want) {
		t.Fatalf("notices name %v, want %v", got, want)
	}
}

// markPasswordSet treats usernames as accounts whose users have already
// set their own passwords, keeping their keys, for tests about something
// other than the first sign-in.
func markPasswordSet(t *testing.T, store *Store, usernames ...string) {
	t.Helper()
	for _, name := range usernames {
		mustExec(t, store, `UPDATE users SET must_set_password = 0 WHERE username = ?`, name)
	}
}

// The flag is checked again where the sign-in commits, so an account
// marked while its password was being checked gets no session.
func TestSignInRechecksTheFirstSignInFlagAtCommit(t *testing.T) {
	store, aliceDEK := escrowStore(t)
	addUser(t, store, "bob", openEscrow(t, store, "alice", aliceDEK))
	markPasswordSet(t, store, "bob")
	other := otherProcess(t, store)
	betweenCheckAndCommit(t, false, func() {
		if _, err := other.conn.Exec(`UPDATE users SET must_set_password = 1 WHERE username = 'bob'`); err != nil {
			t.Fatal(err)
		}
	})
	_, _, dek, err := store.SignIn("bob", statusPassword)
	if !errors.Is(err, ErrMustSetPassword) || dek != nil {
		t.Fatalf("SignIn = key %v, %v; want no key and ErrMustSetPassword", dek != nil, err)
	}
}

// The role and the standby are not given to an administrator who has not
// chosen their own password: their first sign-in replaces the personal
// key a grant would be sealed to.
func TestTheSuperRoleAndStandbyWaitForTheFirstSignIn(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	session := openEscrow(t, store, "alice", aliceDEK)
	if _, _, err := store.CreateAccountWithKey("alice", "bob", "Bob", statusPassword, true, session); err != nil {
		t.Fatalf("create bob: %v", err)
	}
	grants := countRows(t, store, "escrow_grants", "1 = 1")
	if _, err := store.HandOverSuper("alice", aliceDEK, "bob"); !errors.Is(err, ErrTargetMustSetPassword) {
		t.Fatalf("HandOverSuper to bob before his first sign-in = %v, want ErrTargetMustSetPassword", err)
	}
	if _, err := store.SetStandby("alice", aliceDEK, "bob", 30); !errors.Is(err, ErrTargetMustSetPassword) {
		t.Fatalf("SetStandby(bob) before his first sign-in = %v, want ErrTargetMustSetPassword", err)
	}
	if n := countRows(t, store, "escrow_grants", "1 = 1"); n != grants {
		t.Fatal("a refused hand-over or standby granted the administrator key")
	}

	_, _, dek, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
	if err != nil {
		t.Fatalf("bob's first sign-in: %v", err)
	}
	clear(dek)
	if keyPassed, err := store.SetStandby("alice", aliceDEK, "bob", 30); err != nil || !keyPassed {
		t.Fatalf("SetStandby(bob) after his first sign-in = %v, %v; want the key passed", keyPassed, err)
	}
}

// An account that has been through first sign-in made its own codes, so
// it is not told to replace them.
func TestNoRecoveryCodeNoticeAfterAFirstSignIn(t *testing.T) {
	t.Parallel()
	store, aliceDEK := escrowStore(t)
	addUser(t, store, "bob", openEscrow(t, store, "alice", aliceDEK))
	_, _, dek, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
	if err != nil {
		t.Fatalf("CompleteFirstSignIn: %v", err)
	}
	defer clear(dek)
	if _, err := store.IssueRecoveryCodes("bob", dek); err != nil {
		t.Fatal(err)
	}
	root := store.RootDir()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	if store, err = Open(root); err != nil {
		t.Fatalf("reopen: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if notices, err := store.UnreadAccessNotices("bob"); err != nil || len(notices) != 0 {
		t.Fatalf("notices after bob's own first sign-in = %v, %v; want none", notices, err)
	}
}

// Only files the account's key could protect stop the first sign-in.
func TestFirstSignInIgnoresFilesTheKeyCannotProtect(t *testing.T) {
	t.Parallel()
	for name, rel := range map[string]string{
		"hidden file in projects": filepath.Join("projects", ".DS_Store"),
		"export":                  filepath.Join("exports", "report.pdf"),
		"file in the folder":      ".DS_Store",
		"administrator view copy": filepath.Join("admin-view-1", "project.gopmgr"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store, aliceDEK := escrowStore(t)
			addUser(t, store, "bob", openEscrow(t, store, "alice", aliceDEK))
			path := filepath.Join(store.RootDir(), "bob", rel)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
				t.Fatal(err)
			}
			_, _, dek, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
			if err != nil {
				t.Fatalf("CompleteFirstSignIn with %s: %v", rel, err)
			}
			clear(dek)
		})
	}
	t.Run("certificate", func(t *testing.T) {
		t.Parallel()
		store, aliceDEK := escrowStore(t)
		addUser(t, store, "bob", openEscrow(t, store, "alice", aliceDEK))
		if err := os.WriteFile(filepath.Join(store.RootDir(), "bob", "certs", "signing.p12"), []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, _, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword); !errors.Is(err, ErrAccountFolderNotEmpty) {
			t.Fatalf("CompleteFirstSignIn with a certificate = %v, want ErrAccountFolderNotEmpty", err)
		}
	})
}

// When the sign-in after the password was set fails, the error says the
// password is set, so the user does not retry the temporary one.
func TestFirstSignInReportsASetPasswordWhenTheSignInAfterFails(t *testing.T) {
	store, aliceDEK := escrowStore(t)
	addUser(t, store, "bob", openEscrow(t, store, "alice", aliceDEK))
	other := otherProcess(t, store)
	calls := 0
	betweenCheckAndCommit(t, true, func() {
		// The first call is the password change; the second, the sign-in.
		if calls++; calls == 2 {
			if err := other.SetDisabled("alice", "bob", true); err != nil {
				t.Fatal(err)
			}
		}
	})
	_, _, dek, err := store.CompleteFirstSignIn("bob", statusPassword, ownPassword)
	if !errors.Is(err, ErrFirstPasswordSetSignInFailed) || !errors.Is(err, ErrAccountDisabled) || dek != nil {
		t.Fatalf("CompleteFirstSignIn = key %v, %v; want no key and ErrFirstPasswordSetSignInFailed wrapping ErrAccountDisabled", dek != nil, err)
	}
	if mustSetPassword(t, store, "bob") {
		t.Fatal("the password was not set")
	}
}
