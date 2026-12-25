// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"gopmgr/internal/sqlitedriver"
	"gopmgr/internal/users"
)

func newAdminTestApp(t *testing.T) *App {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "root"))
	if err != nil {
		t.Fatalf("users.Open: %v", err)
	}
	app := &App{store: store}
	t.Cleanup(func() { app.shutdown(context.Background()) })
	return app
}

// signIn sets app.user to the account with the given username, simulating a
// successful login without needing the full Authenticate path.
func signIn(t *testing.T, app *App, username string) {
	t.Helper()
	accs, err := app.store.List()
	if err != nil {
		t.Fatalf("store.List: %v", err)
	}
	for i := range accs {
		if accs[i].Username == username {
			app.mu.Lock()
			app.user = &accs[i]
			app.mu.Unlock()
			return
		}
	}
	t.Fatalf("signIn: user %q not found", username)
}

func TestCreateAccount_BlockedForNonAdminOnceSomeoneIsAdmin(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	// First account: admin.
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	// No session (simulates a new visitor trying to self-register).
	app.mu.Lock()
	app.user = nil
	app.mu.Unlock()

	// CreateAccount.svelte recognises this refusal by its text.
	_, err := app.CreateAccount("eve", "Eve", "passphrase-long", false)
	if err == nil || err.Error() != "account creation requires administrator privileges" {
		t.Fatalf("CreateAccount with no session and admin already present: %v, want the administrator refusal", err)
	}
}

func TestCreateAccount_AllowedForAdminSession(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount first: %v", err)
	}
	signIn(t, app, "alice")

	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount as admin: %v", err)
	}
	markPasswordSet(t, app, "bob")
}

// seedAccountsWithoutAdmin reproduces an install whose accounts predate
// the rule that the first account is an administrator. The app can no
// longer create this state, so the store is written directly.
func seedAccountsWithoutAdmin(t *testing.T, app *App, usernames ...string) {
	t.Helper()
	for _, name := range usernames {
		if _, err := app.store.CreateAccount(name, name, "passphrase-long", false); err != nil {
			t.Fatalf("store.CreateAccount(%s): %v", name, err)
		}
	}
}

func TestBecomeAdmin_SucceedsWhenNoAdminExists(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	seedAccountsWithoutAdmin(t, app, "alice")
	if _, err := app.Login("alice", "passphrase-long"); err != nil {
		t.Fatalf("Login: %v", err)
	}

	if err := app.BecomeAdmin(); err != nil {
		t.Fatalf("BecomeAdmin: %v", err)
	}
	ok, err := app.store.HasAnyAdmin()
	if err != nil {
		t.Fatalf("HasAnyAdmin: %v", err)
	}
	if !ok {
		t.Fatal("HasAnyAdmin = false after BecomeAdmin, want true")
	}
	if u := app.requireUser(); u == nil || !u.IsAdmin {
		t.Fatalf("session after BecomeAdmin = %+v, want an administrator session", u)
	}
	// The new administrator can use admin-only methods without signing in
	// again: each reads the role from the session BecomeAdmin updated.
	if _, err := app.AdminListUsers(); err != nil {
		t.Fatalf("AdminListUsers after BecomeAdmin: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount after BecomeAdmin: %v", err)
	}
}

func TestBecomeAdmin_ErrorsWhenAdminAlreadyExists(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount standard: %v", err)
	}
	markPasswordSet(t, app, "bob")
	signIn(t, app, "bob")

	if err := app.BecomeAdmin(); err == nil {
		t.Fatal("BecomeAdmin with existing admin: got nil, want error")
	}
}

func TestAdminPurgeUser_CannotDeleteSelf(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	signIn(t, app, "alice")

	err := app.AdminPurgeUser("alice", "alice")
	if err == nil {
		t.Fatal("AdminPurgeUser self: got nil, want error")
	}
}

func TestAdminSetUserRole_CannotChangeSelf(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	signIn(t, app, "alice")

	err := app.AdminSetUserRole("alice", false)
	if err == nil {
		t.Fatal("AdminSetUserRole self: got nil, want error")
	}
}

