// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"unicode/utf8"

	"gopmgr/internal/db"
	"gopmgr/internal/users"
)

// acceptNoRecoveryCodes lets a test that only needs a project create one
// for an account without recovery codes, as a user can after ticking "I
// understand" (App.AcceptEncryptionWithoutRecoveryCodes). Tests of that
// rule itself do not use it.
func acceptNoRecoveryCodes(t *testing.T, app *App) {
	t.Helper()
	if err := app.AcceptEncryptionWithoutRecoveryCodes(); err != nil {
		t.Fatalf("AcceptEncryptionWithoutRecoveryCodes: %v", err)
	}
}

func newEncryptionProjectTestApp(t *testing.T) *App {
	t.Helper()
	store, err := users.Open(filepath.Join(t.TempDir(), "root"))
	if err != nil {
		t.Fatalf("users.Open: %v", err)
	}
	app := &App{store: store}
	t.Cleanup(func() {
		app.shutdown(context.Background())
	})
	return app
}

func TestCreateProjectEncryptsAndReopensWithSessionDEK(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Secret Plan", "keep private", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	encrypted, err := db.IsEncryptedFile(file.Path)
	if err != nil {
		t.Fatalf("IsEncryptedFile: %v", err)
	}
	if !encrypted {
		t.Fatalf("created project %s is plaintext", file.Path)
	}

	proj, err := app.OpenProject(file.Path)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if proj.Name != "Secret Plan" || proj.Owner != "alice" {
		t.Fatalf("project = %#v, want Secret Plan owned by alice", proj)
	}
}

// sanitizeFilename bounds its output in bytes, so a multibyte rune that
// straddles the bound must be dropped whole: cutting inside it leaves
// invalid UTF-8, which APFS refuses outright ("illegal byte sequence").
func TestSanitizeFilenameTruncatesAtRuneBoundary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		in   string
	}{
		{"CJK straddling the bound", strings.Repeat("工程", 14)}, // 84 bytes; byte 80 is mid-rune
		{"emoji straddling the bound", strings.Repeat("a", 78) + "📐📐"},
		{"accented Latin", strings.Repeat("é", 45)},
		{"ASCII over the bound", strings.Repeat("x", 100)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeFilename(tc.in)
			if !utf8.ValidString(got) {
				t.Fatalf("sanitizeFilename(%q) = %q, not valid UTF-8", tc.in, got)
			}
			if len(got) > 80 || len(got) < 77 {
				t.Fatalf("sanitizeFilename(%q) is %d bytes, want the longest rune-aligned prefix within 80", tc.in, len(got))
			}
			if !strings.HasPrefix(tc.in, got) {
				t.Fatalf("sanitizeFilename(%q) = %q, want a prefix of the input", tc.in, got)
			}
		})
	}
}

// A long non-ASCII project name must create a project. Before the
// rune-boundary fix this failed on macOS with "illegal byte sequence";
// Linux ext4 accepts invalid UTF-8 names, so on Linux this passes either
// way and TestSanitizeFilenameTruncatesAtRuneBoundary carries the check.
func TestCreateProjectAcceptsLongMultibyteName(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	name := strings.Repeat("工程", 14)
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject(name, "", "", "")
	if err != nil {
		t.Fatalf("CreateProject(%d-byte multibyte name): %v", len(name), err)
	}
	if !utf8.ValidString(filepath.Base(filepath.Dir(file.Path))) {
		t.Fatalf("project folder %q is not valid UTF-8", file.Path)
	}
	proj, err := app.OpenProject(file.Path)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	if proj.Name != name {
		t.Fatalf("project name = %q, want the full untruncated %q", proj.Name, name)
	}
}

func TestCreateProjectFromLaunchpadEncryptsProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	res, err := app.CreateProjectFromLaunchpad(
		"Launchpad Secret",
		"seeded and encrypted",
		"software",
		"saas",
		"agile",
		"US",
		"America/New_York",
		nil,
	)
	if err != nil {
		t.Fatalf("CreateProjectFromLaunchpad: %v", err)
	}
	if res.Project.Name != "Launchpad Secret" || len(res.Seeds) != 0 {
		t.Fatalf("project=%#v receipts=%#v", res.Project, res.Seeds)
	}
	encrypted, err := db.IsEncryptedFile(res.Path)
	if err != nil {
		t.Fatalf("IsEncryptedFile: %v", err)
	}
	if !encrypted {
		t.Fatalf("launchpad project %s is plaintext", res.Path)
	}
}

