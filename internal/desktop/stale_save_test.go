// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
	"gopmgr/internal/sigma/domain"
	"gopmgr/internal/users"
)

// twoCopies is one project open in two running copies of GoPMgr.
func twoCopies(t *testing.T) (a, b *App) {
	t.Helper()
	root := filepath.Join(t.TempDir(), "root")
	open := func() *App {
		store, err := users.Open(root)
		if err != nil {
			t.Fatal(err)
		}
		app := &App{store: store}
		t.Cleanup(func() { app.shutdown(context.Background()) })
		return app
	}
	a = open()
	if _, err := a.CreateAccount("alice", "Alice", "correct horse battery staple", false); err != nil {
		t.Fatal(err)
	}
	path := mustOpenProject(t, a, "Two copies")
	b = open()
	if _, err := b.Login("alice", "correct horse battery staple"); err != nil {
		t.Fatal(err)
	}
	if _, err := b.OpenProject(path); err != nil {
		t.Fatal(err)
	}
	return a, b
}

// staleCase is one kind of record a screen opens, edits and saves. The
// functions hold the record as the screen does: load gives what it opens, and
// save sends that with one text changed and returns what the screen then
// holds.
type staleCase struct {
	name   string
	load   func(*testing.T, *App) any
	save   func(app *App, opened any, text string) (any, error)
	text   func(any) string
	remove func(*App) error // nil: the record cannot be deleted
}

func staleCaseOf[T any](name string, load func(*App) (T, error), save func(*App, T, string) (T, error), text func(T) string, remove func(*App) error) staleCase {
	return staleCase{
		name: name,
		load: func(t *testing.T, app *App) any {
			t.Helper()
			v, err := load(app)
			if err != nil {
				t.Fatalf("load: %v", err)
			}
			return throughJSON(t, v)
		},
		save:   func(app *App, opened any, s string) (any, error) { return save(app, opened.(T), s) },
		text:   func(v any) string { return text(v.(T)) },
		remove: remove,
	}
}

// throughJSON gives a record as a screen sends it back.
func throughJSON[T any](t *testing.T, v T) T {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var back T
	if err := json.Unmarshal(data, &back); err != nil {
		t.Fatal(err)
	}
	return back
}

func byID[T any](list []T, err error, is func(T) bool) (T, error) {
	var none T
	if err != nil {
		return none, err
	}
	for _, v := range list {
		if is(v) {
			return v, nil
		}
	}
	return none, errors.New("not in the list")
}

