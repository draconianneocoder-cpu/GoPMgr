// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopmgr/internal/sigma/domain"
)

// TestSigmaAppMethods_RejectSigmaProjectFromAnotherProjectRowInSameFile is
// the App-layer regression test for the residual risk left by the Sigma
// DMAIC FK-bug fix: every Sigma App method keyed by a bare Sigma project id
// resolved it against whatever GoPMgr project happened to be open, with no
// check that it actually belongs to that project.
//
// An earlier version of this test used two SEPARATE .gopmgr files (open A,
// create a Sigma project, close A, open B, create another) and asserted
// SigmaGetProject(A's sigma id) failed while B was open. That version
// passed, but proved nothing about the fix: CreateProject/OpenProject
// always create/open an independent SQLite database file per project
// (app_projects.go's CreateProject calls db.InitEncryptedDB on a freshly
// generated path every time), so A's Sigma project id never exists as a
// row in B's database at all -- the lookup fails on ordinary not-found,
// exactly the same way it would have failed before this fix existed. This
// was caught while building this test's replacement, not by inspection of
// the original.
//
// The real risk requires TWO project rows inside the SAME open database --
// the exact scenario the Risk #2 ledger entry's reverted trigger attempt
// confirmed is possible (UpsertProject has no schema-level single-row
// enforcement) and is already exercised by this package's own
// project_id-scoping tests elsewhere (agile/documents/audit_events/
// scenarios). This fixture reproduces that directly: open one project
// normally so GetProject()'s `SELECT ... FROM project LIMIT 1` resolves to
// it deterministically (the only row at that point), then insert a second
// project row via raw SQL into the SAME open database, and attach a Sigma
// project to THAT second row via the DB layer directly -- bypassing the
// App layer's SigmaCreateProject, which would itself resolve the now
// two-row-ambiguous "open project" via the same GetProject() call and
// misattribute the new Sigma project to the first row.
func TestSigmaAppMethods_RejectSigmaProjectFromAnotherProjectRowInSameFile(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Open Project")

	app.mu.RLock()
	conn := app.db.Conn
	dbConn := app.db
	app.mu.RUnlock()

	openProject, err := dbConn.GetProject()
	if err != nil {
		t.Fatalf("GetProject (precondition): %v", err)
	}

	var rowCount int
	if err := conn.QueryRow(`SELECT COUNT(*) FROM project`).Scan(&rowCount); err != nil {
		t.Fatalf("count project rows: %v", err)
	}
	if rowCount != 1 {
		t.Fatalf("fixture precondition failed: %d project rows before seeding the second, want 1 -- the rest of this test's premise (which row GetProject() resolves to) depends on this", rowCount)
	}

	if _, err := conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "prj-other-row", "Other Row"); err != nil {
		t.Fatalf("seed second project row: %v", err)
	}

	foreign, err := dbConn.SigmaCreateProject(domain.Project{GopmgrProjectID: "prj-other-row", Title: "Foreign Sigma Project"})
	if err != nil {
		t.Fatalf("SigmaCreateProject (foreign, DB layer): %v", err)
	}

	own, err := app.SigmaCreateProject("Own Sigma Project", "", "green_belt")
	if err != nil {
		t.Fatalf("SigmaCreateProject (own, App layer): %v", err)
	}
	if own.GopmgrProjectID != openProject.ID {
		t.Fatalf("fixture precondition failed: own Sigma project's GopmgrProjectID = %q, want %q -- GetProject() must still resolve to the originally-opened row after the second row was inserted for this test's premise to hold", own.GopmgrProjectID, openProject.ID)
	}

	cases := []struct {
		name string
		call func(id string) error
	}{
		{"SigmaGetProject", func(id string) error { _, err := app.SigmaGetProject(id); return err }},
		{"SigmaSaveCharter", func(id string) error {
			_, err := app.SigmaSaveCharter(domain.Charter{ProjectID: id}, domain.Charter{})
			return err
		}},
		{"SigmaGetCharter", func(id string) error { _, err := app.SigmaGetCharter(id); return err }},
		{"SigmaAdvancePhase", func(id string) error { return app.SigmaAdvancePhase(id, "measure", "analyze") }},
		{"SigmaCheckReadiness", func(id string) error { _, err := app.SigmaCheckReadiness(id, "define"); return err }},
		{"SigmaSaveFishbone", func(id string) error {
			_, err := app.SigmaSaveFishbone(id, domain.FishboneData{}, domain.FishboneData{})
			return err
		}},
		{"SigmaGetFishbone", func(id string) error { _, err := app.SigmaGetFishbone(id); return err }},
		{"SigmaSaveSolutions", func(id string) error { _, err := app.SigmaSaveSolutions(id, nil, nil); return err }},
		{"SigmaGetSolutions", func(id string) error { _, err := app.SigmaGetSolutions(id); return err }},
		{"SigmaSaveControlPlan", func(id string) error { _, err := app.SigmaSaveControlPlan(id, nil, nil); return err }},
		{"SigmaGetControlPlan", func(id string) error { _, err := app.SigmaGetControlPlan(id); return err }},
		{"SigmaSaveSIPOC", func(id string) error {
			_, err := app.SigmaSaveSIPOC(id, domain.SIPOCData{}, domain.SIPOCData{})
			return err
		}},
		{"SigmaGetSIPOC", func(id string) error { _, err := app.SigmaGetSIPOC(id); return err }},
		{"SigmaSaveVoC", func(id string) error { _, err := app.SigmaSaveVoC(id, domain.VoCData{}, domain.VoCData{}); return err }},
		{"SigmaGetVoC", func(id string) error { _, err := app.SigmaGetVoC(id); return err }},
		{"SigmaGetToolStatus", func(id string) error { _, err := app.SigmaGetToolStatus(id, "define"); return err }},
		{"SigmaExportProjectReport", func(id string) error { _, err := app.SigmaExportProjectReport(id); return err }},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := tc.call(foreign.ID); err == nil {
				t.Fatalf("%s(foreign sigma id): want an error, got nil", tc.name)
			}
		})
	}

	// Positive case: the guard must not block legitimate same-file
	// access. Only SigmaGetProject is asserted end-to-end here (its
	// return value is simple to check); the other 15 methods' happy
	// paths are already covered by this file's/sigma_crud_test.go's
	// existing tests, which call them against a freshly created Sigma
	// project in an ordinary single-project-row file and already pass --
	// proving the guard doesn't block them under normal conditions.
	if got, err := app.SigmaGetProject(own.ID); err != nil {
		t.Fatalf("SigmaGetProject(own sigma id): want success, got %v", err)
	} else if got.Title != "Own Sigma Project" {
		t.Fatalf("SigmaGetProject(own): got %+v, want Title=\"Own Sigma Project\"", got)
	}
}

