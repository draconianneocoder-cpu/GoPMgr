// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/auth"
	"gopmgr/internal/users"
)

// An account an administrator creates signs in only after its user sets
// their own password, and then makes its own recovery codes; the
// administrator no longer can.
func TestAdminCreatedAccountSetsItsOwnPasswordAtFirstSignIn(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("admin", "Admin", "admin-password", true); err != nil {
		t.Fatalf("create admin: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "bob-password-12", false); err != nil {
		t.Fatalf("create bob: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := app.Login("bob", "bob-password-12"); err == nil || !strings.Contains(err.Error(), "Set your own password") {
		t.Fatalf("Login with the administrator's password = %v, want the set-your-own-password message", err)
	}
	if app.requireUser() != nil {
		t.Fatal("a refused first sign-in opened a session")
	}
	if _, err := app.CompleteFirstSignIn("bob", "not-the-password", "bob-own-password"); err == nil || err.Error() != "invalid credentials" {
		t.Fatalf("first sign-in with a wrong password = %v, want invalid credentials", err)
	}
	if _, err := app.CompleteFirstSignIn("bob", "bob-password-12", "bob-password-12"); err == nil || !strings.Contains(err.Error(), "different from the one your administrator gave you") {
		t.Fatalf("first sign-in keeping the password = %v", err)
	}
	acc, err := app.CompleteFirstSignIn("bob", "bob-password-12", "bob-own-password")
	if err != nil {
		t.Fatalf("CompleteFirstSignIn: %v", err)
	}
	if u := app.requireUser(); acc.Username != "bob" || u == nil || u.Username != "bob" {
		t.Fatalf("signed in as %q (session %v), want bob", acc.Username, u)
	}
	codes, err := app.IssueRecoveryCodes()
	if err != nil || len(codes) != users.RecoveryCodeCount {
		t.Fatalf("bob's own recovery codes = %d, %v", len(codes), err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := app.Login("bob", "bob-password-12"); err == nil || err.Error() != "invalid credentials" {
		t.Fatalf("Login with the administrator's password afterwards = %v, want invalid credentials", err)
	}
	if _, err := app.Login("bob", "bob-own-password"); err != nil {
		t.Fatalf("Login with bob's own password: %v", err)
	}
	if _, err := app.CompleteFirstSignIn("bob", "bob-own-password", "another-password"); err == nil || !strings.Contains(err.Error(), "already has its own password") {
		t.Fatalf("a second first sign-in = %v", err)
	}
}

// A wrong password at the first sign-in counts toward the sign-in delay,
// like one at Login.
func TestFirstSignInCountsTowardTheSignInDelay(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("create alice: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("create bob: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	clock := &fakeSignInClock{now: time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)}
	clock.install(&app.signIns)
	for _, name := range []string{"bob", "nobody", "bob"} {
		if _, err := app.CompleteFirstSignIn(name, "wrong-password", "bob-own-password"); err == nil || err.Error() != "invalid credentials" {
			t.Fatalf("CompleteFirstSignIn(%s, wrong) = %v, want invalid credentials", name, err)
		}
	}
	if want := []time.Duration{time.Second}; !reflect.DeepEqual(clock.waits, want) {
		t.Fatalf("waits = %v, want %v", clock.waits, want)
	}
}

// TestRecoveryCodeRotation_ConfirmStoresAndSignOutDiscards walks the App
// Settings flow: prepare, then confirm or sign out.
func TestRecoveryCodeRotation_ConfirmStoresAndSignOutDiscards(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	oldCodes, err := app.IssueRecoveryCodes()
	if err != nil {
		t.Fatalf("IssueRecoveryCodes: %v", err)
	}

	if _, err := app.PrepareRecoveryCodes("wrong-password"); err == nil || err.Error() != "current password is incorrect" {
		t.Fatalf("PrepareRecoveryCodes with a wrong password: err = %v", err)
	}
	if err := app.ConfirmRecoveryCodes(); err == nil {
		t.Fatal("ConfirmRecoveryCodes with nothing prepared: got nil, want error")
	}

	// Prepared, then discarded by signing out: the old codes stay.
	if _, err := app.PrepareRecoveryCodes("alice-password"); err != nil {
		t.Fatalf("PrepareRecoveryCodes: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := app.Login("alice", "alice-password"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if err := app.ConfirmRecoveryCodes(); err == nil {
		t.Fatal("ConfirmRecoveryCodes after signing out and back in: got nil, want error")
	}

	// Prepared, then discarded explicitly.
	if _, err := app.PrepareRecoveryCodes("alice-password"); err != nil {
		t.Fatalf("PrepareRecoveryCodes: %v", err)
	}
	app.DiscardRecoveryCodes()
	if err := app.ConfirmRecoveryCodes(); err == nil {
		t.Fatal("ConfirmRecoveryCodes after a discard: got nil, want error")
	}
	status, err := app.RecoveryCodeStatus()
	if err != nil || status.Unused != 8 || status.Total != 8 || status.Legacy {
		t.Fatalf("status before confirming = %+v, %v; want the old 8 unused", status, err)
	}

	// Prepared and confirmed: the new codes replace the old ones.
	newCodes, err := app.PrepareRecoveryCodes("alice-password")
	if err != nil {
		t.Fatalf("PrepareRecoveryCodes: %v", err)
	}
	if err := app.ConfirmRecoveryCodes(); err != nil {
		t.Fatalf("ConfirmRecoveryCodes: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if err := app.ResetWithRecoveryCode("alice", oldCodes[0], "after-old-code"); err == nil {
		t.Fatal("an old code still reset the password after new codes were confirmed")
	}
	if err := app.ResetWithRecoveryCode("alice", newCodes[0], "after-new-code"); err != nil {
		t.Fatalf("a new code did not reset the password: %v", err)
	}
}

// TestIssueRecoveryCodesRefusesASessionWithoutAKey checks codes are never
// issued without the DEK: they would reset the password with a new key and
// orphan encrypted projects.
func TestIssueRecoveryCodesRefusesASessionWithoutAKey(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.store.CreateAccount("alice", "Alice", "alice-password", true); err != nil {
		t.Fatalf("store.CreateAccount: %v", err)
	}
	signIn(t, app, "alice") // a session with no DEK
	if _, err := app.IssueRecoveryCodes(); err == nil {
		t.Fatal("IssueRecoveryCodes without a session key: got nil, want error")
	}
	legacy, err := app.store.HasLegacyRecoveryCodeWraps("alice")
	if err != nil || legacy {
		t.Fatalf("legacy codes after a refused issue = %v, %v; want none", legacy, err)
	}
}

// IssueRecoveryCodes asks for no password, so it gives codes only to an
// account that has none. An account with codes keeps them: new ones are a
// lasting way in and need the current password (PrepareRecoveryCodes).
func TestIssueRecoveryCodesNeverReplacesAnAccountsCodes(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	codes, err := app.IssueRecoveryCodes()
	if err != nil || len(codes) != users.RecoveryCodeCount {
		t.Fatalf("first IssueRecoveryCodes = %d codes, %v", len(codes), err)
	}
	if again, err := app.IssueRecoveryCodes(); err == nil || again != nil || !strings.Contains(err.Error(), "already have recovery codes") {
		t.Fatalf("second IssueRecoveryCodes = %d codes, %v; want a refusal", len(again), err)
	}

	// The first codes still work, so nothing replaced them.
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if err := app.ResetWithRecoveryCode("alice", codes[0], "alice-new-password"); err != nil {
		t.Fatalf("reset with a first code: %v", err)
	}
	// A used code still counts: the account has codes.
	if _, err := app.Login("alice", "alice-new-password"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if _, err := app.IssueRecoveryCodes(); err == nil {
		t.Fatal("IssueRecoveryCodes with one code used: got nil, want a refusal")
	}
}

// markPasswordSet treats usernames as accounts whose users have already
// set their own passwords at their first sign-in, keeping their keys, for
// tests about something else. An account that never had to is unchanged.
func markPasswordSet(t *testing.T, app *App, usernames ...string) {
	t.Helper()
	conn := systemDB(t, app)
	for _, name := range usernames {
		if _, err := conn.Exec(`UPDATE users SET must_set_password = 0 WHERE username = ?`, name); err != nil {
			t.Fatalf("mark %s's password set: %v", name, err)
		}
	}
}

// A failure of the sign-in after the new password was set says so, even
// when its cause is a wrong password or a contended sign-in, and does not
// count toward the sign-in delay.
func TestFirstSignInErrorAfterThePasswordIsSet(t *testing.T) {
	t.Parallel()
	const setMessage = "your new password is set, but signing in failed; sign in with your new password"
	for _, cause := range []error{auth.ErrMismatch, users.ErrNoSuchUser, users.ErrSignInContended, users.ErrAccountDisabled} {
		err := fmt.Errorf("%w: %w", users.ErrFirstPasswordSetSignInFailed, cause)
		if got := firstSignInError(err); got.Error() != setMessage {
			t.Errorf("firstSignInError(set, then %v) = %q, want %q", cause, got, setMessage)
		}
		if firstSignInInvalid(err) {
			t.Errorf("a failure after the password was set (%v) counts toward the sign-in delay", cause)
		}
	}
	for _, cause := range []error{auth.ErrMismatch, users.ErrNoSuchUser} {
		if !firstSignInInvalid(cause) || firstSignInError(cause).Error() != "invalid credentials" {
			t.Errorf("%v before the password was set is not treated as invalid credentials", cause)
		}
	}
}

// The role and the standby wait for an administrator's first sign-in.
func TestTargetErrorAsksForTheFirstSignIn(t *testing.T) {
	t.Parallel()
	got := targetError(users.ErrTargetMustSetPassword, "bob", "become the standby")
	if want := "bob must sign in once and choose their own password before they can become the standby"; got.Error() != want {
		t.Fatalf("targetError = %q, want %q", got, want)
	}
}
