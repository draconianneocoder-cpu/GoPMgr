// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"

	"gopmgr/internal/crypto"
	"gopmgr/internal/db"
	"gopmgr/internal/export"
	"gopmgr/internal/sysmem"
)

const gib = 1 << 30

// linear is three samples costing 8,000 bytes and 0.1 ms a task, which is
// more than an import is estimated to take.
var linear = []CapacitySampleWire{
	{Tasks: 10_000, PeakBytes: 80_000_000, Seconds: 1},
	{Tasks: 20_000, PeakBytes: 160_000_000, Seconds: 2},
	{Tasks: 40_000, PeakBytes: 320_000_000, Seconds: 4},
}

func stepTasks(r CapacityReportWire) []int {
	var tasks []int
	for _, s := range r.Steps {
		tasks = append(tasks, s.Tasks)
	}
	return tasks
}

// 16 GiB, available unknown: 25% is 4,294,967,296 bytes, room for 535,620
// tasks at 8,000 bytes beside the 10 MB any task takes, but nothing beyond
// ten times the 40,000 measured.
func TestRecommendImportLimitsCapsExtrapolation(t *testing.T) {
	r := recommendImportLimits(linear, sysmem.Info{Total: 16 * gib})
	if r.BytesPerTask != 8000 || r.Superlinear || r.ExtrapolationCap != 400_000 {
		t.Fatalf("per task %d, superlinear %v, cap %d; want 8000, false, 400,000", r.BytesPerTask, r.Superlinear, r.ExtrapolationCap)
	}
	if r.RecommendedTasks != 400_000 || r.BelowDefault {
		t.Fatalf("recommended %d, below default %v", r.RecommendedTasks, r.BelowDefault)
	}
	if got, want := stepTasks(r), []int{150_000, 200_000, 250_000, 300_000, 350_000, 400_000}; !equalInts(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
	if last := r.Steps[len(r.Steps)-1]; last.EstimatedSeconds != 40 || last.EstimatedBytes != 3_200_000_000 || last.Slow {
		t.Errorf("400,000-task estimate = %+v; want 40 s, 3,200,000,000 bytes, not slow", last)
	}
}

// With 4 GiB available the budget is half of it: 2 GiB, room for 267,185
// tasks, so 250,000. Nothing between that and a larger share is offered
// (owner decision 2026-12-29).
func TestRecommendImportLimitsUsesAvailableMemory(t *testing.T) {
	r := recommendImportLimits(linear, sysmem.Info{Total: 16 * gib, Available: 4 * gib, AvailableKnown: true})
	if r.RecommendedTasks != 250_000 {
		t.Fatalf("recommended %d; want 250,000", r.RecommendedTasks)
	}
	if got, want := stepTasks(r), []int{150_000, 200_000, 250_000}; !equalInts(got, want) {
		t.Errorf("steps %v, want %v", got, want)
	}
}

// An import is refused by its estimate, whatever this computer measured, so
// a cheap measurement must not offer a limit whose files are then refused.
// The schedule measured is estimated at about 5,700 bytes a task: 8 GiB / 4
// has room for some 376,000.
func TestRecommendImportLimitsOffersOnlyWhatTheEstimateAdmits(t *testing.T) {
	samples := []CapacitySampleWire{{Tasks: 40_000, PeakBytes: 40_000_000, Seconds: 4}}
	mem := sysmem.Info{Total: 8 * gib}
	r := recommendImportLimits(samples, mem)
	if r.BytesPerTask != 1000 || r.RecommendedTasks != 350_000 {
		t.Fatalf("per task %d, recommended %d; want the measured 1000 and 350,000", r.BytesPerTask, r.RecommendedTasks)
	}
	e, file := export.CountMSPDI(synthMSPDI(10_000)), len(synthMSPDI(10_000))
	const times = 35 // the 10,000 tasks of e
	need := importMemory(export.MSPDIExtent{Tasks: times * e.Tasks, Links: times * e.Links, Resources: times * e.Resources, Assignments: times * e.Assignments, Text: times * e.Text}, times*file)
	if err := memoryLimitFor(mem, nil).admit(heavyScheduleImport, need); err != nil {
		t.Errorf("a schedule at the recommended limit: %v", err)
	}
}

// The worst size decides, not the average: the 20,000-task sample's 10,000
// bytes a task gives 8 GiB / 4 / 10,000 = 213,748 tasks, so 200,000.
func TestRecommendImportLimitsUsesTheWorstSize(t *testing.T) {
	samples := []CapacitySampleWire{
		{Tasks: 10_000, PeakBytes: 80_000_000, Seconds: 1},
		{Tasks: 20_000, PeakBytes: 200_000_000, Seconds: 2},
		{Tasks: 40_000, PeakBytes: 320_000_000, Seconds: 4},
	}
	r := recommendImportLimits(samples, sysmem.Info{Total: 8 * gib})
	if r.BytesPerTask != 10_000 || r.RecommendedTasks != 200_000 {
		t.Errorf("per task %d, recommended %d; want 10,000 and 200,000", r.BytesPerTask, r.RecommendedTasks)
	}
}

// Cost per task rising 50% from 10,000 to 40,000 tasks is not extrapolated:
// nothing beyond the measured 40,000 is offered.
func TestRecommendImportLimitsStopsAtTheMeasuredSizeWhenCostsGrow(t *testing.T) {
	samples := []CapacitySampleWire{
		{Tasks: 10_000, PeakBytes: 50_000_000, Seconds: 1},
		{Tasks: 40_000, PeakBytes: 300_000_000, Seconds: 4},
	}
	r := recommendImportLimits(samples, sysmem.Info{Total: 64 * gib})
	if !r.Superlinear || r.ExtrapolationCap != 0 || r.RecommendedTasks != 0 || !r.BelowDefault || len(r.Steps) != 0 {
		t.Errorf("report = %+v; want superlinear with nothing offered", r)
	}
}

// A small computer is told so; the default is not lowered.
func TestRecommendImportLimitsOnASmallComputer(t *testing.T) {
	r := recommendImportLimits(linear, sysmem.Info{Total: 2 * gib})
	if r.RecommendedTasks != 50_000 || !r.BelowDefault || len(r.Steps) != 0 {
		t.Errorf("recommended %d, below default %v, steps %d; want 50,000, true, none", r.RecommendedTasks, r.BelowDefault, len(r.Steps))
	}
}

func TestRecommendImportLimitsMarksSlowSteps(t *testing.T) {
	// 1.5 ms a task: 150,000 tasks take 225 s, 250,000 take 375 s.
	slow := []CapacitySampleWire{{Tasks: 40_000, PeakBytes: 200_000_000, Seconds: 60}}
	r := recommendImportLimits(slow, sysmem.Info{Total: 64 * gib})
	for _, s := range r.Steps {
		if want := s.EstimatedSeconds > 300; s.Slow != want {
			t.Errorf("step %d: %.0f s, slow %v", s.Tasks, s.EstimatedSeconds, s.Slow)
		}
	}
	if len(r.Steps) < 3 || r.Steps[0].Slow || !r.Steps[len(r.Steps)-1].Slow {
		t.Errorf("want a fast first step and a slow last one: %+v", r.Steps)
	}
}

func fakeRun(perTask uint64, seconds float64) func(int) (CapacitySampleWire, error) {
	return func(n int) (CapacitySampleWire, error) {
		return CapacitySampleWire{Tasks: n, PeakBytes: perTask * uint64(n), Seconds: seconds}, nil
	}
}

// 1 GiB: the next size may use 10% (107,374,182 bytes). 20,000 tasks at
// 5,000 bytes (100,000,000) runs; 40,000 (200,000,000) does not.
func TestMeasureCapacityStopsBeforeStrainingMemory(t *testing.T) {
	var ran []int
	run := func(n int) (CapacitySampleWire, error) {
		ran = append(ran, n)
		return fakeRun(5000, 1)(n)
	}
	r, err := measureCapacity([]int{10_000, 20_000, 40_000}, sysmem.Info{Total: gib}, run)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{10_000, 10_000, 20_000, 20_000}; !equalInts(ran, want) || r.StoppedEarly != "memory" || len(r.Samples) != 4 {
		t.Errorf("ran %v, stopped %q, samples %d; want %v (each size twice), stopped for memory", ran, r.StoppedEarly, len(r.Samples), want)
	}
}

func TestMeasureCapacityStopsAfterASlowSize(t *testing.T) {
	r, err := measureCapacity([]int{10_000, 20_000}, sysmem.Info{Total: 64 * gib}, fakeRun(5000, 11))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Samples) != 2 || r.StoppedEarly != "time" {
		t.Errorf("samples %d, stopped %q; want the first size's two runs, stopped for time", len(r.Samples), r.StoppedEarly)
	}
}

