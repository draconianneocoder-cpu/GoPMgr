// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"golang.org/x/crypto/argon2"
)

func TestOpenCreatesPrivateRootDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("stat root: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Fatalf("root mode = %o, want 700", mode)
	}
}

func TestOpenTightensExistingRootDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}

	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("stat root: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o700 {
		t.Fatalf("root mode = %o, want 700", mode)
	}
}

func TestOpenCreatesPrivateSystemDatabaseFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	info, err := os.Stat(filepath.Join(root, "system.db"))
	if err != nil {
		t.Fatalf("stat system.db: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("system.db mode = %o, want 600", mode)
	}
}

func TestOpenTightensExistingSystemDatabaseFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	if err := os.MkdirAll(root, 0o700); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	dbPath := filepath.Join(root, "system.db")
	if err := os.WriteFile(dbPath, nil, 0o644); err != nil {
		t.Fatalf("write system.db: %v", err)
	}

	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat system.db: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("system.db mode = %o, want 600", mode)
	}
}

// TestCreateAccountCreatesPrivateUserFolders checks the new account's
// folder and subfolders are owner-only. A folder that already exists is
// refused rather than tightened and adopted; see
// TestCreateAccountRefusesAnythingAtTheFolderPath.
func TestCreateAccountCreatesPrivateUserFolders(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	for _, sub := range []string{"alice", filepath.Join("alice", "projects"), filepath.Join("alice", "certs"), filepath.Join("alice", "exports")} {
		info, err := os.Stat(filepath.Join(store.RootDir(), sub))
		if err != nil {
			t.Fatalf("stat %s: %v", sub, err)
		}
		if mode := info.Mode().Perm(); mode != 0o700 {
			t.Fatalf("%s mode = %o, want 700", sub, mode)
		}
	}
}