// staleCases creates one record of every kind in a.
func staleCases(t *testing.T, a *App) []staleCase {
	t.Helper()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	doc, err := a.NewDocument("status_report", "Report")
	must(err)
	stk, err := a.SaveStakeholder(db.Stakeholder{Name: "Kim"})
	must(err)
	cal, err := a.SaveResourceCalendar(db.ResourceCalendar{Resource: "kim"})
	must(err)
	scn, err := a.SaveScenario(db.Scenario{Name: "What if"})
	must(err)
	chart, err := a.SaveChart(db.Chart{Kind: "cpm", Title: "Plan", Data: "{}", Config: "{}"})
	must(err)
	copied, err := a.BranchScenarioChart(scn.ID, chart.ID, "")
	must(err)
	item, err := a.SaveWorkItem(agile.WorkItem{Title: "Item"})
	must(err)
	sprint, err := a.SaveSprint(agile.Sprint{Name: "Sprint", StartDate: "2026-06-01", EndDate: "2026-06-14"}, nil)
	must(err)
	board, err := a.EnsureDefaultBoard()
	must(err)
	column, err := a.SaveColumn(agile.Column{BoardID: board.Board.ID, Name: "Blocked", OrderIdx: 9}, nil)
	must(err)
	six, err := a.SigmaCreateProject("Line 3", "", "green_belt")
	must(err)

	return []staleCase{
		staleCaseOf("document", func(x *App) (db.Document, error) { return x.GetDocument(doc.ID) },
			func(x *App, d db.Document, s string) (db.Document, error) { d.Title = s; return x.SaveDocument(d) },
			func(d db.Document) string { return d.Title },
			func(x *App) error { return x.DeleteDocument(doc.ID) }),
		staleCaseOf("project", (*App).GetProjectMeta,
			func(x *App, m ProjectMetaWire, s string) (ProjectMetaWire, error) {
				m.Description = s
				return x.UpdateProjectMeta(m)
			},
			func(m ProjectMetaWire) string { return m.Description }, nil),
		staleCaseOf("stakeholder", func(x *App) (db.Stakeholder, error) {
			list, err := x.ListStakeholders("")
			return byID(list, err, func(s db.Stakeholder) bool { return s.ID == stk.ID })
		}, func(x *App, k db.Stakeholder, s string) (db.Stakeholder, error) {
			k.Notes = s
			return x.SaveStakeholder(k)
		},
			func(k db.Stakeholder) string { return k.Notes },
			func(x *App) error { return x.DeleteStakeholder(stk.ID) }),
		staleCaseOf("resource calendar", func(x *App) (db.ResourceCalendar, error) {
			list, err := x.ListResourceCalendars()
			return byID(list, err, func(c db.ResourceCalendar) bool { return c.ID == cal.ID })
		}, func(x *App, c db.ResourceCalendar, s string) (db.ResourceCalendar, error) {
			c.Name = s
			return x.SaveResourceCalendar(c)
		}, func(c db.ResourceCalendar) string { return c.Name },
			func(x *App) error { return x.DeleteResourceCalendar(cal.ID) }),
		staleCaseOf("scenario chart", func(x *App) (db.ScenarioChart, error) { return x.GetScenarioChart(copied.ID) },
			func(x *App, c db.ScenarioChart, s string) (db.ScenarioChart, error) {
				c.Title = s
				return x.SaveScenarioChart(c)
			},
			func(c db.ScenarioChart) string { return c.Title }, nil),
		staleCaseOf("scenario", func(x *App) (db.Scenario, error) { return x.GetScenario(scn.ID) },
			func(x *App, c db.Scenario, s string) (db.Scenario, error) {
				c.Description = s
				return x.SaveScenario(c)
			},
			func(c db.Scenario) string { return c.Description },
			func(x *App) error { return x.DeleteScenario(scn.ID) }),
		staleCaseOf("work item", func(x *App) (agile.WorkItem, error) { return x.GetWorkItem(item.ID) },
			func(x *App, w agile.WorkItem, s string) (agile.WorkItem, error) {
				w.Description = s
				return x.SaveWorkItem(w)
			},
			func(w agile.WorkItem) string { return w.Description },
			func(x *App) error { return x.DeleteWorkItem(item.ID) }),
		staleCaseOf("sprint", func(x *App) (agile.Sprint, error) { return sprintByID(x, sprint.ID) },
			func(x *App, opened agile.Sprint, s string) (agile.Sprint, error) {
				next := opened
				next.Goal = s
				return x.SaveSprint(next, &opened)
			}, func(s agile.Sprint) string { return s.Goal },
			func(x *App) error { return x.DeleteSprint(sprint.ID) }),
		staleCaseOf("board column", func(x *App) (agile.Column, error) {
			b, err := x.EnsureDefaultBoard()
			return byID(b.Columns, err, func(c agile.Column) bool { return c.ID == column.ID })
		}, func(x *App, opened agile.Column, s string) (agile.Column, error) {
			next := opened
			next.Name = s
			return x.SaveColumn(next, &opened)
		}, func(c agile.Column) string { return c.Name },
			func(x *App) error { return x.DeleteColumn(column.ID) }),
		staleCaseOf("project settings", (*App).GetSettings,
			func(x *App, opened db.UserSettings, s string) (db.UserSettings, error) {
				next := opened
				next.CertPath = s
				return x.SaveSettings(next, opened)
			}, func(s db.UserSettings) string { return s.CertPath }, nil),
		staleCaseOf("charter", func(x *App) (domain.Charter, error) { return x.SigmaGetCharter(six.ID) },
			func(x *App, opened domain.Charter, s string) (domain.Charter, error) {
				next := opened
				next.BusinessCase = s
				return x.SigmaSaveCharter(next, opened)
			}, func(c domain.Charter) string { return c.BusinessCase }, nil),
		staleCaseOf("fishbone", func(x *App) (domain.FishboneData, error) { return x.SigmaGetFishbone(six.ID) },
			func(x *App, opened domain.FishboneData, s string) (domain.FishboneData, error) {
				next := opened
				next.ProblemStatement = s
				return x.SigmaSaveFishbone(six.ID, next, opened)
			}, func(f domain.FishboneData) string { return f.ProblemStatement }, nil),
		staleCaseOf("solutions", func(x *App) ([]domain.Solution, error) { return x.SigmaGetSolutions(six.ID) },
			func(x *App, opened []domain.Solution, s string) ([]domain.Solution, error) {
				return x.SigmaSaveSolutions(six.ID, []domain.Solution{{Title: s}}, opened)
			}, func(l []domain.Solution) string {
				if len(l) == 0 {
					return ""
				}
				return l[0].Title
			}, nil),
		staleCaseOf("control plan", func(x *App) ([]domain.ControlPlanItem, error) { return x.SigmaGetControlPlan(six.ID) },
			func(x *App, opened []domain.ControlPlanItem, s string) ([]domain.ControlPlanItem, error) {
				return x.SigmaSaveControlPlan(six.ID, []domain.ControlPlanItem{{Metric: s}}, opened)
			}, func(l []domain.ControlPlanItem) string {
				if len(l) == 0 {
					return ""
				}
				return l[0].Metric
			}, nil),
		staleCaseOf("SIPOC", func(x *App) (domain.SIPOCData, error) { return x.SigmaGetSIPOC(six.ID) },
			func(x *App, opened domain.SIPOCData, s string) (domain.SIPOCData, error) {
				next := opened
				next.ProcessName = s
				return x.SigmaSaveSIPOC(six.ID, next, opened)
			}, func(d domain.SIPOCData) string { return d.ProcessName }, nil),
		staleCaseOf("voice of the customer", func(x *App) (domain.VoCData, error) { return x.SigmaGetVoC(six.ID) },
			func(x *App, opened domain.VoCData, s string) (domain.VoCData, error) {
				next := opened
				next.Entries = []domain.VoCEntry{{CustomerNeed: s}}
				return x.SigmaSaveVoC(six.ID, next, opened)
			}, func(d domain.VoCData) string {
				if len(d.Entries) == 0 {
					return ""
				}
				return d.Entries[0].CustomerNeed
			}, nil),
	}
}