func TestMeasureCapacityReportsAFailedImport(t *testing.T) {
	boom := errors.New("disk full")
	_, err := measureCapacity([]int{10_000}, sysmem.Info{Total: 64 * gib}, func(int) (CapacitySampleWire, error) { return CapacitySampleWire{}, boom })
	if !errors.Is(err, boom) {
		t.Errorf("err = %v, want the import's error", err)
	}
}

// The synthetic schedule is reproducible, has two links and two
// assignments a task, and takes the levelling path: its delays are applied
// and stored as levelled starts, none skipped.
func TestSynthMSPDITakesTheLevellingPath(t *testing.T) {
	if !bytes.Equal(synthMSPDI(300), synthMSPDI(300)) {
		t.Fatal("synthMSPDI is not reproducible")
	}
	key := make([]byte, crypto.DEKSize)
	if _, err := rand.Read(key); err != nil {
		t.Fatal(err)
	}
	d, err := db.InitEncryptedDB(filepath.Join(t.TempDir(), "m.gopmgr"), key)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "capacity", Name: "M", StartDate: capacityStartDate}); err != nil {
		t.Fatal(err)
	}
	c, err := importMSPDIInto(d, synthMSPDI(300), capacityImportOptions, export.MSPDILimits{})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	var doc struct {
		Nodes []struct {
			LevelStart  string            `json:"level_start"`
			Assignments []json.RawMessage `json:"assignments"`
		} `json:"nodes"`
		Edges []json.RawMessage `json:"edges"`
	}
	if err := json.Unmarshal([]byte(c.Data), &doc); err != nil {
		t.Fatal(err)
	}
	levelled := 0
	for _, n := range doc.Nodes {
		if n.LevelStart != "" {
			levelled++
		}
		if len(n.Assignments) != 2 {
			t.Fatalf("a task has %d assignments, want 2", len(n.Assignments))
		}
	}
	if len(doc.Nodes) != 300 || len(doc.Edges) != 2*299 || levelled == 0 {
		t.Errorf("tasks %d, links %d, levelled %d; want 300, 598, some", len(doc.Nodes), len(doc.Edges), levelled)
	}
	if !strings.Contains(c.Config, `"skipped_leveling_delays":0`) {
		t.Errorf("levelling delays were skipped: %s", c.Config)
	}
}

