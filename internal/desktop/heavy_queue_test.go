// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/documents"
)

// Two simulations at once would double the memory one is held to, so the
// second waits for the first instead of being refused.
func TestSimulationsRunOneAtATime(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var q heavyQueue
		first, err := q.enter(heavySimulation, 0, context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		next := make(chan *heavyTask, 2)
		for range 2 {
			go func() {
				sim, err := q.enter(heavySimulation, 0, context.Background(), nil)
				if err != nil {
					t.Errorf("a waiting simulation was refused: %v", err)
				}
				next <- sim
			}()
		}
		synctest.Wait()
		if len(next) != 0 {
			t.Fatal("a second simulation started beside the first")
		}
		first.leave()
		second := <-next
		first.leave() // it has no turn to give up any more
		synctest.Wait()
		if len(next) != 0 {
			t.Fatal("leaving twice gave up another simulation's turn")
		}
		second.leave()
		(<-next).leave()
	})
}

// A stop reaches every simulation asked for before it, running or waiting,
// and none asked for after it.
func TestStoppingEndsRunningAndWaitingSimulations(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var q heavyQueue
		running, err := q.enter(heavySimulation, 0, context.Background(), nil)
		if err != nil {
			t.Fatal(err)
		}
		waiting := make(chan error, 1)
		go func() {
			_, err := q.enter(heavySimulation, 0, context.Background(), nil)
			waiting <- err
		}()
		synctest.Wait()

		reason := errors.New("why")
		q.stop(func(heavyKind, bool) error { return reason })
		if got := context.Cause(running.ctx); !errors.Is(got, reason) {
			t.Errorf("running simulation ended with %v, want %v", got, reason)
		}
		if got := <-waiting; !errors.Is(got, reason) {
			t.Errorf("waiting simulation got %v, want %v", got, reason)
		}
		running.leave()

		next, err := q.enter(heavySimulation, 0, context.Background(), nil)
		if err != nil {
			t.Fatalf("a simulation asked for after the stop was refused: %v", err)
		}
		if err := next.ctx.Err(); err != nil {
			t.Errorf("a simulation asked for after the stop is stopped: %v", err)
		}
		next.leave()
	})
}

// Each of these ends the project or the session a simulation is working
// for. The host context is the one closing the window cancels before it
// waits for running calls, so a simulation that ignored it kept the
// application open until it had finished.
func TestSimulationsStopWithTheirProjectSessionAndApplication(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	acceptNoRecoveryCodes(t, app)
	file, err := app.CreateProject("Simulated", "", "", "")
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	host, closeWindow := context.WithCancel(context.Background())
	defer closeWindow()

	for _, tc := range []struct {
		name string
		end  func() error
		want error
	}{
		{"stop", func() error { app.StopSimulations(); return nil }, errSimulationStopped},
		{"another project opens", func() error { _, err := app.OpenProject(file.Path); return err }, errSimulationProjectClosed},
		{"the project file is encrypted", func() error { return encryptOpenProject(app, file.Path) }, errSimulationProjectClosed},
		{"the project closes", app.CloseProject, errSimulationProjectClosed},
		{"sign-out", app.Logout, errSessionChanged},
		{"the window closes", func() error { closeWindow(); return nil }, errSimulationStopped},
	} {
		if app.requireUser() != nil {
			if _, err := app.OpenProject(file.Path); err != nil {
				t.Fatalf("OpenProject: %v", err)
			}
		}
		sim, err := app.heavy.enter(heavySimulation, 0, host, nil)
		if err != nil {
			t.Fatalf("%s: enter: %v", tc.name, err)
		}
		if err := tc.end(); err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		select {
		case <-sim.ctx.Done():
			if got := context.Cause(sim.ctx); !errors.Is(got, tc.want) {
				t.Errorf("%s: the simulation ended with %v, want %v", tc.name, got, tc.want)
			}
		case <-time.After(10 * time.Second):
			t.Errorf("%s: the simulation was not stopped", tc.name)
		}
		sim.leave()
	}
}