func TestAuthenticateReturnsLastLoginUpdateError(t *testing.T) {
	t.Parallel()
	store, err := Open(filepath.Join(t.TempDir(), "GoPMgr"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
	if _, err := store.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := store.conn.Exec(`
		CREATE TRIGGER block_last_login
		BEFORE UPDATE OF last_login ON users
		BEGIN
			SELECT RAISE(ABORT, 'last login blocked');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	_, err = authenticate(store, "alice", "correct horse battery staple")
	if err == nil || !strings.Contains(err.Error(), "update last_login") {
		t.Fatalf("Authenticate error = %v, want update last_login error", err)
	}
}

func TestAuthenticateReturnsPasswordRehashUpdateError(t *testing.T) {
	t.Parallel()
	store, err := Open(filepath.Join(t.TempDir(), "GoPMgr"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
	const password = "correct horse battery staple"
	if _, err := store.CreateAccount("alice", "Alice", password, false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := store.conn.Exec(
		`UPDATE users SET password_hash = ? WHERE username = ?`,
		weakPasswordHash(password), "alice",
	); err != nil {
		t.Fatalf("seed weak hash: %v", err)
	}
	if _, err := store.conn.Exec(`
		CREATE TRIGGER block_password_rehash
		BEFORE UPDATE OF password_hash ON users
		BEGIN
			SELECT RAISE(ABORT, 'password rehash blocked');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	_, err = authenticate(store, "alice", password)
	if err == nil || !strings.Contains(err.Error(), "persist password rehash") {
		t.Fatalf("Authenticate error = %v, want persist password rehash error", err)
	}
}

// TestCreateAccount_RejectsCaseVariantUsername is a regression test for the
// APFS case-insensitive filesystem collision: "alice" and "Alice" resolve to
// the same directory on macOS, leaking project names across accounts.
// The fix uses lower(username) = lower(?) in the duplicate check.
func TestCreateAccount_RejectsCaseVariantUsername(t *testing.T) {
	t.Parallel()
	store, err := Open(filepath.Join(t.TempDir(), "GoPMgr"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})

	if _, err := store.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount (original): %v", err)
	}
	for _, variant := range []string{"Alice", "ALICE", "aLiCe"} {
		_, got := store.CreateAccount(variant, "Alice", "another-password", false)
		if !errors.Is(got, ErrUserExists) {
			t.Errorf("CreateAccount(%q) error = %v, want ErrUserExists", variant, got)
		}
	}
}

// TestOpen_RootDirIsFile forces ensurePrivateDir's os.MkdirAll(rootDir, ...)
// to fail by pre-occupying rootDir with a plain file. It asserts the
// specific "mkdir root" wrapper text rather than a bare err != nil check:
// deleting Open's ensurePrivateDir guard doesn't make Open succeed, since
// sql.Open never touches the filesystem (the driver connects lazily) and
// execution falls through to s.migrate()'s first Exec, which fails against
// "<rootDir>/system.db" with an unrelated "unable to open database file"
// error — the same cascading-fallible-path shape as this session's other
// masked-mutation findings, just surfaced by probing before writing the
// assertion instead of by a failed break-verify run.
func TestOpen_RootDirIsFile(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	if err := os.WriteFile(root, []byte("not a directory"), 0o644); err != nil {
		t.Fatalf("write root as file: %v", err)
	}

	_, err := Open(root)
	if err == nil || !strings.Contains(err.Error(), "mkdir root") {
		t.Fatalf("Open with rootDir-as-file error = %v, want \"mkdir root\"", err)
	}
	if strings.Contains(err.Error(), "migrate") {
		t.Fatalf("Open error = %v, want the ensurePrivateDir failure, not the migrate cascade", err)
	}
}

// TestOpen_DBPathIsDirectory forces s.migrate()'s first Exec to fail by
// pre-occupying <rootDir>/system.db with a directory, so sqlite's "unable to
// open database file" surfaces through Open's migrate error wrapper.
func TestOpen_DBPathIsDirectory(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	if err := os.MkdirAll(filepath.Join(root, "system.db"), 0o700); err != nil {
		t.Fatalf("mkdir system.db: %v", err)
	}

	_, err := Open(root)
	if err == nil || !strings.Contains(err.Error(), "migrate") {
		t.Fatalf("Open with system.db-as-directory error = %v, want a migrate error", err)
	}
}

// TestClose_NilStoreAndNilConnAreNoops covers Close's s == nil || s.conn ==
// nil guard, both ways it can be true: a nil *Store (e.g. a caller that
// never checked Open's error) and a zero-value &Store{} (conn never set).
func TestClose_NilStoreAndNilConnAreNoops(t *testing.T) {
	t.Parallel()
	var nilStore *Store
	if err := nilStore.Close(); err != nil {
		t.Fatalf("(*Store)(nil).Close() = %v, want nil", err)
	}
	if err := (&Store{}).Close(); err != nil {
		t.Fatalf("(&Store{}).Close() = %v, want nil", err)
	}
}

// TestStore_RootDirReturnsConfiguredRoot covers RootDir, a trivial getter
// that no other test happens to call.
func TestStore_RootDirReturnsConfiguredRoot(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	store, err := Open(root)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	if got := store.RootDir(); got != root {
		t.Fatalf("RootDir() = %q, want %q", got, root)
	}
}

// TestMigrate_FailsOnClosedStore forces migrate's own first Exec (the users
// table CREATE) to fail. migrate's two downstream propagation checks
// (migrateRecoveryTable's and migrateDEKColumns's own "if err != nil"
// wrappers) are NOT independently forceable: both run as later statements
// on the same already-open connection with no intervening hook a test can
// break, and SQLite triggers only fire on DML, not the CREATE TABLE DDL
// those functions issue — closing the store trips this first Exec instead,
// every time. Kept as documented, uncovered lines rather than deleted.
func TestMigrate_FailsOnClosedStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := store.migrate(); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("migrate on closed store = %v, want \"database is closed\"", err)
	}
}

// TestMigrateAdminColumn_QueryFailsOnClosedStore forces the PRAGMA
// table_info query itself to fail. The Scan and rows.Err() checks that
// follow it read PRAGMA table_info's fixed six-column shape, which cannot
// be forced to fail without a corrupted SQLite build — the same reasoning
// already applied to dek.go's migrateDEKColumns; kept as documented,
// uncovered lines.
func TestMigrateAdminColumn_QueryFailsOnClosedStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := store.migrateAdminColumn(); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("migrateAdminColumn on closed store = %v, want \"database is closed\"", err)
	}
}