// A real measurement of a small schedule reports memory and time, and deletes
// its temporary file, which Windows refuses while the file is open.
func TestRunCapacitySampleMeasures(t *testing.T) {
	temporary := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, temporary)
	}
	s, err := runCapacitySample(500)
	if err != nil {
		t.Fatal(err)
	}
	if s.Tasks != 500 || s.PeakBytes == 0 || s.Seconds <= 0 {
		t.Errorf("sample = %+v", s)
	}
	if left, err := os.ReadDir(temporary); err != nil || len(left) > 0 {
		t.Errorf("the measurement left %v behind, %v", left, err)
	}
}

// useCapacitySeams gives MeasureImportCapacity a fixed computer and run.
// Tests using it do not run in parallel: the seams are package variables.
func useCapacitySeams(t *testing.T, mem sysmem.Info, run func(int) (CapacitySampleWire, error)) {
	t.Helper()
	oldRun, oldMem, oldSupported := capacityRun, capacityMemory, capacitySupported
	capacityRun = run
	capacityMemory = func() (sysmem.Info, error) { return mem, nil }
	// The fake computer can be read, whatever system runs the tests.
	capacitySupported = true
	t.Cleanup(func() { capacityRun, capacityMemory, capacitySupported = oldRun, oldMem, oldSupported })
}