// encryptOpenProject closes the project to encrypt its file. This file is
// encrypted already, so the encryption itself is refused after that.
func encryptOpenProject(app *App, path string) error {
	_, err := app.EncryptProjectAtRest(path)
	if app.requireDB() != nil {
		return fmt.Errorf("the project is still open: %w", err)
	}
	return nil
}

// waitUntilQueued returns when a task of this kind waits for its turn, and
// fails the test if call ends first.
func waitUntilQueued(t *testing.T, app *App, kind heavyKind, done <-chan error) {
	t.Helper()
	deadline := time.After(30 * time.Second)
	for {
		app.heavy.mu.Lock()
		waiting := len(app.heavy.tasks) > 1 && app.heavy.tasks[len(app.heavy.tasks)-1].kind == kind
		app.heavy.mu.Unlock()
		if waiting {
			return
		}
		select {
		case err := <-done:
			t.Fatalf("%s did not wait for its turn: err = %v", kind, err)
		case <-deadline:
			t.Fatalf("%s neither waits nor ends", kind)
		case <-time.After(time.Millisecond):
		}
	}
}

// heavyCalls starts each task that can need much memory as the window does,
// or, where it opens a dialog first, from the point after the dialog.
func heavyCalls(app *App, chartID, importPath string) map[string]struct {
	kind heavyKind
	call func() error
} {
	sections := []documents.ReportSection{{ScheduleAudit: &documents.ScheduleAuditSection{ChartID: chartID}}}
	type entry = struct {
		kind heavyKind
		call func() error
	}
	return map[string]entry{
		"RunChartMonteCarlo":              {heavySimulation, func() error { _, err := app.RunChartMonteCarlo(chartID, 10, 1); return err }},
		"ExportChartMonteCarloRiskReport": {heavyRiskReport, func() error { _, err := app.ExportChartMonteCarloRiskReport(chartID, 10, 1); return err }},
		"ImportMSPDIChartWithOptions": {heavyScheduleImport, func() error {
			_, err := app.importMSPDIChartWithPicker(allMSPDIFields, func(string) (string, error) { return importPath, nil })
			return err
		}},
		"MeasureImportCapacity": {heavyMeasurement, func() error { _, err := app.MeasureImportCapacity(); return err }},
		"ImportDatasetForAnalysis": {heavyTableImport, func() error {
			_, err := app.importDataset(context.Background(), importPath, app.heavyScope())
			return err
		}},
		"LevelChartResources":       {heavyLevelling, func() error { _, err := app.LevelChartResources(chartID, "", false, false); return err }},
		"PreviewSplitLeveling":      {heavySplitPreview, func() error { _, err := app.PreviewSplitLeveling(chartID); return err }},
		"GenerateResourceHistogram": {heavyHistogram, func() error { _, err := app.GenerateResourceHistogram(chartID); return err }},
		"AuditSchedule":             {heavyScheduleAudit, func() error { _, err := app.AuditSchedule(context.Background(), chartID, "", ""); return err }},
		"ExportScheduleReportCSV":   {heavyScheduleExport, func() error { _, err := app.ExportScheduleReportCSV(); return err }},
		"ExportProjectICS":          {heavyCalendarExport, func() error { _, err := app.ExportProjectICS(false); return err }},
		"PreflightCombinedReport":   {heavyReportCheck, func() error { _, err := app.PreflightCombinedReport(sections, CombinedReportOptions{}); return err }},
		"ExportCombinedReport":      {heavyReport, func() error { _, err := app.ExportCombinedReport("Pack", "", sections); return err }},
		"ExportCombinedReportSigned": {heavyReport, func() error {
			_, err := app.exportCombinedReportSignedWithRuntime("Signed", "", sections, "", "", padesExportRuntime{})
			return err
		}},
		"ExportCombinedReportGnuPG": {heavyReport, func() error { _, err := app.ExportCombinedReportGnuPG("Sidecar", "", sections, "key"); return err }},
	}
}

func heavyTestApp(t *testing.T) (*App, *db.Database, db.Chart, string) {
	t.Helper()
	app, d, chart := newMonteCarloTestApp(t)
	path := filepath.Join(t.TempDir(), "schedule.xml")
	if err := os.WriteFile(path, []byte(sampleImportXML), 0o600); err != nil {
		t.Fatal(err)
	}
	return app, d, chart, path
}