// TestCreateProjectFromLaunchpadActivatesProject verifies that the project is
// immediately usable after CreateProjectFromLaunchpad without a separate
// OpenProject call. Previously the backend closed the DB and returned without
// setting a.db, so every chart/document operation failed until the user
// manually closed and reopened the project.
func TestCreateProjectFromLaunchpadActivatesProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	if _, err := app.CreateProjectFromLaunchpad(
		"Immediate Access",
		"db must be active",
		"software",
		"web",
		"agile",
		"US",
		"America/New_York",
		nil,
	); err != nil {
		t.Fatalf("CreateProjectFromLaunchpad: %v", err)
	}

	// Call a method that requires requireDB() without calling OpenProject first.
	if _, err := app.ListChartSummaries(""); err != nil {
		t.Fatalf("ListChartSummaries immediately after launchpad creation (without OpenProject): %v", err)
	}
}

// TestCreateProjectFromLaunchpadEnablesAgilePackWhenSeeded guards against a
// regression to the bug fixed 2026-08-17: the launchpad wizard's "Starter
// Artifacts" step defaults kanban/backlog/sprint1 to checked for Scrum-ish
// methodologies, promising an active Software-Dev Pack, but the seeder only
// ever wrote the board/backlog/sprint rows — it never flipped the separate
// agile.PackEnabled setting the Dashboard actually gates the pack's
// visibility on. The user got a project with real seeded data sitting
// behind a pack shown as "(disabled)", discoverable only via a manual
// "Enable Agile Pack" button at the bottom of a long scrolling dashboard.
func TestCreateProjectFromLaunchpadEnablesAgilePackWhenSeeded(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	res, err := app.CreateProjectFromLaunchpad(
		"Seeded Agile Project",
		"kanban/backlog/sprint1 requested",
		"software",
		"web",
		"scrum",
		"US",
		"America/New_York",
		[]string{"kanban", "backlog", "sprint1", "charter"},
	)
	if err != nil {
		t.Fatalf("CreateProjectFromLaunchpad: %v", err)
	}
	seeded := make(map[string]bool, len(res.Seeds))
	for _, r := range res.Seeds {
		seeded[r.Seed] = true
	}
	for _, want := range []string{"kanban", "backlog", "sprint1", "charter_word"} {
		if !seeded[want] {
			t.Fatalf("receipts = %#v, missing a receipt for seed %q", res.Seeds, want)
		}
	}

	enabled, err := app.AgileEnabled()
	if err != nil {
		t.Fatalf("AgileEnabled: %v", err)
	}
	if !enabled {
		t.Fatalf("AgileEnabled = false, want true after seeding kanban/backlog/sprint1")
	}
}

// TestCreateProjectFromLaunchpadLeavesAgilePackDisabledWithoutAgileSeeds is
// the negative-case sibling of the test above: a project created without
// requesting any agile starter artifact must NOT have the pack silently
// switched on behind the user's back.
func TestCreateProjectFromLaunchpadLeavesAgilePackDisabledWithoutAgileSeeds(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	if _, err := app.CreateProjectFromLaunchpad(
		"Non-Agile Project",
		"no agile seeds requested",
		"software",
		"web",
		"waterfall",
		"US",
		"America/New_York",
		[]string{"charter", "wbs"},
	); err != nil {
		t.Fatalf("CreateProjectFromLaunchpad: %v", err)
	}

	enabled, err := app.AgileEnabled()
	if err != nil {
		t.Fatalf("AgileEnabled: %v", err)
	}
	if enabled {
		t.Fatalf("AgileEnabled = true, want false — no agile seeds were requested")
	}
}

