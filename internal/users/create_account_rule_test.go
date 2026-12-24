// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package users

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"

	"gopmgr/internal/sqlitedriver"
)

const rulePassword = "passphrase-long"

// accountRoles returns every stored account's admin flag by username.
func accountRoles(t *testing.T, store *Store) map[string]bool {
	t.Helper()
	accs, err := store.List()
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	roles := make(map[string]bool, len(accs))
	for _, acc := range accs {
		roles[acc.Username] = acc.IsAdmin
	}
	return roles
}

func assertNoAccountFolder(t *testing.T, store *Store, username string) {
	t.Helper()
	if _, err := os.Stat(filepath.Join(store.RootDir(), username)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("folder for account %q: stat err = %v, want not exist", username, err)
	}
}

// assertAccountRuleWriteLock probes the actual database lock after the rule
// check, without depending on how long other callers take to hash passwords.
func assertAccountRuleWriteLock(t *testing.T, store *Store) *atomic.Int64 {
	t.Helper()
	requireSerial(t)
	probe, err := sql.Open(sqlitedriver.Name, filepath.Join(store.RootDir(), "system.db")+"?_busy_timeout=0&_txlock=immediate")
	if err != nil {
		t.Fatalf("open lock probe: %v", err)
	}
	probe.SetMaxOpenConns(1)
	probe.SetMaxIdleConns(1)
	t.Cleanup(func() {
		if err := probe.Close(); err != nil {
			t.Errorf("close lock probe: %v", err)
		}
	})
	if err := probe.Ping(); err != nil {
		t.Fatalf("warm lock probe: %v", err)
	}
	var calls atomic.Int64
	previous := afterAccountRuleCheck
	afterAccountRuleCheck = func() {
		calls.Add(1)
		tx, err := probe.BeginTx(context.Background(), nil)
		if err == nil {
			t.Error("account rule check does not hold write lock")
			if err := tx.Rollback(); err != nil {
				t.Errorf("roll back lock probe: %v", err)
			}
			return
		}
		var sqliteErr sqlite3.Error
		if !errors.As(err, &sqliteErr) || sqliteErr.Code != sqlite3.ErrBusy {
			t.Errorf("lock probe: %v; want SQLite busy", err)
		}
	}
	t.Cleanup(func() { afterAccountRuleCheck = previous })
	return &calls
}

func TestCreateAccountAsHoldsWriteLockAcrossRuleCheck(t *testing.T) {
	for _, seedAdmin := range []bool{false, true} {
		name := "first_account"
		if seedAdmin {
			name = "administrator_creates"
		}
		t.Run(name, func(t *testing.T) {
			store := openTestStore(t)
			caller, username, wantAccounts := "", "alice", 1
			if seedAdmin {
				if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
					t.Fatalf("seed administrator: %v", err)
				}
				caller, username, wantAccounts = "alice", "bob", 2
			}
			calls := assertAccountRuleWriteLock(t, store)
			acc, err := store.CreateAccountAs(caller, username, "", rulePassword, false)
			if err != nil {
				t.Fatalf("CreateAccountAs: %v", err)
			}
			if got := calls.Load(); got != 1 {
				t.Errorf("lock probe calls = %d, want 1", got)
			}
			roles := accountRoles(t, store)
			isAdmin, exists := roles[username]
			if len(roles) != wantAccounts || !exists || isAdmin != !seedAdmin || acc.IsAdmin != !seedAdmin {
				t.Errorf("returned admin = %v, stored roles = %v; want %d accounts and %s admin = %v", acc.IsAdmin, roles, wantAccounts, username, !seedAdmin)
			}
			events, err := store.AccountEvents()
			if err != nil || len(events) != wantAccounts {
				t.Fatalf("creation history = %+v, %v; want %d events", events, err, wantAccounts)
			}
			for _, event := range events {
				if event.Action != AccountCreated {
					t.Errorf("history action = %q, want created", event.Action)
				}
			}
		})
	}
}

func TestHasAnyAccount(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if got, err := store.HasAnyAccount(); err != nil || got {
		t.Fatalf("HasAnyAccount on empty store = %v, %v; want false, nil", got, err)
	}
	if _, err := store.CreateAccount("alice", "Alice", rulePassword, false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if got, err := store.HasAnyAccount(); err != nil || !got {
		t.Fatalf("HasAnyAccount with one account = %v, %v; want true, nil", got, err)
	}
}

func TestCreateAccountAsMakesFirstAccountAdmin(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	acc, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false)
	if err != nil {
		t.Fatalf("CreateAccountAs: %v", err)
	}
	if !acc.IsAdmin {
		t.Fatal("returned first account is not an administrator")
	}
	if roles := accountRoles(t, store); !roles["alice"] {
		t.Fatalf("stored roles = %v, want alice as administrator", roles)
	}
}

