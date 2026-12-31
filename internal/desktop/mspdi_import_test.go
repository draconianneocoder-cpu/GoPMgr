// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/cli"
	"gopmgr/internal/db"
	"gopmgr/internal/export"
	"gopmgr/internal/users"
)

const sampleImportXML = `<?xml version="1.0" encoding="UTF-8"?>
<Project xmlns="http://schemas.microsoft.com/project">
  <Title>Imported Plan</Title>
  <StartDate>2026-07-06T08:00:00</StartDate>
  <Tasks>
    <Task><UID>1</UID><Name>Pack</Name><Duration>PT16H0M0S</Duration></Task>
    <Task>
      <UID>2</UID><Name>Move</Name><Duration>PT8H0M0S</Duration>
      <ConstraintType>5</ConstraintType><ConstraintDate>2026-07-10T08:00:00</ConstraintDate>
      <PredecessorLink><PredecessorUID>1</PredecessorUID><Type>3</Type><LinkLag>4800</LinkLag></PredecessorLink>
    </Task>
  </Tasks>
</Project>`

// allMSPDIFields imports every schedule field, the import dialog's default.
var allMSPDIFields = export.MSPDIImportOptions{IncludeDependencies: true, IncludeProgress: true, IncludeAssignments: true, IncludeConstraints: true}

func newMSPDIProject(t *testing.T, id string) *db.Database {
	t.Helper()
	d, err := db.InitDB(filepath.Join(t.TempDir(), id+".pmforge"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: id, Name: id}); err != nil {
		t.Fatal(err)
	}
	return d
}

func assertNoMSPDIWrites(t *testing.T, d *db.Database) {
	t.Helper()
	proj, err := d.GetProject()
	if err != nil {
		t.Fatal(err)
	}
	charts, err := storedCharts(d, proj.ID, "cpm")
	if err != nil {
		t.Fatal(err)
	}
	if proj.StartDate != "" || len(charts) != 0 {
		t.Errorf("%s changed: start date %q, %d charts", proj.ID, proj.StartDate, len(charts))
	}
}

func TestMSPDIImportCancelsWhenDestinationChangesBeforeSave(t *testing.T) {
	for _, change := range []string{"project", "session"} {
		t.Run(change, func(t *testing.T) {
			original := newMSPDIProject(t, "original")
			replacement := newMSPDIProject(t, "replacement")
			app := &App{db: original}
			path := filepath.Join(t.TempDir(), "schedule.xml")
			if err := os.WriteFile(path, []byte(sampleImportXML), 0600); err != nil {
				t.Fatal(err)
			}

			// Pause the first database read without adding an import hook.
			original.Conn.SetMaxOpenConns(1)
			conn, err := original.Conn.Conn(t.Context())
			if err != nil {
				t.Fatal(err)
			}
			initialWaits := original.Conn.Stats().WaitCount
			done := make(chan struct{})
			var importErr error
			go func() {
				defer close(done)
				_, importErr = app.importScheduleFileWithOptions(path, allMSPDIFields, app.captureMSPDIImportTarget())
			}()
			t.Cleanup(func() {
				_ = conn.Close()
				<-done
			})
			deadline := time.Now().Add(5 * time.Second)
			for original.Conn.Stats().WaitCount == initialWaits {
				select {
				case <-done:
					t.Fatalf("import finished before the database read: %v", importErr)
				default:
				}
				if time.Now().After(deadline) {
					t.Fatal("import did not reach the database read")
				}
				time.Sleep(time.Millisecond)
			}
			switched := make(chan struct{})
			go func() {
				defer close(switched)
				app.mu.Lock()
				defer app.mu.Unlock()
				if change == "project" {
					app.db = replacement
				} else {
					// Keep the same handle to isolate the session check.
					app.epoch++
				}
			}()
			t.Cleanup(func() {
				_ = conn.Close()
				<-switched
			})
			select {
			case <-switched:
			case <-time.After(5 * time.Second):
				t.Fatal("import preparation blocked the project or session change")
			}
			if err := conn.Close(); err != nil {
				t.Fatal(err)
			}
			<-done
			if importErr == nil || !strings.Contains(importErr.Error(), "try again") {
				t.Errorf("import error = %v, want retryable cancellation", importErr)
			}
			assertNoMSPDIWrites(t, original)
			assertNoMSPDIWrites(t, replacement)
		})
	}
}