func TestApplyLaunchpadSeedsLeavesAgilePackDisabledAfterPartialFailure(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name           string
		seeds          []string
		blockedTable   string
		wantErrorSeed  string
		wantReceipts   []string
		wantBoardCount int
		wantBacklog    int
	}{
		{
			name:          "before agile seed",
			seeds:         []string{"wbs", "kanban", "backlog"},
			blockedTable:  "charts",
			wantErrorSeed: "wbs",
			wantBacklog:   0,
		},
		{
			name:          "in agile seed",
			seeds:         []string{"kanban", "backlog"},
			blockedTable:  "agile_boards",
			wantErrorSeed: "kanban",
			wantBacklog:   0,
		},
		{
			name:           "after agile seed",
			seeds:          []string{"kanban", "wbs", "backlog"},
			blockedTable:   "charts",
			wantErrorSeed:  "wbs",
			wantReceipts:   []string{"kanban"},
			wantBoardCount: 1,
			wantBacklog:    0,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d, err := db.InitDB(filepath.Join(t.TempDir(), "launchpad-seed-failure.gopmgr"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = d.Close() })
			project, err := d.UpsertProject(db.Project{Name: "Partial seed failure"})
			if err != nil {
				t.Fatal(err)
			}
			blockLaunchpadSeedInsert(t, d, tc.blockedTable)

			receipts, err := applyLaunchpadSeeds(d, project.ID, tc.seeds)
			if err == nil || !strings.Contains(err.Error(), "seed "+tc.wantErrorSeed+":") {
				t.Fatalf("applyLaunchpadSeeds error = %v, want failure for seed %q", err, tc.wantErrorSeed)
			}
			var gotReceipts []string
			for _, receipt := range receipts {
				gotReceipts = append(gotReceipts, receipt.Seed)
			}
			if !reflect.DeepEqual(gotReceipts, tc.wantReceipts) {
				t.Fatalf("receipts = %q, want %q", gotReceipts, tc.wantReceipts)
			}
			settings, err := d.GetSettings()
			if err != nil {
				t.Fatal(err)
			}
			if settings.AgileEnabled {
				t.Fatal("AgileEnabled = true after partial seed failure, want false")
			}
			var boardCount, backlogCount int
			if err = d.Conn.QueryRow(`SELECT COUNT(*) FROM agile_boards WHERE project_id=?`, project.ID).Scan(&boardCount); err != nil {
				t.Fatal(err)
			}
			if err = d.Conn.QueryRow(`SELECT COUNT(*) FROM agile_work_items WHERE project_id=?`, project.ID).Scan(&backlogCount); err != nil {
				t.Fatal(err)
			}
			if boardCount != tc.wantBoardCount || backlogCount != tc.wantBacklog {
				t.Fatalf("persisted boards=%d backlog=%d, want %d %d", boardCount, backlogCount, tc.wantBoardCount, tc.wantBacklog)
			}
		})
	}
}

func blockLaunchpadSeedInsert(t *testing.T, d *db.Database, table string) {
	t.Helper()
	var statement string
	switch table {
	case "charts":
		statement = `CREATE TRIGGER block_launchpad_seed BEFORE INSERT ON charts BEGIN SELECT RAISE(ABORT, 'forced chart seed failure'); END`
	case "agile_boards":
		statement = `CREATE TRIGGER block_launchpad_seed BEFORE INSERT ON agile_boards BEGIN SELECT RAISE(ABORT, 'forced board seed failure'); END`
	default:
		t.Fatalf("unsupported blocked table %q", table)
	}
	if _, err := d.Conn.Exec(statement); err != nil {
		t.Fatal(err)
	}
}

func TestCreateProjectFromLaunchpadPreservesCalendarPolicyAndTimeZone(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	res, err := app.CreateProjectFromLaunchpad(
		"Tokyo Delivery",
		"schedule in local business time",
		"software",
		"web",
		"scrum",
		"JP",
		"Asia/Tokyo",
		nil,
	)
	if err != nil {
		t.Fatalf("CreateProjectFromLaunchpad: %v", err)
	}
	if res.Project.CountryCode != "JP" || res.Project.TimeZone != "Asia/Tokyo" {
		t.Fatalf(
			"calendar policy = %s/%s, want JP/Asia/Tokyo",
			res.Project.CountryCode,
			res.Project.TimeZone,
		)
	}
}