func TestCreateAccountAsRefusesNonAdminCallers(t *testing.T) {
	t.Parallel()
	for _, state := range []struct {
		name      string
		seedAdmin bool
	}{
		{"with an administrator", true},
		// Installs whose accounts predate the first-account rule.
		{"with accounts but no administrator", false},
	} {
		for _, caller := range []string{"", "bob", "nobody"} {
			t.Run(fmt.Sprintf("%s/caller %q", state.name, caller), func(t *testing.T) {
				store := openTestStore(t)
				if _, err := store.CreateAccount("alice", "Alice", rulePassword, state.seedAdmin); err != nil {
					t.Fatalf("seed alice: %v", err)
				}
				if _, err := store.CreateAccount("bob", "Bob", rulePassword, false); err != nil {
					t.Fatalf("seed bob: %v", err)
				}

				_, err := store.CreateAccountAs(caller, "eve", "Eve", rulePassword, true)
				if !errors.Is(err, ErrNotAdmin) {
					t.Fatalf("CreateAccountAs by %q: err = %v, want ErrNotAdmin", caller, err)
				}
				if roles := accountRoles(t, store); len(roles) != 2 {
					t.Fatalf("accounts after refusal = %v, want only alice and bob", roles)
				}
				assertNoAccountFolder(t, store, "eve")
			})
		}
	}
}

func TestCreateAccountAsHonorsRoleForAdminCaller(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
		t.Fatalf("first account: %v", err)
	}
	if acc, err := store.CreateAccountAs("alice", "bob", "Bob", rulePassword, false); err != nil || acc.IsAdmin {
		t.Fatalf("standard account = %+v, %v; want a non-admin account", acc, err)
	}
	if acc, err := store.CreateAccountAs("alice", "carol", "Carol", rulePassword, true); err != nil || !acc.IsAdmin {
		t.Fatalf("admin account = %+v, %v; want an administrator", acc, err)
	}
	want := map[string]bool{"alice": true, "bob": false, "carol": true}
	if got := accountRoles(t, store); fmt.Sprint(got) != fmt.Sprint(want) {
		t.Fatalf("stored roles = %v, want %v", got, want)
	}
}

// TestCreateAccountAsReadsCallerRoleFromStore proves the caller's role is
// read when the account is created, not trusted from an earlier moment.
func TestCreateAccountAsReadsCallerRoleFromStore(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
		t.Fatalf("first account: %v", err)
	}
	if _, err := store.CreateAccountAs("alice", "bob", "Bob", rulePassword, false); err != nil {
		t.Fatalf("create bob: %v", err)
	}

	if err := store.SetAdmin("alice", "bob", true); err != nil {
		t.Fatalf("promote bob: %v", err)
	}
	if _, err := store.CreateAccountAs("bob", "carol", "Carol", rulePassword, false); err != nil {
		t.Fatalf("promoted caller refused: %v", err)
	}

	if err := store.SetAdmin("alice", "bob", false); err != nil {
		t.Fatalf("demote bob: %v", err)
	}
	if _, err := store.CreateAccountAs("bob", "dave", "Dave", rulePassword, false); !errors.Is(err, ErrNotAdmin) {
		t.Fatalf("demoted caller: err = %v, want ErrNotAdmin", err)
	}
	assertNoAccountFolder(t, store, "dave")
}

// TestCreateAccountAsConcurrentFirstAccounts races several unauthenticated
// callers on an empty store: exactly one may take the first-account path.
func TestCreateAccountAsConcurrentFirstAccounts(t *testing.T) {
	const contenders = 3
	store := openTestStore(t)
	calls := assertAccountRuleWriteLock(t, store)

	start := make(chan struct{})
	errs := make([]error, contenders)
	var wg sync.WaitGroup
	for i := range contenders {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = store.CreateAccountAs("", fmt.Sprintf("user%d", i), "", rulePassword, false)
		}()
	}
	close(start)
	wg.Wait()
	if got := calls.Load(); got != 1 {
		t.Errorf("lock probe calls = %d, want 1", got)
	}

	winners := 0
	for i, err := range errs {
		switch {
		case err == nil:
			winners++
		case errors.Is(err, ErrNotAdmin):
			assertNoAccountFolder(t, store, fmt.Sprintf("user%d", i))
		default:
			t.Fatalf("contender %d: unexpected error %v", i, err)
		}
	}
	roles := accountRoles(t, store)
	if winners != 1 || len(roles) != 1 {
		t.Fatalf("winners = %d, accounts = %v; want exactly one account", winners, roles)
	}
	for name, isAdmin := range roles {
		if !isAdmin {
			t.Fatalf("sole account %q is not an administrator", name)
		}
	}
	if events, err := store.AccountEvents(); err != nil || len(events) != 1 || events[0].Action != AccountCreated {
		t.Fatalf("history after racing first accounts = %+v, %v; want exactly one creation", events, err)
	}
}