// TestSigmaListProjects_AppLayerScopesToOpenProject is the App-layer
// regression test for the other half of the same fix
// (TestSigmaAppMethods_RejectSigmaProjectFromAnotherProjectRowInSameFile
// covers every method keyed by a bare Sigma project id; SigmaListProjects
// takes no id at all, so it falls outside that test's table and had no
// App-layer coverage of its own). internal/db's
// TestSigmaListProjects_ScopesToGivenGopmgrProject already proves the DB
// layer filters correctly given a project id; what that leaves unverified
// is that App.SigmaListProjects actually resolves the open project and
// threads its id through rather than, say, reverting to the old
// zero-argument call (which would compile against a stale service-layer
// signature but silently return every row in the file again). Reuses the
// same two-project-row-in-one-open-database fixture as the sibling test
// above, for the same reason documented there.
func TestSigmaListProjects_AppLayerScopesToOpenProject(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Open Project")

	app.mu.RLock()
	conn := app.db.Conn
	dbConn := app.db
	app.mu.RUnlock()

	openProject, err := dbConn.GetProject()
	if err != nil {
		t.Fatalf("GetProject (precondition): %v", err)
	}

	if _, err := conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "prj-other-row", "Other Row"); err != nil {
		t.Fatalf("seed second project row: %v", err)
	}

	if _, err := dbConn.SigmaCreateProject(domain.Project{GopmgrProjectID: "prj-other-row", Title: "Foreign Sigma Project"}); err != nil {
		t.Fatalf("SigmaCreateProject (foreign, DB layer): %v", err)
	}

	own, err := app.SigmaCreateProject("Own Sigma Project", "", "green_belt")
	if err != nil {
		t.Fatalf("SigmaCreateProject (own, App layer): %v", err)
	}
	if own.GopmgrProjectID != openProject.ID {
		t.Fatalf("fixture precondition failed: own Sigma project's GopmgrProjectID = %q, want %q", own.GopmgrProjectID, openProject.ID)
	}

	got, err := app.SigmaListProjects()
	if err != nil {
		t.Fatalf("SigmaListProjects: %v", err)
	}
	if len(got) != 1 || got[0].Title != "Own Sigma Project" {
		t.Fatalf("SigmaListProjects() = %+v, want exactly [Own Sigma Project] -- the foreign row's Sigma project must not appear", got)
	}
}