// Each of these may use the memory set for all heavy work, so none starts
// beside another one. The user can end the wait, and then nothing was done.
// Saving goes on meanwhile.
func TestHeavyTasksWaitForTheirTurn(t *testing.T) {
	t.Parallel()
	app, d, chart, path := heavyTestApp(t)
	running, err := app.heavy.enter(heavyReport, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer running.leave()
	for name, tc := range heavyCalls(app, chart.ID, path) {
		if tc.kind == heavyMeasurement && !capacitySupported {
			continue // refused before it would wait, as on Windows
		}
		done := make(chan error, 1)
		go func() { done <- tc.call() }()
		waitUntilQueued(t, app, tc.kind, done)

		chart.Title += "."
		if chart, err = app.SaveChart(chart); err != nil {
			t.Fatalf("%s: saving while it waits: %v", name, err)
		}

		app.StopWaitingWork("")
		want := errHeavyWaitStopped
		if tc.kind == heavySimulation || tc.kind == heavyRiskReport {
			want = errSimulationStopped // MonteCarloPanel.svelte matches its text
		}
		if err := <-done; !errors.Is(err, want) {
			t.Errorf("%s: err = %v, want %v", name, err, want)
		}
	}
	if err := running.ctx.Err(); err != nil {
		t.Errorf("the running task was stopped with the waiting ones: %v", err)
	}
	if entries, err := os.ReadDir(filepath.Join(app.user.DataDir, "exports")); err == nil && len(entries) > 0 {
		t.Errorf("tasks that did not start wrote %d files", len(entries))
	}
	if charts, err := storedCharts(d, chart.ProjectID, ""); err != nil || len(charts) != 1 {
		t.Errorf("tasks that did not start left %d charts, want the 1 before them (%v)", len(charts), err)
	}
}

// The user has chosen a project, perhaps also a file name, before the wait.
// The task must not go on with another project, or with the handle that a
// repair has replaced without closing the project.
func TestHeavyTasksDoNotStartForAnotherProject(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(app *App, other *db.Database){
		"closed":   func(app *App, _ *db.Database) { _ = app.CloseProject() },
		"replaced": func(app *App, other *db.Database) { app.mu.Lock(); app.db = other; app.mu.Unlock() },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for call, any := range heavyCalls(nil, "", "") {
				// A simulation reads its chart again from the project then open.
				if !any.kind.needsProject() || any.kind.simulates() {
					continue
				}
				app, _, chart, path := heavyTestApp(t)
				_, other, _ := newMonteCarloTestApp(t)
				tc := heavyCalls(app, chart.ID, path)[call]
				running, err := app.heavy.enter(heavyTableImport, 0, nil, nil)
				if err != nil {
					t.Fatal(err)
				}
				done := make(chan error, 1)
				go func() { done <- tc.call() }()
				waitUntilQueued(t, app, tc.kind, done)
				change(app, other)
				if err := running.ctx.Err(); err != nil {
					t.Errorf("%s: a task that needs no project was stopped: %v", call, err)
				}
				running.leave()
				want := map[string]error{"closed": errHeavyProjectClosed, "replaced": errHeavyProjectChanged}[name]
				if err := <-done; !errors.Is(err, want) {
					t.Errorf("%s: err = %v, want %v", call, err, want)
				}
				if entries, err := os.ReadDir(filepath.Join(app.user.DataDir, "exports")); err == nil && len(entries) > 0 {
					t.Errorf("%s did not start and wrote %d files", call, len(entries))
				}
			}
		})
	}
}