// TestCreateAccountAsConcurrentCaseVariants races "Carol" against "carol":
// the case-insensitive duplicate check runs inside the same transaction as
// the insert, so only one can be created.
func TestCreateAccountAsConcurrentCaseVariants(t *testing.T) {
	store := openTestStore(t)
	if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
		t.Fatalf("first account: %v", err)
	}
	calls := assertAccountRuleWriteLock(t, store)

	names := []string{"Carol", "carol", "CAROL"}
	start := make(chan struct{})
	errs := make([]error, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, errs[i] = store.CreateAccountAs("alice", name, "", rulePassword, false)
		}()
	}
	close(start)
	wg.Wait()
	if got := calls.Load(); got != int64(len(names)) {
		t.Errorf("lock probe calls = %d, want %d", got, len(names))
	}

	created := 0
	for i, err := range errs {
		switch {
		case err == nil:
			created++
		case errors.Is(err, ErrUserExists):
		default:
			t.Fatalf("%s: unexpected error %v", names[i], err)
		}
	}
	if roles := accountRoles(t, store); created != 1 || len(roles) != 2 {
		t.Fatalf("created = %d, accounts = %v; want alice plus one Carol", created, roles)
	}
}

// isCaseInsensitiveDir reports whether dir's filesystem ignores case, as
// APFS and NTFS do by default.
func isCaseInsensitiveDir(t *testing.T, dir string) bool {
	t.Helper()
	probe := filepath.Join(dir, "CaseProbe")
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		t.Fatalf("write case probe: %v", err)
	}
	defer func() { _ = os.Remove(probe) }()
	_, err := os.Stat(filepath.Join(dir, "caseprobe"))
	return err == nil
}

// TestCreateAccountRefusesAnythingAtTheFolderPath covers a folder left by a
// deleted account: a new account must never inherit it, and the refusal
// must leave it exactly as it was.
func TestCreateAccountRefusesAnythingAtTheFolderPath(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name     string
		existing string // entry created in the data root before the attempt
		newUser  string
		prepare  func(t *testing.T, path string)
	}{
		{"leftover folder", "bob", "bob", func(t *testing.T, path string) {
			if err := os.MkdirAll(filepath.Join(path, "projects"), 0o755); err != nil {
				t.Fatalf("mkdir leftover: %v", err)
			}
			if err := os.WriteFile(filepath.Join(path, "projects", "old.gopmgr"), []byte("old project"), 0o644); err != nil {
				t.Fatalf("write leftover project: %v", err)
			}
		}},
		{"plain file", "bob", "bob", func(t *testing.T, path string) {
			if err := os.WriteFile(path, []byte("old project"), 0o644); err != nil {
				t.Fatalf("write file: %v", err)
			}
		}},
		{"symlink", "bob", "bob", func(t *testing.T, path string) {
			if err := os.Symlink(t.TempDir(), path); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
		}},
		{"leftover folder in another case", "Bob", "bob", func(t *testing.T, path string) {
			if !isCaseInsensitiveDir(t, filepath.Dir(path)) {
				t.Skip("case-sensitive filesystem: Bob and bob are different folders")
			}
			if err := os.Mkdir(path, 0o755); err != nil {
				t.Fatalf("mkdir leftover: %v", err)
			}
			if err := os.WriteFile(filepath.Join(path, "old.gopmgr"), []byte("old project"), 0o644); err != nil {
				t.Fatalf("write leftover project: %v", err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := openTestStore(t)
			if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
				t.Fatalf("first account: %v", err)
			}
			path := filepath.Join(store.RootDir(), tc.existing)
			tc.prepare(t, path)
			before := snapshotTree(t, path)

			_, err := store.CreateAccountAs("alice", tc.newUser, "", rulePassword, false)
			if !errors.Is(err, ErrUserFolderExists) {
				t.Fatalf("CreateAccountAs over %s: err = %v, want ErrUserFolderExists", tc.name, err)
			}
			if roles := accountRoles(t, store); len(roles) != 1 {
				t.Fatalf("accounts after refusal = %v, want only alice", roles)
			}
			if after := snapshotTree(t, path); after != before {
				t.Fatalf("existing entry changed by refused creation:\nbefore %s\nafter  %s", before, after)
			}
		})
	}
}

// snapshotTree describes path and everything under it (names, modes,
// contents, symlink targets) without following symlinks.
func snapshotTree(t *testing.T, path string) string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(path, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(p)
		if err != nil {
			return err
		}
		entry := fmt.Sprintf("%s %v", p, info.Mode())
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			entry += " -> " + target
		case info.Mode().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			entry += " " + string(data)
		}
		out = append(out, entry)
		return nil
	})
	if err != nil {
		t.Fatalf("snapshot %s: %v", path, err)
	}
	return fmt.Sprint(out)
}