func TestAdminPurgeUser_RejectsNonAdmin(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount standard: %v", err)
	}
	markPasswordSet(t, app, "bob")
	signIn(t, app, "bob")

	if err := app.AdminPurgeUser("alice", "alice"); err == nil {
		t.Fatal("AdminPurgeUser as non-admin: got nil, want error")
	}
}

func TestCreateAccount_FirstAccountIsAlwaysAdmin(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	acc, err := app.CreateAccount("alice", "Alice", "passphrase-long", false)
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if !acc.IsAdmin {
		t.Fatal("first account returned as a standard account, want administrator")
	}
	if u := app.requireUser(); u == nil || u.Username != "alice" || !u.IsAdmin {
		t.Fatalf("session after first account = %+v, want alice signed in as administrator", u)
	}
}

// TestCreateAccount_RefusedWhenAccountsExistWithoutAdmin covers installs
// whose accounts predate the first-account rule: nobody may add an account
// until someone claims the administrator role.
func TestCreateAccount_RefusedWhenAccountsExistWithoutAdmin(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	seedAccountsWithoutAdmin(t, app, "alice")

	if _, err := app.CreateAccount("eve", "Eve", "passphrase-long", true); err == nil {
		t.Fatal("CreateAccount with no session: got nil, want error")
	}
	if _, err := app.Login("alice", "passphrase-long"); err != nil {
		t.Fatalf("Login: %v", err)
	}
	if _, err := app.CreateAccount("eve", "Eve", "passphrase-long", true); err == nil {
		t.Fatal("CreateAccount by a standard user: got nil, want error")
	}
	markPasswordSet(t, app, "eve")
	accs, err := app.store.List()
	if err != nil {
		t.Fatalf("store.List: %v", err)
	}
	if len(accs) != 1 {
		t.Fatalf("accounts = %d, want only alice", len(accs))
	}
}