// Leaving the risk panel stops simulations. That must not end another task
// that waits, and a call that its page has cancelled must stop waiting.
func TestStoppingOneTaskLeavesTheOthersInOrder(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var app App
		var mu sync.Mutex
		var last HeavyWorkWire // what the window shows: it ignores older states
		app.heavy.changed = func(s HeavyWorkWire) {
			mu.Lock()
			defer mu.Unlock()
			if s.Revision > last.Revision {
				last = s
			}
		}
		running, err := app.heavy.enter(heavySimulation, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		page, leavePage := context.WithCancel(context.Background())
		results := map[heavyKind]chan error{}
		order := make(chan heavyKind, 4)
		for _, tc := range []struct {
			kind heavyKind
			call context.Context
		}{{heavyRiskReport, nil}, {heavyScheduleExport, nil}, {heavyScheduleAudit, page}, {heavyLevelling, nil}, {heavyReportCheck, nil}} {
			done := make(chan error, 1)
			results[tc.kind] = done
			go func() {
				task, err := app.heavy.enter(tc.kind, 0, nil, tc.call)
				if err == nil {
					order <- tc.kind
					task.leave()
				}
				done <- err
			}()
			synctest.Wait()
		}
		want := []heavyKind{heavyRiskReport, heavyScheduleExport, heavyScheduleAudit, heavyLevelling, heavyReportCheck}
		if last.Running != heavySimulation || !slices.Equal(last.Waiting, want) {
			t.Errorf("the window was told %+v, want the simulation running and %v waiting", last, want)
		}

		app.StopSimulations()
		app.StopWaitingWork(string(heavyReportCheck))
		leavePage()
		synctest.Wait()
		if err := <-results[heavyRiskReport]; !errors.Is(err, errSimulationStopped) {
			t.Errorf("waiting risk report: %v, want %v", err, errSimulationStopped)
		}
		if err := <-results[heavyReportCheck]; !errors.Is(err, errHeavyWaitStopped) {
			t.Errorf("waiting report check: %v, want %v", err, errHeavyWaitStopped)
		}
		if err := <-results[heavyScheduleAudit]; !errors.Is(err, context.Canceled) {
			t.Errorf("cancelled audit: %v, want %v", err, context.Canceled)
		}
		if len(order) != 0 {
			t.Fatal("a task started before the running one had left")
		}
		running.leave()
		synctest.Wait()
		if first, second := <-order, <-order; first != heavyScheduleExport || second != heavyLevelling {
			t.Errorf("started %s, then %s; want the order they were asked for in", first, second)
		}
		synctest.Wait()
		if last.Running != "" || len(last.Waiting) != 0 {
			t.Errorf("the window was last told %+v, want nothing running or waiting", last)
		}
	})
}

// The running report does not consume one of the 16 waiting places.
func TestHeavyWaitingLimit(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var app App
		first, err := app.heavy.enter(heavyReport, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer first.leave()
		newest, _ := shownStates(&app.heavy)
		done := make(chan error, 18)
		enqueue := func(kind heavyKind) {
			go func() {
				task, err := app.heavy.enter(kind, 0, nil, nil)
				if task != nil {
					task.leave()
				}
				done <- err
			}()
			synctest.Wait()
		}
		enqueue(heavyHistogram)
		for range 15 {
			enqueue(heavyScheduleAudit)
		}
		before := newest()
		if _, err := app.heavy.enter(heavyReport, (8<<20)+1, nil, nil); !errors.Is(err, errWaitingInputTooLarge) || newest().Revision != before.Revision {
			t.Errorf("oversized request at full count: %v", err)
		}
		if len(before.Waiting) != 16 || len(done) != 0 {
			t.Fatal("could not fill all 16 waiting places")
		}
		enqueue(heavyLevelling)
		if len(done) != 1 || newest().Revision != before.Revision {
			app.StopWaitingWork("")
			t.Fatal("overflow must return immediately without a queue update")
		}
		if err := <-done; err == nil || err.Error() != "16 large tasks are already waiting. Try again when a place is free." {
			t.Errorf("overflow: %v", err)
		}
		app.StopWaitingWork(string(heavyHistogram))
		if err := <-done; !errors.Is(err, errHeavyWaitStopped) {
			t.Fatal(err)
		}
		enqueue(heavyLevelling)
		after := newest()
		if len(after.Waiting) != 16 || after.Waiting[15] != heavyLevelling || after.Running != heavyReport {
			t.Errorf("retry did not join the back of the queue: %+v", after)
		}
		app.StopWaitingWork("")
		for range 16 {
			if err := <-done; !errors.Is(err, errHeavyWaitStopped) {
				t.Errorf("accepted call: %v", err)
			}
		}
	})
}