// TestMigrateAdminColumn_AlreadyPresentIsNoop covers the "is_admin already
// exists" short-circuit by opening the same rootDir a second time — the
// first Open's migration already added the column, so the second Open's
// migrateAdminColumn call must take the already-present branch instead of
// re-running the ALTER TABLE (which would error on a duplicate column).
func TestMigrateAdminColumn_AlreadyPresentIsNoop(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	s1, err := Open(root)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	s2, err := Open(root)
	if err != nil {
		t.Fatalf("second Open (should hit the already-present branch, not error): %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })
}

func TestMigrateLastExportDirColumn_QueryFailsOnClosedStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if err := store.migrateLastExportDirColumn(); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("migrateLastExportDirColumn on closed store = %v, want \"database is closed\"", err)
	}
}

// TestMigrateLastExportDirColumn_AlreadyPresentIsNoop mirrors
// TestMigrateAdminColumn_AlreadyPresentIsNoop: the first Open's migration
// already added last_export_directory, so a second Open must take the
// already-present branch rather than re-running the ALTER TABLE.
func TestMigrateLastExportDirColumn_AlreadyPresentIsNoop(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "GoPMgr")
	s1, err := Open(root)
	if err != nil {
		t.Fatalf("first Open: %v", err)
	}
	if err := s1.Close(); err != nil {
		t.Fatalf("close first store: %v", err)
	}

	s2, err := Open(root)
	if err != nil {
		t.Fatalf("second Open (should hit the already-present branch, not error): %v", err)
	}
	t.Cleanup(func() { _ = s2.Close() })
}

func TestSetLastExportDirectoryPersistsAndRoundTripsThroughAuthenticateAndList(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acc, err := authenticate(store, "alice", "correct horse battery staple")
	if err != nil {
		t.Fatalf("Authenticate before set: %v", err)
	}
	if acc.LastExportDirectory != "" {
		t.Fatalf("LastExportDirectory before any export = %q, want empty", acc.LastExportDirectory)
	}

	if err := store.SetLastExportDirectory("alice", "/Users/alice/Documents/Reports"); err != nil {
		t.Fatalf("SetLastExportDirectory: %v", err)
	}

	acc, err = authenticate(store, "alice", "correct horse battery staple")
	if err != nil {
		t.Fatalf("Authenticate after set: %v", err)
	}
	if acc.LastExportDirectory != "/Users/alice/Documents/Reports" {
		t.Fatalf("Authenticate LastExportDirectory = %q, want the set directory", acc.LastExportDirectory)
	}

	list, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 1 || list[0].LastExportDirectory != "/Users/alice/Documents/Reports" {
		t.Fatalf("List = %#v, want LastExportDirectory set", list)
	}
}

// TestSetAdmin_NoSuchUserReturnsError covers SetAdmin's role lookup
// finding no account, for both promotion and demotion. The enabled-admin
// COUNT that follows has no independent failure trigger on the same live
// connection; kept as a documented, uncovered line.
func TestSetAdmin_NoSuchUserReturnsError(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	for _, promote := range []bool{true, false} {
		if err := store.SetAdmin("alice", "nobody", promote); !errors.Is(err, ErrNoSuchUser) {
			t.Fatalf("SetAdmin(nonexistent user, %v) = %v, want ErrNoSuchUser", promote, err)
		}
	}
}

// TestPurgeAccount_NoSuchUserReturnsError is PurgeAccount's analogue of
// TestSetAdmin_NoSuchUserReturnsError above.
func TestPurgeAccount_NoSuchUserReturnsError(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.PurgeAccount("alice", "nobody"); err == nil {
		t.Fatal("PurgeAccount(nonexistent user) = nil, want an error")
	}
}

