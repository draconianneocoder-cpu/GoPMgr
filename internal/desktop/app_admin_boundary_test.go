// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"database/sql"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// adminCalls calls each administrator method as the signed-in user, with
// arguments that name real accounts, so a method cannot appear to refuse
// only because an argument was empty. carolPath is carol's project file.
var adminCalls = map[string]func(app *App, carolPath string) error{
	"AdminConfirmEscrowRecoveryCode": func(a *App, _ string) error { return a.AdminConfirmEscrowRecoveryCode("ABCD-EFGH-IJKL-MNOP") },
	"AdminCreateEscrowRecoveryCode":  func(a *App, _ string) error { _, err := a.AdminCreateEscrowRecoveryCode(); return err },
	"AdminCreateNewEscrowKey":        func(a *App, _ string) error { _, err := a.AdminCreateNewEscrowKey("lost"); return err },
	"AdminHandOverSuper":             func(a *App, _ string) error { _, err := a.AdminHandOverSuper("bob"); return err },
	"AdminListAccountEvents":         func(a *App, _ string) error { _, err := a.AdminListAccountEvents(); return err },
	"AdminListUserProjects":          func(a *App, _ string) error { _, err := a.AdminListUserProjects(); return err },
	"AdminListUsers":                 func(a *App, _ string) error { _, err := a.AdminListUsers(); return err },
	"AdminOpenUserData":              func(a *App, _ string) error { return a.AdminOpenUserData("carol", "audit question") },
	"AdminPrintEscrowRecoveryCode":   func(a *App, _ string) error { return a.AdminPrintEscrowRecoveryCode("ABCD-EFGH-IJKL-MNOP", "Office") },
	"AdminPrinters":                  func(a *App, _ string) error { _, err := a.AdminPrinters(); return err },
	"AdminPurgeUser":                 func(a *App, _ string) error { return a.AdminPurgeUser("carol", "carol") },
	"AdminRecoverEscrowKey":          func(a *App, _ string) error { return a.AdminRecoverEscrowKey("ABCD-EFGH-IJKL-MNOP") },
	"AdminReplaceEscrowKey":          func(a *App, _ string) error { _, err := a.AdminReplaceEscrowKey(""); return err },
	"AdminRoles":                     func(a *App, _ string) error { _, err := a.AdminRoles(); return err },
	"AdminSetStandby":                func(a *App, _ string) error { _, err := a.AdminSetStandby("bob", 30); return err },
	"AdminSetUserDisabled":           func(a *App, _ string) error { return a.AdminSetUserDisabled("carol", true) },
	"AdminSetUserRole":               func(a *App, _ string) error { return a.AdminSetUserRole("bob", true) },
	"AdminStopUserData":              func(a *App, _ string) error { return a.AdminStopUserData() },
	"AdminTakeOverSuper":             func(a *App, _ string) error { _, err := a.AdminTakeOverSuper("vacation", ""); return err },
	"AdminViewCosts":                 func(a *App, _ string) error { _, err := a.AdminViewCosts(); return err },
	"AdminViewDocuments":             func(a *App, _ string) error { _, err := a.AdminViewDocuments(); return err },
	"AdminViewSchedule":              func(a *App, _ string) error { _, err := a.AdminViewSchedule(); return err },
	"AdminViewUserProject":           func(a *App, p string) error { _, err := a.AdminViewUserProject(p); return err },
	"CreateAccount": func(a *App, _ string) error {
		_, err := a.CreateAccount("dave", "Dave", escrowTestPassword, false)
		return err
	},
	"BecomeAdmin": func(a *App, _ string) error { return a.BecomeAdmin() },
}

// adminRefusal is the reason a standard user is refused. The exceptions
// below expect a different outcome, each for a stated reason.
var adminRefusal = regexp.MustCompile(`administrator privileges required|requires administrator privileges`)

var adminCallExceptions = map[string]func(err error) bool{
	// Ends the caller's own administrator access; a standard user has none,
	// so there is nothing to end.
	"AdminStopUserData": func(err error) bool { return err == nil },
	// Claims the role only on a machine with no administrator yet.
	"BecomeAdmin": func(err error) bool {
		return err != nil && strings.Contains(err.Error(), "an administrator already exists")
	},
}