// A measured increase needs both a current report that supports it and
// confirmation of the safety warning.
func TestMeasuredImportLimit(t *testing.T) {
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib, Available: 4 * gib, AvailableKnown: true}, fakeRun(8000, 1))
	app, _ := adminAccessApp(t)
	if _, err := app.SetImportTaskLimit(150_000, "measured", true); err == nil {
		t.Fatal("a measured limit before any measurement was accepted")
	}
	r, err := app.MeasureImportCapacity()
	if err != nil {
		t.Fatal(err)
	}
	if r.RecommendedTasks != 250_000 || r.OS == "" || r.CPUs == 0 || r.MeasuredAt == "" {
		t.Fatalf("report = %+v", r)
	}
	if got, _ := app.GetImportLimits(); got.Measurement == nil || got.Measurement.RecommendedTasks != 250_000 {
		t.Errorf("GetImportLimits measurement = %+v", got.Measurement)
	}
	saved, err := app.SetImportTaskLimit(300_000, "manual", true)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.SetImportTaskLimit(200_000, "measured", false); err == nil || !strings.Contains(err.Error(), "safety warning") {
		t.Errorf("unacknowledged recommended limit should be refused for the warning, got %v", err)
	}
	if got, err := app.GetImportLimits(); err != nil || got.TaskLimit != saved.TaskLimit || got.Source != saved.Source || got.SetAt != saved.SetAt {
		t.Fatalf("refused limit changed saved settings: %+v, %v", got, err)
	}
	if got, err := app.SetImportTaskLimit(200_000, "measured", true); err != nil || got.TaskLimit != 200_000 || got.Source != "measured" {
		t.Errorf("recommended limit = %+v, %v", got, err)
	}
	if _, err := app.SetImportTaskLimit(300_000, "measured", true); err == nil {
		t.Error("a limit above the recommended one was accepted as measured")
	}
	if got, _ := app.GetImportLimits(); got.TaskLimit != 200_000 || got.Source != "measured" {
		t.Errorf("stored limit = %+v", got)
	}

	// The measurement belongs to this session; the stored limit stays.
	switchUser(t, app, "bob")
	switchUser(t, app, "alice")
	if got, _ := app.GetImportLimits(); got.Measurement != nil || got.TaskLimit != 200_000 {
		t.Errorf("after signing in again: measurement %+v, limit %d", got.Measurement, got.TaskLimit)
	}
	if _, err := app.SetImportTaskLimit(200_000, "measured", true); err == nil {
		t.Error("a measured limit was accepted from the previous session's measurement")
	}
}

func TestMeasuredImportLimitAtOrBelowDefaultNeedsNoWarning(t *testing.T) {
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib}, fakeRun(100_000, 1))
	app, _ := adminAccessApp(t)
	report, err := app.MeasureImportCapacity()
	if err != nil || report.RecommendedTasks >= export.DefaultMSPDITaskLimit {
		t.Fatalf("expected a measurement below the default: %+v, %v", report, err)
	}
	for _, limit := range []int{50_000, export.DefaultMSPDITaskLimit} {
		if got, err := app.SetImportTaskLimit(limit, "measured", false); err != nil || got.TaskLimit != limit || got.Source != "measured" {
			t.Errorf("measured limit %d: %+v, %v", limit, got, err)
		}
	}
}