func TestCreateProjectFromLaunchpadRejectsMismatchedTimeZone(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}

	acceptNoRecoveryCodes(t, app)
	_, err := app.CreateProjectFromLaunchpad(
		"Invalid Calendar",
		"",
		"software",
		"web",
		"scrum",
		"US",
		"Asia/Tokyo",
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "time zone") {
		t.Fatalf("CreateProjectFromLaunchpad error = %v, want invalid time zone error", err)
	}
}

func TestOpenProjectRejectsDifferentUsersDEK(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount alice: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Alice Only", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	// Alice is the first account and so the administrator; she creates Bob.
	if _, err := app.CreateAccount("bob", "Bob", "bob-password", false); err != nil {
		t.Fatalf("CreateAccount bob: %v", err)
	}
	markPasswordSet(t, app, "bob")
	if err := app.Logout(); err != nil {
		t.Fatalf("Logout alice: %v", err)
	}
	if _, err := app.Login("bob", "bob-password"); err != nil {
		t.Fatalf("Login bob: %v", err)
	}

	if _, err := app.OpenProject(file.Path); err == nil {
		t.Fatal("OpenProject accepted a project encrypted with another user's DEK")
	}
}

func TestOpenProjectPlaintextRequiresMigration(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	acc, err := app.CreateAccount("alice", "Alice", "alice-password", false)
	if err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	// A legacy plaintext project lives in the user's own projects dir (flat
	// layout). OpenProject confines to that dir, so the file must be there for
	// the migration-required path to be exercised rather than rejected.
	projectsDir := filepath.Join(acc.DataDir, "projects")
	if err := os.MkdirAll(projectsDir, 0o700); err != nil {
		t.Fatalf("mkdir projects: %v", err)
	}
	path := filepath.Join(projectsDir, "legacy.pmforge")
	legacy, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("InitDB legacy: %v", err)
	}
	if _, err := legacy.UpsertProject(db.Project{Name: "Legacy Plaintext"}); err != nil {
		t.Fatalf("UpsertProject legacy: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}

	_, err = app.OpenProject(path)
	if !errors.Is(err, ErrProjectRequiresEncryptionMigration) {
		t.Fatalf("OpenProject plaintext err = %v, want ErrProjectRequiresEncryptionMigration", err)
	}
	// The project list knows this case by its text (open-project.svelte.ts),
	// and offers to encrypt the file. Without that it cannot be opened at all.
	if !strings.Contains(err.Error(), "project requires encryption migration") {
		t.Fatalf("OpenProject plaintext err = %q, without the text the project list looks for", err)
	}

	// The offer: encrypt the file that is not open, then open it.
	acceptNoRecoveryCodes(t, app)
	if _, err := app.EncryptProjectAtRest(path); err != nil {
		t.Fatalf("EncryptProjectAtRest of a project that is not open: %v", err)
	}
	opened, err := app.OpenProject(path)
	if err != nil || opened.Name != "Legacy Plaintext" {
		t.Fatalf("OpenProject after encrypting = %+v, %v", opened, err)
	}
}

func TestOpenProjectComplianceModeRejectsTamperedAuditChain(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Compliance Project", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	project, err := app.OpenProject(file.Path)
	if err != nil {
		t.Fatalf("OpenProject initial: %v", err)
	}
	settings, err := app.GetSettings()
	if err != nil {
		t.Fatalf("GetSettings: %v", err)
	}
	settings.ComplianceMode = true
	if err := overwriteSettings(app, settings); err != nil {
		t.Fatalf("SaveSettings compliance mode: %v", err)
	}
	if _, err := app.db.Conn.Exec(
		`UPDATE audit_events SET after_canonical_json = ? WHERE project_id = ? AND sequence_number = 1`,
		`{"name":"tampered"}`,
		project.ID,
	); err != nil {
		t.Fatalf("tamper audit chain: %v", err)
	}
	if err := app.CloseProject(); err != nil {
		t.Fatalf("CloseProject: %v", err)
	}

	if _, err := app.OpenProject(file.Path); err == nil || !strings.Contains(err.Error(), "audit verification failed") {
		t.Fatalf("OpenProject tampered err = %v, want audit verification failure", err)
	}
}

// A blank project keeps the calendar and time zone it is given, gets the same
// ones as a Launchpad project when it is given none, and is not created with a
// pair that contradicts itself.
func TestCreateProjectUsesTheLaunchpadCalendarRules(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)

	for _, tc := range []struct{ country, zone, wantCountry, wantZone string }{
		{"", "", "US", "America/New_York"},
		{"JP", "", "JP", "Asia/Tokyo"},
		{"US", "America/Chicago", "US", "America/Chicago"},
		{" gb ", " Europe/London ", "GB", "Europe/London"},
	} {
		blank, err := app.CreateProject("Blank Plan", "", tc.country, tc.zone)
		if err != nil {
			t.Fatalf("CreateProject(%q, %q): %v", tc.country, tc.zone, err)
		}
		meta, err := app.OpenProject(blank.Path)
		if err != nil {
			t.Fatalf("OpenProject: %v", err)
		}
		if meta.CountryCode != tc.wantCountry || meta.TimeZone != tc.wantZone {
			t.Errorf("blank project for %q/%q has %q/%q, want %q/%q",
				tc.country, tc.zone, meta.CountryCode, meta.TimeZone, tc.wantCountry, tc.wantZone)
		}
		wizard, err := app.CreateProjectFromLaunchpad("Wizard Plan", "", "custom", "", "", tc.country, tc.zone, nil)
		if err != nil {
			t.Fatalf("CreateProjectFromLaunchpad(%q, %q): %v", tc.country, tc.zone, err)
		}
		if wizard.Project.CountryCode != tc.wantCountry || wizard.Project.TimeZone != tc.wantZone {
			t.Errorf("Launchpad project for %q/%q has %q/%q, want %q/%q",
				tc.country, tc.zone, wizard.Project.CountryCode, wizard.Project.TimeZone, tc.wantCountry, tc.wantZone)
		}
	}

	before, err := app.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if _, err := app.CreateProject("Mismatch", "", "US", "Asia/Tokyo"); err == nil || !strings.Contains(err.Error(), "not supported by the US") {
		t.Fatalf("CreateProject with a US calendar and a Tokyo time zone: %v, want a refusal", err)
	}
	after, err := app.ListProjects()
	if err != nil {
		t.Fatalf("ListProjects: %v", err)
	}
	if len(after) != len(before) {
		t.Fatalf("a refused project left a file: %d projects, had %d", len(after), len(before))
	}
}