// TestCreateAccount_RejectsInvalidUsername covers CreateAccount's
// ValidateUsername guard. Unlike Authenticate's same guard (see
// TestAuthenticate_ValidateUsernameShortCircuitsBeforeDBAccess below),
// CreateAccount returns the distinct ErrInvalidUsername sentinel with no
// downstream code path that could produce the same value, so a plain
// equality check already break-verifies it — no closed-store trick needed.
func TestCreateAccount_RejectsInvalidUsername(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("!!", "Bad Name", "passphrase-long", false); !errors.Is(err, ErrInvalidUsername) {
		t.Fatalf("CreateAccount with invalid username error = %v, want ErrInvalidUsername", err)
	}
}

// A closed store refuses creation before provisioning or identity allocation.
func TestCreateAccount_DuplicateCheckFailsOnClosedStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	_, err := store.CreateAccount("alice", "Alice", "passphrase-long", false)
	if err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("CreateAccount on closed store = %v, want \"database is closed\"", err)
	}
}

// TestCreateAccount_HashPasswordEntropyFailure forces auth.HashPassword's
// salt read to fail by swapping crypto/rand.Reader for an always-failing
// reader (the same package-level swap recovery_test.go already validates).
func TestCreateAccount_HashPasswordEntropyFailure(t *testing.T) {
	store := openTestStore(t)
	restore := replaceRecoveryRandReader(t, failingRecoveryReader{})
	defer restore()

	_, err := store.CreateAccount("alice", "Alice", "passphrase-long", false)
	if err == nil || !strings.Contains(err.Error(), "read salt") {
		t.Fatalf("CreateAccount with failing entropy source = %v, want a \"read salt\" error", err)
	}
}

// TestCreateAccount_ProvisioningFailsWhenRootIsReadOnly forces the new
// account's folder creation to fail for a reason other than an existing
// path, which must surface as a "provision" error.
func TestCreateAccount_ProvisioningFailsWhenRootIsReadOnly(t *testing.T) {
	t.Parallel()
	if runtime.GOOS == "windows" {
		t.Skip("directory permission bits do not block creation on Windows")
	}
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	store := openTestStore(t)
	if err := os.Chmod(store.RootDir(), 0o500); err != nil {
		t.Fatalf("chmod root: %v", err)
	}
	t.Cleanup(func() { _ = os.Chmod(store.RootDir(), 0o700) })

	_, err := store.CreateAccount("alice", "Alice", "passphrase-long", false)
	if err == nil || !strings.Contains(err.Error(), "provision") {
		t.Fatalf("CreateAccount with read-only root = %v, want a \"provision\" error", err)
	}
}

// TestCreateAccount_InsertFailsOnBlockedTrigger forces the final INSERT
// with a SQLite trigger, distinct message from every other trigger in this
// package's test files.
func TestCreateAccount_InsertFailsOnBlockedTrigger(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.conn.Exec(`
		CREATE TRIGGER block_account_insert
		BEFORE INSERT ON users
		BEGIN
			SELECT RAISE(ABORT, 'account insert blocked');
		END;
	`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}

	_, err := store.CreateAccount("alice", "Alice", "passphrase-long", false)
	if err == nil || !strings.Contains(err.Error(), "account insert blocked") {
		t.Fatalf("CreateAccount with blocked insert = %v, want the trigger error", err)
	}
}

// TestAuthenticate_ValidateUsernameShortCircuitsBeforeDBAccess distinguishes
// Authenticate's ValidateUsername guard from a deleted one, even though
// both a present and an absent guard can return the identical ErrNoSuchUser
// value for an invalid-format username (present: the guard itself; absent:
// zero rows from the following SELECT, per ErrNoSuchUser's own merge-in-UI
// doc comment) — so an open-store equality check alone cannot break-verify
// this guard, the same shape as recovery.go's anti-enumeration finding.
// The discriminator is instead WHEN the DB gets touched: closing the store
// first means a present guard still returns ErrNoSuchUser untouched, while
// a deleted guard would reach the closed connection and surface
// "database is closed" instead — a value ErrNoSuchUser can never equal.
func TestAuthenticate_ValidateUsernameShortCircuitsBeforeDBAccess(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := authenticate(store, "!!", "whatever"); !errors.Is(err, ErrNoSuchUser) {
		t.Fatalf("Authenticate(invalid username, closed store) = %v, want ErrNoSuchUser (guard must run before any DB access)", err)
	}
}