// overwriteSettings saves settings from what is stored now, for tests that are
// not about two copies.
func overwriteSettings(app *App, s db.UserSettings) error {
	base, err := app.GetSettings()
	if err == nil {
		_, err = app.SaveSettings(s, base)
	}
	return err
}

func sprintByID(app *App, id string) (agile.Sprint, error) {
	list, err := app.ListSprints()
	return byID(list, err, func(s agile.Sprint) bool { return s.ID == id })
}

// PROJ-10: a save made from a state that another copy has replaced writes
// nothing, for every record a screen edits. The screens match the two texts.
func TestSaveFromAnOlderStateIsRefused(t *testing.T) {
	t.Parallel()
	a, b := twoCopies(t)
	for _, tc := range staleCases(t, a) {
		t.Run(tc.name, func(t *testing.T) {
			inA, inB := tc.load(t, a), tc.load(t, b)
			inA, err := tc.save(a, inA, "first")
			if err != nil {
				t.Fatalf("save in the first copy: %v", err)
			}
			if _, err := tc.save(b, inB, "second"); !errors.Is(err, db.ErrRecordChanged) ||
				!strings.Contains(err.Error(), "changed in another window") {
				t.Fatalf("save from the older state: err = %v, want ErrRecordChanged", err)
			}
			before := tc.load(t, a)
			if got := tc.text(before); got != "first" {
				t.Fatalf("stored text = %q, want the first copy's", got)
			}

			// What is stored already is no conflict and is not written again.
			if _, err := tc.save(b, inB, "first"); err != nil {
				t.Fatalf("save of the stored content from the older state: %v", err)
			}
			if after := tc.load(t, a); !reflect.DeepEqual(after, before) {
				t.Fatalf("saving the stored content changed the record:\n%+v\n%+v", before, after)
			}

			// A copy's own earlier save is not a conflict.
			if _, err := tc.save(a, inA, "third"); err != nil {
				t.Fatalf("second save in the first copy: %v", err)
			}
			// Overwrite: the same edit, based on what is stored now.
			if _, err := tc.save(b, tc.load(t, b), "second"); err != nil {
				t.Fatalf("save based on the stored state: %v", err)
			}
			if got := tc.text(tc.load(t, a)); got != "second" {
				t.Fatalf("stored text = %q, want the overwrite", got)
			}

			if tc.remove == nil {
				return
			}
			inB = tc.load(t, b)
			if err := tc.remove(a); err != nil {
				t.Fatalf("delete: %v", err)
			}
			if _, err := tc.save(b, inB, "revived"); !errors.Is(err, db.ErrRecordDeleted) ||
				!strings.Contains(err.Error(), "deleted in another window") {
				t.Fatalf("save of a deleted record: err = %v, want ErrRecordDeleted", err)
			}
		})
	}
}

