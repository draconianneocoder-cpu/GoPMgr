// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"gopmgr/internal/calendar"
	"gopmgr/internal/charts"
	"gopmgr/internal/charts/dag"
	chartstats "gopmgr/internal/charts/stats"
	"gopmgr/internal/db"
	"gopmgr/internal/export"
	"gopmgr/internal/kernel"
)

// =========================================================
// Charts
// =========================================================

func (a *App) ListChartKinds() []charts.Definition { return charts.All() }

// ListChartSummaries returns the chart list for the open project.
func (a *App) ListChartSummaries(kind string) ([]db.ChartSummary, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	return d.ListChartSummaries(p.ID, kind)
}

// chartForProject resolves a bare chart ID without allowing records from a
// different project row in the same database file to cross the App boundary.
// Return the ordinary not-found sentinel so callers do not learn whether a
// foreign record exists.
func chartForProject(d *db.Database, projectID, chartID string) (db.Chart, error) {
	c, err := d.GetChart(chartID)
	if err != nil {
		return db.Chart{}, err
	}
	if c.ProjectID != projectID {
		return db.Chart{}, db.ErrNoChart
	}
	return c, nil
}

func baselineForProject(d *db.Database, projectID, baselineID string) (db.Baseline, error) {
	b, err := d.GetBaseline(baselineID)
	if err != nil {
		return db.Baseline{}, err
	}
	if b.ProjectID != projectID {
		return db.Baseline{}, db.ErrNoBaseline
	}
	return b, nil
}

func (a *App) GetChart(id string) (db.Chart, error) {
	d := a.requireDB()
	if d == nil {
		return db.Chart{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Chart{}, err
	}
	return chartForProject(d, p.ID, id)
}

func (a *App) SaveChart(c db.Chart) (db.Chart, error) {
	d := a.requireDB()
	if d == nil {
		return db.Chart{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Chart{}, err
	}
	if c.ID != "" {
		if err := d.CheckChartProject(p.ID, c.ID); err != nil {
			return db.Chart{}, err
		}
	}
	c.ProjectID = p.ID
	if _, ok := charts.Get(charts.Kind(c.Kind)); !ok {
		return db.Chart{}, fmt.Errorf("unknown chart kind %q", c.Kind)
	}
	if err := checkChartContent(charts.Kind(c.Kind), &c.Data, &c.Config); err != nil {
		return db.Chart{}, err
	}
	return chartSaveResult(d.SaveChart(c))
}

// checkChartContent refuses a chart, or a scenario's copy of one, that its
// editor could not open again. Data or configuration left blank becomes "{}".
func checkChartContent(kind charts.Kind, data, config *string) error {
	if *data == "" {
		*data = "{}"
	}
	if *config == "" {
		*config = "{}"
	}
	if !json.Valid([]byte(*data)) || !json.Valid([]byte(*config)) {
		return errors.New("chart data and configuration must be valid JSON")
	}
	if *data == "{}" {
		return nil
	}
	if err := charts.Validate(kind, *data); err != nil {
		if errors.Is(err, kernel.ErrScheduleTooLong) {
			return scheduleTooLongErr(err)
		}
		return fmt.Errorf("chart data does not satisfy the %s schema: %w", kind, err)
	}
	return nil
}

// chartSaveResult words a chart save refused as stale (REL-04) for every
// App method that saves a chart.
func chartSaveResult(c db.Chart, err error) (db.Chart, error) {
	if errors.Is(err, db.ErrChartChanged) {
		return db.Chart{}, errChartChanged{}
	}
	return c, err
}

// errChartChanged is the message an editor's chart save refused as stale
// (REL-04) shows. Nothing matches the text yet; the reload-or-overwrite
// prompt will (docs/ERROR_HANDLING.md).
type errChartChanged struct{}

func (errChartChanged) Error() string {
	return "this chart was changed in another window since you opened it, so your changes were not saved; reopen the chart to see the other changes"
}

func (errChartChanged) Unwrap() error { return db.ErrChartChanged }

// chartUpdateResult words a refused save for an App method that rebuilds a
// stored chart itself, such as levelling. Its read can be overtaken by any
// save, including the open editor's own, so it does not blame another window.
func chartUpdateResult(c db.Chart, err error) (db.Chart, error) {
	if errors.Is(err, db.ErrChartChanged) {
		return db.Chart{}, errChartUpdateOvertaken{}
	}
	return c, err
}

type errChartUpdateOvertaken struct{}

func (errChartUpdateOvertaken) Error() string {
	return "this chart was saved while it was being updated, so nothing was changed; try again"
}

func (errChartUpdateOvertaken) Unwrap() error { return db.ErrChartChanged }

func (a *App) DeleteChart(id string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	if err := d.CheckChartProject(p.ID, id); err != nil {
		if errors.Is(err, db.ErrNoChart) {
			return nil
		}
		return err
	}
	actor := "unknown"
	if u := a.requireUser(); u != nil {
		actor = u.Username
	}
	return d.DeleteChart(id, db.AuditAction{Actor: actor, Action: "delete_chart", TargetID: id})
}

// LayoutChart asks the chart engine to produce a frontend-ready
// layout. The Svelte renderer reads `engine` and dispatches.
//
// CPM charts are calendar-anchored when the open project has a start
// date: each node additionally carries StartDate/FinishDate computed
// against the project country's work calendar. Projects without a
// start date keep the plain day-offset layout.
func (a *App) LayoutChart(id string) (charts.LayoutResult, error) {
	d := a.requireDB()
	if d == nil {
		return charts.LayoutResult{}, errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return charts.LayoutResult{}, err
	}
	c, err := chartForProject(d, proj.ID, id)
	if err != nil {
		return charts.LayoutResult{}, err
	}
	return layoutChartForProject(d, c, proj)
}

// layoutChartForProject produces a chart layout with the project's calendar
// and resource-capacity context. It is shared by the chart endpoint and
// timeline aggregation so both expose the same scheduled dates.
func layoutChartForProject(d *db.Database, c db.Chart, proj db.Project) (charts.LayoutResult, error) {

	var (
		projectStart time.Time
		isWorkday    kernel.WorkdayFunc
		capacityPlan kernel.ResourceCapacityPlan
		capacityErr  error
		context      string
	)
	if start, ok := parseProjectDate(proj.StartDate); ok && isScheduleKind(c.Kind) {
		projectStart = start
		isWorkday = calendar.For(proj.CountryCode).IsWorkday
		// The dates do not depend on capacity, so the diagram, the timeline
		// and the calendar export go on without it. The result says so, and
		// without a context it does not call the levelling out of date.
		if capacityPlan, capacityErr = resourceCapacityPlan(d, proj.ID); capacityErr != nil {
			log.Printf("layout: %v", capacityErr)
		} else if doc, err := dag.ParseLayered(c.Data); err == nil {
			context = levellingContext(proj, capacityPlan, doc)
		}
	}

	res, err := charts.LayoutWithSchedulePlan(charts.Kind(c.Kind), c.Data, projectStart, isWorkday, capacityPlan, context)
	if err != nil && !errors.Is(err, charts.ErrEngineNotImplemented) {
		return charts.LayoutResult{}, scheduleTooLongErr(err)
	}
	res.Title = c.Title
	res.TimeZone = proj.TimeZone
	res.CapacityUnread = capacityErr != nil
	return res, nil
}

// =========================================================
// Schedule baselines (roadmap item 17)
// =========================================================

// SetScheduleBaseline snapshots the current scheduled state of a CPM
// chart under an optional name. The stored payload is the fully
// scheduled kernel task map (constraints armed, CPM run, dates
// anchored when the project has a start date).
func (a *App) SetScheduleBaseline(chartID, name string) (db.Baseline, error) {
	d := a.requireDB()
	if d == nil {
		return db.Baseline{}, errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return db.Baseline{}, err
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return db.Baseline{}, err
	}
	data, err := scheduledBaselineData(proj, c.Kind, c.Data)
	if err != nil {
		return db.Baseline{}, err
	}
	return d.SaveBaseline(db.Baseline{
		ProjectID: proj.ID,
		ChartID:   chartID,
		Name:      name,
		Data:      data,
	})
}

// scheduledBaselineData schedules a CPM or Gantt chart's tasks and returns
// them as a baseline stores them. decodeBaseline reads the result.
func scheduledBaselineData(proj db.Project, kind, chartData string) (string, error) {
	if !isScheduleKind(kind) {
		return "", errors.New("only a CPM or Gantt chart has a schedule to baseline")
	}
	tasks, err := cpmChartDataToKernelTasks(chartData)
	if err != nil {
		return "", err
	}
	if len(tasks) == 0 {
		return "", errors.New("chart has no tasks to baseline")
	}
	if err := scheduleProjectTasks(proj, tasks); err != nil {
		return "", err
	}
	blob, err := json.Marshal(tasks)
	if err != nil {
		return "", err
	}
	return string(blob), nil
}

// errBaselineIsChart marks a baseline that holds a chart. Promoting a scenario
// stored the copy's chart until 2026-12-29. The dates of the schedule that was
// approved cannot be told from it, because the project's start date or
// calendar may have changed since.
var errBaselineIsChart = errors.New("it was promoted from a scenario by an earlier version of GoPMgr, which did not store the schedule")

// decodeBaseline reads the scheduled tasks that a baseline stores.
func decodeBaseline(data string) (map[string]*kernel.Task, error) {
	baseline := make(map[string]*kernel.Task)
	err := json.Unmarshal([]byte(data), &baseline)
	if err == nil {
		return baseline, nil
	}
	var chart struct {
		Nodes []json.RawMessage `json:"nodes"`
	}
	if json.Unmarshal([]byte(data), &chart) == nil && chart.Nodes != nil {
		return nil, errBaselineIsChart
	}
	return nil, err
}

func (a *App) baselineListScope(chartID string) (*db.Database, string, error) {
	d := a.requireDB()
	if d == nil {
		return nil, "", errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return nil, "", err
	}
	if err := d.CheckChartProject(proj.ID, chartID); err != nil {
		return nil, "", err
	}
	return d, proj.ID, nil
}

// CountScheduleBaselines reports the number of baselines owned by the open project.
func (a *App) CountScheduleBaselines(chartID string) (int, error) {
	d, projectID, err := a.baselineListScope(chartID)
	if err != nil {
		return 0, err
	}
	return d.CountBaselines(projectID, chartID)
}

// ListScheduleBaselineSummaries returns baseline metadata, newest first.
func (a *App) ListScheduleBaselineSummaries(chartID string) ([]db.BaselineSummary, error) {
	d, projectID, err := a.baselineListScope(chartID)
	if err != nil {
		return nil, err
	}
	return d.ListBaselineSummaries(projectID, chartID)
}

// DeleteScheduleBaseline removes a baseline snapshot.
func (a *App) DeleteScheduleBaseline(id string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return err
	}
	if _, err := baselineForProject(d, proj.ID, id); err != nil {
		if errors.Is(err, db.ErrNoBaseline) {
			return nil
		}
		return err
	}
	return d.DeleteBaseline(id)
}

// CompareScheduleBaseline diffs the chart's CURRENT schedule against
// a stored baseline (the newest one when baselineID is empty).
// Returns per-task variances keyed by task ID; an empty map when the
// chart has no baseline yet.
func (a *App) CompareScheduleBaseline(chartID, baselineID string) (map[string]kernel.ScheduleVariance, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return nil, err
	}

	var base db.Baseline
	if baselineID != "" {
		base, err = baselineForProject(d, proj.ID, baselineID)
		if err != nil {
			return nil, err
		}
		if base.ChartID != chartID {
			return nil, db.ErrNoBaseline
		}
	} else {
		base, err = d.NewestBaseline(proj.ID, chartID)
		if errors.Is(err, db.ErrNoBaseline) {
			return map[string]kernel.ScheduleVariance{}, nil
		}
		if err != nil {
			return nil, err
		}
	}

	baseline, err := decodeBaseline(base.Data)
	if errors.Is(err, errBaselineIsChart) {
		return nil, fmt.Errorf("the baseline %q cannot be compared: %w; delete it and promote the scenario copy again", base.Name, err)
	}
	if err != nil {
		return nil, fmt.Errorf("baseline %s is corrupt: %w", base.ID, err)
	}

	current, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return nil, err
	}
	if err := scheduleProjectTasks(proj, current); err != nil {
		return nil, err
	}

	return kernel.CompareSchedules(current, baseline), nil
}