// TestAuthenticate_NoSuchUser covers the real sql.ErrNoRows branch: a
// well-formed username that simply has no matching row, as opposed to the
// ValidateUsername short-circuit above.
func TestAuthenticate_NoSuchUser(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := authenticate(store, "nosuchuser", "whatever"); !errors.Is(err, ErrNoSuchUser) {
		t.Fatalf("Authenticate(unknown username) = %v, want ErrNoSuchUser", err)
	}
}

// TestAuthenticate_ScanFailsOnCorruptedIsAdminColumn forces the query's
// Scan to fail by writing a non-integer value into is_admin directly —
// SQLite's type affinity stores it as TEXT rather than rejecting the
// UPDATE, and Scan into *int then fails to convert it.
func TestAuthenticate_ScanFailsOnCorruptedIsAdminColumn(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := store.conn.Exec(`UPDATE users SET is_admin = 'not-an-int' WHERE username = 'alice'`); err != nil {
		t.Fatalf("corrupt is_admin: %v", err)
	}

	if _, err := authenticate(store, "alice", "passphrase-long"); err == nil {
		t.Fatal("Authenticate with corrupted is_admin column = nil, want a Scan error")
	}
}

// TestAuthenticate_WrongPasswordReturnsMismatch covers the
// auth.VerifyPassword failure branch.
func TestAuthenticate_WrongPasswordReturnsMismatch(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := authenticate(store, "alice", "wrong password entirely"); err == nil {
		t.Fatal("Authenticate with wrong password = nil, want an error")
	}
}

// TestAuthenticate_ParsesExistingLastLogin covers the lastLogin != ""
// branch and its successful time.Parse: the first Authenticate call always
// finds last_login empty (fresh account), so a second call is needed to
// exercise the non-empty, successfully-parsed path.
func TestAuthenticate_ParsesExistingLastLogin(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := authenticate(store, "alice", "passphrase-long"); err != nil {
		t.Fatalf("first Authenticate: %v", err)
	}

	acc, err := authenticate(store, "alice", "passphrase-long")
	if err != nil {
		t.Fatalf("second Authenticate: %v", err)
	}
	if acc.LastLogin.IsZero() {
		t.Fatal("LastLogin is zero after a prior successful Authenticate, want a parsed timestamp")
	}
}

// TestAuthenticate_RehashEntropyFailure forces auth.HashPassword's salt
// read to fail during the transparent-rehash path: seed a weak hash (so
// NeedsRehash reports true after VerifyPassword succeeds), then fail
// crypto/rand.Reader before the rehash's own HashPassword call.
func TestAuthenticate_RehashEntropyFailure(t *testing.T) {
	store := openTestStore(t)
	const password = "correct horse battery staple"
	if _, err := store.CreateAccount("alice", "Alice", password, false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := store.conn.Exec(
		`UPDATE users SET password_hash = ? WHERE username = ?`,
		weakPasswordHash(password), "alice",
	); err != nil {
		t.Fatalf("seed weak hash: %v", err)
	}

	restore := replaceRecoveryRandReader(t, failingRecoveryReader{})
	defer restore()

	_, err := authenticate(store, "alice", password)
	if err == nil || !strings.Contains(err.Error(), "rehash password") {
		t.Fatalf("Authenticate with failing rehash entropy = %v, want a \"rehash password\" error", err)
	}
}

// TestList_QueryFailsOnClosedStore forces List's top-level Query to fail.
func TestList_QueryFailsOnClosedStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	if _, err := store.List(); err == nil || !strings.Contains(err.Error(), "database is closed") {
		t.Fatalf("List on closed store = %v, want \"database is closed\"", err)
	}
}

// TestList_ScanFailsOnCorruptedIsAdminColumn is List's analogue of
// TestAuthenticate_ScanFailsOnCorruptedIsAdminColumn above.
func TestList_ScanFailsOnCorruptedIsAdminColumn(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := store.conn.Exec(`UPDATE users SET is_admin = 'not-an-int' WHERE username = 'alice'`); err != nil {
		t.Fatalf("corrupt is_admin: %v", err)
	}

	if _, err := store.List(); err == nil {
		t.Fatal("List with corrupted is_admin column = nil, want a Scan error")
	}
}

