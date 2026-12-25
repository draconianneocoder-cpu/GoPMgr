// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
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

	"gopmgr/internal/users"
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
	project, err := app.CreateProject("Carol's plan", "", "", "")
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
	var names []string
	func() {
		tables, err := conn.Query(`SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name NOT LIKE '%event%' ORDER BY name`)
		if err != nil {
			t.Fatalf("list tables: %v", err)
		}
		defer func() {
			if err := tables.Close(); err != nil {
				t.Fatalf("list tables: %v", err)
			}
		}()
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
	}()
	volatile := map[string]bool{"last_login": true, "last_export_directory": true}
	var b strings.Builder
	for _, table := range names {
		var cols []string
		func() {
			info, err := conn.Query(`SELECT name FROM pragma_table_info(?)`, table)
			if err != nil {
				t.Fatalf("columns of %s: %v", table, err)
			}
			defer func() {
				if err := info.Close(); err != nil {
					t.Fatalf("columns of %s: %v", table, err)
				}
			}()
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
		}()
		func() {
			rows, err := conn.Query(`SELECT ` + strings.Join(cols, ` || '|' || `) + ` AS r FROM "` + table + `" ORDER BY r`)
			if err != nil {
				t.Fatalf("read %s: %v", table, err)
			}
			defer func() {
				if err := rows.Close(); err != nil {
					t.Fatalf("read %s: %v", table, err)
				}
			}()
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
		}()
	}
	return b.String()
}

// requiredAdminMethods collects every bound App method in the administrator
// surface: every Admin-prefixed method, every method called by the Admin
// panel, and BecomeAdmin.
func requiredAdminMethods(t *testing.T) map[string]bool {
	t.Helper()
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
	return required
}