// ComputeScheduleEVM derives earned-value metrics for a CPM chart at
// a status date (YYYY-MM-DD, counted through the end of that day; "" =
// the previous working day). The result names the status date it used. EVM needs the project
// start date to place the status date on the schedule's working-day
// axis, so projects without one get a clear error instead of numbers
// that look right but mean nothing.
func (a *App) ComputeScheduleEVM(chartID, asOfDate string) (kernel.EVMetrics, error) {
	d := a.requireDB()
	if d == nil {
		return kernel.EVMetrics{}, errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return kernel.EVMetrics{}, err
	}
	start, ok := parseProjectDate(proj.StartDate)
	if !ok {
		return kernel.EVMetrics{}, errors.New("earned value needs a project start date (Project Settings)")
	}

	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return kernel.EVMetrics{}, err
	}
	tasks, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return kernel.EVMetrics{}, err
	}
	if len(tasks) == 0 {
		return kernel.EVMetrics{}, errors.New("chart has no tasks")
	}
	if err := scheduleProjectTasks(proj, tasks); err != nil {
		return kernel.EVMetrics{}, err
	}

	asOfDay, statusDate, err := evmStatus(start, asOfDate, time.Now(), calendar.For(proj.CountryCode).IsWorkday)
	if err != nil {
		return kernel.EVMetrics{}, err
	}
	m, err := kernel.ComputeEVM(tasks, asOfDay)
	if err != nil {
		return kernel.EVMetrics{}, err
	}
	m.StatusDate = statusDate
	return m, nil
}

// RunChartMonteCarlo runs probabilistic scheduling for a CPM chart
// using each task's optional DurationEstimate. Tasks without an
// estimate use their deterministic Duration. It waits while another
// heavy task runs, and StopSimulations stops it.
func (a *App) RunChartMonteCarlo(chartID string, iterations int, workers int) (kernel.SimResult, error) {
	if a.requireDB() == nil {
		return kernel.SimResult{}, errors.New("no project open")
	}
	sim, err := a.heavy.enter(heavySimulation, len(chartID), a.ctx, nil)
	if err != nil {
		return kernel.SimResult{}, err
	}
	defer sim.leave()
	run, err := a.simulateChart(sim.ctx, chartID, iterations, workers)
	return run.result, err
}

// chartSimulation is a simulation's result with the project and chart it
// was read from.
type chartSimulation struct {
	project db.Project
	chart   db.Chart
	result  kernel.SimResult
}

