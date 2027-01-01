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
	"sort"
	"strings"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/analytics"
	"gopmgr/internal/budget"
	"gopmgr/internal/calendar"
	"gopmgr/internal/charts"
	"gopmgr/internal/charts/dag"
	"gopmgr/internal/charts/itemid"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/kernel"
	"gopmgr/internal/templates"
	"gopmgr/internal/timeline"
	"gopmgr/internal/update"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// =========================================================
// V2.x Foundation Slice — Launchpad / Stakeholders /
// Timeline / Budget / iCal (rickar integration)
// =========================================================

// LaunchpadEvaluate returns the list of seed actions (chart kinds +
// document kinds + agile flags) for a given (industry, methodology)
// pair. The actual decision lives in internal/templates'
// launchpad_seeds.json and is evaluated by that package.
func (a *App) LaunchpadEvaluate(industry, methodology string) ([]string, error) {
	if a.templates == nil {
		return []string{"charter"}, nil
	}
	resp, err := a.templates.Evaluate(a.ctx, templates.SeedRequest{
		Industry:    industry,
		Methodology: methodology,
	})
	if err != nil {
		return nil, err
	}
	return resp.Seeds, nil
}

// CreateProjectFromLaunchpad creates a new .gopmgr file just like
// CreateProject, then applies the seed actions returned by the
// templates engine. The receipts slice records what was created so
// the GUI can show the user a "we set up the following for you" toast.
// LaunchpadResult is the single-object result of CreateProjectFromLaunchpad.
// Returned as one struct (not multiple values) so the Wails bridge marshals
// it to a JS object with named fields, which the frontend reads as
// `res.project` / `res.path` instead of destructuring an array (a null
// array result silently broke project creation in the UI).
type LaunchpadResult struct {
	Project ProjectMetaWire         `json:"project"`
	Seeds   []templates.SeedReceipt `json:"seeds"`
	Path    string                  `json:"path"`
}

// ListCalendarPolicies exposes the calendar package's authoritative policy
// catalogue to Wails clients. Keeping the jurisdiction and IANA time-zone
// pairs in Go prevents onboarding and settings screens from drifting apart.
func (a *App) ListCalendarPolicies() []calendar.Policy {
	return calendar.SupportedPolicies()
}

// newProjectCalendar cleans up the calendar and time zone sent for a new
// project and fills in what is empty: the United States, and the country's
// first time zone. The Wails boundary is checked even though the Launchpad
// offers fixed choices, so that no client can store a time zone that
// contradicts the business-calendar policy.
func newProjectCalendar(countryCode, timeZone string) (country, zone string, err error) {
	country = countryCodeOrDefault(strings.ToUpper(strings.TrimSpace(countryCode)))
	zone = strings.TrimSpace(timeZone)
	if zone == "" {
		zone = calendar.DefaultTimeZone(country)
	}
	if !calendar.ValidTimeZone(country, zone) {
		return "", "", fmt.Errorf("time zone %q is not supported by the %s business-calendar policy", zone, country)
	}
	return country, zone, nil
}

func (a *App) CreateProjectFromLaunchpad(
	name, description, industry, subCategory, methodology, countryCode string,
	timeZone string,
	seeds []string,
) (LaunchpadResult, error) {
	s := a.currentSession()
	user := s.user
	if user == nil {
		return LaunchpadResult{}, errors.New("not signed in")
	}
	if err := a.encryptionReadiness(user.Username); err != nil {
		return LaunchpadResult{}, err
	}
	safe := sanitizeFilename(name)
	if safe == "" {
		return LaunchpadResult{}, errors.New("invalid project name")
	}
	countryCode, timeZone, err := newProjectCalendar(countryCode, timeZone)
	if err != nil {
		return LaunchpadResult{}, err
	}
	dir := filepath.Join(user.DataDir, "projects")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return LaunchpadResult{}, err
	}
	dek, err := a.sessionDEK(s)
	if err != nil {
		return LaunchpadResult{}, err
	}
	defer zeroBytes(dek)

	// Each project gets its own uniquely-named, time-stamped subfolder
	// (same scheme as CreateProject).
	path, err := newProjectPath(dir, safe)
	if err != nil {
		return LaunchpadResult{}, err
	}

	// We close the local handle at the end and rely on OpenProject
	// to install the project as the app's active one, so the flow
	// matches what the user expects after CreateProject.
	d, proj, err := createProjectDatabase(path, dek, db.Project{
		Name:        name,
		Description: description,
		Status:      "planning",
		Phase:       "initiation",
		Owner:       user.Username,
		Industry:    industry,
		SubCategory: subCategory,
		Methodology: methodology,
		CountryCode: countryCode,
		TimeZone:    timeZone,
	})
	if err != nil {
		return LaunchpadResult{}, err
	}
	a.applyGlobalDefaults(d)

	receipts, seedErr := applyLaunchpadSeeds(d, proj.ID, seeds)
	_ = d.Close()

	// Install as the active project now so that dashboard operations
	// (opening charts, documents, etc.) work immediately after creation
	// without requiring a separate OpenProject call from the frontend.
	if _, openErr := a.OpenProject(path); openErr != nil {
		return LaunchpadResult{Project: projectMetaWire(proj), Seeds: receipts, Path: path},
			fmt.Errorf("project created but it could not be opened: %w", openErr)
	}

	// Even on seedErr we keep the project — the user can fix it
	// from the dashboard. Bubble the error up so the GUI shows a
	// notice.
	if seedErr != nil {
		return LaunchpadResult{Project: projectMetaWire(proj), Seeds: receipts, Path: path},
			fmt.Errorf("project created but some starter artifacts were not added: %w", seedErr)
	}
	return LaunchpadResult{Project: projectMetaWire(proj), Seeds: receipts, Path: path}, nil
}