func TestProjectsOverviewLeavesACurrentWALProjectUnchanged(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("ada", "Ada", "ada-strong-password", false); err != nil {
		t.Fatal(err)
	}
	acceptNoRecoveryCodes(t, app)
	project, err := app.CreateProject("Current", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	before := stampAppDBFile(t, project.Path)
	overview, err := app.ProjectsOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(overview) != 1 || !overview[0].Readable || overview[0].Name != "Current" {
		t.Fatalf("overview = %+v", overview)
	}
	after := stampAppDBFile(t, project.Path)
	if !bytes.Equal(before.Data, after.Data) || before.Perm != after.Perm {
		t.Fatalf("current project changed: perm %v/%v bytes equal %v",
			before.Perm, after.Perm, bytes.Equal(before.Data, after.Data))
	}
	if before.Wal && !after.Wal {
		t.Fatal("the read removed an existing wal sidecar")
	}
	// A database already in WAL mode can gain a header-only sidecar when
	// the previous one was checkpointed away. A sidecar with frames would
	// mean the read wrote database pages.
	if info, err := os.Stat(project.Path + "-wal"); err == nil && info.Size() > 32 {
		t.Fatalf("read wrote a wal sidecar of %d bytes", info.Size())
	}
	s := app.currentSession()
	dek, err := app.sessionDEK(s)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(dek)
	ro, err := db.OpenEncryptedReadOnly(project.Path, dek)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	var mode string
	if err := ro.Conn.QueryRow(`PRAGMA journal_mode`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "wal" {
		t.Fatalf("journal_mode = %s, want wal", mode)
	}
}

func TestReadPathsDoNotUpgradeAProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("ada", "Ada", "ada-strong-password", false); err != nil {
		t.Fatal(err)
	}
	acceptNoRecoveryCodes(t, app)
	project, err := app.CreateProject("Legacy Name", "", "", "")
	if err != nil {
		t.Fatal(err)
	}
	s := app.currentSession()
	dek, err := app.sessionDEK(s)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(dek)
	d, err := db.InitEncryptedDB(project.Path, dek)
	if err != nil {
		t.Fatal(err)
	}
	omitAppSQLiteColumn(t, d, "project", "currency_code")
	if _, err := d.Conn.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec(`DROP TABLE audit_events`); err != nil {
		t.Fatal(err)
	}
	freezeAppDeleteJournal(t, d)
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}
	removeAppSQLiteSidecars(t, project.Path)
	before := stampAppDBFile(t, project.Path)

	overview, err := app.ProjectsOverview()
	if err != nil {
		t.Fatal(err)
	}
	if len(overview) != 1 || !overview[0].Readable || overview[0].Name != "Legacy Name" {
		t.Fatalf("overview = %+v", overview)
	}
	req, err := app.projectDeletionRequest(s, project.Path, filepath.Join(s.user.DataDir, "projects"))
	if err != nil {
		t.Fatal(err)
	}
	if req.ProjectName != "Legacy Name" || !req.AuditValid || req.AuditEvents != 0 {
		t.Fatalf("deletion request = %+v", req)
	}
	// Portfolio analytics reads every project too (ported from the retired
	// Slice B branch, whose version measured the DuckDB engine).
	summary, err := app.RunPortfolioAnalytics()
	if err != nil {
		t.Fatal(err)
	}
	if summary.ProjectCount != 1 || summary.CurrencyCode != "USD" {
		t.Fatalf("portfolio summary = %+v", summary)
	}
	after := stampAppDBFile(t, project.Path)
	if !reflect.DeepEqual(before, after) {
		t.Fatalf("read paths changed the file: perm %v/%v wal %v/%v shm %v/%v bytes %d/%d",
			before.Perm, after.Perm, before.Wal, after.Wal, before.Shm, after.Shm, len(before.Data), len(after.Data))
	}
	ro, err := db.OpenEncryptedReadOnly(project.Path, dek)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ro.Close() }()
	var currency, audit int
	if err := ro.Conn.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('project') WHERE name = 'currency_code'`).Scan(&currency); err != nil {
		t.Fatal(err)
	}
	if currency != 0 {
		t.Fatal("currency_code was added")
	}
	if err := ro.Conn.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type = 'table' AND name = 'audit_events'`).Scan(&audit); err != nil {
		t.Fatal(err)
	}
	if audit != 0 {
		t.Fatal("audit_events was created")
	}
}