// A save of a stored record that does not say what it was made from is
// refused, not taken as a fresh one.
func TestSaveWithoutAnOpenedStateIsRefused(t *testing.T) {
	t.Parallel()
	app, _ := twoCopies(t)
	stk, err := app.SaveStakeholder(db.Stakeholder{Name: "Kim"})
	if err != nil {
		t.Fatal(err)
	}
	stk.UpdatedAt, stk.Notes = "", "typed"
	if _, err := app.SaveStakeholder(stk); !errors.Is(err, db.ErrRecordChanged) {
		t.Errorf("stakeholder without updated_at: err = %v, want ErrRecordChanged", err)
	}
	sprint, err := app.SaveSprint(agile.Sprint{Name: "Sprint"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	column := agile.Column{}
	if board, err := app.EnsureDefaultBoard(); err != nil {
		t.Fatal(err)
	} else {
		column = board.Columns[0]
	}
	column.Name = "typed"
	if _, err := app.SaveColumn(column, nil); !errors.Is(err, db.ErrRecordChanged) {
		t.Errorf("board column without the opened state: err = %v, want ErrRecordChanged", err)
	}
	sprint.Goal = "typed"
	if _, err := app.SaveSprint(sprint, nil); !errors.Is(err, db.ErrRecordChanged) {
		t.Errorf("sprint without the opened state: err = %v, want ErrRecordChanged", err)
	}
}

// A control for one value leaves what another copy changed meanwhile.
func TestSingleValueControlsKeepOtherChanges(t *testing.T) {
	t.Parallel()
	a, b := twoCopies(t)
	sprint, err := a.SaveSprint(agile.Sprint{Name: "Sprint", StartDate: "2026-06-01", EndDate: "2026-06-14"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	other, err := a.SaveSprint(agile.Sprint{Name: "Next"}, nil)
	if err != nil {
		t.Fatal(err)
	}

	t.Run("overlapping timeline moves", func(t *testing.T) {
		for i := range 40 {
			start, end := []string{"2026-01-02", "2026-01-03"}[i%2], []string{"2026-12-02", "2026-12-03"}[i%2]
			sprintStart, sprintEnd := []string{"2026-05-02", "2026-05-03"}[i%2], []string{"2026-07-02", "2026-07-03"}[i%2]
			moves := []func() error{
				func() error { _, err := a.MoveTimelineEntry("project_start", "", start); return err },
				func() error { _, err := b.MoveTimelineEntry("project_end", "", end); return err },
				func() error { _, err := a.MoveTimelineEntry("sprint_start", sprint.ID, sprintStart); return err },
				func() error { _, err := b.MoveTimelineEntry("sprint_end", sprint.ID, sprintEnd); return err },
			}
			errs := make(chan error, len(moves))
			for _, move := range moves {
				go func() { errs <- move() }()
			}
			for range moves {
				if err := <-errs; err != nil {
					t.Fatal(err)
				}
			}
			meta, err := a.GetProjectMeta()
			if err != nil {
				t.Fatal(err)
			}
			if meta.StartDate != start || meta.EndDate != end {
				t.Fatalf("round %d: project dates = %s to %s, want %s to %s", i, meta.StartDate, meta.EndDate, start, end)
			}
			if got, err := sprintByID(a, sprint.ID); err != nil || got.StartDate != sprintStart || got.EndDate != sprintEnd {
				t.Fatalf("round %d: sprint = %+v (%v), want %s to %s", i, got, err, sprintStart, sprintEnd)
			}
		}
	})

	// The form was opened before the pack switch and the document font
	// changed: neither is its conflict, and it stores neither.
	t.Run("pack switch and settings form", func(t *testing.T) {
		opened, err := b.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		if err := a.SetAgileEnabled(!opened.AgileEnabled); err != nil {
			t.Fatal(err)
		}
		next := opened
		next.ComplianceMode = true
		if _, err := b.SaveSettings(next, opened); err != nil {
			t.Fatalf("settings form: %v", err)
		}
		got, err := a.GetSettings()
		if err != nil {
			t.Fatal(err)
		}
		next.AgileEnabled = !opened.AgileEnabled
		if got != next {
			t.Fatalf("settings = %+v, want compliance mode on and the switch changed", got)
		}
	})

	t.Run("sprint status", func(t *testing.T) {
		opened, err := sprintByID(b, sprint.ID)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := a.ActivateSprint(sprint.ID); err != nil {
			t.Fatal(err)
		}
		if _, err := a.ActivateSprint(other.ID); err != nil { // completes the first
			t.Fatal(err)
		}
		// The editor does not show the status, so it neither conflicts nor
		// takes the sprint back to planning.
		next := opened
		next.Goal = "Ship"
		saved, err := b.SaveSprint(next, &opened)
		if err != nil || saved.Status != agile.SprintComplete || saved.Goal != "Ship" {
			t.Fatalf("editor save = %+v, %v; want the goal and a complete sprint", saved, err)
		}
		if _, err := b.ActivateSprint(sprint.ID); !errors.Is(err, agile.ErrSprintComplete) {
			t.Fatalf("activating a completed sprint: err = %v, want ErrSprintComplete", err)
		}
		if got, err := sprintByID(a, other.ID); err != nil || got.Status != agile.SprintActive {
			t.Fatalf("the active sprint = %+v, %v", got, err)
		}
		if got, err := b.CompleteSprint(other.ID); err != nil || got.Status != agile.SprintComplete {
			t.Fatalf("CompleteSprint = %+v, %v", got, err)
		}
	})

	t.Run("backlog", func(t *testing.T) {
		first, err := a.SaveWorkItem(agile.WorkItem{Title: "First"})
		if err != nil {
			t.Fatal(err)
		}
		second, err := a.SaveWorkItem(agile.WorkItem{Title: "Second"})
		if err != nil {
			t.Fatal(err)
		}
		opened, err := b.GetWorkItem(first.ID)
		if err != nil {
			t.Fatal(err)
		}
		// A new order is not a change to the item an editor has open.
		if err := a.ReorderWorkItems([]string{second.ID, "gone", first.ID}); err != nil {
			t.Fatal(err)
		}
		opened.Description = "typed"
		saved, err := b.SaveWorkItem(opened)
		if err != nil || saved.OrderIdx != 2 {
			t.Fatalf("editor save after a reorder = %+v, %v; want place 2 kept", saved, err)
		}
		assigned, err := a.AssignWorkItemSprint(first.ID, sprint.ID)
		if err != nil || assigned.Description != "typed" || assigned.SprintID != sprint.ID {
			t.Fatalf("AssignWorkItemSprint = %+v, %v", assigned, err)
		}
		if _, err := a.AssignWorkItemSprint(first.ID, "sprint-gone"); !errors.Is(err, agile.ErrNoSprint) {
			t.Fatalf("assigning a missing sprint: err = %v, want ErrNoSprint", err)
		}
		// Deleting the sprint frees the item; an editor opened before must
		// not put the deleted sprint back.
		if err := a.DeleteSprint(sprint.ID); err != nil {
			t.Fatal(err)
		}
		assigned.Points = 3
		if _, err := b.SaveWorkItem(assigned); !errors.Is(err, db.ErrRecordChanged) {
			t.Fatalf("save after the sprint was deleted: err = %v, want ErrRecordChanged", err)
		}
		if err := a.MoveWorkItem(second.ID, "done", 0); err != nil {
			t.Fatal(err)
		}
		if _, err := b.SaveWorkItem(second); err != nil && !errors.Is(err, db.ErrRecordChanged) {
			t.Fatal(err)
		}
		done, err := a.GetWorkItem(second.ID)
		if err != nil || done.State != "done" || done.ClosedAt.IsZero() {
			t.Fatalf("moved item = %+v, %v; want it done", done, err)
		}
		// An editor never decides when the item was closed.
		next := done
		next.Description, next.ClosedAt = "typed", next.ClosedAt.AddDate(1, 0, 0)
		if saved, err := b.SaveWorkItem(next); err != nil || !saved.ClosedAt.Equal(done.ClosedAt) {
			t.Fatalf("editor save of a done item = %+v, %v; want it closed at %v", saved, err, done.ClosedAt)
		}
	})

	t.Run("sigma phase", func(t *testing.T) {
		six, err := a.SigmaCreateProject("Line 3", "", "green_belt")
		if err != nil {
			t.Fatal(err)
		}
		conn := a.requireDB().Conn
		if _, err := conn.Exec(`UPDATE sigma_projects SET phase = 'improve' WHERE id = ?`, six.ID); err != nil {
			t.Fatal(err)
		}
		if err := b.SigmaAdvancePhase(six.ID, "measure", "analyze"); !errors.Is(err, db.ErrRecordChanged) {
			t.Fatalf("advance from a phase already left: err = %v, want ErrRecordChanged", err)
		}
		if err := b.SigmaAdvancePhase(six.ID, "improve", "control"); err != nil {
			t.Fatal(err)
		}
		if got, err := a.SigmaGetProject(six.ID); err != nil || got.Phase != "control" {
			t.Fatalf("project = %+v, %v; want the control phase", got, err)
		}
	})
}

// Lists stored before every row had its own ID (SIG-01) are given IDs when
// they are read, so what a screen opened differs from the stored text. That
// is not another copy's change.
func TestSectionStoredWithoutRowIDsCanBeSaved(t *testing.T) {
	t.Parallel()
	app, _ := twoCopies(t)
	six, err := app.SigmaCreateProject("Line 3", "", "green_belt")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := app.requireDB().Conn.Exec(`INSERT INTO sigma_solutions (id, project_id, data_json) VALUES ('s', ?, '[{"id":"x","title":"A"},{"id":"x","title":"B"},{"title":"C"}]')`, six.ID); err != nil {
		t.Fatal(err)
	}
	opened, err := app.SigmaGetSolutions(six.ID)
	if err != nil {
		t.Fatal(err)
	}
	next := append([]domain.Solution{}, opened...)
	next[1].Title = "B2"
	saved, err := app.SigmaSaveSolutions(six.ID, next, throughJSON(t, opened))
	if err != nil || len(saved) != 3 || saved[1].Title != "B2" {
		t.Fatalf("save = %+v, %v", saved, err)
	}
}

// updated_at names the save a screen's record came from, so every change gets
// a later one, even when the clock has not moved on or was set back.
func TestEveryChangeGetsALaterTimestamp(t *testing.T) {
	t.Parallel()
	app, _ := twoCopies(t)
	conn := app.requireDB().Conn
	future := time.Now().AddDate(1, 0, 0).UTC().Format(time.RFC3339Nano)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	project, err := app.GetProjectMeta()
	must(err)
	sprint, err := app.SaveSprint(agile.Sprint{Name: "Sprint"}, nil)
	must(err)
	item, err := app.SaveWorkItem(agile.WorkItem{Title: "Item"})
	must(err)
	active, err := app.SaveScenario(db.Scenario{Name: "Active", IsActive: true})
	must(err)
	other, err := app.SaveScenario(db.Scenario{Name: "Other"})
	must(err)
	for _, change := range []struct {
		name, table, id string
		run             func() error
	}{
		{"project dates", "project", project.ID, func() error {
			_, err := app.MoveTimelineEntry("project_start", "", "2026-01-02")
			return err
		}},
		{"project settings", "project", project.ID, func() error {
			m, err := app.GetProjectMeta()
			must(err)
			m.Description = "typed"
			_, err = app.UpdateProjectMeta(m)
			return err
		}},
		{"item moved", "agile_work_items", item.ID, func() error { return app.MoveWorkItem(item.ID, "done", 0) }},
		{"item assigned", "agile_work_items", item.ID, func() error {
			_, err := app.AssignWorkItemSprint(item.ID, sprint.ID)
			return err
		}},
		{"item freed from a deleted sprint", "agile_work_items", item.ID, func() error { return app.DeleteSprint(sprint.ID) }},
		{"item edited", "agile_work_items", item.ID, func() error {
			w, err := app.GetWorkItem(item.ID)
			must(err)
			w.Title = "typed"
			_, err = app.SaveWorkItem(w)
			return err
		}},
		{"scenario made inactive", "scenarios", active.ID, func() error {
			s, err := app.GetScenario(other.ID)
			must(err)
			s.IsActive = true
			_, err = app.SaveScenario(s)
			return err
		}},
	} {
		t.Run(change.name, func(t *testing.T) {
			if _, err := conn.Exec(`UPDATE `+change.table+` SET updated_at = ? WHERE id = ?`, future, change.id); err != nil {
				t.Fatal(err)
			}
			if err := change.run(); err != nil {
				t.Fatal(err)
			}
			var text string
			if err := conn.QueryRow(`SELECT updated_at FROM `+change.table+` WHERE id = ?`, change.id).Scan(&text); err != nil {
				t.Fatal(err)
			}
			got, err := time.Parse(time.RFC3339Nano, text)
			if err != nil {
				t.Fatal(err)
			}
			if before, _ := time.Parse(time.RFC3339Nano, future); !got.After(before) {
				t.Fatalf("updated_at = %s, want it after %s", text, future)
			}
		})
	}
}

// The screens tell a deleted record by these exact texts when they read it
// again (NOT_FOUND_TEXTS in frontend/src/lib/stale-save.svelte.ts).
func TestDeletedRecordsAreReportedAsNotFound(t *testing.T) {
	a, _ := twoCopies(t)
	for want, read := range map[string]func(string) error{
		"db: document not found":       func(id string) error { _, err := a.GetDocument(id); return err },
		"db: scenario chart not found": func(id string) error { _, err := a.GetScenarioChart(id); return err },
		"agile: work item not found":   func(id string) error { _, err := a.GetWorkItem(id); return err },
	} {
		if err := read("gone"); err == nil || err.Error() != want {
			t.Errorf("read of a deleted record = %v, want %q", err, want)
		}
	}
}
