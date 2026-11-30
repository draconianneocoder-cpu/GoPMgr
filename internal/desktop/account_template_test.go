// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"gopmgr/internal/sqlitedriver"
	"gopmgr/internal/users"
)

// Account templates with working recovery codes. Issuing codes hashes each
// one with the full Argon2id cost (311 ms normally and 2.7 s under the race
// detector, against 0.34 s to sign in), so TestMain issues them once per
// test binary and each test signs in to a copy. Plain accounts are not
// templated: under the race detector signing in costs as much as creating
// the account. This follows internal/users/fixture_test.go; the copy code
// is repeated here because that package's helpers are unexported.
type accountTemplate struct {
	root     string // the template's store root
	username string
	password string
	codes    []string
	sum      string // treeChecksum of root after building
}

var accountTemplates struct {
	// alice, password "alice-password", with working recovery codes.
	withCodes *accountTemplate
	// alice, password "correct horse battery staple", with working codes.
	withCodesHorse *accountTemplate
}

// runWithAccountTemplates builds the templates before any test runs, so no
// test can have replaced a package hook or crypto/rand yet, runs the tests,
// and fails the run if any test changed a template.
func runWithAccountTemplates(m *testing.M) (code int, err error) {
	dir, err := os.MkdirTemp("", "gopmgr-desktop-templates-")
	if err != nil {
		return 1, err
	}
	defer func() {
		if removeErr := os.RemoveAll(dir); err == nil && removeErr != nil {
			err = removeErr
		}
	}()
	builders := []struct {
		slot     **accountTemplate
		password string
	}{
		{&accountTemplates.withCodes, "alice-password"},
		{&accountTemplates.withCodesHorse, "correct horse battery staple"},
	}
	for i, b := range builders {
		tmpl, err := buildCodesTemplate(filepath.Join(dir, fmt.Sprint(i), "root"), b.password)
		if err != nil {
			return 1, fmt.Errorf("build account template %d: %w", i, err)
		}
		*b.slot = tmpl
	}
	code = m.Run()
	for _, b := range builders {
		sum, err := treeChecksum((*b.slot).root)
		if err != nil {
			return code, err
		}
		if sum != (*b.slot).sum {
			return code, fmt.Errorf("a test changed the account template at %s; tests must use copies", (*b.slot).root)
		}
	}
	return code, nil
}

// buildCodesTemplate creates alice through the App, as a test would, issues
// her recovery codes, signs out and closes the store so the database is
// complete on disk before it is copied.
func buildCodesTemplate(root, password string) (*accountTemplate, error) {
	store, err := users.Open(root)
	if err != nil {
		return nil, err
	}
	app := &App{store: store}
	tmpl := &accountTemplate{root: root, username: "alice", password: password}
	buildErr := func() error {
		if _, err := app.CreateAccount(tmpl.username, "Alice", password, false); err != nil {
			return err
		}
		codes, err := app.IssueRecoveryCodes()
		if err != nil {
			return err
		}
		tmpl.codes = codes
		return app.Logout()
	}()
	app.shutdown(context.Background())
	if buildErr != nil {
		return nil, buildErr
	}
	if err := checkTemplatePathsOnlyInDataDir(root); err != nil {
		return nil, err
	}
	if tmpl.sum, err = treeChecksum(root); err != nil {
		return nil, err
	}
	return tmpl, nil
}

// appFromTemplate copies tmpl into a new store root and returns an App
// signed in to it, with a private copy of the template's recovery codes.
// It is the same state as creating the account and issuing codes, which
// TestAccountTemplateMatchesAFreshSetup checks.
func appFromTemplate(t *testing.T, tmpl *accountTemplate) (*App, []string) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "root")
	if err := copyAccountTemplate(tmpl, root); err != nil {
		t.Fatalf("copy account template: %v", err)
	}
	store, err := users.Open(root)
	if err != nil {
		t.Fatalf("users.Open copy: %v", err)
	}
	app := &App{store: store}
	t.Cleanup(func() { app.shutdown(context.Background()) })
	if _, err := app.Login(tmpl.username, tmpl.password); err != nil {
		t.Fatalf("Login to template copy: %v", err)
	}
	return app, slices.Clone(tmpl.codes)
}

// copyAccountTemplate copies tmpl to root and points every account's stored
// folder at root, as creating the accounts there would have. It fails if
// any stored folder still names the template.
func copyAccountTemplate(tmpl *accountTemplate, root string) error {
	if err := copyTemplateTree(tmpl.root, root); err != nil {
		return err
	}
	conn, err := sql.Open(sqlitedriver.Name, filepath.Join(root, "system.db"))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	if _, err := conn.Exec(`UPDATE users SET data_dir = ? || substr(data_dir, ?)`, root, len(tmpl.root)+1); err != nil {
		return err
	}
	var stale int
	if err := conn.QueryRow(
		`SELECT COUNT(*) FROM users WHERE substr(data_dir, 1, ?) = ?`, len(tmpl.root), tmpl.root,
	).Scan(&stale); err != nil {
		return err
	}
	if stale != 0 {
		return fmt.Errorf("%d account folder(s) still point at the template", stale)
	}
	return nil
}