// simulateChart loads the chart and simulates it, on as many workers as the
// computer has memory for. The caller has its turn (heavyQueue), so
// that a waiting simulation holds no schedule and only one task counts on
// that memory. It returns no result with an error.
func (a *App) simulateChart(ctx context.Context, chartID string, iterations int, workers int) (chartSimulation, error) {
	d := a.requireDB()
	if d == nil {
		return chartSimulation{}, errors.New("no project open")
	}
	proj, err := d.GetProject()
	if err != nil {
		return chartSimulation{}, err
	}
	memory := memoryLimitFor(capacityMemory())
	if err := memory.admitSimulation(d, chartID, iterations); err != nil {
		return chartSimulation{}, err
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return chartSimulation{}, err
	}
	if c.Kind != string(charts.KindCPM) {
		return chartSimulation{}, fmt.Errorf("monte carlo requires a CPM chart, got %q", c.Kind)
	}
	tasks, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return chartSimulation{}, err
	}
	if len(tasks) == 0 {
		return chartSimulation{}, errors.New("chart has no tasks")
	}
	loaded := db.ChartExtent{Bytes: int64(len(c.Data)), Nodes: len(tasks)}
	for _, t := range tasks {
		loaded.Edges += len(t.Links) + len(t.Precedents)
	}
	workers, err = memory.workersFor(loaded, iterations, workers)
	if err != nil {
		return chartSimulation{}, err
	}
	// Each simulated run schedules as the chart does (owner decision
	// 2026-11-21): date constraints and levelled starts are armed against
	// the project start and calendar, and without a start date they are
	// not applied, as in the schedule itself.
	if start, ok := parseProjectDate(proj.StartDate); ok {
		kernel.ApplyConstraintDates(tasks, start, calendar.For(proj.CountryCode).IsWorkday)
	} else {
		kernel.MarkConstraintsUnapplied(tasks, kernel.ConstraintNoStart)
	}
	// The simulation refuses what scheduling refuses: a constraint or
	// levelled start can put the schedule beyond the kernel's limit, which
	// the simulation's own input checks do not see. Check a copy, so the
	// simulated tasks keep their inputs.
	check := make(map[string]*kernel.Task, len(tasks))
	for id, t := range tasks {
		copied := *t
		check[id] = &copied
	}
	if err := kernel.ScheduleCPM(check); err != nil {
		if errors.Is(err, kernel.ErrSchedulingCycle) {
			return chartSimulation{}, errScheduleCycle
		}
		return chartSimulation{}, scheduleTooLongErr(err)
	}
	result := kernel.RunMonteCarlo(ctx, tasks, iterations, workers)
	if !result.Valid {
		if ctx.Err() != nil {
			return chartSimulation{}, context.Cause(ctx)
		}
		return chartSimulation{}, errors.New(result.Error)
	}
	return chartSimulation{project: proj, chart: c, result: result}, nil
}

// ExportChartMonteCarloRiskReport runs probabilistic scheduling for a CPM
// chart and writes a PDF/A-tagged Monte Carlo risk report to the user's
// private exports folder. StopSimulations stops it until the report is
// ready to be saved.
func (a *App) ExportChartMonteCarloRiskReport(chartID string, iterations int, workers int) (string, error) {
	u := a.requireUser()
	if u == nil || a.requireDB() == nil {
		return "", errors.New("not signed in or no project open")
	}
	sim, err := a.heavy.enter(heavyRiskReport, len(chartID), a.ctx, nil)
	if err != nil {
		return "", err
	}
	defer sim.leave()
	run, err := a.simulateChart(sim.ctx, chartID, iterations, workers)
	if err != nil {
		return "", err
	}
	raw, err := export.GenerateMonteCarloRiskReport(export.MonteCarloRiskReportSpec{
		ProjectName: run.project.Name,
		ChartTitle:  run.chart.Title,
		Result:      run.result,
	})
	if err != nil {
		return "", err
	}
	if sim.ctx.Err() != nil {
		return "", context.Cause(sim.ctx)
	}
	sim.leave() // the save dialog may stay open for any time
	path, err := a.selectExportDestination(
		filepath.Join(u.DataDir, "exports"),
		fmt.Sprintf("Monte-Carlo-Risk-Report-%s-%s.pdf", sanitizeFilename(run.chart.Title), time.Now().UTC().Format("20060102-150405")),
		".pdf", "Export Monte Carlo risk report",
	)
	if err != nil {
		return "", err
	}
	if err := writeNewPrivateExport(path, raw); err != nil {
		return "", err
	}
	return path, nil
}

// LevelResult is the outcome of LevelChartResources: how many tasks were
// given a levelled start (node level_start), plus any tasks whose demand
// could not be fit within resource capacity. Unplaceable tasks are
// returned by ID and by human-readable label so the UI can warn that the
// schedule stays overallocated for them.
type LevelResult struct {
	Pinned          int      `json:"pinned"`
	UnplacedTaskIDs []string `json:"unplaced_task_ids,omitempty"`
	UnplacedLabels  []string `json:"unplaced_labels,omitempty"`
	// SplitLabels names tasks that allowSplitting placed on non-contiguous
	// days (persisted as node WorkSegments and rendered as split Gantt bars).
	SplitLabels []string `json:"split_labels,omitempty"`
	// ConstraintViolationTaskIDs and ConstraintViolationLabels name the
	// tasks whose SNLT, FNLT, MSO or MFO date levelling broke: violated
	// after levelling and not before.
	ConstraintViolationTaskIDs []string `json:"constraint_violation_task_ids,omitempty"`
	ConstraintViolationLabels  []string `json:"constraint_violation_labels,omitempty"`
}

// relativeWorkSegments collapses a split task's absolute working-day offsets
// (kernel WorkDays) into contiguous runs expressed RELATIVE to the task's
// first working day, for persistence on a LayeredNode. Returns nil for a
// non-split task so ordinary contiguous tasks carry no segments.
func relativeWorkSegments(workDays []int) []dag.WorkSegment {
	var segs []dag.WorkSegment
	for _, r := range kernel.DayRuns(workDays) {
		base := float64(workDays[0])
		segs = append(segs, dag.WorkSegment{Start: r.Start - base, End: r.End - base})
	}
	return segs
}

// levelingStrategyFor maps a frontend strategy string to the kernel enum,
// defaulting to least-total-float for empty or unrecognised values so a
// stale or malformed request can never fail the level action.
func levelingStrategyFor(s string) kernel.LevelingStrategy {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case string(kernel.EarliestDeadline):
		return kernel.EarliestDeadline
	default:
		return kernel.LeastTotalFloat
	}
}