// TestList_ParsesExistingLastLogin is List's analogue of
// TestAuthenticate_ParsesExistingLastLogin above.
func TestList_ParsesExistingLastLogin(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := authenticate(store, "alice", "passphrase-long"); err != nil {
		t.Fatalf("Authenticate: %v", err)
	}

	accs, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	found := false
	for _, a := range accs {
		if a.Username == "alice" {
			found = true
			if a.LastLogin.IsZero() {
				t.Error("alice's LastLogin is zero after a prior successful Authenticate, want a parsed timestamp")
			}
		}
	}
	if !found {
		t.Fatal("alice missing from List() results")
	}
}

// TestEnsurePrivateSQLiteFiles_MainPathMissing forces the main os.Chmod call
// to fail directly, by pointing it at a path that was never created. Not
// reachable through Open (see the disclosure comment on Open's own
// ensurePrivateSQLiteFiles call): by the time Open reaches that call,
// s.migrate() has already written to dbPath, so it necessarily exists.
func TestEnsurePrivateSQLiteFiles_MainPathMissing(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), "does-not-exist.db")
	if err := ensurePrivateSQLiteFiles(path); err == nil {
		t.Fatal("ensurePrivateSQLiteFiles on a missing path = nil, want an error")
	}
}

// TestCopyTree_SkipsSymlinksAndIrregularFiles pins a real behavioral
// contract — copyTree never copies symlinks or non-regular files, only
// directories and regular files — but is NOT a guard-presence test for
// either the symlink case (line ~617) or the default case (line ~621)
// individually: deleting the symlink case's own body makes a symlink's
// info.Mode().IsRegular() check (false, since Lstat-based mode carries
// ModeSymlink) fall through to the identical default: nil return, so the
// two arms are behaviorally indistinguishable from the caller's side, and
// the default: case can't be deleted at all without leaving the switch
// without a fallthrough return (a compile error). A named pipe
// (syscall.Mkfifo, not a Unix socket: a socket's path here would be close
// to macOS's ~104-byte sun_path limit, and Mkfifo has no such limit)
// stands in for "some irregular file type," landing in the same default:
// arm a real socket or device file would.
// Windows has no named pipes in the file system; there only the link is checked.
func TestCopyTree_SkipsSymlinksAndIrregularFiles(t *testing.T) {
	t.Parallel()
	src := t.TempDir()
	dst := filepath.Join(t.TempDir(), "dst")

	if err := os.WriteFile(filepath.Join(src, "real.txt"), []byte("hi"), 0o644); err != nil {
		t.Fatalf("write real.txt: %v", err)
	}
	if err := os.Symlink(filepath.Join(src, "real.txt"), filepath.Join(src, "link.txt")); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	fifoPath := filepath.Join(src, "myfifo")
	makeFIFO(t, fifoPath)

	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copyTree: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "link.txt")); !os.IsNotExist(err) {
		t.Fatalf("link.txt should have been skipped, lstat err = %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dst, "myfifo")); !os.IsNotExist(err) {
		t.Fatalf("myfifo should have been skipped, lstat err = %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(dst, "real.txt")); err != nil || string(got) != "hi" {
		t.Fatalf("real.txt should have been copied: got %q err %v", got, err)
	}
}

// TestCopyTree_PropagatesWalkError forces filepath.WalkDir's own walkErr
// argument to be non-nil (src doesn't exist) and confirms copyTree
// propagates it rather than swallowing it.
func TestCopyTree_PropagatesWalkError(t *testing.T) {
	t.Parallel()
	src := filepath.Join(t.TempDir(), "does-not-exist")
	if err := copyTree(src, filepath.Join(t.TempDir(), "dst")); err == nil {
		t.Fatal("copyTree with a nonexistent src = nil, want an error")
	}
}

// TestCopyFile_MkdirAllFails forces os.MkdirAll(filepath.Dir(dst), ...) to
// fail by pre-occupying dst's parent directory with a plain file. Asserts
// the substring "mkdir" rather than a bare non-nil check: deleting this
// guard doesn't make copyFile fail differently, since os.Open(src) then
// succeeds and os.OpenFile(dst) traverses the same colliding-file path,
// producing a different but still non-nil "open ...: not a directory"
// error (both real and cascaded errors happen to contain "not a
// directory," which "mkdir" alone discriminates).
func TestCopyFile_MkdirAllFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	collide := filepath.Join(dir, "collide")
	if err := os.WriteFile(collide, []byte("x"), 0o644); err != nil {
		t.Fatalf("write collide: %v", err)
	}
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dst := filepath.Join(collide, "sub", "dst.txt")

	err := copyFile(src, dst, 0o600)
	if err == nil || !strings.Contains(err.Error(), "mkdir") {
		t.Fatalf("copyFile with a blocked dst directory = %v, want a \"mkdir\" error", err)
	}
}