// One stop must not send the window a succession of waiting lists that
// still include tasks the user just stopped.
func TestStopWaitingPublishesSurvivorsTogether(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		var app App
		first, err := app.heavy.enter(heavyReport, 0, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		kinds := []heavyKind{heavyScheduleAudit, heavyHistogram, heavyScheduleAudit, heavyLevelling, heavyScheduleAudit}
		done := make(chan error, len(kinds))
		for _, kind := range kinds {
			go func() {
				task, err := app.heavy.enter(kind, 0, nil, nil)
				if task != nil {
					task.leave()
				}
				done <- err
			}()
			synctest.Wait()
		}

		events := make(chan HeavyWorkWire, len(kinds)+1)
		app.heavy.changed = func(s HeavyWorkWire) { events <- s }
		app.StopWaitingWork(string(heavyScheduleAudit))
		synctest.Wait()
		app.heavy.changed = nil
		if len(events) != 1 {
			t.Errorf("one stop published %d updates, want one", len(events))
		}
		close(events)
		for s := range events {
			if s.Running != heavyReport || !slices.Equal(s.Waiting, []heavyKind{heavyHistogram, heavyLevelling}) {
				t.Errorf("after stopping audits: %+v", s)
			}
		}
		if len(done) != 3 || first.ctx.Err() != nil {
			t.Fatalf("finished %d calls, running report error %v", len(done), first.ctx.Err())
		}
		for range 3 {
			if err := <-done; !errors.Is(err, errHeavyWaitStopped) {
				t.Errorf("audit returned %v", err)
			}
		}
		first.leave()
		for range 2 {
			if err := <-done; err != nil {
				t.Errorf("surviving caller returned %v", err)
			}
		}
	})
}

// GnuPG can ask for a passphrase, which takes as long as the user does. No
// other task may wait for that: the report is laid out and saved by then.
func TestGnuPGSigningHoldsNoTurn(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("stand-in signer is a POSIX shell script")
	}
	app, _, chart, _ := heavyTestApp(t)
	fixture := t.TempDir()
	asked, answer := filepath.Join(fixture, "asked"), filepath.Join(fixture, "answer")
	script := fmt.Sprintf("#!/bin/sh\n: >'%s'\nwhile [ ! -e '%s' ]; do sleep 0.01; done\nexit 1\n", asked, answer)
	if err := os.WriteFile(filepath.Join(fixture, "gpg"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", fixture+string(os.PathListSeparator)+os.Getenv("PATH"))
	done := make(chan error, 1)
	go func() {
		_, err := app.ExportCombinedReportGnuPG("Sidecar", "", []documents.ReportSection{{ScheduleAudit: &documents.ScheduleAuditSection{ChartID: chart.ID}}}, "key")
		done <- err
	}()
	for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(time.Millisecond) {
		if _, err := os.Stat(asked); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the signer was not asked")
		}
	}
	app.heavy.mu.Lock()
	held := len(app.heavy.tasks)
	app.heavy.mu.Unlock()
	if err := os.WriteFile(answer, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("the stand-in signer refuses, but the export reports no error")
	}
	if held != 0 {
		t.Error("the turn was held while the signer waited for the user")
	}
}

// Signing out ends the tasks that wait. One that is just about to wait then
// is not among them yet, so the scope it was asked for in must refuse it,
// without keeping the turn.
func TestAHeavyTaskOfAnEarlierSessionDoesNotStart(t *testing.T) {
	t.Parallel()
	app, _, _ := newMonteCarloTestApp(t)
	scope := app.heavyScope()
	app.mu.Lock()
	app.epoch++
	app.mu.Unlock()
	if _, err := app.startHeavy(heavyTableImport, 0, scope, nil, nil); !errors.Is(err, errSessionChanged) {
		t.Errorf("err = %v, want %v", err, errSessionChanged)
	}
	if held := len(app.heavy.tasks); held != 0 {
		t.Error("the refused task kept the turn")
	}
}