// LevelChartResources runs the kernel's serial resource-levelling
// pass on a CPM chart and PERSISTS the result: every task the saved chart
// would otherwise start earlier than levelling placed it gets its levelled
// start, as the day it starts in (node level_start) and the share of that
// day already passed (level_start_fraction; owner decision 2026-11-23); every other task's is cleared, including successors their
// links move as far. Levelling ignores the previous run's levelled starts
// and never changes a constraint (owner decision 2026-11-18). An ALAP task
// levelling places keeps its levelled start, and the ALAP pass leaves it
// there (owner decision 2026-11-23).
// Requires a project start date to express levelled offsets as dates.
//
// Returns a LevelResult with the number of tasks pinned and any tasks
// whose demand could not be fit within capacity (still overallocated).
// A dependency cycle is a hard error; an over-constrained schedule is
// not — the placeable tasks are still pinned and saved, and the
// unplaceable ones are reported for the UI to warn about.
//
// strategy selects the leveling heuristic: "edf" (earliest deadline) or
// "ltf"/"" (least total float, the default). Any other value falls back
// to the default. When priorityCritical is true, critical-path tasks win
// resource contention ahead of floating tasks. When allowSplitting is true,
// a task that can't fit contiguously is interrupted across non-contiguous
// days and its working-day runs are persisted as node WorkSegments (which
// the Gantt renders as split bars).
func (a *App) LevelChartResources(chartID string, strategy string, priorityCritical, allowSplitting bool) (LevelResult, error) {
	scope := a.heavyScope()
	d := scope.db
	if d == nil {
		return LevelResult{}, errors.New("no project open")
	}
	task, err := a.startHeavy(heavyLevelling, inputBytes(chartID, strategy), scope, nil, func(l memoryLimit) error {
		return l.admitChart(d, heavyLevelling, levelCost, chartID)
	})
	if err != nil {
		return LevelResult{}, err
	}
	defer task.leave()
	proj, err := d.GetProject()
	if err != nil {
		return LevelResult{}, err
	}
	start, ok := parseProjectDate(proj.StartDate)
	if !ok {
		return LevelResult{}, errors.New("resource levelling needs a project start date (Project Settings)")
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return LevelResult{}, err
	}

	var doc dagDoc
	if err := json.Unmarshal([]byte(c.Data), &doc); err != nil {
		return LevelResult{}, err
	}

	cal := calendar.For(proj.CountryCode)

	// Baseline pass: the logic and the user's constraints, without any
	// earlier levelled start, anchored for the date comparison below.
	plain, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return LevelResult{}, err
	}
	if len(plain) == 0 {
		return LevelResult{}, errors.New("chart has no tasks")
	}
	for _, t := range plain {
		t.LevelStart = ""
	}
	kernel.ApplyConstraintDates(plain, start, cal.IsWorkday)
	if err := kernel.ScheduleCPM(plain); err != nil {
		if errors.Is(err, kernel.ErrSchedulingCycle) {
			return LevelResult{}, errors.New("chart contains a dependency cycle")
		}
		return LevelResult{}, scheduleTooLongErr(err)
	}
	kernel.AnchorSchedule(plain, start, cal.IsWorkday)

	// Levelling pass on a fresh copy.
	levelled, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return LevelResult{}, err
	}
	kernel.ApplyConstraintDates(levelled, start, cal.IsWorkday)
	capacity, err := resourceCapacityPlan(d, proj.ID)
	if err != nil {
		return LevelResult{}, err
	}
	levelOutcome, levelErr := kernel.LevelResourcesWithOptions(
		levelled, capacity,
		kernel.LevelingOptions{
			Strategy:         levelingStrategyFor(strategy),
			PriorityCritical: priorityCritical,
			AllowSplitting:   allowSplitting,
		})
	if errors.Is(levelErr, kernel.ErrSchedulingCycle) {
		return LevelResult{}, errors.New("chart contains a dependency cycle")
	}
	// ErrLevelingHorizonExceeded is non-fatal: the schedule is levelled as
	// far as capacity allows; the unplaceable tasks are reported below and
	// stay visible to the overallocation badges. Any other unexpected error
	// is surfaced.
	if levelErr != nil && !errors.Is(levelErr, kernel.ErrLevelingHorizonExceeded) {
		return LevelResult{}, scheduleTooLongErr(levelErr)
	}
	kernel.AnchorSchedule(levelled, start, cal.IsWorkday)
	// The levelled starts the saved chart needs: those of the
	// tasks the saved chart would otherwise start earlier than levelling
	// placed them. Successors their links move as far get none.
	keep, ok := kernel.LevelStartsToKeep(levelled)
	if !ok {
		return LevelResult{}, errors.New("chart contains a dependency cycle")
	}

	pinned := 0
	var violated []string
	for i := range doc.Nodes {
		n := &doc.Nodes[i]
		lt, lok := levelled[n.ID]
		pt, pok := plain[n.ID]
		if !lok || !pok {
			continue
		}
		// Persist (or clear) the split working-day runs regardless of the
		// levelled start below, so the Gantt can draw split bars.
		n.WorkSegments = relativeWorkSegments(lt.WorkDays)
		if lt.ConstraintViolated && !pt.ConstraintViolated {
			violated = append(violated, n.ID)
		}
		n.LevelStart, n.LevelStartFraction = "", 0
		if _, keepIt := keep[n.ID]; keepIt {
			// Stored as the day it starts in and the share of that day
			// already passed (owner decision D-STORE, 2026-11-23).
			_, fraction := kernel.SplitDayOffset(lt.ES)
			n.LevelStart, n.LevelStartFraction = lt.StartDate, fraction
			pinned++
		}
	}
	sort.Strings(violated)

	// Record what levelling read, so the editors can warn when the
	// schedule changes before the next levelling (owner decision
	// 2026-11-21). Nothing levelled, nothing to go stale.
	doc.LevelledInputs = ""
	for _, n := range doc.Nodes {
		if n.LevelStart != "" || len(n.WorkSegments) > 0 {
			layered := dag.LayeredDocument{Nodes: doc.Nodes, Edges: doc.Edges}
			doc.LevelledInputs = dag.LevellingInputsDigest(layered, levellingContext(proj, capacity, layered))
			break
		}
	}

	blob, err := json.Marshal(doc)
	if err != nil {
		return LevelResult{}, err
	}
	before := chartCallBytes(c)
	c.Data = string(blob)
	if err := admitMadeChart(heavyLevelling, before, c); err != nil {
		return LevelResult{}, err
	}
	if _, err := chartUpdateResult(d.SaveChart(c)); err != nil {
		return LevelResult{}, err
	}

	labelByID := make(map[string]string, len(doc.Nodes))
	for _, n := range doc.Nodes {
		labelByID[n.ID] = strings.TrimSpace(n.Label)
	}
	labelsFor := func(ids []string) []string {
		if len(ids) == 0 {
			return nil
		}
		out := make([]string, 0, len(ids))
		for _, id := range ids {
			if lbl := labelByID[id]; lbl != "" {
				out = append(out, lbl)
			} else {
				out = append(out, id)
			}
		}
		return out
	}

	out := LevelResult{Pinned: pinned}
	if len(levelOutcome.UnplacedTaskIDs) > 0 {
		out.UnplacedTaskIDs = levelOutcome.UnplacedTaskIDs
		out.UnplacedLabels = labelsFor(levelOutcome.UnplacedTaskIDs)
	}
	out.SplitLabels = labelsFor(levelOutcome.SplitTaskIDs)
	if len(violated) > 0 {
		out.ConstraintViolationTaskIDs = violated
		out.ConstraintViolationLabels = labelsFor(violated)
	}
	return out, nil
}

// SplitLevelingPreview is a read-only projection of what activity splitting
// would achieve on a CPM chart, computed WITHOUT persisting anything.
// Splitting interrupts a task across non-contiguous days; the current
// single-start node model cannot store that, so this preview only reports
// the outcome (which tasks would be split, and whether the result is
// conflict-free) for the user to act on.
type SplitLevelingPreview struct {
	// SplitTaskLabels names the tasks that splitting would interrupt.
	SplitTaskLabels []string `json:"split_task_labels,omitempty"`
	// ResolvesOverallocation is true when the split-levelled schedule has no
	// remaining resource breach.
	ResolvesOverallocation bool `json:"resolves_overallocation"`
	// RemainingOverallocatedResources lists resources still over capacity
	// even with splitting (their single-day demand exceeds supply).
	RemainingOverallocatedResources []string `json:"remaining_overallocated_resources,omitempty"`
}