// adminPanelMethods returns the App methods the Admin panel calls. Only
// administrators see the panel, so each is an administrator action
// whatever its name (the pre-sign-in ListUsers leak of #94 had no Admin
// prefix).
func adminPanelMethods(t *testing.T) []string {
	t.Helper()
	dir := filepath.Join("..", "..", "frontend", "src", "lib", "components", "admin")
	call := regexp.MustCompile(`desktopApi\.([A-Za-z]+)`)
	seen := map[string]bool{}
	// Every component and helper under the panel's folder, tests excluded.
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		name := d.Name()
		if strings.HasSuffix(name, ".test.ts") || !strings.HasSuffix(name, ".svelte") && !strings.HasSuffix(name, ".ts") {
			return nil
		}
		src, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for _, m := range call.FindAllStringSubmatch(string(src), -1) {
			seen[m[1]] = true
		}
		return nil
	})
	if err != nil {
		t.Fatalf("read the Admin panel's components: %v", err)
	}
	if len(seen) == 0 {
		t.Fatalf("found no desktopApi calls in %s", dir)
	}
	names := make([]string, 0, len(seen))
	for name := range seen {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// standardUserApp returns an App with alice (super administrator), bob and
// carol (standard accounts, carol with a project), signed in as bob, and
// carol's project path.
func standardUserApp(t *testing.T) (*App, string) {
	t.Helper()
	app, _ := adminAccessApp(t)
	if _, err := app.CreateAccount("carol", "Carol", escrowTestPassword, false); err != nil {
		t.Fatalf("CreateAccount(carol): %v", err)
	}
	markPasswordSet(t, app, "carol")
	switchUser(t, app, "carol")
	if err := app.AcceptEncryptionWithoutRecoveryCodes(); err != nil {
		t.Fatalf("AcceptEncryptionWithoutRecoveryCodes(carol): %v", err)
	}
	project, err := app.CreateProject("Carol's plan", "")
	if err != nil {
		t.Fatalf("CreateProject(carol): %v", err)
	}
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}
	switchUser(t, app, "bob")
	return app, project.Path
}

// accountState renders every table of the account file except account
// events (a refused attempt may be recorded) and the columns a sign-in
// rewrites, so a refused call that changed a role, the super
// administrator, the standby, a key or a grant shows as a difference.
func accountState(t *testing.T, app *App) string {
	t.Helper()
	conn := systemDB(t, app)
	tables, err := conn.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%event%' ORDER BY name`)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	var names []string
	for tables.Next() {
		var name string
		if err := tables.Scan(&name); err != nil {
			t.Fatalf("scan table name: %v", err)
		}
		names = append(names, name)
	}
	if err := tables.Err(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	if err := tables.Close(); err != nil {
		t.Fatalf("list tables: %v", err)
	}
	volatile := map[string]bool{"last_login": true, "last_export_directory": true}
	var b strings.Builder
	for _, table := range names {
		var cols []string
		info, err := conn.Query(`SELECT name FROM pragma_table_info(?)`, table)
		if err != nil {
			t.Fatalf("columns of %s: %v", table, err)
		}
		for info.Next() {
			var col string
			if err := info.Scan(&col); err != nil {
				t.Fatalf("scan column: %v", err)
			}
			if table != "users" || !volatile[col] {
				cols = append(cols, `quote("`+col+`")`)
			}
		}
		if err := info.Err(); err != nil {
			t.Fatalf("columns of %s: %v", table, err)
		}
		if err := info.Close(); err != nil {
			t.Fatalf("columns of %s: %v", table, err)
		}
		rows, err := conn.Query(`SELECT ` + strings.Join(cols, ` || '|' || `) + ` AS r FROM "` + table + `" ORDER BY r`)
		if err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		fmt.Fprintf(&b, "[%s]\n", table)
		for rows.Next() {
			var r sql.NullString
			if err := rows.Scan(&r); err != nil {
				t.Fatalf("scan %s: %v", table, err)
			}
			b.WriteString(r.String + "\n")
		}
		if err := rows.Err(); err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
		if err := rows.Close(); err != nil {
			t.Fatalf("read %s: %v", table, err)
		}
	}
	return b.String()
}

func TestEveryAdministratorMethodRefusesAStandardUser(t *testing.T) {
	required := map[string]bool{"BecomeAdmin": true}
	appType := reflect.TypeOf(&App{})
	for i := range appType.NumMethod() {
		if name := appType.Method(i).Name; strings.HasPrefix(name, "Admin") {
			required[name] = true
		}
	}
	for _, name := range adminPanelMethods(t) {
		required[name] = true
	}
	for name := range required {
		if _, ok := adminCalls[name]; !ok {
			t.Errorf("%s is an administrator method (Admin prefix or called by the Admin panel) but not in adminCalls; add it so a standard user's refusal is tested", name)
		}
	}
	for name := range adminCalls {
		if _, ok := appType.MethodByName(name); !ok {
			t.Errorf("adminCalls names %s, which the App no longer has", name)
		}
	}

	for name, call := range adminCalls {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			app, carolPath := standardUserApp(t)
			before := accountState(t, app)

			err := call(app, carolPath)
			if expect, ok := adminCallExceptions[name]; ok {
				if !expect(err) {
					t.Errorf("%s as a standard user: err = %v; not the expected outcome", name, err)
				}
			} else if err == nil || !adminRefusal.MatchString(err.Error()) {
				t.Errorf("%s as a standard user: err = %v; want administrator privileges required", name, err)
			}

			// The live session is still bob's, still standard, with no
			// administrator access open.
			if user := app.requireUser(); user == nil || user.Username != "bob" || user.IsAdmin {
				t.Errorf("%s as a standard user left the session as %+v; want bob, not an administrator", name, user)
			}
			app.mu.RLock()
			accessOpen := app.access != nil
			app.mu.RUnlock()
			if accessOpen {
				t.Errorf("%s as a standard user opened administrator access", name)
			}
			if after := accountState(t, app); after != before {
				t.Errorf("%s as a standard user changed the account file:\nbefore:\n%s\nafter:\n%s", name, before, after)
			}
		})
	}
}