// One measurement runs at a time, and a sign-out while it runs discards it.
func TestMeasureImportCapacityRunsOnceAndBelongsToItsSession(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib}, func(n int) (CapacitySampleWire, error) {
		if n == capacitySizes[0] {
			once.Do(func() { close(started) })
			<-release
		}
		return fakeRun(5000, 1)(n)
	})
	app, _ := adminAccessApp(t)
	done := make(chan error, 1)
	go func() {
		_, err := app.MeasureImportCapacity()
		done <- err
	}()
	<-started
	if _, err := app.MeasureImportCapacity(); err == nil || !strings.Contains(err.Error(), "already running") {
		t.Errorf("second measurement: err = %v, want already running", err)
	}
	if err := app.Logout(); err != nil {
		t.Fatal(err)
	}
	close(release)
	if err := <-done; !errors.Is(err, errSessionChanged) {
		t.Errorf("measurement across a sign-out: err = %v, want errSessionChanged", err)
	}
	app.mu.RLock()
	stored := app.importCapacity
	app.mu.RUnlock()
	if stored != nil {
		t.Error("a measurement from before the sign-out was kept")
	}
}

func TestFileImportRefusesWhileMeasuringAndCanRetry(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	sampleErr := errors.New("sample failed")
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib}, func(int) (CapacitySampleWire, error) {
		close(started)
		<-release
		return CapacitySampleWire{}, sampleErr
	})
	app, d, path := capacityImportFixture(t)

	finish := sync.OnceFunc(func() { close(release) })
	done := make(chan struct{})
	var measureErr error
	go func() {
		defer close(done)
		_, measureErr = app.MeasureImportCapacity()
	}()
	t.Cleanup(func() {
		finish()
		<-done
	})
	select {
	case <-started:
	case <-done:
		t.Fatalf("measurement finished before sampling: %v", measureErr)
	case <-time.After(5 * time.Second):
		t.Fatal("measurement did not reach sampling")
	}

	paths := []string{filepath.Join(filepath.Dir(path), "missing.xml"), path, filepath.Join(filepath.Dir(path), "schedule.mpp")}
	results := make([]error, len(paths))
	checked := make(chan struct{})
	go func() {
		defer close(checked)
		for i, path := range paths {
			_, results[i] = app.importScheduleFileWithOptions(path, allMSPDIFields, app.captureMSPDIImportTarget())
		}
	}()
	t.Cleanup(func() {
		finish()
		<-checked
	})
	select {
	case <-checked:
	case <-time.After(5 * time.Second):
		t.Fatal("file imports did not return while the measurement was active")
	}
	for i, want := range []string{"retry the import", "retry the import", "binary format"} {
		if err := results[i]; err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("import %s during measurement: got %v, want %q", filepath.Base(paths[i]), err, want)
		}
	}
	proj, err := d.GetProject()
	if err != nil || proj.StartDate != "" {
		t.Errorf("refused import: start = %q, err = %v", proj.StartDate, err)
	}
	charts, err := storedCharts(d, "project-1", "cpm")
	if err != nil || len(charts) != 0 {
		t.Errorf("refused import: %d charts, err = %v", len(charts), err)
	}
	finish()
	<-done
	if !errors.Is(measureErr, sampleErr) {
		t.Errorf("measurement: got %v, want sample failure", measureErr)
	}
	if chart, err := app.importScheduleFileWithOptions(path, allMSPDIFields, app.captureMSPDIImportTarget()); err != nil || chart.Title != "Imported Plan" {
		t.Errorf("retried import: title = %q, err = %v", chart.Title, err)
	}
}