// checkTemplatePathsOnlyInDataDir fails if the template's root path appears
// anywhere a copy would not rewrite: in any file other than system.db, or in
// system.db outside users.data_dir.
func checkTemplatePathsOnlyInDataDir(root string) error {
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || filepath.Base(path) == "system.db" {
			return err
		}
		data, err := os.ReadFile(path) // #nosec G304 -- a test template under os.MkdirTemp.
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(root)) {
			return fmt.Errorf("%s names the template root, which a copy would not rewrite", path)
		}
		return nil
	})
	if err != nil {
		return err
	}
	conn, err := sql.Open(sqlitedriver.Name, filepath.Join(root, "system.db"))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	tables, err := queryStrings(conn, `SELECT name FROM sqlite_master WHERE type = 'table'`)
	if err != nil {
		return err
	}
	for _, table := range tables {
		cols, err := queryStrings(conn, `SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			return err
		}
		for _, col := range cols {
			if table == "users" && col == "data_dir" {
				continue
			}
			var n int
			q := fmt.Sprintf(`SELECT COUNT(*) FROM %q WHERE instr(CAST(%q AS TEXT), ?) > 0`, table, col)
			if err := conn.QueryRow(q, root).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				return fmt.Errorf("system.db %s.%s names the template root, which a copy would not rewrite", table, col)
			}
		}
	}
	return nil
}

func queryStrings(conn *sql.DB, query string, args ...any) ([]string, error) {
	rows, err := conn.Query(query, args...)
	if err != nil {
		return nil, err
	}
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			_ = rows.Close()
			return nil, err
		}
		out = append(out, s)
	}
	return out, errors.Join(rows.Err(), rows.Close())
}

// copyTemplateTree copies the regular files and folders under src to dst
// with their permissions.
func copyTemplateTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(target, info.Mode().Perm())
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("unexpected non-regular file in template: %s", path)
		}
		in, err := os.Open(path) // #nosec G304 -- a test template under os.MkdirTemp.
		if err != nil {
			return err
		}
		defer func() { _ = in.Close() }()
		out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, info.Mode().Perm()) // #nosec G304 -- under t.TempDir.
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(out, in)
		return errors.Join(copyErr, out.Close())
	})
}

// treeChecksum hashes every path, permission and file under root.
func treeChecksum(root string) (string, error) {
	h := sha256.New()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		fmt.Fprintf(h, "%s %v\n", rel, info.Mode())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path) // #nosec G304 -- a test template under os.MkdirTemp.
			if err != nil {
				return err
			}
			h.Write(data)
		}
		return nil
	})
	return hex.EncodeToString(h.Sum(nil)), err
}

// A copy must behave like creating the account and issuing codes: the same
// recovery-code status and readiness, codes that reset the password, and a
// copy that is independent of the template and of other copies.
func TestAccountTemplateMatchesAFreshSetup(t *testing.T) {
	t.Parallel()
	fresh := newEncryptionProjectTestApp(t)
	if _, err := fresh.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	if _, err := fresh.IssueRecoveryCodes(); err != nil {
		t.Fatalf("IssueRecoveryCodes: %v", err)
	}
	copied, codes := appFromTemplate(t, accountTemplates.withCodes)

	for name, app := range map[string]*App{"fresh": fresh, "copy": copied} {
		status, err := app.RecoveryCodeStatus()
		if err != nil {
			t.Fatalf("%s RecoveryCodeStatus: %v", name, err)
		}
		want := RecoveryCodeStatusWire{Unused: users.RecoveryCodeCount, Total: users.RecoveryCodeCount, EncryptionReady: true}
		if status != want {
			t.Fatalf("%s status = %+v, want %+v", name, status, want)
		}
		u := app.requireUser()
		if u == nil || u.Username != "alice" || !filepath.IsAbs(u.DataDir) {
			t.Fatalf("%s signed-in user = %+v", name, u)
		}
		if dek, err := app.sessionDEK(app.currentSession()); err != nil || len(dek) == 0 {
			t.Fatalf("%s session key: %v (%d bytes)", name, err, len(dek))
		}
	}
	if !isUnder(copied.requireUser().DataDir, copied.store.RootDir()) {
		t.Fatalf("copy's data folder %s is outside its own root %s", copied.requireUser().DataDir, copied.store.RootDir())
	}

	// The copied codes are real: one resets the password and still opens
	// a project encrypted before the reset.
	file, err := copied.CreateProject("Plan", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	if err := copied.Logout(); err != nil {
		t.Fatalf("Logout: %v", err)
	}
	if err := copied.ResetWithRecoveryCode("alice", codes[0], "new-alice-password"); err != nil {
		t.Fatalf("ResetWithRecoveryCode: %v", err)
	}
	if _, err := copied.Login("alice", "new-alice-password"); err != nil {
		t.Fatalf("Login after reset: %v", err)
	}
	if _, err := copied.OpenProject(file.Path); err != nil {
		t.Fatalf("OpenProject after reset: %v", err)
	}

	// A second copy is untouched by the first's reset.
	other, _ := appFromTemplate(t, accountTemplates.withCodes)
	if status, err := other.RecoveryCodeStatus(); err != nil || status.Unused != users.RecoveryCodeCount {
		t.Fatalf("second copy status = %+v, %v; the first copy's reset leaked", status, err)
	}
	codes[0] = "changed"
	if accountTemplates.withCodes.codes[0] == "changed" {
		t.Fatal("the returned codes share storage with the template")
	}
}

func isUnder(path, root string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !filepath.IsAbs(rel) && (len(rel) < 3 || rel[:3] != "../")
}