type appDBStamp struct {
	Data []byte
	Perm os.FileMode
	Wal  bool
	Shm  bool
}

func stampAppDBFile(t *testing.T, path string) appDBStamp {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	_, walErr := os.Lstat(path + "-wal")
	_, shmErr := os.Lstat(path + "-shm")
	return appDBStamp{Data: data, Perm: info.Mode().Perm(), Wal: walErr == nil, Shm: shmErr == nil}
}

func freezeAppDeleteJournal(t *testing.T, d *db.Database) {
	t.Helper()
	if _, err := d.Conn.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	var mode string
	if err := d.Conn.QueryRow(`PRAGMA journal_mode = DELETE`).Scan(&mode); err != nil {
		t.Fatal(err)
	}
	if mode != "delete" {
		t.Fatalf("journal_mode = %s", mode)
	}
}

func removeAppSQLiteSidecars(t *testing.T, path string) {
	t.Helper()
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	}
}

func omitAppSQLiteColumn(t *testing.T, d *db.Database, table, drop string) {
	t.Helper()
	if _, err := d.Conn.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = d.Conn.Exec(`PRAGMA foreign_keys = ON`) }()
	var info string
	switch table {
	case "project":
		info = `PRAGMA table_info(project)`
	case "stakeholders":
		info = `PRAGMA table_info(stakeholders)`
	case "charts":
		info = `PRAGMA table_info(charts)`
	case "documents":
		info = `PRAGMA table_info(documents)`
	case "cost_entries":
		info = `PRAGMA table_info(cost_entries)`
	default:
		t.Fatalf("unsupported table %s", table)
	}
	var names []string
	func() {
		rows, err := d.Conn.Query(info)
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := rows.Close(); err != nil {
				t.Fatal(err)
			}
		}()
		for rows.Next() {
			var cid, notnull, pk int
			var name, ctype string
			var dflt interface{}
			if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
				t.Fatal(err)
			}
			if name == drop {
				continue
			}
			names = append(names, appSQLIdent(t, name))
		}
		if err := rows.Err(); err != nil {
			t.Fatal(err)
		}
	}()
	if len(names) == 0 {
		t.Fatal("no columns left")
	}
	keep := appSQLIdent(t, table+"_keep")
	quotedTable := appSQLIdent(t, table)
	list := names[0]
	for _, name := range names[1:] {
		list += ", " + name
	}
	if _, err := d.Conn.Exec(`CREATE TABLE ` + keep + ` AS SELECT ` + list + ` FROM ` + quotedTable); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec(`DROP TABLE ` + quotedTable); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Conn.Exec(`ALTER TABLE ` + keep + ` RENAME TO ` + quotedTable); err != nil {
		t.Fatal(err)
	}
}