// TestCopyFile_SourceOpenFails forces os.Open(src) to fail (nonexistent
// src). Asserts "no such file or directory" rather than a bare non-nil
// check: deleting this guard leaves `in` nil, and io.Copy(out, in) routes
// through out.ReadFrom(in), whose read from a nil *os.File fails with the
// unrelated "invalid argument" (os.ErrInvalid) instead — a value this
// text can never match, discriminating the guard from its own deletion.
func TestCopyFile_SourceOpenFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "does-not-exist.txt")
	dst := filepath.Join(dir, "dst.txt")

	err := copyFile(src, dst, 0o600)
	if err == nil || !strings.Contains(err.Error(), "no such file or directory") {
		t.Fatalf("copyFile with a missing src = %v, want \"no such file or directory\"", err)
	}
}

// TestCopyFile_DestOpenFails forces os.OpenFile(dst, ...) to fail (dst is
// an existing directory, not a file). Asserts "is a directory" rather than
// a bare non-nil check: deleting this guard leaves `out` nil, and the same
// nil-*os.File-Read cascade as TestCopyFile_SourceOpenFails above produces
// "invalid argument" instead — this text discriminates the two.
func TestCopyFile_DestOpenFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "src.txt")
	if err := os.WriteFile(src, []byte("hi"), 0o644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	dst := filepath.Join(dir, "dstdir")
	if err := os.MkdirAll(dst, 0o700); err != nil {
		t.Fatalf("mkdir dst: %v", err)
	}

	err := copyFile(src, dst, 0o600)
	if err == nil || !strings.Contains(err.Error(), "is a directory") {
		t.Fatalf("copyFile with dst as an existing directory = %v, want \"is a directory\"", err)
	}
}

// TestCopyFile_IoCopyFails forces io.Copy(out, in) to fail (src is a
// directory: os.Open succeeds on a directory, but reading from it fails).
// Deliberately a bare non-nil check, not a pinned substring: deleting this
// guard makes copyFile fall through to a valid `return out.Close()` on an
// empty-but-successfully-created dst file, i.e. nil — genuinely
// break-verifiable without pinning platform-specific wording, since on
// Linux io.Copy may route a directory read through copy_file_range rather
// than the "read ...: is a directory" text this produces on macOS.
func TestCopyFile_IoCopyFails(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	src := filepath.Join(dir, "srcdir")
	if err := os.MkdirAll(src, 0o700); err != nil {
		t.Fatalf("mkdir src: %v", err)
	}
	dst := filepath.Join(dir, "dst.txt")

	if err := copyFile(src, dst, 0o600); err == nil {
		t.Fatal("copyFile with src as a directory = nil, want an error")
	}
}

func weakPasswordHash(password string) string {
	const (
		memory  = 8 * 1024
		time    = 1
		threads = 1
		keyLen  = 32
	)
	salt := []byte("weak-test-salt!!")
	key := argon2.IDKey([]byte(password), salt, time, memory, threads, keyLen)
	return fmt.Sprintf(
		"$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s",
		argon2.Version,
		memory, time, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(key),
	)
}

// --- admin role tests -------------------------------------------------------

func openTestStore(t *testing.T) *Store {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "GoPMgr"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() {
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
	})
	return store
}