func TestMSPDIPickerKeepsTheOriginalDestination(t *testing.T) {
	for _, change := range []string{"project switch", "same path reopened", "new session", "stale selection before file access"} {
		t.Run(change, func(t *testing.T) {
			original := newMSPDIProject(t, "original")
			dir := t.TempDir()
			app := &App{db: original, user: &users.Account{DataDir: dir}}
			path := filepath.Join(dir, "schedule.xml")
			if change != "stale selection before file access" {
				if err := os.WriteFile(path, []byte(sampleImportXML), 0600); err != nil {
					t.Fatal(err)
				}
			}
			replacement := original
			switch change {
			case "project switch", "stale selection before file access":
				replacement = newMSPDIProject(t, "replacement")
			case "same path reopened":
				var err error
				replacement, err = db.InitDB(original.Path)
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = replacement.Close() })
			}
			_, err := app.importMSPDIChartWithPicker(allMSPDIFields, func(directory string) (string, error) {
				if directory != dir {
					t.Errorf("picker directory = %q, want %q", directory, dir)
				}
				if !app.mu.TryLock() {
					t.Fatal("import held the project lock while awaiting file selection")
				}
				defer app.mu.Unlock()
				app.db = replacement
				if change == "new session" {
					app.epoch++
				}
				return path, nil
			})
			want := "the open project changed while importing; try again"
			if change == "new session" {
				want = errSessionChanged.Error()
			}
			if err == nil || err.Error() != want {
				t.Errorf("import error = %v, want visible retryable refusal", err)
			}
			assertNoMSPDIWrites(t, original)
			if replacement != original {
				assertNoMSPDIWrites(t, replacement)
			}
		})
	}
}

// Dashboard.svelte stays silent for exactly this text.
func TestMSPDIImportReportsACancelledPicker(t *testing.T) {
	project := newMSPDIProject(t, "original")
	app := &App{db: project, user: &users.Account{DataDir: t.TempDir()}}
	_, err := app.importMSPDIChartWithPicker(allMSPDIFields, func(string) (string, error) { return "", nil })
	if err == nil || err.Error() != "import cancelled" {
		t.Fatalf("cancelled picker = %v, want \"import cancelled\"", err)
	}
	assertNoMSPDIWrites(t, project)
}

func TestMSPDIImportRefusesChangedLevellingInputs(t *testing.T) {
	for _, tc := range []struct {
		name, start, nextStart, nextCountry string
		hasFileStart                        bool
	}{
		{"country calendar", capacityStartDate, capacityStartDate, "JP", true},
		{"existing start", capacityStartDate, "2026-01-12", "US", true},
		{"calendar while adopting date", "", "", "JP", true},
		{"start set after delays were skipped", "", capacityStartDate, "US", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			d := newMSPDIProject(t, "project-1")
			app := &App{db: d}
			project, err := d.GetProject()
			if err != nil {
				t.Fatal(err)
			}
			project.StartDate, project.CountryCode = tc.start, "US"
			if _, err := d.UpsertProject(project); err != nil {
				t.Fatal(err)
			}
			data := synthMSPDI(300)
			if !tc.hasFileStart {
				data = []byte(strings.Replace(string(data), "<StartDate>"+capacityStartDate+"T08:00:00</StartDate>", "", 1))
			}
			prepared, err := prepareMSPDIImport(d, data, capacityImportOptions, export.MSPDILimits{})
			if err != nil {
				t.Fatal(err)
			}
			project.StartDate, project.CountryCode = tc.nextStart, tc.nextCountry
			if _, err := d.UpsertProject(project); err != nil {
				t.Fatal(err)
			}
			before, err := d.ListAuditEvents(project.ID)
			if err != nil {
				t.Fatal(err)
			}

			if _, err := prepared.save(d); err == nil || !strings.Contains(err.Error(), "try again") {
				t.Errorf("stale save = %v, want retryable conflict", err)
			}
			charts, err := storedCharts(d, project.ID, "cpm")
			if err != nil || len(charts) != 0 {
				t.Errorf("stale save left %d charts, error %v", len(charts), err)
			}
			after, err := d.ListAuditEvents(project.ID)
			if err != nil || !slices.Equal(before, after) {
				t.Errorf("stale save changed audit events from %d to %d, error %v", len(before), len(after), err)
			}
			storedProject, err := d.GetProject()
			if err != nil || storedProject.StartDate != tc.nextStart || storedProject.CountryCode != tc.nextCountry {
				t.Errorf("stale save changed project to date %q, country %q, error %v", storedProject.StartDate, storedProject.CountryCode, err)
			}

			retry, err := app.importMSPDIFromBytesWithOptions(data, capacityImportOptions, app.captureMSPDIImportTarget())
			if err != nil {
				t.Fatal(err)
			}
			if layoutReportsStale(t, app, retry.ID) || storedLevelledInputs(t, d, retry.ID) == "" {
				t.Error("fresh import should have current levelling inputs")
			}
			if tc.name == "country calendar" {
				var old dagDoc
				if err := json.Unmarshal([]byte(prepared.chart.Data), &old); err != nil {
					t.Fatal(err)
				}
				fresh := storedLevelling(t, d, retry.ID)
				changed := 0
				for _, n := range old.Nodes {
					if fresh[n.ID] != (levelledNode{LevelStart: n.LevelStart, LevelStartFraction: n.LevelStartFraction}) {
						changed++
					}
				}
				if changed != 24 {
					t.Errorf("Japan retry changed %d task starts relative to US preparation, want 24", changed)
				}
			}
		})
	}
}