// PreviewSplitLeveling reports what activity splitting would do to a CPM
// chart's schedule without changing anything on disk. It is the read-only
// counterpart to LevelChartResources: the CPM editor applies levelled
// starts only, so splitting is surfaced there as guidance; the Gantt view
// applies it through LevelChartResources with allowSplitting.
func (a *App) PreviewSplitLeveling(chartID string) (SplitLevelingPreview, error) {
	scope := a.heavyScope()
	d := scope.db
	if d == nil {
		return SplitLevelingPreview{}, errors.New("no project open")
	}
	task, err := a.startHeavy(heavySplitPreview, len(chartID), scope, nil, func(l memoryLimit) error {
		return l.admitChart(d, heavySplitPreview, splitCost, chartID)
	})
	if err != nil {
		return SplitLevelingPreview{}, err
	}
	defer task.leave()
	proj, err := d.GetProject()
	if err != nil {
		return SplitLevelingPreview{}, err
	}
	start, ok := parseProjectDate(proj.StartDate)
	if !ok {
		return SplitLevelingPreview{}, errors.New("resource levelling needs a project start date (Project Settings)")
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return SplitLevelingPreview{}, err
	}

	var doc dagDoc
	if err := json.Unmarshal([]byte(c.Data), &doc); err != nil {
		return SplitLevelingPreview{}, err
	}

	cal := calendar.For(proj.CountryCode)
	tasks, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return SplitLevelingPreview{}, err
	}
	if len(tasks) == 0 {
		return SplitLevelingPreview{}, errors.New("chart has no tasks")
	}
	kernel.ApplyConstraintDates(tasks, start, cal.IsWorkday)
	plan, err := resourceCapacityPlan(d, proj.ID)
	if err != nil {
		return SplitLevelingPreview{}, err
	}
	outcome, err := kernel.LevelResourcesWithOptions(tasks, plan, kernel.LevelingOptions{AllowSplitting: true})
	if errors.Is(err, kernel.ErrSchedulingCycle) {
		return SplitLevelingPreview{}, errors.New("chart contains a dependency cycle")
	}
	// ErrLevelingHorizonExceeded is expected when demand is truly infeasible;
	// the remaining breaches are reported below. Any other error is fatal.
	if err != nil && !errors.Is(err, kernel.ErrLevelingHorizonExceeded) {
		return SplitLevelingPreview{}, scheduleTooLongErr(err)
	}

	labelByID := make(map[string]string, len(doc.Nodes))
	for _, n := range doc.Nodes {
		labelByID[n.ID] = strings.TrimSpace(n.Label)
	}
	preview := SplitLevelingPreview{}
	for _, id := range outcome.SplitTaskIDs {
		if lbl := labelByID[id]; lbl != "" {
			preview.SplitTaskLabels = append(preview.SplitTaskLabels, lbl)
		} else {
			preview.SplitTaskLabels = append(preview.SplitTaskLabels, id)
		}
	}

	// Any resource still over capacity in the split-levelled schedule
	// (DetectOverallocations honours the split WorkDays, so idle days are
	// not counted).
	kernel.DetectOverallocations(tasks, plan, func(b kernel.Overallocation) {
		// One resource's days come together.
		if over := preview.RemainingOverallocatedResources; len(over) == 0 || over[len(over)-1] != b.Resource {
			preview.RemainingOverallocatedResources = append(over, b.Resource)
		}
	})
	preview.ResolvesOverallocation = len(preview.RemainingOverallocatedResources) == 0
	return preview, nil
}

// GenerateResourceHistogram builds (or refreshes) a Bar chart showing
// each resource's per-day demand for a CPM chart's schedule. The
// histogram is a snapshot: regenerate it after editing the schedule.
// The bar chart's config carries {"source_chart_id": ...} so repeated
// generation updates the same chart instead of accumulating copies.
func (a *App) GenerateResourceHistogram(chartID string) (db.Chart, error) {
	scope := a.heavyScope()
	d := scope.db
	if d == nil {
		return db.Chart{}, errors.New("no project open")
	}
	var memory memoryLimit
	var scheduleMemory uint64
	task, err := a.startHeavy(heavyHistogram, len(chartID), scope, nil, func(l memoryLimit) error {
		need, err := l.chartMemory(d, histogramCost, chartID)
		if err != nil {
			return err
		}
		memory, scheduleMemory = l, need
		return l.admitHistogram(need, 0, 0)
	})
	if err != nil {
		return db.Chart{}, err
	}
	defer task.leave()
	proj, err := d.GetProject()
	if err != nil {
		return db.Chart{}, err
	}
	c, err := chartForProject(d, proj.ID, chartID)
	if err != nil {
		return db.Chart{}, err
	}
	tasks, err := cpmChartDataToKernelTasks(c.Data)
	if err != nil {
		return db.Chart{}, err
	}
	if len(tasks) == 0 {
		return db.Chart{}, errors.New("chart has no tasks")
	}
	if err := scheduleProjectTasks(proj, tasks); err != nil {
		return db.Chart{}, err
	}

	values := histogramValues(tasks)
	if err := memory.admitHistogram(scheduleMemory, values, 0); err != nil {
		return db.Chart{}, err
	}
	usage := kernel.ResourceUsage(tasks)
	if len(usage) == 0 {
		return db.Chart{}, errors.New("no resource assignments on this chart")
	}

	// Shared horizon across resources; day labels are real dates when
	// the project is anchored, plain offsets otherwise.
	horizon := 0
	for _, profile := range usage {
		if len(profile) > horizon {
			horizon = len(profile)
		}
	}
	categories := make([]string, horizon)
	if start, ok := parseProjectDate(proj.StartDate); ok {
		categories = kernel.WorkdayDates(start, calendar.For(proj.CountryCode).IsWorkday, horizon)
	} else {
		for i := 0; i < horizon; i++ {
			categories[i] = fmt.Sprintf("Day %d", i+1)
		}
	}

	resources := make([]string, 0, len(usage))
	for r := range usage {
		resources = append(resources, r)
	}
	sort.Strings(resources)

	capacity, err := resourceCapacityPlan(d, proj.ID)
	if err != nil {
		return db.Chart{}, err
	}
	capacityProfiles := kernel.ResourceCapacityProfiles(capacity, resources, horizon)
	text := profileTextBytes(usage) + profileTextBytes(capacityProfiles)
	if err := memory.admitHistogram(scheduleMemory, values, text); err != nil {
		return db.Chart{}, err
	}
	barDoc := struct {
		Title      string                 `json:"title"`
		XLabel     string                 `json:"x_label"`
		YLabel     string                 `json:"y_label"`
		Categories []string               `json:"categories"`
		Series     []chartstats.BarSeries `json:"series"`
	}{
		Title:      "Resource usage — " + c.Title,
		XLabel:     "Day",
		YLabel:     "Units",
		Categories: categories,
	}
	// Every profile covers the shared horizon, so the document uses them as
	// they are. A copy would hold each profile twice (KRN-05).
	for _, r := range resources {
		barDoc.Series = append(barDoc.Series, chartstats.BarSeries{Name: r, Values: usage[r]})
	}
	for _, r := range resources {
		barDoc.Series = append(barDoc.Series, chartstats.BarSeries{
			Name:   r + " capacity",
			Values: capacityProfiles[r],
			Type:   "line",
			Color:  "#94a3b8", // neutral: every other colour is some resource's
			Dashed: true,
		})
	}

	blob, err := json.Marshal(barDoc)
	if err != nil {
		return db.Chart{}, err
	}

	// Reuse the previous histogram for this source chart if present.
	configMarker := fmt.Sprintf(`{"source_chart_id":%q}`, chartID)
	target := db.Chart{
		ProjectID: proj.ID,
		Kind:      string(charts.KindBar),
		Title:     "Resource Histogram — " + c.Title,
		Config:    configMarker,
	}
	// A derived chart is rebuilt from its source, so it replaces whatever
	// version is stored.
	target.ID, target.Version, err = d.FindChartByConfig(proj.ID, target.Kind, configMarker)
	if err != nil && !errors.Is(err, db.ErrNoChart) {
		return db.Chart{}, err
	}
	target.Data = string(blob)
	if err := admitMadeChart(heavyHistogram, 0, target); err != nil {
		return db.Chart{}, err
	}
	return chartSaveResult(d.SaveChart(target))
}