func TestHasAnyAdmin_FalseOnFreshStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	got, err := store.HasAnyAdmin()
	if err != nil {
		t.Fatalf("HasAnyAdmin: %v", err)
	}
	if got {
		t.Fatal("HasAnyAdmin = true on empty store, want false")
	}
}

func TestHasAnyAdmin_TrueAfterAdminCreated(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	got, err := store.HasAnyAdmin()
	if err != nil {
		t.Fatalf("HasAnyAdmin: %v", err)
	}
	if !got {
		t.Fatal("HasAnyAdmin = false after admin created, want true")
	}
}

func TestSetAdmin_DemoteSoleAdminReturnsErrLastAdmin(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	// The sole administrator is the super administrator (ADR-005).
	if err := store.SetAdmin("alice", "alice", false); !errors.Is(err, ErrTargetIsSuper) {
		t.Fatalf("SetAdmin sole admin to false: got %v, want ErrTargetIsSuper", err)
	}
}

func TestSetAdmin_DemoteNonAdminSucceeds(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	if _, err := store.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount standard: %v", err)
	}
	// Demoting a non-admin with exactly one real admin should NOT return ErrLastAdmin.
	if err := store.SetAdmin("alice", "bob", false); err != nil {
		t.Fatalf("SetAdmin non-admin to false: got %v, want nil", err)
	}
}

func TestSetAdmin_DemoteSucceedsWhenMultipleAdmins(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	if _, err := store.CreateAccount("bob", "Bob", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	// alice, the earliest administrator, is the super administrator
	// (ADR-005): only she demotes, and nobody demotes her.
	if err := store.SetAdmin("bob", "alice", false); !errors.Is(err, ErrNotSuper) {
		t.Fatalf("bob demoting alice: %v, want ErrNotSuper", err)
	}
	if err := store.SetAdmin("alice", "bob", false); err != nil {
		t.Fatalf("SetAdmin bob to false: %v", err)
	}
	accs, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, a := range accs {
		if a.Username == "alice" && !a.IsAdmin {
			t.Error("alice should still be admin after demoting bob")
		}
		if a.Username == "bob" && a.IsAdmin {
			t.Error("bob should no longer be admin")
		}
	}
}

func TestPurgeAccount_SoleAdminReturnsErrLastAdmin(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if err := store.PurgeAccount("alice", "alice"); !errors.Is(err, ErrTargetIsSuper) {
		t.Fatalf("PurgeAccount sole admin: got %v, want ErrTargetIsSuper", err)
	}
}

func TestPurgeAccount_StandardUserSucceeds(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	if _, err := store.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount standard: %v", err)
	}
	if err := store.PurgeAccount("alice", "bob"); err != nil {
		t.Fatalf("PurgeAccount standard user: %v", err)
	}
	accs, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, a := range accs {
		if strings.EqualFold(a.Username, "bob") {
			t.Error("bob still present after PurgeAccount")
		}
	}
}

func TestPurgeAccount_CascadesRecoveryCodes(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccount("alice", "Alice", "passphrase-long", true); err != nil {
		t.Fatalf("CreateAccount admin: %v", err)
	}
	if _, err := store.CreateAccount("bob", "Bob", "passphrase-long", false); err != nil {
		t.Fatalf("CreateAccount standard: %v", err)
	}
	// Insert a fake recovery code for bob directly via the connection.
	if _, err := store.conn.Exec(
		`INSERT INTO recovery_codes (username, code_hash, used, created_at) VALUES ('bob', 'fakehash', 0, '2026-01-01T00:00:00Z')`,
	); err != nil {
		t.Fatalf("insert recovery code: %v", err)
	}
	if err := store.PurgeAccount("alice", "bob"); err != nil {
		t.Fatalf("PurgeAccount: %v", err)
	}
	var n int
	if err := store.conn.QueryRow(
		`SELECT COUNT(*) FROM recovery_codes WHERE username = 'bob'`,
	).Scan(&n); err != nil {
		t.Fatalf("count recovery_codes: %v", err)
	}
	if n != 0 {
		t.Errorf("recovery_codes: got %d rows for deleted user, want 0", n)
	}
}