func TestMSPDIImportAcceptsEquivalentProjectDate(t *testing.T) {
	d := newMSPDIProject(t, "project-1")
	project, err := d.GetProject()
	if err != nil {
		t.Fatal(err)
	}
	project.StartDate = capacityStartDate
	if _, err := d.UpsertProject(project); err != nil {
		t.Fatal(err)
	}
	prepared, err := prepareMSPDIImport(d, synthMSPDI(300), capacityImportOptions, export.MSPDILimits{})
	if err != nil {
		t.Fatal(err)
	}
	// Same wall date, different UTC date and stored representation.
	project.StartDate = capacityStartDate + "T23:00:00-08:00"
	project.CountryCode = " us "
	project.Description = "Edited during import"
	if _, err := d.UpsertProject(project); err != nil {
		t.Fatal(err)
	}
	chart, err := prepared.save(d)
	if err != nil {
		t.Fatal(err)
	}
	if layoutReportsStale(t, &App{db: d}, chart.ID) {
		t.Error("the equivalent wall date and calendar should keep the levelling digest current")
	}
}

func TestMSPDIImportRollsBackDateAndAuditWhenChartSaveFails(t *testing.T) {
	for name, trigger := range map[string]string{
		"chart insert": `CREATE TRIGGER refuse_import BEFORE INSERT ON charts
			BEGIN SELECT RAISE(ABORT, 'fixture rejected import'); END`,
		"chart audit": `CREATE TRIGGER refuse_import BEFORE INSERT ON audit_events
			WHEN NEW.event_type = 'chart.create'
			BEGIN SELECT RAISE(ABORT, 'fixture rejected import'); END`,
	} {
		t.Run(name, func(t *testing.T) {
			d := newMSPDIProject(t, "import-target")
			app := &App{db: d}
			before, err := d.ListAuditEvents("import-target")
			if err != nil {
				t.Fatal(err)
			}
			if _, err := d.Conn.Exec(trigger); err != nil {
				t.Fatal(err)
			}
			_, err = app.importMSPDIFromBytesWithOptions([]byte(sampleImportXML), allMSPDIFields, app.captureMSPDIImportTarget())
			if err == nil || !strings.Contains(err.Error(), "fixture rejected import") {
				t.Fatalf("import = %v, want the injected save error", err)
			}
			assertNoMSPDIWrites(t, d)
			after, err := d.ListAuditEvents("import-target")
			if err != nil || !slices.Equal(before, after) {
				t.Errorf("failed import altered audit events: %d to %d, error %v", len(before), len(after), err)
			}

			if _, err := d.Conn.Exec("DROP TRIGGER refuse_import"); err != nil {
				t.Fatal(err)
			}
			chart, err := app.importMSPDIFromBytesWithOptions([]byte(sampleImportXML), allMSPDIFields, app.captureMSPDIImportTarget())
			if err != nil {
				t.Fatal(err)
			}
			project, err := d.GetProject()
			if err != nil || project.StartDate != "2026-07-06" {
				t.Errorf("retry date = %q, error %v", project.StartDate, err)
			}
			charts, err := storedCharts(d, "import-target", "cpm")
			if err != nil || len(charts) != 1 || charts[0].ID != chart.ID {
				t.Errorf("retry charts = %d, error %v, want exactly the returned chart", len(charts), err)
			}
			events, err := d.ListAuditEvents("import-target")
			if err != nil || len(events) != len(before)+2 || !slices.Equal(events[:len(before)], before) ||
				events[len(before)].EventType != "project.update" || events[len(before)+1].EventType != "chart.create" ||
				events[len(before)+1].EntityID != chart.ID {
				t.Errorf("retry audit = %d events, error %v, want original events plus one date and chart event", len(events), err)
			}
			report, err := d.VerifyAuditChain("import-target")
			if err != nil || !report.Valid {
				t.Errorf("retry audit chain = %+v, error %v", report, err)
			}
		})
	}
}