func TestEveryAdministratorMethodRefusesAStandardUser(t *testing.T) {
	required := requiredAdminMethods(t)
	appType := reflect.TypeOf(&App{})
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

// subordinateAdminFixture holds a closed, read-only store root with:
//   - alice: super administrator holding the active escrow key and a live,
//     unconfirmed escrow recovery code (validCode)
//   - bob: subordinate administrator named as standby successor (30 days),
//     holding a valid escrow key grant while alice is active
//   - dave: ordinary subordinate administrator with no escrow key grant
//   - frank: disabled subordinate administrator
//   - carol: enrolled standard account with an encrypted project (carolRel)
type subordinateAdminFixture struct {
	tmpl      *accountTemplate
	carolRel  string
	validCode string
}

func buildSubordinateAdminFixture(t *testing.T) subordinateAdminFixture {
	t.Helper()
	root := filepath.Join(t.TempDir(), "template")
	if err := copyAccountTemplate(accountTemplates.withCodes, root); err != nil {
		t.Fatalf("copy base account template: %v", err)
	}
	store, err := users.Open(root)
	if err != nil {
		t.Fatalf("users.Open: %v", err)
	}
	app := &App{store: store}
	var carolPath, code string
	func() {
		defer app.shutdown(context.Background())
		if _, err := app.Login("alice", accountTemplates.withCodes.password); err != nil {
			t.Fatalf("Login(alice): %v", err)
		}
		const tempPassword = "initial-temp-password"
		for _, name := range []string{"bob", "dave", "frank", "carol"} {
			if _, err := app.CreateAccount(name, name, tempPassword, false); err != nil {
				t.Fatalf("CreateAccount(%s): %v", name, err)
			}
		}
		if err := app.Logout(); err != nil {
			t.Fatalf("Logout(alice): %v", err)
		}
		for _, name := range []string{"bob", "dave", "frank", "carol"} {
			if _, err := app.CompleteFirstSignIn(name, tempPassword, escrowTestPassword); err != nil {
				t.Fatalf("CompleteFirstSignIn(%s): %v", name, err)
			}
			if name == "carol" {
				if err := app.AcceptEncryptionWithoutRecoveryCodes(); err != nil {
					t.Fatalf("AcceptEncryptionWithoutRecoveryCodes(carol): %v", err)
				}
				proj, err := app.CreateProject("Carol's plan", "", "", "")
				if err != nil {
					t.Fatalf("CreateProject(carol): %v", err)
				}
				carolPath = proj.Path
				if err := app.CloseProject(); err != nil {
					t.Fatalf("CloseProject(carol): %v", err)
				}
			}
			if err := app.Logout(); err != nil {
				t.Fatalf("Logout(%s): %v", name, err)
			}
		}

		if _, err := app.Login("alice", accountTemplates.withCodes.password); err != nil {
			t.Fatalf("re-Login(alice): %v", err)
		}
		for _, admin := range []string{"bob", "dave", "frank"} {
			if err := app.AdminSetUserRole(admin, true); err != nil {
				t.Fatalf("AdminSetUserRole(%s, true): %v", admin, err)
			}
		}
		if err := app.AdminSetUserDisabled("frank", true); err != nil {
			t.Fatalf("AdminSetUserDisabled(frank, true): %v", err)
		}
		standbyRes, err := app.AdminSetStandby("bob", 30)
		if err != nil || !standbyRes.KeyPassed {
			t.Fatalf("AdminSetStandby(bob) = %+v, %v; want key passed", standbyRes, err)
		}
		code, err = app.AdminCreateEscrowRecoveryCode()
		if err != nil || code == "" {
			t.Fatalf("AdminCreateEscrowRecoveryCode = %q, %v", code, err)
		}
		roles, err := app.AdminRoles()
		if err != nil || roles.Super != "alice" || roles.Standby != "bob" || !roles.StandbyHoldsKey || roles.CanTakeOver || !roles.RecoveryCodeExists || roles.RecoveryConfirmed {
			t.Fatalf("AdminRoles = %+v, %v; fixture preconditions not met", roles, err)
		}
		if err := app.Logout(); err != nil {
			t.Fatalf("Logout: %v", err)
		}
	}()
	if err := checkTemplatePathsOnlyInDataDir(root); err != nil {
		t.Fatalf("checkTemplatePathsOnlyInDataDir: %v", err)
	}
	rel, err := filepath.Rel(root, carolPath)
	if err != nil {
		t.Fatalf("filepath.Rel: %v", err)
	}
	return subordinateAdminFixture{
		tmpl:      &accountTemplate{root: root},
		carolRel:  rel,
		validCode: code,
	}
}

func (f subordinateAdminFixture) openAs(t *testing.T, username string) (*App, string) {
	t.Helper()
	dst := filepath.Join(t.TempDir(), "root")
	if err := copyAccountTemplate(f.tmpl, dst); err != nil {
		t.Fatalf("copy subordinate fixture: %v", err)
	}
	store, err := users.Open(dst)
	if err != nil {
		t.Fatalf("users.Open copy: %v", err)
	}
	app := &App{store: store}
	t.Cleanup(func() { app.shutdown(context.Background()) })
	if _, err := app.Login(username, escrowTestPassword); err != nil {
		t.Fatalf("Login(%s): %v", username, err)
	}
	return app, filepath.Join(dst, f.carolRel)
}

type subordinateAllowance struct {
	reason             string
	hasSuperOnlyBranch bool
}

// subordinateAllowedMethods lists the administrator methods an ordinary or
// standby subordinate administrator may use, and under what ADR-005 rule.
// Dual-mode methods (hasSuperOnlyBranch: true) allow standard-account
// operations and must also list their administrator-affecting call shapes in
// subordinateRefusedCalls below.
var subordinateAllowedMethods = map[string]subordinateAllowance{
	"AdminListUsers":         {reason: "subordinates read the account list to manage standard accounts (ADR-005)"},
	"AdminListAccountEvents": {reason: "every administrator may read the account history (ADR-005, user-guide.md)"},
	"AdminRoles":             {reason: "administrators read succession state and whether takeover is due (ADR-005)"},
	"AdminStopUserData":      {reason: "idempotent cleanup of open access; a subordinate has none open"},
	"CreateAccount":          {reason: "subordinates may create standard accounts (isAdmin=false); isAdmin=true is refused below", hasSuperOnlyBranch: true},
	"AdminSetUserDisabled":   {reason: "subordinates may disable/enable standard accounts; administrator targets are refused below", hasSuperOnlyBranch: true},
	"AdminPurgeUser":         {reason: "subordinates may delete standard accounts; administrator targets are refused below", hasSuperOnlyBranch: true},
}

type subordinateRefusalCase struct {
	method string
	call   func(app *App, peerAdmin, carolPath, validCode string) error
	// want is the exact refusal message expected for both subordinate roles,
	// or wantByCaller overrides it when the standby successor and an ordinary
	// subordinate are refused for distinct reasons (AdminTakeOverSuper).
	want         string
	wantByCaller map[string]string
}

const wantSuperAdminChangesOnly = "only the super administrator can change administrators or open users' data"

var subordinateRefusedCalls = map[string]subordinateRefusalCase{
	"AdminConfirmEscrowRecoveryCode": {
		method: "AdminConfirmEscrowRecoveryCode",
		call:   func(a *App, _, _, code string) error { return a.AdminConfirmEscrowRecoveryCode(code) },
		want:   "only the super administrator can confirm the recovery code",
	},
	"AdminCreateEscrowRecoveryCode": {
		method: "AdminCreateEscrowRecoveryCode",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminCreateEscrowRecoveryCode(); return err },
		want:   "only the super administrator can make a recovery code",
	},
	"AdminCreateNewEscrowKey": {
		method: "AdminCreateNewEscrowKey",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminCreateNewEscrowKey("lost"); return err },
		want:   "only the super administrator can make a new administrator key",
	},
	"AdminHandOverSuper": {
		method: "AdminHandOverSuper",
		call:   func(a *App, peer, _, _ string) error { _, err := a.AdminHandOverSuper(peer); return err },
		want:   "only the super administrator can hand over the role",
	},
	"AdminListUserProjects": {
		method: "AdminListUserProjects",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminListUserProjects(); return err },
		want:   "administrator privileges required",
	},
	"AdminOpenUserData": {
		method: "AdminOpenUserData",
		call:   func(a *App, _, _, _ string) error { return a.AdminOpenUserData("carol", "audit question") },
		want:   "only the super administrator can open users' data",
	},
	"AdminPrintEscrowRecoveryCode": {
		method: "AdminPrintEscrowRecoveryCode",
		call: func(a *App, _, _, code string) error {
			return a.AdminPrintEscrowRecoveryCode(code, "Invalid-Test-Printer")
		},
		want: "only the super administrator can print the recovery code",
	},
	"AdminPrinters": {
		method: "AdminPrinters",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminPrinters(); return err },
		want:   "only the super administrator can print the recovery code",
	},
	"AdminPurgeUser/peer_admin": {
		method: "AdminPurgeUser",
		call:   func(a *App, peer, _, _ string) error { return a.AdminPurgeUser(peer, peer) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminPurgeUser/disabled_admin": {
		method: "AdminPurgeUser",
		call:   func(a *App, _, _, _ string) error { return a.AdminPurgeUser("frank", "frank") },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminPurgeUser/super_admin": {
		method: "AdminPurgeUser",
		call:   func(a *App, _, _, _ string) error { return a.AdminPurgeUser("alice", "alice") },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminRecoverEscrowKey": {
		method: "AdminRecoverEscrowKey",
		call:   func(a *App, _, _, code string) error { return a.AdminRecoverEscrowKey(code) },
		want:   "only the super administrator can restore the administrator key",
	},
	"AdminReplaceEscrowKey/no_standby": {
		method: "AdminReplaceEscrowKey",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminReplaceEscrowKey(""); return err },
		want:   "only the super administrator can replace the administrator key",
	},
	"AdminReplaceEscrowKey/keep_standby": {
		method: "AdminReplaceEscrowKey",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminReplaceEscrowKey("bob"); return err },
		want:   "only the super administrator can replace the administrator key",
	},
	"AdminSetStandby/assign": {
		method: "AdminSetStandby",
		call:   func(a *App, peer, _, _ string) error { _, err := a.AdminSetStandby(peer, 30); return err },
		want:   "only the super administrator can name a standby",
	},
	"AdminSetStandby/clear": {
		method: "AdminSetStandby",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminSetStandby("", 30); return err },
		want:   "only the super administrator can name a standby",
	},
	"AdminSetUserDisabled/disable_peer_admin": {
		method: "AdminSetUserDisabled",
		call:   func(a *App, peer, _, _ string) error { return a.AdminSetUserDisabled(peer, true) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserDisabled/noop_enable_peer_admin": {
		method: "AdminSetUserDisabled",
		call:   func(a *App, peer, _, _ string) error { return a.AdminSetUserDisabled(peer, false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserDisabled/enable_disabled_admin": {
		method: "AdminSetUserDisabled",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserDisabled("frank", false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserDisabled/disable_super": {
		method: "AdminSetUserDisabled",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserDisabled("alice", true) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/promote_standard": {
		method: "AdminSetUserRole",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserRole("carol", true) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/noop_demote_standard": {
		method: "AdminSetUserRole",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserRole("carol", false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/unknown_demote": {
		method: "AdminSetUserRole",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserRole("nobody", false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/demote_peer_admin": {
		method: "AdminSetUserRole",
		call:   func(a *App, peer, _, _ string) error { return a.AdminSetUserRole(peer, false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/demote_disabled_admin": {
		method: "AdminSetUserRole",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserRole("frank", false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/noop_promote_peer_admin": {
		method: "AdminSetUserRole",
		call:   func(a *App, peer, _, _ string) error { return a.AdminSetUserRole(peer, true) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminSetUserRole/demote_super": {
		method: "AdminSetUserRole",
		call:   func(a *App, _, _, _ string) error { return a.AdminSetUserRole("alice", false) },
		want:   wantSuperAdminChangesOnly,
	},
	"AdminTakeOverSuper": {
		method: "AdminTakeOverSuper",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminTakeOverSuper("vacation", ""); return err },
		wantByCaller: map[string]string{
			"dave": "only the standby successor can take over",
			"bob":  "the super administrator has signed in within the takeover period, so the role can't be taken over",
		},
	},
	"AdminViewCosts": {
		method: "AdminViewCosts",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminViewCosts(); return err },
		want:   "administrator privileges required",
	},
	"AdminViewDocuments": {
		method: "AdminViewDocuments",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminViewDocuments(); return err },
		want:   "administrator privileges required",
	},
	"AdminViewSchedule": {
		method: "AdminViewSchedule",
		call:   func(a *App, _, _, _ string) error { _, err := a.AdminViewSchedule(); return err },
		want:   "administrator privileges required",
	},
	"AdminViewUserProject": {
		method: "AdminViewUserProject",
		call:   func(a *App, _, p, _ string) error { _, err := a.AdminViewUserProject(p); return err },
		want:   "administrator privileges required",
	},
	"BecomeAdmin": {
		method: "BecomeAdmin",
		call:   func(a *App, _, _, _ string) error { return a.BecomeAdmin() },
		want:   "an administrator already exists; ask them to grant you admin rights",
	},
	"CreateAccount/admin": {
		method: "CreateAccount",
		call: func(a *App, _, _, _ string) error {
			_, err := a.CreateAccount("zed", "Zed", escrowTestPassword, true)
			return err
		},
		want: "only the super administrator can create administrator accounts",
	},
}

func TestEverySuperAdministratorActionRefusesASubordinateAdministrator(t *testing.T) {
	required := requiredAdminMethods(t)
	appType := reflect.TypeOf(&App{})

	refusedMethods := map[string]bool{}
	for caseName, tc := range subordinateRefusedCalls {
		if _, ok := appType.MethodByName(tc.method); !ok {
			t.Errorf("subordinateRefusedCalls[%q] names %s, which the App no longer has", caseName, tc.method)
		}
		refusedMethods[tc.method] = true
	}
	for name, rule := range subordinateAllowedMethods {
		if _, ok := appType.MethodByName(name); !ok {
			t.Errorf("subordinateAllowedMethods names %s, which the App no longer has", name)
		}
		if strings.TrimSpace(rule.reason) == "" {
			t.Errorf("subordinateAllowedMethods[%q] must state a reason", name)
		}
		if rule.hasSuperOnlyBranch && !refusedMethods[name] {
			t.Errorf("%s has a super-administrator-only branch that is missing from subordinateRefusedCalls", name)
		}
		if !rule.hasSuperOnlyBranch && refusedMethods[name] {
			t.Errorf("%s is marked purely allowed in subordinateAllowedMethods and also appears in subordinateRefusedCalls", name)
		}
	}
	for name := range required {
		if _, allowed := subordinateAllowedMethods[name]; !allowed && !refusedMethods[name] {
			t.Errorf("%s is an administrator method (Admin prefix or called by the Admin panel) but is unclassified for subordinate administrators; classify it in subordinateAllowedMethods or subordinateRefusedCalls", name)
		}
	}

	fixture := buildSubordinateAdminFixture(t)

	callers := []struct {
		label string
		user  string
		peer  string
	}{
		{label: "ordinary_subordinate", user: "dave", peer: "bob"},
		{label: "standby_with_key", user: "bob", peer: "dave"},
	}

	for _, caller := range callers {
		t.Run(caller.label, func(t *testing.T) {
			for caseName, tc := range subordinateRefusedCalls {
				t.Run(caseName, func(t *testing.T) {
					t.Parallel()
					app, carolPath := fixture.openAs(t, caller.user)
					before := accountState(t, app)

					err := tc.call(app, caller.peer, carolPath, fixture.validCode)
					want := tc.want
					if byCaller, ok := tc.wantByCaller[caller.user]; ok {
						want = byCaller
					}
					if err == nil || err.Error() != want {
						t.Errorf("%s as %s (%s): err = %v; want %q", caseName, caller.user, caller.label, err, want)
					}

					if user := app.requireUser(); user == nil || user.Username != caller.user || !user.IsAdmin {
						t.Errorf("%s as %s left session = %+v; want %s (enabled administrator)", caseName, caller.user, user, caller.user)
					}
					app.mu.RLock()
					accessOpen := app.access != nil
					app.mu.RUnlock()
					if accessOpen {
						t.Errorf("%s as %s opened administrator access", caseName, caller.user)
					}
					if after := accountState(t, app); after != before {
						t.Errorf("%s as %s changed the account file:\nbefore:\n%s\nafter:\n%s", caseName, caller.user, before, after)
					}
					root := app.store.RootDir()
					for _, keep := range []string{"alice", "bob", "carol", "dave", "frank"} {
						if _, statErr := os.Stat(filepath.Join(root, keep)); statErr != nil {
							t.Errorf("%s as %s removed %s's folder: %v", caseName, caller.user, keep, statErr)
						}
					}
					if _, statErr := os.Stat(filepath.Join(root, "zed")); !os.IsNotExist(statErr) {
						t.Errorf("%s as %s created zed's folder (stat err = %v)", caseName, caller.user, statErr)
					}
				})
			}

			t.Run("allowed_standard_account_actions", func(t *testing.T) {
				t.Parallel()
				app, _ := fixture.openAs(t, caller.user)
				if list, err := app.AdminListUsers(); err != nil || len(list) != 5 {
					t.Fatalf("AdminListUsers as %s = %d accounts, %v; want 5", caller.user, len(list), err)
				}
				if events, err := app.AdminListAccountEvents(); err != nil || len(events) == 0 {
					t.Fatalf("AdminListAccountEvents as %s = %d events, %v; want non-empty", caller.user, len(events), err)
				}
				roles, err := app.AdminRoles()
				if err != nil || roles.Super != "alice" || roles.Standby != "bob" || !roles.StandbyHoldsKey || roles.CanTakeOver {
					t.Fatalf("AdminRoles as %s = %+v, %v", caller.user, roles, err)
				}
				if err := app.AdminStopUserData(); err != nil {
					t.Fatalf("AdminStopUserData as %s: %v", caller.user, err)
				}
				acc, err := app.CreateAccount("erin", "Erin", escrowTestPassword, false)
				if err != nil || acc.IsAdmin {
					t.Fatalf("CreateAccount(erin, standard) as %s = %+v, %v; want standard account", caller.user, acc, err)
				}
				if err := app.AdminSetUserDisabled("carol", true); err != nil {
					t.Fatalf("AdminSetUserDisabled(carol, true) as %s: %v", caller.user, err)
				}
				if err := app.AdminSetUserDisabled("carol", false); err != nil {
					t.Fatalf("AdminSetUserDisabled(carol, false) as %s: %v", caller.user, err)
				}
				if err := app.AdminPurgeUser("erin", "erin"); err != nil {
					t.Fatalf("AdminPurgeUser(erin) as %s: %v", caller.user, err)
				}
			})
		})
	}
}