func TestAccountSetupReportsFirstRunState(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		seed func(t *testing.T, app *App)
		want AccountSetupWire
	}{
		{"no accounts", func(*testing.T, *App) {}, AccountSetupWire{}},
		{"accounts without an administrator", func(t *testing.T, app *App) {
			seedAccountsWithoutAdmin(t, app, "alice")
		}, AccountSetupWire{HasAccounts: true}},
		{"an administrator", func(t *testing.T, app *App) {
			if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
				t.Fatalf("CreateAccount: %v", err)
			}
		}, AccountSetupWire{HasAccounts: true, HasAdmin: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			app := newAdminTestApp(t)
			tc.seed(t, app)
			got, err := app.AccountSetup()
			if err != nil {
				t.Fatalf("AccountSetup: %v", err)
			}
			if got != tc.want {
				t.Fatalf("AccountSetup = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestAdminPurgeUser_RequiresTheExactUsername(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	markPasswordSet(t, app, "bob")
	for _, typed := range []string{"", "Bob", "bob ", "alice"} {
		if err := app.AdminPurgeUser("bob", typed); err == nil {
			t.Fatalf("AdminPurgeUser(bob) confirmed with %q: got nil, want error", typed)
		}
	}
	events, err := app.AdminListAccountEvents()
	if err != nil {
		t.Fatalf("AdminListAccountEvents: %v", err)
	}
	// The refused purges recorded nothing.
	for _, e := range events {
		if e.Action == users.AccountPurged {
			t.Fatalf("events after refused purges = %+v, want no deletion recorded", events)
		}
	}
	if err := app.AdminPurgeUser("bob", "bob"); err != nil {
		t.Fatalf("AdminPurgeUser with the exact name: %v", err)
	}
	events, err = app.AdminListAccountEvents()
	if err != nil || events[0].Action != users.AccountPurged || events[0].Actor != "alice" || events[0].Username != "bob" {
		t.Fatalf("events after purge = %+v, %v; want a purge of bob by alice, newest", events, err)
	}
}

// AdminPanel.svelte recognises a deletion that left files behind by the start
// of this message, and must not report it as a failed deletion.
func TestAdminPurgeUser_SaysTheAccountIsGoneWhenItsFolderIsNot(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("directory permission bits do not block removal on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatal(err)
	}
	bob, err := app.CreateAccount("bob", "Bob", "passphrase-long", false)
	if err != nil {
		t.Fatal(err)
	}
	locked := filepath.Join(bob.DataDir, "locked")
	if err := os.Mkdir(locked, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(locked, "plan.gopmgr"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(locked, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(locked, 0o700) })

	if err := app.AdminPurgeUser("bob", "bob"); err == nil || !strings.HasPrefix(err.Error(), "the account was deleted, but ") {
		t.Fatalf("AdminPurgeUser with an unremovable file = %v, want a message that starts with the deletion", err)
	}
}

func TestAdminSetUserDisabled_BlocksAndRestoresSignIn(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	markPasswordSet(t, app, "bob")
	// With bob an administrator too, only the self-check can refuse this;
	// the last-administrator guard would not.
	if err := app.AdminSetUserRole("bob", true); err != nil {
		t.Fatalf("promote bob: %v", err)
	}
	if err := app.AdminSetUserDisabled("alice", true); err == nil {
		t.Fatal("AdminSetUserDisabled self: got nil, want error")
	}
	if err := app.AdminSetUserRole("bob", false); err != nil {
		t.Fatalf("demote bob: %v", err)
	}
	if err := app.AdminSetUserDisabled("bob", true); err != nil {
		t.Fatalf("disable bob: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}

	_, err := app.Login("bob", "passphrase-long")
	if err == nil || err.Error() != "this account is disabled; ask your administrator to enable it" {
		t.Fatalf("Login disabled bob: err = %v, want the disabled message", err)
	}
	if _, err := app.Login("bob", "wrong-password"); err == nil || err.Error() != "invalid credentials" {
		t.Fatalf("Login disabled bob with a wrong password: err = %v, want invalid credentials", err)
	}
	if u := app.requireUser(); u != nil {
		t.Fatalf("session after refused sign-in = %+v, want none", u)
	}
	if err := app.AdminSetUserDisabled("alice", false); err == nil {
		t.Fatal("AdminSetUserDisabled with no session: got nil, want error")
	}

	if _, err := app.Login("alice", "passphrase-long"); err != nil {
		t.Fatalf("Login alice: %v", err)
	}
	if err := app.AdminSetUserDisabled("bob", false); err != nil {
		t.Fatalf("enable bob: %v", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := app.Login("bob", "passphrase-long"); err != nil {
		t.Fatalf("Login bob after enabling: %v", err)
	}
	if _, err := app.AdminListAccountEvents(); err == nil {
		t.Fatal("AdminListAccountEvents as a standard user: got nil, want error")
	}
}

func TestChangePassword_KeepsSessionAndEncryptedProjects(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "original-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	project, err := app.CreateProject("Encrypted Plan", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	encrypted, err := app.IsProjectEncrypted(project.Path)
	if err != nil || !encrypted {
		t.Fatalf("IsProjectEncrypted = %v, %v; want an encrypted project", encrypted, err)
	}

	if err := app.ChangePassword("wrong-password", "replacement-password"); err == nil || err.Error() != "current password is incorrect" {
		t.Fatalf("ChangePassword with a wrong current password: err = %v", err)
	}
	if err := app.ChangePassword("original-password", "short"); err == nil || err.Error() != "new password must be at least 8 characters" {
		t.Fatalf("ChangePassword with a short new password: err = %v", err)
	}
	if err := app.ChangePassword("original-password", "replacement-password"); err != nil {
		t.Fatalf("ChangePassword: %v", err)
	}
	if u := app.requireUser(); u == nil || u.Username != "alice" {
		t.Fatalf("session after ChangePassword = %+v, want alice still signed in", u)
	}

	if err := app.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if _, err := app.Login("alice", "original-password"); err == nil {
		t.Fatal("Login with the old password succeeded")
	}
	if _, err := app.Login("alice", "replacement-password"); err != nil {
		t.Fatalf("Login with the new password: %v", err)
	}
	if _, err := app.OpenProject(project.Path); err != nil {
		t.Fatalf("OpenProject after the password change: %v", err)
	}
}

func TestChangePassword_RequiresASession(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if err := app.ChangePassword("anything-long", "replacement-password"); err == nil {
		t.Fatal("ChangePassword with no session: got nil, want error")
	}
}

func TestCreateAccount_RefusesAShortPasswordInPlainWords(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "short", false); err == nil || err.Error() != "password must be at least 8 characters" {
		t.Fatalf("CreateAccount with a short password: err = %v", err)
	}
}

// TestChangePassword_ReportsACorruptWrapInPlainWords corrupts the stored
// password wrap through a second connection to system.db.
func TestChangePassword_ReportsACorruptWrapInPlainWords(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "original-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	conn, err := sql.Open(sqlitedriver.Name, filepath.Join(app.store.RootDir(), "system.db"))
	if err != nil {
		t.Fatalf("open system.db: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if _, err := conn.Exec(`UPDATE users SET wrapped_dek_pw = 'bm90IGEgd3JhcA==' WHERE username = 'alice'`); err != nil {
		t.Fatalf("corrupt wrap: %v", err)
	}

	err = app.ChangePassword("original-password", "replacement-password")
	want := "your stored encryption key could not be read with this password, so nothing was changed; sign out and use a recovery code"
	if err == nil || err.Error() != want {
		t.Fatalf("ChangePassword with a corrupt wrap: err = %v, want %q", err, want)
	}
}

// The last-administrator guard (users.ErrLastAdmin) cannot be reached
// through the App: its methods refuse the caller's own account, and the
// store re-checks inside the transaction that the caller is still an
// enabled administrator. So the Admin panel never needs to explain it.
func TestAdminMethodsNeverReachTheLastAdministratorGuard(t *testing.T) {
	t.Parallel()
	const lastAdmin = "only administrator who can sign in"
	app := newAdminTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	signIn(t, app, "alice")

	// The only administrator aiming at herself: refused as her own account.
	for name, err := range map[string]error{
		"role":    app.AdminSetUserRole("alice", false),
		"disable": app.AdminSetUserDisabled("alice", true),
		"delete":  app.AdminPurgeUser("alice", "alice"),
	} {
		if err == nil || !strings.Contains(err.Error(), "own") || strings.Contains(err.Error(), lastAdmin) {
			t.Errorf("%s of your own account = %v, want the own-account refusal", name, err)
		}
	}

	// Another enabled administrator can be demoted and disabled: the caller
	// is still one.
	if _, err := app.CreateAccount("bob", "Bob", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	markPasswordSet(t, app, "bob")
	if err := app.AdminSetUserRole("bob", false); err != nil {
		t.Fatalf("demote another administrator: %v", err)
	}
	if err := app.AdminSetUserRole("bob", true); err != nil {
		t.Fatalf("promote bob again: %v", err)
	}
	if err := app.AdminSetUserDisabled("bob", true); err != nil {
		t.Fatalf("disable another administrator: %v", err)
	}
	if err := app.AdminSetUserDisabled("bob", false); err != nil {
		t.Fatalf("enable bob again: %v", err)
	}

	// Another GoPMgr process hands the super administrator role to bob;
	// alice's session still says admin. Acting on bob, now the super
	// administrator, is refused because she is no longer super, before
	// the last-administrator guard runs (ADR-005).
	if _, err := app.store.HandOverSuper("alice", sessionDEK(app), "bob"); err != nil {
		t.Fatalf("hand over to bob from another session: %v", err)
	}
	err := app.AdminSetUserDisabled("bob", true)
	if err == nil || err.Error() != "only the super administrator can change administrators or open users' data" {
		t.Fatalf("stale session disabling the super administrator = %v, want the super administrator refusal", err)
	}
	accounts, err := app.store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, a := range accounts {
		if a.Username == "bob" && (!a.IsAdmin || a.Disabled) {
			t.Fatalf("bob = admin %v, disabled %v; want an enabled administrator", a.IsAdmin, a.Disabled)
		}
	}
}

func TestCreateAccount_ExplainsAWindowsDeviceName(t *testing.T) {
	t.Parallel()
	app := newAdminTestApp(t)
	_, err := app.CreateAccount("Con", "Con", "passphrase-long", false)
	want := `"Con" is a name Windows keeps for devices, so it can't be a folder; choose another username`
	if err == nil || err.Error() != want {
		t.Fatalf("CreateAccount(Con) = %v, want %q", err, want)
	}
}