func TestMSPDIImportDoesNotOverwriteProjectEditsSincePreparation(t *testing.T) {
	for _, editDate := range []bool{false, true} {
		t.Run(fmt.Sprintf("date_changed_%t", editDate), func(t *testing.T) {
			d := newMSPDIProject(t, "import-target")
			prepared, err := prepareMSPDIImport(d, []byte(sampleImportXML), allMSPDIFields, export.MSPDILimits{})
			if err != nil {
				t.Fatal(err)
			}
			project, err := d.GetProject()
			if err != nil {
				t.Fatal(err)
			}
			project.Description = "new description"
			wantDate := "2026-07-06"
			if editDate {
				wantDate = "2026-09-01"
				project.StartDate = wantDate
			}
			if _, err := d.UpsertProject(project); err != nil {
				t.Fatal(err)
			}
			_, err = prepared.save(d)
			wantCharts := 1
			if editDate {
				wantCharts = 0
				if err == nil || !strings.Contains(err.Error(), "try again") {
					t.Errorf("save error = %v, want retryable date conflict", err)
				}
			} else if err != nil {
				t.Errorf("save after description edit: %v", err)
			}
			project, err = d.GetProject()
			if err != nil || project.Description != "new description" || project.StartDate != wantDate {
				t.Errorf("saved description %q and date %q, expected new description and %q (error %v)", project.Description, project.StartDate, wantDate, err)
			}
			charts, err := storedCharts(d, "import-target", "cpm")
			if err != nil || len(charts) != wantCharts {
				t.Errorf("stored %d charts, want %d (error %v)", len(charts), wantCharts, err)
			}
		})
	}
}