func TestCreateAccountRefusesReservedFolderNames(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"logs", "LOGS", "Logs"} {
		t.Run(name, func(t *testing.T) {
			store := openTestStore(t)
			if _, err := store.CreateAccountAs("", name, "", rulePassword, false); !errors.Is(err, ErrReservedUsername) {
				t.Fatalf("CreateAccountAs(%q): err = %v, want ErrReservedUsername", name, err)
			}
			assertNoAccountFolder(t, store, name)
			if got, err := store.HasAnyAccount(); err != nil || got {
				t.Fatalf("HasAnyAccount after refusal = %v, %v; want false", got, err)
			}
		})
	}
}

// Windows keeps these names for devices, so they cannot be account folders
// there; new accounts are refused on every platform, in any letter case.
// All 24 are spelled out here, independently of the production list.
func TestCreateAccountRefusesWindowsDeviceNames(t *testing.T) {
	t.Parallel()
	names := []string{
		"con", "prn", "aux", "nul",
		"com0", "com1", "com2", "com3", "com4", "com5", "com6", "com7", "com8", "com9",
		"lpt0", "lpt1", "lpt2", "lpt3", "lpt4", "lpt5", "lpt6", "lpt7", "lpt8", "lpt9",
		"CON", "Prn", "NUL", "Com9", "LPT1",
	}
	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			store := openTestStore(t)
			if _, err := store.CreateAccountAs("", name, "", rulePassword, false); !errors.Is(err, ErrWindowsDeviceName) {
				t.Fatalf("CreateAccountAs(%q): err = %v, want ErrWindowsDeviceName", name, err)
			}
			// List the folder: Windows finds a device name in every folder.
			entries, err := os.ReadDir(store.RootDir())
			if err != nil {
				t.Fatal(err)
			}
			for _, entry := range entries {
				if strings.EqualFold(entry.Name(), name) {
					t.Fatalf("refused account %q left %q in the data folder", name, entry.Name())
				}
			}
			if got, err := store.HasAnyAccount(); err != nil || got {
				t.Fatalf("HasAnyAccount after refusal = %v, %v; want false", got, err)
			}
		})
	}
}

// Names that only start like a device name are ordinary usernames.
func TestCreateAccountAllowsNamesThatOnlyResembleDevices(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"com10", "console", "auxiliary", "lpt", "nul_1", "con-2"} {
		t.Run(name, func(t *testing.T) {
			store := openTestStore(t)
			if _, err := store.CreateAccountAs("", name, "", rulePassword, false); err != nil {
				t.Fatalf("CreateAccountAs(%q): %v", name, err)
			}
		})
	}
}

// TestCreateAccountRemovesFoldersWhenInsertFails proves a failed insert
// does not leave a folder behind that would block the username forever.
func TestCreateAccountRemovesFoldersWhenInsertFails(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.conn.Exec(`CREATE TRIGGER block_insert BEFORE INSERT ON users BEGIN SELECT RAISE(ABORT, 'insert blocked for cleanup test'); END`); err != nil {
		t.Fatalf("create trigger: %v", err)
	}
	if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err == nil {
		t.Fatal("CreateAccountAs with blocked insert: got nil error")
	}
	assertNoAccountFolder(t, store, "alice")

	if _, err := store.conn.Exec(`DROP TRIGGER block_insert`); err != nil {
		t.Fatalf("drop trigger: %v", err)
	}
	if _, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false); err != nil {
		t.Fatalf("retry after the failure: %v", err)
	}
}

// TestCreateAccountAsRemovesFoldersWhenCommitFails makes COMMIT itself fail
// with a deferred foreign-key violation raised by the insert.
func TestCreateAccountAsRemovesFoldersWhenCommitFails(t *testing.T) {
	t.Parallel()
	store := openTestStore(t)
	if _, err := store.conn.Exec(`
		CREATE TABLE commit_guard_parent (id TEXT PRIMARY KEY);
		CREATE TABLE commit_guard_child (
			ref TEXT REFERENCES commit_guard_parent(id) DEFERRABLE INITIALLY DEFERRED
		);
		CREATE TRIGGER commit_guard AFTER INSERT ON users BEGIN
			INSERT INTO commit_guard_child (ref) VALUES ('missing');
		END`); err != nil {
		t.Fatalf("create commit guard: %v", err)
	}

	_, err := store.CreateAccountAs("", "alice", "Alice", rulePassword, false)
	if err == nil || !strings.Contains(err.Error(), "commit account creation") {
		t.Fatalf("CreateAccountAs with failing COMMIT: err = %v, want a commit error", err)
	}
	assertNoAccountFolder(t, store, "alice")
	if got, err := store.HasAnyAccount(); err != nil || got {
		t.Fatalf("HasAnyAccount after failed commit = %v, %v; want false", got, err)
	}
}