func appSQLIdent(t *testing.T, name string) string {
	t.Helper()
	if name == "" {
		t.Fatal("empty identifier")
	}
	for _, r := range name {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '_'
		if !ok {
			t.Fatalf("refusing identifier %q", name)
		}
	}
	return `"` + name + `"`
}

// OpenProject closed the open project before opening the new one, so a
// file that failed to open left no project open behind a screen that
// still showed the old one, and its next save failed. Whether the file
// fails to open or opens without a project, the open project stays open;
// and reopening it works.
func TestOpenProjectFailureLeavesTheOpenProjectOpen(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Still Open", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	open, err := app.OpenProject(file.Path)
	if err != nil {
		t.Fatalf("OpenProject: %v", err)
	}
	projects := filepath.Join(app.requireUser().DataDir, "projects")
	garbage := filepath.Join(projects, "garbage.gopmgr")
	if err := os.WriteFile(garbage, []byte("not a database"), 0o600); err != nil {
		t.Fatal(err)
	}
	noProject := filepath.Join(projects, "no-project.gopmgr")
	d, err := db.InitEncryptedDB(noProject, sessionDEK(app))
	if err != nil {
		t.Fatalf("InitEncryptedDB: %v", err)
	}
	if err := d.Close(); err != nil {
		t.Fatal(err)
	}

	stillOpen := func(after string) {
		t.Helper()
		meta, err := app.GetProjectMeta()
		if err != nil || meta.ID != open.ID {
			t.Fatalf("after %s: open project = %+v, %v; want %q", after, meta, err, open.Name)
		}
		app.mu.RLock()
		path, sigma, adm := app.dbPath, app.sigmaSvc, app.adminSvc
		app.mu.RUnlock()
		if path != file.Path || sigma == nil || adm == nil {
			t.Fatalf("after %s: dbPath %q, services %v/%v; want the open project's", after, path, sigma != nil, adm != nil)
		}
	}
	for name, path := range map[string]string{"a file that is not a database": garbage, "a database with no project": noProject} {
		if _, err := app.OpenProject(path); err == nil {
			t.Fatalf("OpenProject(%s) succeeded, want an error", name)
		}
		stillOpen("opening " + name)
	}
	if again, err := app.OpenProject(file.Path); err != nil || again.ID != open.ID {
		t.Fatalf("reopening the open project = %+v, %v", again, err)
	}
	stillOpen("reopening it")
}