func TestImportMSPDIFromBytes(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-import.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	// Project WITHOUT a start date: the import should adopt the file's.
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Import Target"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}

	c, err := app.importMSPDIFromBytesWithOptions([]byte(sampleImportXML), allMSPDIFields, app.captureMSPDIImportTarget())
	if err != nil {
		t.Fatalf("importMSPDIFromBytesWithOptions: %v", err)
	}
	if c.Kind != "cpm" || c.Title != "Imported Plan" {
		t.Errorf("chart = %s %q", c.Kind, c.Title)
	}

	var doc struct {
		Nodes []struct {
			ID             string  `json:"id"`
			Label          string  `json:"label"`
			Duration       float64 `json:"duration"`
			Constraint     string  `json:"constraint"`
			ConstraintDate string  `json:"constraint_date"`
		} `json:"nodes"`
		Edges []struct {
			From, To, Label string
		} `json:"edges"`
	}
	if err := json.Unmarshal([]byte(c.Data), &doc); err != nil {
		t.Fatalf("unmarshal chart data: %v", err)
	}
	if len(doc.Nodes) != 2 || len(doc.Edges) != 1 {
		t.Fatalf("doc shape: %d nodes %d edges", len(doc.Nodes), len(doc.Edges))
	}
	if doc.Edges[0].Label != "SS+1" {
		t.Errorf("edge label = %q, want SS+1", doc.Edges[0].Label)
	}
	// Move's SNLT (type 5) reaches the chart node.
	for _, n := range doc.Nodes {
		want := [2]string{}
		if n.ID == "2" {
			want = [2]string{"SNLT", "2026-07-10"}
		}
		if got := [2]string{n.Constraint, n.ConstraintDate}; got != want {
			t.Errorf("node %s constraint = %v, want %v", n.ID, got, want)
		}
	}

	proj, err := d.GetProject()
	if err != nil {
		t.Fatalf("GetProject: %v", err)
	}
	if proj.StartDate != "2026-07-06" {
		t.Errorf("project start date = %q, want adopted 2026-07-06", proj.StartDate)
	}

	// The imported chart must schedule end-to-end.
	tasks, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil || len(tasks) != 2 {
		t.Fatalf("loader: %v (%d tasks)", err, len(tasks))
	}
	scheduleProjectTasks(proj, tasks)
	if tasks["2"].ES != 1 { // SS+1 off task 1's start (day 0)
		t.Errorf("Move ES = %v, want 1", tasks["2"].ES)
	}
	if tasks["2"].StartDate != "2026-07-07" {
		t.Errorf("Move StartDate = %q, want 2026-07-07", tasks["2"].StartDate)
	}
	// SNLT Friday 07-10 (index 4) is armed and met by a Tuesday start.
	if m := tasks["2"]; !m.ConstraintArmed || m.ConstraintDay != 4 || m.ConstraintViolated {
		t.Errorf("Move constraint armed %v day %v violated %v, want armed day 4 met", m.ConstraintArmed, m.ConstraintDay, m.ConstraintViolated)
	}
}

func TestImportMSPDIWithOptionsPersistsMappingReceipt(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-import-options.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Import Target"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}
	c, err := app.importMSPDIFromBytesWithOptions([]byte(sampleImportXML), export.MSPDIImportOptions{
		IncludeDependencies: false, IncludeProgress: false, IncludeAssignments: false,
	}, app.captureMSPDIImportTarget())
	if err != nil {
		t.Fatalf("importMSPDIFromBytesWithOptions: %v", err)
	}
	var config struct {
		Receipt export.MSPDIImportReceipt `json:"mspdi_import_receipt"`
	}
	if err := json.Unmarshal([]byte(c.Config), &config); err != nil {
		t.Fatalf("decode import receipt: %v", err)
	}
	// All five options off: links, progress, assignments, constraints and
	// levelling delays.
	if len(config.Receipt.ExcludedFields) != 5 {
		t.Fatalf("receipt exclusions = %#v, want five", config.Receipt.ExcludedFields)
	}
}

func TestImportMSPDIKeepsExistingStartDate(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-import2.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Has Date", StartDate: "2026-01-01"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}

	if _, err := app.importMSPDIFromBytesWithOptions([]byte(sampleImportXML), allMSPDIFields, app.captureMSPDIImportTarget()); err != nil {
		t.Fatalf("importMSPDIFromBytesWithOptions: %v", err)
	}
	proj, _ := d.GetProject()
	if proj.StartDate != "2026-01-01" {
		t.Errorf("existing start date must be preserved, got %q", proj.StartDate)
	}
}

// A file task without a readable duration is imported with an empty one, so
// the chart marks it. A task of zero hours is imported as 0.
func TestMSPDIImportTellsAMissingDurationFromZero(t *testing.T) {
	d := newMSPDIProject(t, "durations")
	app := &App{db: d}
	c, err := app.importMSPDIFromBytesWithOptions([]byte(`<Project><Tasks>
		<Task><UID>1</UID><Name>zero</Name><Duration>PT0H0M0S</Duration></Task>
		<Task><UID>2</UID><Name>missing</Name></Task>
		<Task><UID>3</UID><Name>unreadable</Name><Duration>soon</Duration></Task>
		<Task><UID>4</UID><Name>day</Name><Duration>PT8H0M0S</Duration></Task>
	</Tasks></Project>`), allMSPDIFields, app.captureMSPDIImportTarget())
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	const want = `{"nodes":[{"id":"1","label":"zero","duration":0},{"id":"2","label":"missing"},{"id":"3","label":"unreadable"},{"id":"4","label":"day","duration":1}],"edges":null}`
	if c.Data != want {
		t.Errorf("chart data = %s, want %s", c.Data, want)
	}
}