// The report's file name holds the title as other exports do: in its own
// script, and cut short when it is long. A Japanese title used to become
// underscores, and one of 250 characters made a name the disk refused.
func TestSigmaExportProjectReportNamesTheFileAfterALongTitle(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Line 3")
	sigma, err := app.SigmaCreateProject("不良率の低減/"+strings.Repeat("x", 250), "", "green_belt")
	if err != nil {
		t.Fatalf("SigmaCreateProject: %v", err)
	}
	path, err := app.SigmaExportProjectReport(sigma.ID)
	if err != nil {
		t.Fatalf("SigmaExportProjectReport: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the report is not where the export says: %v", err)
	}
	if name := filepath.Base(path); !strings.HasPrefix(name, "sigma_report_不良率の低減_xxx") || !strings.HasSuffix(name, ".pdf") {
		t.Errorf("file name = %q, want sigma_report_<title>_<time>.pdf", name)
	}
}

// The Six Sigma report takes the open project's reporting currency: a euro
// project exports, and a stored code the report would refuse fails the
// export, so a fixed currency passed in its place fails this test.
// internal/export's tests check how the currency prints.
func TestSigmaExportProjectReportUsesTheProjectCurrency(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Euro Line")
	meta, err := app.GetProjectMeta()
	if err != nil {
		t.Fatal(err)
	}
	meta.CurrencyCode = "EUR"
	if _, err := app.UpdateProjectMeta(meta); err != nil {
		t.Fatalf("switch the empty project to EUR: %v", err)
	}
	sigma, err := app.SigmaCreateProject("Line 3 scrap", "", "green_belt")
	if err != nil {
		t.Fatalf("SigmaCreateProject: %v", err)
	}
	if _, err := app.SigmaSaveSolutions(sigma.ID, []domain.Solution{{Title: "New fixture", Impact: 8, Effort: 3, Risk: 2, Cost: 1284500, Status: "pilot"}}, nil); err != nil {
		t.Fatalf("SigmaSaveSolutions: %v", err)
	}

	path, err := app.SigmaExportProjectReport(sigma.ID)
	if err != nil {
		t.Fatalf("SigmaExportProjectReport in EUR: %v", err)
	}
	pdf, err := os.ReadFile(path)
	if err != nil || !bytes.HasPrefix(pdf, []byte("%PDF-")) {
		t.Fatalf("exported report at %s is not a PDF: %v", path, err)
	}
	// The next export may reuse this name within the same second.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}

	d := app.requireDB()
	if _, err := d.Conn.Exec(`UPDATE project SET currency_code='eur' WHERE id=?`, sigma.GopmgrProjectID); err != nil {
		t.Fatalf("store a malformed code: %v", err)
	}
	if _, err := app.SigmaExportProjectReport(sigma.ID); err == nil || !strings.Contains(err.Error(), "reporting currency") {
		t.Fatalf("export with a malformed stored currency: error = %v, want a reporting currency error", err)
	}
}