// Closing the audit panel cancels its call, which must not stay in the
// queue to audit the schedule for nobody.
func TestACancelledAuditStopsWaiting(t *testing.T) {
	t.Parallel()
	app, _, chart := newMonteCarloTestApp(t)
	running, err := app.heavy.enter(heavyReport, 0, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer running.leave()
	call, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { _, err := app.AuditSchedule(call, chart.ID, "", ""); done <- err }()
	waitUntilQueued(t, app, heavyScheduleAudit, done)
	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want %v", err, context.Canceled)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("the cancelled audit still waits")
	}
}

// storedCharts loads every chart of a project, the last updated first.
func storedCharts(d *db.Database, projectID, kind string) ([]db.Chart, error) {
	summaries, err := d.ListChartSummaries(projectID, kind)
	if err != nil {
		return nil, err
	}
	var out []db.Chart
	for _, s := range summaries {
		c, err := d.GetChart(s.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// Run alone. HeapAlloc includes other Go allocations in the test process.
func TestWaitingPayloadMemory(t *testing.T) {
	if os.Getenv("GOPMGR_MEASURE_WAITING") != "1" {
		t.Skip("opt-in queue memory diagnostic")
	}
	heap := func() int64 {
		runtime.GC()
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		return int64(m.HeapAlloc)
	}
	for _, tc := range []struct {
		name           string
		sections, size int
	}{
		{"audit-small", 0, 16}, {"audit-large", 0, 1 << 20},
		{"report-small", 1, 16}, {"report-large", 1, 1 << 20}, {"report-many", 4096, 16},
		{"draft-1", 1, 0}, {"draft-16", 16, 0}, {"draft-64", 64, 0}, {"draft-256", 256, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			app, _, chart := newMonteCarloTestApp(t)
			var draft []documents.ReportSection
			var options CombinedReportOptions
			if tc.size == 0 {
				options = CombinedReportOptions{ProfileID: "custom", Mode: documents.ReportModeDraft}
				draft = acceptedReport(t, app, tc.sections, options)
				runtime.GC() // Drop export buffers from the previous pool generation before the baseline GC.
			}
			count := 16
			if tc.size == 1<<20 {
				count = 7 // Eight such calls plus IDs exceed the byte limit.
			}
			full := make(chan struct{}, 1)
			app.heavy.changed = func(s HeavyWorkWire) {
				if s.Running == heavyReport && len(s.Waiting) == count {
					full <- struct{}{}
				}
			}
			head, err := app.heavy.enter(heavyReport, 0, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			var callers sync.WaitGroup
			defer func() {
				app.StopWaitingWork("")
				head.leave()
				callers.Wait()
			}()
			done := make(chan error, 16)
			before := heap()
			for range count {
				callers.Go(func() {
					if tc.sections == 0 {
						_, err := app.AuditSchedule(context.Background(), chart.ID, "", strings.Repeat("a", tc.size))
						done <- err
						return
					}
					sections := make([]documents.ReportSection, tc.sections)
					for i := range sections {
						if draft == nil {
							sections[i] = documents.ReportSection{DocumentID: "missing", Description: strings.Repeat("b", tc.size)}
							continue
						}
						src := draft[i]
						sections[i] = documents.ReportSection{DocumentID: strings.Clone(src.DocumentID), Title: strings.Clone(src.Title), Description: strings.Clone(src.Description)}
					}
					_, err := app.PreflightCombinedReport(sections, options)
					done <- err
				})
			}
			select {
			case <-full:
			case err := <-done:
				t.Fatalf("returned before full queue: %v", err)
			case <-time.After(30 * time.Second):
				t.Fatal("queue did not fill")
			}
			waiting := heap()
			app.StopWaitingWork("")
			deadline := time.After(30 * time.Second)
			for i := range count {
				select {
				case err := <-done:
					if !errors.Is(err, errHeavyWaitStopped) {
						t.Fatalf("stop: %v", err)
					}
				case <-deadline:
					t.Fatalf("only %d of %d callers returned after stop", i, count)
				}
			}
			callers.Wait()
			t.Logf("heap bytes relative to baseline: waiting=%d stopped=%d", waiting-before, heap()-before)
			runtime.KeepAlive(draft)
		})
	}
}

// Use only inputs that pass preflight and reach the exported manifest.
func acceptedReport(t *testing.T, app *App, count int, options CombinedReportOptions) []documents.ReportSection {
	t.Helper()
	sections := make([]documents.ReportSection, count)
	ids := make(map[string]bool, count)
	for i := range sections {
		title := fmt.Sprintf("Work package %03d", i+1)
		doc, err := app.NewDocument("charter_word", title)
		if err != nil {
			t.Fatal(err)
		}
		if doc.ID == "" || ids[doc.ID] {
			t.Fatal("expected distinct document IDs")
		}
		ids[doc.ID] = true
		sections[i] = documents.ReportSection{DocumentID: doc.ID, Title: title, Description: "Scope, milestones and accountable teams for the next reporting period."}
	}
	check, err := app.PreflightCombinedReport(sections, options)
	if err != nil || !check.Ready {
		t.Fatalf("draft preflight: %v, issues: %v", err, check.Issues)
	}
	path, err := app.ExportCombinedReportWithOptions("Work packages", "", sections, options)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || filepath.Dir(path) != filepath.Join(app.CurrentUser().DataDir, "exports") {
		t.Fatalf("missing or unexpected report %q: %v", path, err)
	}
	data, err := os.ReadFile(path + ".manifest.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Documents []struct {
			ID string `json:"id"`
		} `json:"documents"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	for _, doc := range manifest.Documents {
		if !ids[doc.ID] {
			t.Fatal("unexpected or duplicate manifest entry")
		}
		delete(ids, doc.ID)
	}
	if len(ids) != 0 {
		t.Fatalf("manifest omitted %d documents", len(ids))
	}
	return sections
}

func TestWaitingInputBudget(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		app := &App{db: new(db.Database)}
		// Two section slots (seven words each), one audit (six words)
		// and ten bytes of text besides the description.
		sections := make([]documents.ReportSection, 1, 2)
		sections[0] = documents.ReportSection{DocumentID: "a", Title: "é", ScheduleAudit: &documents.ScheduleAuditSection{ChartID: "b", ReportingDate: "c", Profile: "d"}}
		options := CombinedReportOptions{ProfileID: "ef", Mode: "gh"}
		sections[0].Description = strings.Repeat("x", (8<<20)-20*(strconv.IntSize/8)-10+1)
		if _, err := app.PreflightCombinedReport(sections, options); !errors.Is(err, errWaitingInputTooLarge) {
			t.Fatalf("oversized idle draft: %v", err)
		}
		head, err := app.heavy.enter(heavyReport, 8<<20, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer head.leave()
		defer app.StopWaitingWork("")
		newest, _ := shownStates(&app.heavy)
		done := make(chan error, 4)
		audit := func(profile string) {
			go func() { _, err := app.AuditSchedule(context.Background(), "a", "b", profile); done <- err }()
			synctest.Wait()
		}
		audit(strings.Repeat("x", (8<<20)-5))
		audit("y")
		before := newest()
		if len(before.Waiting) != 2 {
			t.Fatal("exact fit refused")
		}
		go func() { _, err := app.RunChartMonteCarlo("z", 1, 1); done <- err }()
		synctest.Wait()
		if len(done) != 1 || newest().Revision != before.Revision {
			t.Fatal("one extra byte must fail without publishing")
		}
		if err := <-done; err == nil || !strings.Contains(err.Error(), "Try again") {
			t.Fatal(err)
		}
		app.StopWaitingWork("")
		for range 2 {
			if err := <-done; !errors.Is(err, errHeavyWaitStopped) {
				t.Fatal(err)
			}
		}
		sections[0].Description = sections[0].Description[1:]
		go func() { _, err := app.PreflightCombinedReport(sections, options); done <- err }()
		synctest.Wait()
		if len(newest().Waiting) != 1 {
			t.Fatal("cancelled bytes not available for retry")
		}
		app.StopWaitingWork("")
		if err := <-done; !errors.Is(err, errHeavyWaitStopped) {
			t.Fatal(err)
		}
	})
}