// dagDoc is the minimal layered-document shape LevelChartResources
// round-trips. It must list every persisted node field so the
// re-marshal does not drop data.
type dagDoc struct {
	Nodes []dag.LayeredNode `json:"nodes"`
	Edges []dag.LayeredEdge `json:"edges"`
	// LevelledInputs is dag.LayeredDocument's stored levelling digest;
	// LevelChartResources sets it.
	LevelledInputs string `json:"levelled_inputs,omitempty"`
}

// ImportMSPDIChartWithOptions opens a file dialog for a Microsoft Project Data
// Interchange XML file, after the user has selected the schedule fields to
// preserve, and imports it as a new CPM chart in the open project. If the
// project has no start date yet and the file carries one, the project start
// date is adopted so the imported schedule anchors immediately. The chart
// config contains a durable mapping receipt for later audit and re-import
// decisions.
func (a *App) ImportMSPDIChartWithOptions(options export.MSPDIImportOptions) (db.Chart, error) {
	return a.importMSPDIChartWithPicker(options, func(directory string) (string, error) {
		if a.ctx == nil {
			return "", errors.New("no context (Wails not started)")
		}
		return a.native.openFileDialog(a.ctx, application.OpenFileDialogOptions{
			Title:     "Import project schedule",
			Directory: directory,
			Filters: []application.FileFilter{
				{DisplayName: "Project schedules (*.xml, *.mpp, *.mpx, *.pod)", Pattern: "*.xml;*.mpp;*.mpx;*.pod"},
				{DisplayName: "MS Project XML (*.xml)", Pattern: "*.xml"},
				{DisplayName: "All files", Pattern: "*.*"},
			},
		})
	})
}

type mspdiImportTarget struct {
	db      *db.Database
	epoch   uint64
	dataDir string
}

func (a *App) captureMSPDIImportTarget() mspdiImportTarget {
	a.mu.RLock()
	defer a.mu.RUnlock()
	target := mspdiImportTarget{db: a.db, epoch: a.epoch}
	if a.user != nil {
		target.dataDir = a.user.DataDir
	}
	return target
}

// checkMSPDIImportTargetLocked requires a.mu to be held.
func (a *App) checkMSPDIImportTargetLocked(target mspdiImportTarget) error {
	if a.epoch != target.epoch {
		return errSessionChanged
	}
	if a.db != target.db {
		return errors.New("the open project changed while importing; try again")
	}
	return nil
}

func (a *App) importMSPDIChartWithPicker(options export.MSPDIImportOptions, pick func(string) (string, error)) (db.Chart, error) {
	target := a.captureMSPDIImportTarget()
	if target.db == nil {
		return db.Chart{}, errors.New("no project open")
	}
	path, err := pick(target.dataDir)
	if err != nil {
		return db.Chart{}, err
	}
	if path == "" {
		return db.Chart{}, errors.New("import cancelled")
	}
	return a.importScheduleFileWithOptions(path, options, target)
}

// maxMSPDIImportSize bounds the user-selected MSPDI/.xml chart import file
// GoPMgr will read into memory before parsing. It's a var, not a const, so
// tests can shrink it and prove the LimitReader bound actually holds rather
// than only exercising the early os.Stat-based refusal. The value is
// generous relative to observed MSPDI file sizes rather than tightly
// measured. It bounds the bytes read. It does not bound parser allocation
// for many small elements, and there is no element-count cap
// (docs/testing/mspdi-import-limits.md).
var maxMSPDIImportSize int64 = 64 << 20 // 64 MiB

// mspdiImportError words a refusal for being over the import limits for
// the person importing; other errors pass through unchanged.
func mspdiImportError(err error) error {
	var tooLarge *export.ImportTooLargeError
	if !errors.As(err, &tooLarge) {
		return err
	}
	return &importTooLargeMessage{cause: tooLarge}
}

// importTooLargeMessage is the refusal shown to the user. Its text is only
// the sentence; Unwrap keeps the typed error for callers.
type importTooLargeMessage struct{ cause *export.ImportTooLargeError }

func (m *importTooLargeMessage) Error() string {
	msg := fmt.Sprintf("This schedule has %s %s, more than the %s GoPMgr imports, so nothing was imported. "+
		"The limit stops a very large file from using more memory than this computer can spare.",
		groupDigits(m.cause.Count), m.cause.Element, groupDigits(m.cause.Limit))
	if m.cause.Element != "tasks" {
		msg += " Assignments follow the task limit at two per task, resources at one and links at four, so raising the task limit raises them too."
	}
	return msg + " You can raise the limit in Settings, under Large schedule imports."
}

func (m *importTooLargeMessage) Unwrap() error { return m.cause }