func TestMeasurementRefusesWhileFileImportRunsAndCanRetry(t *testing.T) {
	mem := sysmem.Info{Total: 16 * gib}
	useCapacitySeams(t, mem, fakeRun(5000, 1))
	app, d, path := capacityImportFixture(t)
	if _, err := app.MeasureImportCapacity(); err != nil {
		t.Fatal(err)
	}
	previous := app.sessionCapacity()
	reads := 0
	capacityMemory = func() (sysmem.Info, error) {
		reads++
		return mem, nil
	}

	// Hold the only SQL connection until the real import queues its first
	// project read. The wait count confirms the import reached the database.
	d.Conn.SetMaxOpenConns(1)
	conn, err := d.Conn.Conn(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	waitCount := d.Conn.Stats().WaitCount
	importDone := make(chan struct{})
	var importErr error
	go func() {
		defer close(importDone)
		_, importErr = app.importScheduleFileWithOptions(path, allMSPDIFields, app.captureMSPDIImportTarget())
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-importDone
	})
	deadline := time.Now().Add(5 * time.Second)
	for d.Conn.Stats().WaitCount == waitCount {
		select {
		case <-importDone:
			t.Fatalf("file import finished before its database read: %v", importErr)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("file import did not reach its database read")
		}
		time.Sleep(time.Millisecond)
	}

	// The second file must reach Stat even with another import admitted.
	missing := filepath.Join(filepath.Dir(path), "missing.xml")
	checked := make(chan struct{})
	var measureErr, secondErr error
	go func() {
		defer close(checked)
		_, measureErr = app.MeasureImportCapacity()
		_, secondErr = app.importScheduleFileWithOptions(missing, allMSPDIFields, app.captureMSPDIImportTarget())
	}()
	t.Cleanup(func() {
		_ = conn.Close()
		<-checked
	})
	select {
	case <-checked:
	case <-time.After(5 * time.Second):
		t.Fatal("competing requests did not return while the import was active")
	}
	if measureErr == nil || !strings.Contains(measureErr.Error(), "retry the measurement") {
		t.Errorf("measurement during import: got %v, want retryable busy", measureErr)
	}
	if reads != 0 || app.sessionCapacity() != previous {
		t.Errorf("busy measurement read memory %d times or replaced the report", reads)
	}
	if !errors.Is(secondErr, os.ErrNotExist) {
		t.Errorf("second import: got %v, want os.ErrNotExist", secondErr)
	}

	if err := conn.Close(); err != nil {
		t.Fatal(err)
	}
	<-importDone
	if importErr != nil {
		t.Errorf("admitted import: %v", importErr)
	}
	if _, err := app.MeasureImportCapacity(); err != nil || app.sessionCapacity() == previous {
		t.Errorf("retried measurement: err = %v, new report = %v", err, app.sessionCapacity() != previous)
	}
}