// applyLaunchpadSeeds applies the requested starter artifacts and enables the
// Software-Dev Pack only when every requested seed succeeds.
func applyLaunchpadSeeds(d *db.Database, projectID string, seeds []string) ([]templates.SeedReceipt, error) {
	receipts, seedErr := templates.NewSeeder(d, projectID).Apply(seeds)
	// The wizard's "Starter Artifacts" step defaults kanban/backlog/sprint1
	// to checked for Scrum-ish methodologies, which promises the user an
	// active Software-Dev Pack. Without this, the pack stayed disabled
	// (agile.PackEnabled defaults false) even though the board/backlog/
	// sprint rows were seeded successfully — a stuck, hidden feature the
	// user has to discover a manual toggle for. Only flip it on a clean
	// seedErr == nil: Apply short-circuits on its first error, so a partial
	// failure must not enable a pack around artifacts that didn't all land.
	if seedErr == nil && seedsRequestAgilePack(seeds) {
		if s, err := d.GetSettings(); err != nil {
			seedErr = fmt.Errorf("seeded but could not enable the software-dev pack: %w", err)
		} else {
			s.AgileEnabled = true
			if err := d.SaveSettings(s); err != nil {
				seedErr = fmt.Errorf("seeded but could not enable the software-dev pack: %w", err)
			}
		}
	}
	return receipts, seedErr
}

// seedsRequestAgilePack reports whether the launchpad seed list includes any
// of the Software-Dev Pack starter artifacts (default board, backlog, or
// first sprint), matching the seed names templates.Seeder.applyOne dispatches
// on ("kanban" / "backlog" / "sprint1").
func seedsRequestAgilePack(seeds []string) bool {
	for _, s := range seeds {
		switch s {
		case "kanban", "backlog", "sprint1":
			return true
		}
	}
	return false
}

// ----- Stakeholders -----

func stakeholderForProject(d *db.Database, projectID, stakeholderID string) (db.Stakeholder, error) {
	stakeholder, err := d.GetStakeholder(stakeholderID)
	if err != nil {
		return db.Stakeholder{}, err
	}
	if stakeholder.ProjectID != projectID {
		return db.Stakeholder{}, db.ErrNoStakeholder
	}
	return stakeholder, nil
}

// ListStakeholders returns every stakeholder for the open project,
// optionally filtered by category ("team" / "vendor" / "sponsor" /
// "external").
func (a *App) ListStakeholders(category string) ([]db.Stakeholder, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	return d.ListStakeholders(p.ID, category)
}