// groupDigits writes a count with comma thousands separators.
func groupDigits(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// mspdiImportTooLargeErr is shared by both size guards below (the fast
// os.Stat check and the io.LimitReader-backed post-read check) so a user
// sees the same actionable message regardless of which one catches it.
func mspdiImportTooLargeErr() error {
	return fmt.Errorf(
		"import file exceeds GoPMgr's %d MiB MSPDI import limit; this is larger "+
			"than any real MSPDI schedule export and was refused rather than read into memory",
		maxMSPDIImportSize>>20)
}

// scheduleTooLongError is kernel.ErrScheduleTooLong worded for the person
// who has to shorten the schedule. The kernel's detail (which task, which
// value) follows the fixed sentence.
type scheduleTooLongError struct{ cause error }

func (e *scheduleTooLongError) Error() string {
	msg := fmt.Sprintf(
		"the schedule is longer than GoPMgr's limit of %d working days (at least 50 years); "+
			"shorten the task durations or lags", kernel.MaxScheduleDays)
	if detail := strings.TrimPrefix(e.cause.Error(), kernel.ErrScheduleTooLong.Error()+": "); detail != e.cause.Error() {
		msg += " (" + detail + ")"
	}
	return msg
}

func (e *scheduleTooLongError) Unwrap() error { return e.cause }

// scheduleTooLongErr rewords err if it is kernel.ErrScheduleTooLong and
// returns any other error unchanged.
func scheduleTooLongErr(err error) error {
	if !errors.Is(err, kernel.ErrScheduleTooLong) {
		return err
	}
	return &scheduleTooLongError{cause: err}
}

// importScheduleFileWithOptions routes an imported project file by
// extension. MS Project XML (MSPDI, *.xml) is parsed directly.
// Binary/serialized formats (.mpp, .pod) and the legacy .mpx text format
// cannot be read in pure Go, so we return a precise, actionable message
// pointing at the universally-supported MS Project XML interchange path
// rather than failing opaquely.
func (a *App) importScheduleFileWithOptions(path string, options export.MSPDIImportOptions, target mspdiImportTarget) (db.Chart, error) {
	a.mu.RLock()
	err := a.checkMSPDIImportTargetLocked(target)
	a.mu.RUnlock()
	if err != nil {
		return db.Chart{}, err
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mpp":
		return db.Chart{}, errors.New(
			"Microsoft Project .mpp is a binary format GoPMgr cannot read directly. " +
				"In Microsoft Project choose File → Save As → \"Microsoft Project XML (*.xml)\", " +
				"then import that .xml here.")
	case ".mpx":
		return db.Chart{}, errors.New(
			"The legacy .mpx format is not supported directly. Re-save it as " +
				"\"Microsoft Project XML (*.xml)\" from Microsoft Project and import the .xml here.")
	case ".pod":
		return db.Chart{}, errors.New(
			"ProjectLibre .pod is a native binary format GoPMgr cannot read directly. " +
				"In ProjectLibre choose File → Save As / Export → \"Microsoft Project XML (*.xml)\", " +
				"then import that .xml here.")
	default:
		// .xml or any other extension: attempt the MSPDI parser (it fails
		// clearly if the content is not MSPDI XML).
		if !a.mspdiActivity.TryRLock() {
			return db.Chart{}, errors.New("an MSPDI capacity measurement is running or waiting to run; wait for it to finish and retry the import")
		}
		defer a.mspdiActivity.RUnlock()

		info, err := os.Stat(path)
		if err != nil {
			return db.Chart{}, err
		}
		if !info.Mode().IsRegular() {
			return db.Chart{}, errors.New(
				"the selected import path is not a regular file; choose a Microsoft " +
					"Project XML (.xml) file exported from your scheduling tool")
		}
		if info.Size() > maxMSPDIImportSize {
			return db.Chart{}, mspdiImportTooLargeErr()
		}
		// What it needs is known once the file has been counted (limits.Admit).
		task, err := a.startHeavy(heavyScheduleImport, inputBytes(path, target.dataDir), heavyScope{db: target.db, epoch: target.epoch}, nil, nil)
		if err != nil {
			return db.Chart{}, err
		}
		defer task.leave()
		f, err := os.Open(path) // #nosec G304 -- user-selected import file; size-checked above.
		if err != nil {
			return db.Chart{}, err
		}
		defer func() { _ = f.Close() }()
		// Bound the actual read regardless of what os.Stat reported above
		// (TOCTOU, or a path whose Stat().Size() doesn't reflect what a
		// read actually returns).
		data, err := io.ReadAll(io.LimitReader(f, maxMSPDIImportSize+1))
		if err != nil {
			return db.Chart{}, err
		}
		if int64(len(data)) > maxMSPDIImportSize {
			return db.Chart{}, mspdiImportTooLargeErr()
		}
		return a.importMSPDIFromBytesWithOptions(data, options, target)
	}
}

func (a *App) importMSPDIFromBytesWithOptions(data []byte, options export.MSPDIImportOptions, target mspdiImportTarget) (db.Chart, error) {
	if target.db == nil {
		return db.Chart{}, errors.New("no project open")
	}
	limits := mspdiLimits(target.dataDir)
	limits.Admit = func(e export.MSPDIExtent) error {
		return memoryLimitFor(capacityMemory()).admit(heavyScheduleImport, importMemory(e, len(data)))
	}
	prepared, err := prepareMSPDIImport(target.db, data, options, limits)

	// Project and session transitions take the write lock. Keep them out
	// from the final identity check through the persistence transaction.
	a.mu.RLock()
	defer a.mu.RUnlock()
	if scopeErr := a.checkMSPDIImportTargetLocked(target); scopeErr != nil {
		return db.Chart{}, scopeErr
	}
	if err != nil {
		return db.Chart{}, err
	}
	return prepared.save(target.db)
}

// importMSPDIInto runs the same preparation and persistence for a synthetic
// capacity sample against its own throwaway project.
func importMSPDIInto(d *db.Database, data []byte, options export.MSPDIImportOptions, limits export.MSPDILimits) (db.Chart, error) {
	prepared, err := prepareMSPDIImport(d, data, options, limits)
	if err != nil {
		return db.Chart{}, err
	}
	return prepared.save(d)
}

type preparedMSPDIImport struct {
	chart            db.Chart
	adoptedStartDate string
	matchesProject   func(db.Project) bool
}

func (p preparedMSPDIImport) save(d *db.Database) (db.Chart, error) {
	if p.matchesProject != nil {
		return d.SaveImportedCPMChart(p.chart, p.adoptedStartDate, p.matchesProject)
	}
	return d.SaveChart(p.chart)
}

// prepareMSPDIImport builds the chart and any start-date update without writing.
func prepareMSPDIImport(d *db.Database, data []byte, options export.MSPDIImportOptions, limits export.MSPDILimits) (preparedMSPDIImport, error) {
	proj, err := d.GetProject()
	if err != nil {
		return preparedMSPDIImport{}, err
	}

	imported, err := export.FromMSPDIWithOptions(data, options, limits)
	if err != nil {
		return preparedMSPDIImport{}, mspdiImportError(err)
	}

	var doc dagDoc
	names := make(map[string]string, len(imported.Tasks))
	for _, t := range imported.Tasks {
		if first, taken := names[t.UID]; taken {
			return preparedMSPDIImport{}, fmt.Errorf("this file was not imported: %q and %q have the same task UID", cmp.Or(first, t.UID), cmp.Or(t.Name, t.UID))
		}
		names[t.UID] = t.Name
		var duration *float64
		if !t.NoDuration {
			duration = &t.DurationDays
		}
		doc.Nodes = append(doc.Nodes, dag.LayeredNode{
			ID:              t.UID,
			Label:           t.Name,
			Duration:        duration,
			Milestone:       t.Milestone,
			PercentComplete: t.PercentComplete,
			Assignments:     t.Assignments,
			Constraint:      string(t.Constraint),
			ConstraintDate:  t.ConstraintDate,
		})
		for _, l := range t.Links {
			doc.Edges = append(doc.Edges, dag.LayeredEdge{
				From:  l.Pred,
				To:    t.UID,
				Label: dag.FormatLinkLabel(l.Type, l.Lag),
			})
		}
	}

	// The project start the chart will be scheduled from: the project's,
	// or the file's when the project has none (adopted below).
	startProj := proj
	if _, ok := parseProjectDate(proj.StartDate); !ok && imported.StartDate != "" {
		startProj.StartDate = imported.StartDate
	}
	levelled := applyImportedLevelingDelays(&doc, &imported, startProj)
	if levelled {
		capacity, err := resourceCapacityPlan(d, proj.ID)
		if err != nil {
			return preparedMSPDIImport{}, fmt.Errorf("this file was not imported: %w", err)
		}
		layered := dag.LayeredDocument{Nodes: doc.Nodes, Edges: doc.Edges}
		doc.LevelledInputs = dag.LevellingInputsDigest(layered, levellingContext(startProj, capacity, layered))
	}

	blob, err := json.Marshal(doc)
	if err != nil {
		return preparedMSPDIImport{}, err
	}
	// Refuse a file whose schedule is beyond the kernel's limit before
	// anything is stored, including the project start date below. Other
	// layout errors (a dependency cycle) are left for the editor, where
	// they can be corrected. Levelled starts count: they are checked on
	// the anchored schedule.
	if err := charts.Validate(charts.KindCPM, string(blob)); errors.Is(err, kernel.ErrScheduleTooLong) {
		return preparedMSPDIImport{}, fmt.Errorf("this file was not imported: %w", scheduleTooLongErr(err))
	}
	if levelled {
		tasks, err := cpmChartDataToKernelTasks(string(blob))
		if err != nil {
			return preparedMSPDIImport{}, err
		}
		if err := scheduleProjectTasks(startProj, tasks); err != nil && !errors.Is(err, errScheduleCycle) {
			return preparedMSPDIImport{}, fmt.Errorf("this file was not imported: %w", err)
		}
	}

	title := imported.Title
	if title == "" {
		title = "Imported Schedule"
	}

	receipt, err := json.Marshal(map[string]any{"mspdi_import_receipt": imported.Receipt})
	if err != nil {
		return preparedMSPDIImport{}, fmt.Errorf("encode MSPDI import receipt: %w", err)
	}
	prepared := preparedMSPDIImport{chart: db.Chart{
		ProjectID: proj.ID,
		Kind:      string(charts.KindCPM),
		Title:     title,
		Data:      string(blob),
		Config:    string(receipt),
	}}
	if err := admitMadeChart(heavyScheduleImport, 0, prepared.chart); err != nil {
		return preparedMSPDIImport{}, err
	}
	if startProj.StartDate != proj.StartDate {
		prepared.adoptedStartDate = startProj.StartDate
	}
	usesLevellingInputs := slices.ContainsFunc(imported.LevelingNetwork, func(task export.ImportedTask) bool {
		return task.LevelingDelay != nil
	})
	checkAdoption := prepared.adoptedStartDate != ""
	if usesLevellingInputs || checkAdoption {
		previousStartDate := proj.StartDate
		expected := projectLevellingAnchor(proj)
		prepared.matchesProject = func(current db.Project) bool {
			return (!checkAdoption || current.StartDate == previousStartDate) &&
				(!usesLevellingInputs || projectLevellingAnchor(current) == expected)
		}
	}
	return prepared, nil
}

// applyImportedLevelingDelays turns the levelling delays read from an MSPDI
// file into levelled starts on doc's nodes (date and share of the day),
// measured on the file's full network (imported.LevelingNetwork) with
// proj's start date and calendar, so the starts are the same whether or
// not links and constraints were imported. Delays it cannot apply (no
// start date, a cycle, an ALAP task, beyond the schedule limit) are
// counted in the receipt. It reports whether any start was set.
func applyImportedLevelingDelays(doc *dagDoc, imported *export.ImportedProject, proj db.Project) bool {
	delays := map[string]kernel.LevelingDelay{}
	tasks := map[string]*kernel.Task{}
	for _, t := range imported.LevelingNetwork {
		tasks[t.UID] = &kernel.Task{ID: t.UID, Duration: t.DurationDays, Milestone: t.Milestone,
			Links: t.Links, Constraint: t.Constraint, ConstraintDate: t.ConstraintDate}
		if t.LevelingDelay != nil {
			delays[t.UID] = *t.LevelingDelay
		}
	}
	if len(delays) == 0 {
		return false
	}
	receipt := &imported.Receipt
	start, ok := parseProjectDate(proj.StartDate)
	if !ok {
		receipt.SkippedLevelingDelays += len(delays)
		receipt.Transformations = append(receipt.Transformations, "levelling delays not applied: the project has no start date")
		return false
	}
	isWorkday := calendar.For(proj.CountryCode).IsWorkday
	kernel.ApplyConstraintDates(tasks, start, isWorkday)
	starts, skipped, ok := kernel.ApplyLevelingDelays(tasks, delays, start, isWorkday)
	if !ok {
		receipt.SkippedLevelingDelays += len(delays)
		receipt.Transformations = append(receipt.Transformations, "levelling delays not applied: the file's links form a cycle")
		return false
	}
	receipt.SkippedLevelingDelays += len(skipped)
	if len(starts) == 0 {
		return false
	}
	// The date of each start's day, as the editors show it.
	last := 0
	for _, at := range starts {
		day, _ := kernel.SplitDayOffset(at)
		last = max(last, day)
	}
	dates := kernel.WorkdayDates(start, isWorkday, last+1)
	for i := range doc.Nodes {
		n := &doc.Nodes[i]
		if at, ok := starts[n.ID]; ok {
			day, fraction := kernel.SplitDayOffset(at)
			n.LevelStart, n.LevelStartFraction = dates[max(day, 0)], fraction
		}
	}
	return true
}

type levellingAnchor struct {
	start    string
	calendar string
}

func projectLevellingAnchor(proj db.Project) levellingAnchor {
	anchor := levellingAnchor{calendar: calendar.For(proj.CountryCode).CountryCode}
	if start, ok := parseProjectDate(proj.StartDate); ok {
		anchor.start = start.Format(kernel.DateLayout)
	}
	return anchor
}

// levellingContext is what resource levelling reads from outside a chart,
// in a canonical form for dag.LevellingInputsDigest: the project start date
// (normalised), the work calendar (calendar.For's country code) and the
// capacity of every resource and calendar the chart's assignments name —
// base capacity, and calendar default, weekly and override capacities.
// Notes, skill tags and resources the chart does not use are left out, so
// editing them does not make levelling look out of date. LevelChartResources
// and the layout path both build it here.
func levellingContext(proj db.Project, plan kernel.ResourceCapacityPlan, doc dag.LayeredDocument) string {
	type calendarCapacity struct {
		Default  float64         `json:"default"`
		Weekly   map[int]float64 `json:"weekly"`
		Override map[int]float64 `json:"overrides"`
	}
	type resourceCapacity struct {
		Base     float64           `json:"base"`
		Calendar *calendarCapacity `json:"calendar"`
	}
	calendarOf := func(key string) *calendarCapacity {
		cal, ok := plan.Calendars[key]
		if !ok {
			return nil
		}
		return &calendarCapacity{cal.DefaultCapacity, cal.WeeklyCapacity, cal.Overrides}
	}
	anchor := projectLevellingAnchor(proj)
	ctx := struct {
		Start     string                       `json:"start"`
		Calendar  string                       `json:"calendar"`
		Default   float64                      `json:"default"`
		Resources map[string]resourceCapacity  `json:"resources"`
		Calendars map[string]*calendarCapacity `json:"calendars"`
	}{
		Start:     anchor.start,
		Calendar:  anchor.calendar,
		Default:   plan.DefaultCapacity,
		Resources: map[string]resourceCapacity{},
		Calendars: map[string]*calendarCapacity{},
	}
	for _, n := range doc.Nodes {
		for _, a := range n.Assignments {
			if a.Resource == "" {
				continue
			}
			ctx.Resources[a.Resource] = resourceCapacity{plan.Capacities[a.Resource], calendarOf(a.Resource)}
			if a.CalendarID != "" {
				ctx.Calendars[a.CalendarID] = calendarOf(a.CalendarID)
			}
		}
	}
	raw, _ := json.Marshal(ctx) // maps of numbers and strings: cannot fail; keys are sorted
	return string(raw)
}