// A levelled schedule exported as MSPDI and imported again keeps its
// levelled starts (owner decision 2026-11-23: LevelingDelay, following
// Microsoft's documentation), whether or not links are imported: the
// delays are applied on the file's own network. X (4.75 days on alice,
// critical through X2) holds Y back to Friday 06-05 15:00; Z follows Y by
// its link and needs no start of its own. Y's delay, Monday 08:00 to
// Friday 15:00, is 6180 elapsed minutes, written in tenths: 61800.
func TestMSPDIRoundTripKeepsLevelledStarts(t *testing.T) {
	t.Parallel()
	app, d, _ := newResourceTestApp(t)
	c, err := d.SaveChart(db.Chart{ProjectID: "project-1", Kind: "cpm", Title: "Levelled", Data: `{"nodes":[
		{"id":"X","label":"X","duration":4.75,"assignments":[{"resource":"alice"}]},
		{"id":"X2","label":"X2","duration":3},
		{"id":"Y","label":"Y","duration":1,"assignments":[{"resource":"alice"}]},
		{"id":"Z","label":"Z","duration":1}],
		"edges":[{"from":"X","to":"X2"},{"from":"Y","to":"Z"}]}`})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	if _, err := app.LevelChartResources(c.ID, "", false, false); err != nil {
		t.Fatalf("LevelChartResources: %v", err)
	}
	levelled := storedLevelling(t, d, c.ID)
	if want := (levelledNode{LevelStart: "2026-06-05", LevelStartFraction: 0.75}); levelled["Y"] != want || levelled["Z"] != (levelledNode{}) {
		t.Fatalf("levelled Y %+v Z %+v, want Y %+v and nothing on Z", levelled["Y"], levelled["Z"], want)
	}
	// The export reads the project's current CPM chart: keep only this one.
	charts, err := storedCharts(d, "project-1", "cpm")
	if err != nil {
		t.Fatalf("storedCharts: %v", err)
	}
	for _, other := range charts {
		if other.ID != c.ID {
			if err := d.DeleteChart(other.ID); err != nil {
				t.Fatalf("DeleteChart: %v", err)
			}
		}
	}

	out := filepath.Join(t.TempDir(), "levelled.xml")
	if err := runHeadlessExport(&cli.Config{ExportPath: out, ExportFormat: "mspdi"}, d); err != nil {
		t.Fatalf("export: %v", err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "<LevelingDelay>61800</LevelingDelay>") || strings.Count(string(data), "<LevelingDelay>") != 1 {
		t.Fatalf("export should carry one delay, Y's 61800 tenths of elapsed minutes:\n%s", data)
	}

	if !strings.Contains(string(data), "<StartDate>2026-06-01T08:00:00</StartDate>") {
		t.Errorf("the export lacks the project's start date:\n%s", data)
	}

	for _, withLinks := range []bool{true, false} {
		options := allMSPDIFields
		options.IncludeDependencies, options.IncludeLevelingDelay = withLinks, true
		imported, err := app.importMSPDIFromBytesWithOptions(data, options, app.captureMSPDIImportTarget())
		if err != nil {
			t.Fatalf("import (links %v): %v", withLinks, err)
		}
		got := storedLevelling(t, d, imported.ID)
		// The file numbers the tasks in the order of their IDs.
		for id, uid := range map[string]string{"X": "1", "X2": "2", "Y": "3", "Z": "4"} {
			if n, ok := got[uid]; !ok || n != levelled[id] {
				t.Errorf("links %v: imported %s = %+v (found %v), want %+v", withLinks, id, n, ok, levelled[id])
			}
		}
		if !strings.HasPrefix(storedLevelledInputs(t, d, imported.ID), "v2:") {
			t.Errorf("links %v: the imported levelled chart has no levelling digest", withLinks)
		}
		if withLinks && layoutReportsStale(t, app, imported.ID) {
			t.Error("a just-imported levelled chart reports stale levelling")
		}
	}
}

// Without a project start date the delays cannot be placed on dates: they
// are counted as skipped, and nothing is stored.
func TestMSPDIImportSkipsLevelingDelaysWithoutAStartDate(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-delay.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "No start"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}
	options := allMSPDIFields
	options.IncludeLevelingDelay = true
	c, err := app.importMSPDIFromBytesWithOptions([]byte(`<Project xmlns="http://schemas.microsoft.com/project"><Tasks>
		<Task><UID>1</UID><Name>A</Name><Duration>PT8H0M0S</Duration><LevelingDelay>9600</LevelingDelay><LevelingDelayFormat>7</LevelingDelayFormat></Task>
		</Tasks></Project>`), options, app.captureMSPDIImportTarget())
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if got := storedLevelling(t, d, c.ID)["1"]; got != (levelledNode{}) {
		t.Errorf("stored %+v, want nothing", got)
	}
	var config struct {
		Receipt export.MSPDIImportReceipt `json:"mspdi_import_receipt"`
	}
	if err := json.Unmarshal([]byte(c.Config), &config); err != nil {
		t.Fatal(err)
	}
	if config.Receipt.SkippedLevelingDelays != 1 {
		t.Errorf("skipped %d, want 1", config.Receipt.SkippedLevelingDelays)
	}
}