func TestMeasurementRefusesDuringFileImportCommit(t *testing.T) {
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib}, fakeRun(5000, 1))
	// An incorrectly admitted measurement returns before trying to publish
	// under the session lock that the paused import holds for its save.
	memoryErr := errors.New("measurement reached the memory probe")
	capacityMemory = func() (sysmem.Info, error) { return sysmem.Info{}, memoryErr }
	app, d, path := capacityImportFixture(t)

	committing, release := make(chan struct{}), make(chan struct{})
	resume := sync.OnceFunc(func() { close(release) })
	d.Conn.SetMaxOpenConns(1)
	setHook := func(hook func() int) error {
		conn, err := d.Conn.Conn(t.Context())
		if err != nil {
			return err
		}
		defer func() { _ = conn.Close() }()
		return conn.Raw(func(raw any) error {
			raw.(*sqlite3.SQLiteConn).RegisterCommitHook(hook)
			return nil
		})
	}
	signal := sync.OnceFunc(func() { close(committing) })
	if err := setHook(func() int {
		signal()
		<-release
		return 0
	}); err != nil {
		t.Fatal(err)
	}
	var workers sync.WaitGroup
	t.Cleanup(func() {
		resume()
		workers.Wait()
		// The fixture's database is closed next, which also removes its hook.
	})

	imported := make(chan error, 1)
	workers.Go(func() {
		_, err := app.importScheduleFileWithOptions(path, allMSPDIFields, app.captureMSPDIImportTarget())
		imported <- err
	})
	select {
	case <-committing:
	case err := <-imported:
		t.Fatalf("import returned before reaching commit: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("import did not reach commit")
	}

	measured := make(chan error, 1)
	workers.Go(func() {
		_, err := app.MeasureImportCapacity()
		measured <- err
	})
	select {
	case err := <-measured:
		if err == nil || !strings.Contains(err.Error(), "retry the measurement") {
			t.Errorf("measurement during import commit: got %v, want retryable busy", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("measurement did not return while import commit was active")
	}

	resume()
	if err := <-imported; err != nil {
		t.Fatalf("admitted import did not commit: %v", err)
	}
	project, err := d.GetProject()
	if err != nil || project.StartDate != "2026-07-06" {
		t.Errorf("adopted start date = %q, err = %v", project.StartDate, err)
	}
	charts, err := storedCharts(d, "project-1", "cpm")
	if err != nil || len(charts) != 1 || charts[0].Title != "Imported Plan" {
		t.Errorf("imported charts = %v, err = %v", charts, err)
	}
}

func capacityImportFixture(t *testing.T) (*App, *db.Database, string) {
	t.Helper()
	app, _ := adminAccessApp(t)
	dir := t.TempDir()
	d, err := db.InitDB(filepath.Join(dir, "project.pmforge"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Import Target"}); err != nil {
		t.Fatal(err)
	}
	app.db = d
	path := filepath.Join(dir, "schedule.xml")
	if err := os.WriteFile(path, []byte(sampleImportXML), 0600); err != nil {
		t.Fatal(err)
	}

	return app, d, path
}

func equalInts(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// Two runs of one size can read different peaks; the higher decides. With
// 40,000 tasks read once at 5,000 and once at 8,000 bytes a task, 4 GiB
// gives 4 GiB / 4 / 8,000 = 134,217 tasks, so 100,000.
func TestRecommendImportLimitsUsesTheHigherOfTwoRuns(t *testing.T) {
	samples := []CapacitySampleWire{
		{Tasks: 10_000, PeakBytes: 80_000_000, Seconds: 1},
		{Tasks: 10_000, PeakBytes: 50_000_000, Seconds: 1},
		{Tasks: 40_000, PeakBytes: 200_000_000, Seconds: 4},
		{Tasks: 40_000, PeakBytes: 320_000_000, Seconds: 4},
	}
	r := recommendImportLimits(samples, sysmem.Info{Total: 4 * gib})
	if r.BytesPerTask != 8000 || r.RecommendedTasks != 100_000 || r.Superlinear {
		t.Errorf("per task %d, recommended %d, superlinear %v; want 8000, 100,000, false", r.BytesPerTask, r.RecommendedTasks, r.Superlinear)
	}
}

// A reading of no memory or no time recommends nothing.
func TestRecommendImportLimitsRefusesAReadingOfNothing(t *testing.T) {
	for name, s := range map[string]CapacitySampleWire{
		"no memory": {Tasks: 40_000, PeakBytes: 0, Seconds: 4},
		"no time":   {Tasks: 40_000, PeakBytes: 200_000_000, Seconds: 0},
	} {
		r := recommendImportLimits([]CapacitySampleWire{linear[0], s}, sysmem.Info{Total: 64 * gib})
		if !r.BelowDefault || r.RecommendedTasks != 0 || len(r.Steps) != 0 {
			t.Errorf("%s: report = %+v; want nothing recommended", name, r)
		}
	}
}

// Where the memory cannot be read, the settings say measuring is
// unavailable and the measurement refuses plainly, after the sign-in check.
func TestMeasurementUnavailableWhereMemoryCannotBeRead(t *testing.T) {
	ran := false
	useCapacitySeams(t, sysmem.Info{Total: 16 * gib}, func(n int) (CapacitySampleWire, error) {
		ran = true
		return fakeRun(5000, 1)(n)
	})
	// After useCapacitySeams, which marks its computer readable; it restores
	// the original value.
	capacitySupported = false
	app, _ := adminAccessApp(t)
	got, err := app.GetImportLimits()
	if err != nil || got.MeasurementSupported {
		t.Fatalf("GetImportLimits = %+v, %v; want measurement unsupported", got, err)
	}
	_, err = app.MeasureImportCapacity()
	if err == nil || strings.Contains(err.Error(), "sysmem") || !strings.Contains(err.Error(), "set the limit by hand") {
		t.Errorf("MeasureImportCapacity: err = %v; want a plain refusal pointing to the manual setting", err)
	}
	if ran {
		t.Error("the measurement ran where memory cannot be read")
	}
	if err := app.Logout(); err != nil {
		t.Fatal(err)
	}
	if _, err := app.MeasureImportCapacity(); err == nil || err.Error() != "not signed in" {
		t.Errorf("signed out: err = %v, want not signed in first", err)
	}
}