// A section that cannot be read must stop what depends on it. Read as empty,
// it would change the readiness score, and a report would leave it out.
func TestSigmaDamagedSectionIsReported(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Line 3")
	app.mu.RLock()
	conn := app.db.Conn
	app.mu.RUnlock()

	type call struct {
		name string
		run  func(id string) error
	}
	readiness := call{"SigmaCheckReadiness", func(id string) error { _, err := app.SigmaCheckReadiness(id, "define"); return err }}
	report := call{"SigmaExportProjectReport", func(id string) error { _, err := app.SigmaExportProjectReport(id); return err }}
	advance := call{"SigmaAdvancePhase", func(id string) error { return app.SigmaAdvancePhase(id, "define", "measure") }}
	tools := func(phase string) call {
		return call{"SigmaGetToolStatus", func(id string) error { _, err := app.SigmaGetToolStatus(id, phase); return err }}
	}
	for _, tc := range []struct {
		section, damage string
		save            func(id string) error
		calls           []call
	}{
		{"charter", `UPDATE sigma_charters SET scope_in = '{' WHERE project_id = ?`,
			func(id string) error {
				_, err := app.SigmaSaveCharter(domain.Charter{ProjectID: id}, domain.Charter{})
				return err
			},
			[]call{readiness, report, advance, tools("define")}},
		{"sipoc", `UPDATE sigma_sipocs SET data_json = '{' WHERE project_id = ?`,
			func(id string) error {
				_, err := app.SigmaSaveSIPOC(id, domain.SIPOCData{}, domain.SIPOCData{})
				return err
			},
			[]call{readiness, report, advance, tools("define")}},
		{"voc", `UPDATE sigma_voc SET data_json = '{' WHERE project_id = ?`,
			func(id string) error { _, err := app.SigmaSaveVoC(id, domain.VoCData{}, domain.VoCData{}); return err },
			[]call{readiness, report, advance}},
		{"fishbone", `UPDATE sigma_fishbones SET data_json = '{' WHERE project_id = ?`,
			func(id string) error {
				base, err := app.SigmaGetFishbone(id)
				if err == nil {
					_, err = app.SigmaSaveFishbone(id, domain.FishboneData{}, base)
				}
				return err
			},
			[]call{readiness, report, tools("analyze")}},
		{"solutions", `UPDATE sigma_solutions SET data_json = '{' WHERE project_id = ?`,
			func(id string) error { _, err := app.SigmaSaveSolutions(id, nil, nil); return err },
			[]call{readiness, report, tools("improve")}},
		{"control plan", `UPDATE sigma_control_plans SET data_json = '{' WHERE project_id = ?`,
			func(id string) error { _, err := app.SigmaSaveControlPlan(id, nil, nil); return err },
			[]call{readiness, report, tools("control")}},
	} {
		project, err := app.SigmaCreateProject("Damaged "+tc.section, "", "green_belt")
		if err != nil {
			t.Fatalf("SigmaCreateProject: %v", err)
		}
		if err := tc.save(project.ID); err != nil {
			t.Fatalf("save %s: %v", tc.section, err)
		}
		res, err := conn.Exec(tc.damage, project.ID)
		if err != nil {
			t.Fatalf("damage %s: %v", tc.section, err)
		}
		if n, err := res.RowsAffected(); err != nil || n != 1 {
			t.Fatalf("damage %s changed %d rows (%v), want 1", tc.section, n, err)
		}
		for _, c := range tc.calls {
			t.Run(tc.section+"/"+c.name, func(t *testing.T) {
				err := c.run(project.ID)
				if err == nil || !strings.Contains(err.Error(), tc.section) {
					t.Errorf("error = %v, want one that names the %s", err, tc.section)
				}
			})
		}
	}
}