// SaveStakeholder upserts a stakeholder. Empty ID creates one.
func (a *App) SaveStakeholder(s db.Stakeholder) (db.Stakeholder, error) {
	d := a.requireDB()
	if d == nil {
		return db.Stakeholder{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Stakeholder{}, err
	}
	if s.ID != "" {
		if _, err := stakeholderForProject(d, p.ID, s.ID); err != nil {
			return db.Stakeholder{}, err
		}
	}
	s.ProjectID = p.ID
	return d.SaveStakeholder(s)
}

// DeleteStakeholder removes a stakeholder.
func (a *App) DeleteStakeholder(id string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	if _, err := stakeholderForProject(d, p.ID, id); err != nil {
		if errors.Is(err, db.ErrNoStakeholder) {
			return nil
		}
		return err
	}
	return d.DeleteStakeholder(id)
}

// ----- Resource calendars -----

func resourceCalendarForProject(d *db.Database, projectID, calendarID string) (db.ResourceCalendar, error) {
	calendar, err := d.GetResourceCalendar(calendarID)
	if err != nil {
		return db.ResourceCalendar{}, err
	}
	if calendar.ProjectID != projectID {
		return db.ResourceCalendar{}, db.ErrNoResourceCalendar
	}
	return calendar, nil
}

// ListResourceCalendars returns every named resource-capacity calendar
// for the open project.
func (a *App) ListResourceCalendars() ([]db.ResourceCalendar, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	return d.ListResourceCalendars(p.ID)
}

// SaveResourceCalendar upserts a resource-capacity calendar for the
// open project. The current project ID always wins over frontend input.
func (a *App) SaveResourceCalendar(c db.ResourceCalendar) (db.ResourceCalendar, error) {
	d := a.requireDB()
	if d == nil {
		return db.ResourceCalendar{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.ResourceCalendar{}, err
	}
	if c.ID != "" {
		if _, err := resourceCalendarForProject(d, p.ID, c.ID); err != nil {
			return db.ResourceCalendar{}, err
		}
	}
	c.ProjectID = p.ID
	return d.SaveResourceCalendar(c)
}

// DeleteResourceCalendar removes a named resource-capacity calendar.
func (a *App) DeleteResourceCalendar(id string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	if _, err := resourceCalendarForProject(d, p.ID, id); err != nil {
		if errors.Is(err, db.ErrNoResourceCalendar) {
			return nil
		}
		return err
	}
	return d.DeleteResourceCalendar(id)
}

// ----- Scenarios / what-if analysis -----

// ListScenarios returns what-if scenario metadata for the open project.
func (a *App) ListScenarios() ([]db.Scenario, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	return d.ListScenarios(p.ID)
}

// GetScenario fetches one scenario by ID for the open project.
func (a *App) GetScenario(id string) (db.Scenario, error) {
	d := a.requireDB()
	if d == nil {
		return db.Scenario{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Scenario{}, err
	}
	s, err := d.GetScenario(id)
	if err != nil {
		return db.Scenario{}, err
	}
	if s.ProjectID != p.ID {
		return db.Scenario{}, db.ErrNoScenario
	}
	return s, nil
}

// SaveScenario upserts scenario metadata for the open project. The
// frontend-supplied project ID is ignored, and an ID of another project's
// scenario is refused, so scenarios cannot be written across project
// boundaries.
func (a *App) SaveScenario(s db.Scenario) (db.Scenario, error) {
	d := a.requireDB()
	if d == nil {
		return db.Scenario{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Scenario{}, err
	}
	if s.ID != "" {
		stored, err := d.GetScenario(s.ID)
		if err != nil {
			return db.Scenario{}, err
		}
		if stored.ProjectID != p.ID {
			return db.Scenario{}, db.ErrNoScenario
		}
	}
	s.ProjectID = p.ID
	return d.SaveScenario(s)
}

// DeleteScenario removes one scenario from the open project.
func (a *App) DeleteScenario(id string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	s, err := d.GetScenario(id)
	if err != nil {
		return err
	}
	if s.ProjectID != p.ID {
		return db.ErrNoScenario
	}
	return d.DeleteScenario(id)
}

// BranchScenarioChart copies a live chart and optional baseline into an
// isolated scenario partition for the open project.
func (a *App) BranchScenarioChart(scenarioID, chartID, baselineID string) (db.ScenarioChart, error) {
	d := a.requireDB()
	if d == nil {
		return db.ScenarioChart{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.ScenarioChart{}, err
	}
	s, err := d.GetScenario(scenarioID)
	if err != nil {
		return db.ScenarioChart{}, err
	}
	if s.ProjectID != p.ID {
		return db.ScenarioChart{}, db.ErrNoScenario
	}
	c, err := chartForProject(d, p.ID, chartID)
	if err != nil {
		return db.ScenarioChart{}, err
	}
	// No editor repairs a copy, so the chart is repaired before it is copied.
	if _, err := dag.ParseLayered(c.Data); errors.Is(err, itemid.ErrRepeated) {
		return db.ScenarioChart{}, fmt.Errorf("chart %q: %w%s", c.Title, err, repairHint(err))
	}
	return d.BranchScenarioChart(scenarioID, chartID, baselineID)
}

// ListScenarioCharts returns summaries of a scenario's isolated chart copies
// in the open project.
func (a *App) ListScenarioCharts(scenarioID string) ([]db.ScenarioChartSummary, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	s, err := d.GetScenario(scenarioID)
	if err != nil {
		return nil, err
	}
	if s.ProjectID != p.ID {
		return nil, db.ErrNoScenario
	}
	return d.ListScenarioCharts(scenarioID)
}

// GetScenarioChart fetches one isolated scenario chart copy in the open
// project.
func (a *App) GetScenarioChart(id string) (db.ScenarioChart, error) {
	d := a.requireDB()
	if d == nil {
		return db.ScenarioChart{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.ScenarioChart{}, err
	}
	c, err := d.GetScenarioChart(id)
	if err != nil {
		return db.ScenarioChart{}, err
	}
	if c.ProjectID != p.ID {
		return db.ScenarioChart{}, db.ErrNoScenarioChart
	}
	return c, nil
}

// SaveScenarioChart updates the editable fields of an isolated scenario
// chart copy in the open project.
func (a *App) SaveScenarioChart(c db.ScenarioChart) (db.ScenarioChart, error) {
	d := a.requireDB()
	if d == nil {
		return db.ScenarioChart{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.ScenarioChart{}, err
	}
	existing, err := d.GetScenarioChart(c.ID)
	if err != nil {
		return db.ScenarioChart{}, err
	}
	if existing.ProjectID != p.ID {
		return db.ScenarioChart{}, db.ErrNoScenarioChart
	}
	if err := checkChartContent(charts.Kind(existing.Kind), &c.Data, &c.Config); err != nil {
		return db.ScenarioChart{}, err
	}
	return d.SaveScenarioChart(c)
}

// repairHint says where a stored chart that repeats an item ID is repaired:
// its editor gives each earlier item its own ID on opening.
func repairHint(err error) string {
	if errors.Is(err, itemid.ErrRepeated) {
		return "; open the chart to give each its own"
	}
	return ""
}

// PromoteScenarioChartToBaseline approves an isolated scenario chart copy
// by saving its schedule as a named baseline on the source chart.
func (a *App) PromoteScenarioChartToBaseline(scenarioChartID, name string) (db.Baseline, error) {
	d := a.requireDB()
	if d == nil {
		return db.Baseline{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return db.Baseline{}, err
	}
	scenarioChart, err := d.GetScenarioChart(scenarioChartID)
	if err != nil {
		return db.Baseline{}, err
	}
	if scenarioChart.ProjectID != p.ID {
		return db.Baseline{}, db.ErrNoScenarioChart
	}
	data, err := scheduledBaselineData(p, scenarioChart.Kind, scenarioChart.Data)
	if err != nil {
		return db.Baseline{}, err
	}
	return d.PromoteScenarioChartToBaseline(scenarioChart, name, data)
}

// CompareScenarioChart diffs an isolated scenario chart copy against the
// baseline snapshot captured with that copy.
func (a *App) CompareScenarioChart(scenarioChartID string) (map[string]kernel.ScheduleVariance, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	scenarioChart, err := d.GetScenarioChart(scenarioChartID)
	if err != nil {
		return nil, err
	}
	if scenarioChart.ProjectID != p.ID {
		return nil, db.ErrNoScenarioChart
	}
	if scenarioChart.BaselineData == "" || scenarioChart.BaselineData == "{}" {
		return map[string]kernel.ScheduleVariance{}, nil
	}
	baseline, err := decodeBaseline(scenarioChart.BaselineData)
	if errors.Is(err, errBaselineIsChart) {
		return nil, fmt.Errorf("this copy's baseline cannot be compared: %w; promote that scenario again and make a new copy with the new baseline", err)
	}
	if err != nil {
		return nil, fmt.Errorf("scenario baseline %s is corrupt: %w", scenarioChart.ID, err)
	}
	current, err := cpmChartDataToKernelTasks(scenarioChart.Data)
	if err != nil {
		return nil, err
	}
	if err := scheduleProjectTasks(p, current); err != nil {
		return nil, err
	}
	return kernel.CompareSchedules(current, baseline), nil
}

// ----- Timeline + Budget -----

var errTimelineSourceMismatch = errors.New("timeline: source id does not match open project")

// BuildTimeline returns the project's chronological event stream
// (project start/end, sprint start/end, deployments).
func (a *App) BuildTimeline() ([]timeline.Entry, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	return buildTimelineFromDB(d)
}

// MoveTimelineEntry updates an editable timeline boundary and returns
// the rebuilt event stream. Only project and sprint date boundaries are
// editable from the Timeline view; deployments remain immutable DORA
// history and must be edited through the deployment log.
func (a *App) MoveTimelineEntry(kind, sourceID, dateISO string) ([]timeline.Entry, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	date, err := normaliseTimelineMoveDate(dateISO)
	if err != nil {
		return nil, err
	}

	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	store := agile.NewStore(d.Conn, p.ID)

	switch timeline.EntryKind(kind) {
	case timeline.KindProjectStart:
		if sourceID != "" && sourceID != p.ID {
			return nil, errTimelineSourceMismatch
		}
		p.StartDate = date
		if err := validateTimelineDateRange(p.StartDate, p.EndDate, "project"); err != nil {
			return nil, err
		}
		if _, err := d.UpsertProject(p); err != nil {
			return nil, err
		}
	case timeline.KindProjectEnd:
		if sourceID != "" && sourceID != p.ID {
			return nil, errTimelineSourceMismatch
		}
		p.EndDate = date
		if err := validateTimelineDateRange(p.StartDate, p.EndDate, "project"); err != nil {
			return nil, err
		}
		if _, err := d.UpsertProject(p); err != nil {
			return nil, err
		}
	case timeline.KindSprintStart, timeline.KindSprintEnd:
		if sourceID == "" {
			return nil, errors.New("timeline: sprint move requires a source id")
		}
		sp, err := store.GetSprint(sourceID)
		if err != nil {
			return nil, err
		}
		if timeline.EntryKind(kind) == timeline.KindSprintStart {
			sp.StartDate = date
		} else {
			sp.EndDate = date
		}
		if err := validateTimelineDateRange(sp.StartDate, sp.EndDate, "sprint"); err != nil {
			return nil, err
		}
		if _, err := store.SaveSprint(sp); err != nil {
			return nil, err
		}
	default:
		return nil, fmt.Errorf("timeline: %s entries are read-only", kind)
	}

	return buildTimelineFromDB(d)
}

func buildTimelineFromDB(d *db.Database) ([]timeline.Entry, error) {
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	store := agile.NewStore(d.Conn, p.ID)
	sprints, err := store.ListSprints()
	if err != nil {
		return nil, err
	}
	deploys, err := store.ListDeployments(time.Time{})
	if err != nil {
		return nil, err
	}
	milestones, err := timelineMilestones(d, p)
	if err != nil {
		return nil, err
	}
	return timeline.Build(p, sprints, deploys, milestones), nil
}

// timelineMilestones gathers every dated milestone source that can be
// represented on the project timeline. Chart milestones are completion events:
// an explicit milestone with non-zero duration uses its scheduled finish date;
// the conventional zero-duration case has identical start and finish dates.
func timelineMilestones(d *db.Database, p db.Project) ([]timeline.Milestone, error) {
	charter, err := projectMilestones(d, p.ID)
	if err != nil {
		return nil, err
	}
	chart, err := chartMilestones(d, p)
	if err != nil {
		return nil, err
	}
	return append(charter, chart...), nil
}

// projectMilestones extracts every Charter document's structured
// "milestones" field (name + target date) for the Timeline view and
// iCal export. A milestone has no persisted row ID of its own inside
// document content, so the returned Milestone.ID is synthesized from
// the document ID and array position, for frontend keying only.
// Malformed content on an individual document is skipped rather than
// failing the whole timeline build, since document content is
// freeform JSON the user can hand-edit.
func projectMilestones(d *db.Database, projectID string) ([]timeline.Milestone, error) {
	// Project Charter is stored as one of two document kinds depending on
	// which template the user picked (Word-style vs. Excel-style); both
	// share the same structured "milestones" schema. Team Charter
	// (KindTeamCharter) is a different document with no milestones field
	// and is intentionally excluded.
	var docs []db.Document
	for _, kind := range []documents.Kind{documents.KindProjectCharterWord, documents.KindProjectCharterExcel} {
		kindDocs, err := d.ListDocuments(projectID, string(kind))
		if err != nil {
			return nil, err
		}
		docs = append(docs, kindDocs...)
	}
	var out []timeline.Milestone
	for _, doc := range docs {
		var content map[string]interface{}
		if err := json.Unmarshal([]byte(doc.Content), &content); err != nil {
			continue
		}
		items, ok := content["milestones"].([]interface{})
		if !ok {
			continue
		}
		for i, item := range items {
			m, ok := item.(map[string]interface{})
			if !ok {
				continue
			}
			name, _ := m["name"].(string)
			date, _ := m["date"].(string)
			if name == "" || date == "" {
				continue
			}
			out = append(out, timeline.Milestone{
				ID:     fmt.Sprintf("%s-%d", doc.ID, i),
				Name:   name,
				Date:   date,
				Source: "charter",
			})
		}
	}
	return out, nil
}

// chartMilestones extracts scheduled milestones from every CPM and Gantt
// chart. A project without a valid start date has no calendar-anchored chart
// dates, so its chart rows are intentionally omitted rather than exposing CPM
// day offsets as timeline dates.
func chartMilestones(d *db.Database, p db.Project) ([]timeline.Milestone, error) {
	if _, ok := parseProjectDate(p.StartDate); !ok {
		return nil, nil
	}
	stored, err := d.ListChartSummaries(p.ID, "")
	if err != nil {
		return nil, err
	}

	var out []timeline.Milestone
	for _, summary := range stored {
		if !isScheduleKind(summary.Kind) {
			continue
		}
		// One at a time, so that only the largest chart needs memory.
		c, err := d.GetChart(summary.ID)
		if errors.Is(err, db.ErrNoChart) {
			continue // deleted meanwhile
		}
		if err != nil {
			return nil, err
		}
		res, err := layoutChartForProject(d, c, p)
		if err != nil {
			return nil, fmt.Errorf("layout timeline milestones of chart %q: %w%s", c.Title, err, repairHint(err))
		}
		var body struct {
			Doc dag.LayeredDocument `json:"doc"`
		}
		if err := json.Unmarshal(res.Body, &body); err != nil {
			return nil, fmt.Errorf("decode timeline milestone chart %q layout: %w", c.ID, err)
		}
		for i, task := range body.Doc.Nodes {
			if !task.Milestone && !task.ZeroLength() {
				continue
			}
			if task.FinishDate == "" {
				continue
			}
			title := task.Label
			if title == "" {
				title = task.ID
			}
			if title == "" {
				title = fmt.Sprintf("Task %d", i+1)
			}
			if c.Title != "" {
				title = c.Title + ": " + title
			}
			out = append(out, timeline.Milestone{
				ID:     fmt.Sprintf("chart:%s:task:%d:%s", c.ID, i, task.ID),
				Name:   title,
				Date:   task.FinishDate,
				Source: "chart",
			})
		}
	}
	return out, nil
}

// isScheduleKind reports whether a chart of this kind is a schedule: its
// milestones belong on the timeline, and it can have a baseline.
func isScheduleKind(chartKind string) bool {
	kind := charts.Kind(chartKind)
	return kind == charts.KindCPM || kind == charts.KindGantt
}

func normaliseTimelineMoveDate(dateISO string) (string, error) {
	t, err := time.Parse("2006-01-02", dateISO)
	if err != nil {
		return "", fmt.Errorf("timeline: date must be YYYY-MM-DD: %w", err)
	}
	return t.Format("2006-01-02"), nil
}

func validateTimelineDateRange(start, end, label string) error {
	if start == "" || end == "" {
		return nil
	}
	startDate, ok := projectCalendarDay(start)
	if !ok {
		return fmt.Errorf("timeline: %s start date %q is invalid", label, start)
	}
	endDate, ok := projectCalendarDay(end)
	if !ok {
		return fmt.Errorf("timeline: %s end date %q is invalid", label, end)
	}
	if endDate.Before(startDate) {
		return fmt.Errorf("timeline: %s end date cannot be before start date", label)
	}
	return nil
}

// ListHolidays returns the holidays between `fromISO` and `toISO`
// for the open project's country.
func (a *App) ListHolidays(fromISO, toISO string) ([]calendar.HolidayEvent, error) {
	d := a.requireDB()
	if d == nil {
		return nil, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return nil, err
	}
	from, err := time.Parse("2006-01-02", fromISO)
	if err != nil {
		return nil, fmt.Errorf("from date: %w", err)
	}
	to, err := time.Parse("2006-01-02", toISO)
	if err != nil {
		return nil, fmt.Errorf("to date: %w", err)
	}
	c := calendar.For(p.CountryCode)
	return c.HolidaysIn(from, to)
}

// ComputeBudget rolls up the project's cost picture from stakeholder
// rates × work-item points + vendor contract values.
func (a *App) ComputeBudget() (BudgetSummaryWire, error) {
	d := a.requireDB()
	if d == nil {
		return BudgetSummaryWire{}, errors.New("no project open")
	}
	p, err := d.GetProject()
	if err != nil {
		return BudgetSummaryWire{}, err
	}
	stakeholders, err := d.ListStakeholders(p.ID, "")
	if err != nil {
		return BudgetSummaryWire{}, err
	}
	store := agile.NewStore(d.Conn, p.ID)
	workItems, err := store.ListWorkItems("", "", "")
	if err != nil {
		return BudgetSummaryWire{}, err
	}
	summary, err := budget.Compute(p, stakeholders, workItems)
	if err != nil {
		return BudgetSummaryWire{}, err
	}
	return budgetSummaryWire(summary, p.CurrencyCode), nil
}

// RunPortfolioAnalytics aggregates a cross-project cost and EVM rollup over every
// readable project in the signed-in user's folder, and counts the projects it
// could not read. The analytics engine
// works in memory and never opens the encrypted files: this method reads each
// project with the session DEK, builds the per-project figures, and passes
// them in.
//
// Committed cost (vendor contracts + estimated labour) remains separate from
// EVM actual cost. EV/PV/AC are included only when the current schedule has a
// project start date, valid acyclic tasks, and cost data. The summary exposes
// coverage counts so a partial rollup cannot masquerade as complete evidence.
func (a *App) RunPortfolioAnalytics() (PortfolioSummaryWire, error) {
	s := a.currentSession()
	user := s.user
	if user == nil {
		return PortfolioSummaryWire{}, errors.New("not signed in")
	}

	dek, err := a.sessionDEK(s)
	if err != nil {
		return PortfolioSummaryWire{}, err
	}
	defer zeroBytes(dek)

	dir := filepath.Join(user.DataDir, "projects")
	entries, err := enumerateProjects(dir)
	if err != nil {
		return PortfolioSummaryWire{}, err
	}

	asOf := time.Now().UTC()
	metrics := make([]analytics.ProjectMetrics, 0, len(entries))
	portfolioCurrency := ""
	unreadable := 0
	for _, e := range entries {
		d, derr := db.OpenEncryptedReadOnly(e.Path, dek)
		if derr != nil {
			unreadable++ // no total includes it, and the summary says so
			continue
		}
		p, perr := d.GetProject()
		if perr != nil {
			_ = d.Close()
			unreadable++
			continue
		}
		currencyCode, currencyErr := db.CanonicalProjectCurrency(p.CurrencyCode)
		if currencyErr != nil {
			_ = d.Close()
			return PortfolioSummaryWire{}, fmt.Errorf("portfolio project %q: %w", e.Name, currencyErr)
		}
		if portfolioCurrency != "" && portfolioCurrency != currencyCode {
			_ = d.Close()
			return PortfolioSummaryWire{}, portfolioMixedCurrencyError(portfolioCurrency, currencyCode)
		}
		portfolioCurrency = currencyCode
		projectMetrics, metricsErr := portfolioProjectMetrics(d, p, e.Name, asOf)
		_ = d.Close()
		if metricsErr != nil {
			return PortfolioSummaryWire{}, fmt.Errorf("portfolio project %q: %w", e.Name, metricsErr)
		}
		metrics = append(metrics, projectMetrics)
	}

	summary, err := analytics.PortfolioRollup(metrics)
	if err != nil {
		return PortfolioSummaryWire{}, err
	}
	// Every project is evaluated against the same UTC reporting date. Using
	// one date avoids cross-region portfolios changing meaning at midnight
	// in different project time zones; country calendars still define which
	// dates count as working days for each schedule.
	summary.AsOfDate = portfolioStatusDate(asOf).Format(kernel.DateLayout)
	wire, err := portfolioSummaryWire(summary, portfolioCurrency)
	if err != nil {
		return PortfolioSummaryWire{}, err
	}
	wire.UnreadableProjectCount = unreadable
	return wire, nil
}

// portfolioMixedCurrencyError prevents exact arithmetic from producing a
// financially false total. Portfolio Analytics has no foreign-exchange model,
// so only one reporting currency can be rolled up at a time.
func portfolioMixedCurrencyError(first, second string) error {
	currencies := []string{first, second}
	sort.Strings(currencies)
	return fmt.Errorf("portfolio analytics cannot combine %s and %s reporting currencies because foreign exchange conversion is not implemented", currencies[0], currencies[1])
}

// Work items did not exist in pre-agile projects. An absent table is empty;
// a present table with missing required columns must return its query error.
func portfolioWorkItems(d *db.Database, projectID string) ([]agile.WorkItem, error) {
	ready, err := d.HasTableColumns("agile_work_items")
	if err != nil {
		return nil, fmt.Errorf("list work items for committed cost: %w", err)
	}
	if !ready {
		return nil, nil
	}
	workItems, err := agile.NewStore(d.Conn, projectID).ListWorkItems("", "", "")
	if err != nil {
		return nil, fmt.Errorf("list work items for committed cost: %w", err)
	}
	return workItems, nil
}

// portfolioProjectMetrics builds the trusted hand-off row for the portfolio rollup.
// It deliberately performs all SQLCipher reads and scheduling in Go so the
// analytics engine remains an ephemeral aggregator, never a second system of
// record. Missing EVM prerequisites leave EVMAvailable false while preserving
// budget and committed-cost totals.
func portfolioProjectMetrics(
	d *db.Database,
	p db.Project,
	fallbackName string,
	asOf time.Time,
) (analytics.ProjectMetrics, error) {
	name := strings.TrimSpace(p.Name)
	if name == "" {
		name = fallbackName
	}
	out := analytics.ProjectMetrics{
		ProjectID:              p.ID,
		Name:                   name,
		BudgetedCost:           p.Budget,
		BudgetedCostMinorUnits: p.BudgetMinorUnits,
	}

	stakeholders, err := d.ListStakeholders(p.ID, "")
	if err != nil {
		return analytics.ProjectMetrics{}, fmt.Errorf("list stakeholders for committed cost: %w", err)
	}
	workItems, err := portfolioWorkItems(d, p.ID)
	if err != nil {
		return analytics.ProjectMetrics{}, err
	}
	committed, err := budget.Compute(p, stakeholders, workItems)
	if err != nil {
		return analytics.ProjectMetrics{}, fmt.Errorf("compute committed cost: %w", err)
	}
	out.CommittedCost = committed.Committed
	out.CommittedCostMinorUnits = committed.CommittedMinorUnits

	evm, ok, err := portfolioScheduleEVM(d, p, asOf)
	if err != nil {
		return analytics.ProjectMetrics{}, fmt.Errorf("compute portfolio EVM: %w", err)
	}
	if !ok {
		return out, nil
	}
	out.ActualCost = evm.AC
	out.EarnedValue = evm.EV
	out.PlannedValue = evm.PV
	out.ActualCostMinorUnits = evm.ACMinorUnits
	out.EarnedValueMinorUnits = evm.EVMinorUnits
	out.PlannedValueMinorUnits = evm.PVMinorUnits
	out.PercentComplete = float64(evm.EVMinorUnits) / float64(evm.BACMinorUnits) * 100
	out.EVMAvailable = true
	return out, nil
}

// portfolioStatusDate is the portfolio's earned-value status date when the
// time is now: the previous calendar day (UTC), counted through its end.
// Projects can use different country calendars, so no single previous
// working day fits them all; for each project the figures equal those
// through its own previous working day
// (docs/review/evm-status-date-owner-decision.md).
func portfolioStatusDate(now time.Time) time.Time {
	now = now.UTC()
	return time.Date(now.Year(), now.Month(), now.Day()-1, 0, 0, 0, 0, time.UTC)
}

// portfolioScheduleEVM returns false for any prerequisite that would make the
// figures incomparable or misleading. The caller records that as unavailable
// coverage instead of silently substituting zero or a stale legacy schedule.
// Computation failures are returned separately so they cannot be mislabeled as
// unavailable coverage.
func portfolioScheduleEVM(
	d *db.Database,
	p db.Project,
	asOf time.Time,
) (kernel.EVMetrics, bool, error) {
	start, ok := parseProjectDate(p.StartDate)
	if !ok {
		return kernel.EVMetrics{}, false, nil
	}
	tasks, err := loadCurrentProjectSchedule(d, p.ID)
	if err != nil {
		return kernel.EVMetrics{}, false, err
	}
	if len(tasks) == 0 {
		return kernel.EVMetrics{}, false, nil
	}
	if err := scheduleProjectTasks(p, tasks); err != nil {
		return kernel.EVMetrics{}, false, nil
	}
	day, ok := kernel.StatusDay(start, portfolioStatusDate(asOf), calendar.For(p.CountryCode).IsWorkday)
	if !ok {
		return kernel.EVMetrics{}, false, nil
	}
	evm, err := kernel.ComputeEVM(tasks, day)
	if err != nil {
		return kernel.EVMetrics{}, false, err
	}
	if evm.BACMinorUnits <= 0 {
		return kernel.EVMetrics{}, false, nil
	}
	return evm, true, nil
}

// ImportDatasetForAnalysis opens a native file picker for a CSV, TSV, TXT,
// JSON, NDJSON or Parquet file and reads its first rows into an in-memory
// Dataset. Returns an empty Dataset (no error) when the user cancels. `.xlsx`
// is not handled here: the Sigma import uses the frontend read-excel-file
// reader.
func (a *App) ImportDatasetForAnalysis() (analytics.Dataset, error) {
	scope := a.heavyScope()
	if a.requireUser() == nil {
		return analytics.Dataset{}, errors.New("not signed in")
	}
	if a.ctx == nil {
		return analytics.Dataset{}, errors.New("no context (Wails not started)")
	}

	path, err := a.native.openFileDialog(a.ctx, application.OpenFileDialogOptions{
		Title:     "Select a data file to analyze",
		Directory: a.userDir(),
		Filters: []application.FileFilter{
			{
				DisplayName: "Data files (*.csv, *.tsv, *.txt, *.json, *.ndjson, *.parquet)",
				Pattern:     "*.csv;*.tsv;*.txt;*.json;*.ndjson;*.parquet",
			},
		},
	})
	if err != nil {
		return analytics.Dataset{}, err
	}
	if path == "" {
		return analytics.Dataset{}, nil // user cancelled the picker
	}
	return a.importDataset(a.ctx, path, scope)
}

// importDataset reads the chosen file when it has its turn (heavyQueue).
func (a *App) importDataset(ctx context.Context, path string, scope heavyScope) (analytics.Dataset, error) {
	task, err := a.startHeavy(heavyTableImport, len(path), scope, nil, func(l memoryLimit) error {
		info, err := os.Stat(path)
		if err != nil {
			return nil // reading it gives the reason
		}
		return l.admit(heavyTableImport, tableMemory(info.Size(), strings.EqualFold(filepath.Ext(path), ".parquet")))
	})
	if err != nil {
		return analytics.Dataset{}, err
	}
	defer task.leave()
	return analytics.ImportTabular(ctx, path)
}

// ----- iCal export -----

// CheckLatestVersion runs the signed-manifest update check. The
// frontend calls this from the Settings panel; the result is a
// Status struct describing whether an update is available.
func (a *App) CheckLatestVersion() (update.Status, error) {
	return update.CheckLatest(a.ctx)
}

// DownloadAndInstallUpdate downloads and SHA-256-verifies the update
// artifact CheckLatest currently reports (re-verifying the signed manifest
// fresh, not trusting any status the frontend may be holding — see
// update.DownloadAndInstall's doc comment), then hands it to the
// platform's own install UX: opens the .dmg in Finder on macOS, or
// launches the NSIS installer as a detached process on Windows.
//
// It does not quit GoPMgr. On Windows the installer cannot overwrite the
// running executable, so the frontend must show the user a confirmation
// and then call QuitToInstallUpdate — kept as a separate step so a failed
// download or launch never quits the app out from under the user.
func (a *App) DownloadAndInstallUpdate() (string, error) {
	user := a.requireUser()
	if user == nil {
		return "", errors.New("not signed in")
	}
	return update.DownloadAndInstall(a.ctx, filepath.Join(user.DataDir, "updates"))
}

// QuitToInstallUpdate quits GoPMgr through the same wailsruntime.Quit path
// as the Quit menu item (main.go) and the OS window-close button, so the
// existing native-close guard's unsaved-work protection applies exactly as
// it does for any other quit trigger. Windows-only in practice — the NSIS
// installer launched by DownloadAndInstallUpdate cannot overwrite a
// running GoPMgr.exe, so the frontend calls this only after the user
// confirms — but harmless to expose on every platform rather than gating
// it behind a runtime.GOOS check the frontend would have to duplicate.
func (a *App) QuitToInstallUpdate() {
	a.native.requestQuit()
}

// ChooseCertFile opens a native file-picker for X.509 certificate
// bundles (.p12 / .pfx). Returns the absolute path the user picked
// or empty string on cancel. Used by SignatureSettings.svelte.
func (a *App) ChooseCertFile() (string, error) {
	if a.requireUser() == nil {
		return "", errors.New("not signed in")
	}
	if a.ctx == nil {
		return "", errors.New("no context (Wails not started)")
	}
	return a.native.openFileDialog(a.ctx, application.OpenFileDialogOptions{
		Title:     "Select signing certificate",
		Directory: a.userDir(),
		Filters: []application.FileFilter{
			{
				DisplayName: "PKCS#12 bundles (*.p12, *.pfx)",
				Pattern:     "*.p12;*.pfx",
			},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
}

// ChooseTSARootCertFile opens a native file picker for PEM-encoded TSA trust
// roots. This is intentionally separate from ChooseCertFile: a signing identity
// contains private key material, while a TSA root is public trust policy.
func (a *App) ChooseTSARootCertFile() (string, error) {
	if a.requireUser() == nil {
		return "", errors.New("not signed in")
	}
	if a.ctx == nil {
		return "", errors.New("no context (Wails not started)")
	}
	return a.native.openFileDialog(a.ctx, application.OpenFileDialogOptions{
		Title:     "Select timestamp authority trust root",
		Directory: a.userDir(),
		Filters: []application.FileFilter{
			{
				DisplayName: "PEM certificates (*.pem, *.crt, *.cer)",
				Pattern:     "*.pem;*.crt;*.cer",
			},
			{DisplayName: "All files", Pattern: "*.*"},
		},
	})
}