// A file with more tasks than the import limit is refused with a message
// that names the count and the limit, and nothing is stored.
func TestImportMSPDIRefusesMoreTasksThanTheLimit(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-limit.gopmgr"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Import Target", StartDate: "2026-06-01"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}

	var b strings.Builder
	b.WriteString(`<Project><Tasks>`)
	for i := 1; i <= export.DefaultMSPDITaskLimit+1; i++ {
		fmt.Fprintf(&b, "<Task><UID>%d</UID></Task>", i)
	}
	b.WriteString(`</Tasks></Project>`)

	_, err = app.importMSPDIFromBytesWithOptions([]byte(b.String()), allMSPDIFields, app.captureMSPDIImportTarget())
	want := "This schedule has 100,001 tasks, more than the 100,000 GoPMgr imports, so nothing was imported. " +
		"The limit stops a very large file from using more memory than this computer can spare. " +
		"You can raise the limit in Settings, under Large schedule imports."
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	var tooLarge *export.ImportTooLargeError
	if !errors.As(err, &tooLarge) || tooLarge.Count != 100_001 {
		t.Errorf("the refusal does not unwrap to the count: %v", err)
	}
	charts, err := storedCharts(d, "project-1", "cpm")
	if err != nil {
		t.Fatalf("storedCharts: %v", err)
	}
	if len(charts) != 0 {
		t.Errorf("a refused import stored %d charts", len(charts))
	}
}

// Links in the file name tasks by UID, so with a repeated one they cannot be
// followed. The file is refused before the project start date is adopted.
func TestImportMSPDIRefusesARepeatedUID(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "mspdi-repeat.gopmgr"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Import Target"}); err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	app := &App{db: d}
	const file = `<Project><StartDate>2026-06-01T08:00:00</StartDate><Tasks>` +
		`<Task><UID>7</UID><Name>Dig</Name><Duration>PT16H0M0S</Duration></Task>` +
		`<Task><UID>7</UID><Name>Pour</Name><Duration>PT8H0M0S</Duration></Task></Tasks></Project>`

	_, err = app.importMSPDIFromBytesWithOptions([]byte(file), allMSPDIFields, app.captureMSPDIImportTarget())
	const want = `this file was not imported: "Dig" and "Pour" have the same task UID`
	if err == nil || err.Error() != want {
		t.Fatalf("err = %v, want %q", err, want)
	}
	stored, err := storedCharts(d, "project-1", "")
	if err != nil || len(stored) != 0 {
		t.Fatalf("stored charts = %v, %v; want none", stored, err)
	}
	if p, err := d.GetProject(); err != nil || p.StartDate != "" {
		t.Fatalf("project start = %q, %v; want none adopted", p.StartDate, err)
	}
}
