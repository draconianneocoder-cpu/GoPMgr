// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"gopmgr/internal/charts/itemid"
	"gopmgr/internal/db"
	"gopmgr/internal/kernel"
)

func TestCpmChartDataToKernelTasksPreservesSplitPlanForEVM(t *testing.T) {
	t.Parallel()
	tasks, err := cpmChartDataToKernelTasks(`{
		"nodes": [
			{"id": "P", "label": "Predecessor", "duration": 2},
			{
				"id": "A",
				"label": "Split task",
				"duration": 3,
				"budgeted_cost_minor_units": 30000,
				"work_segments": [
					{"start": 0, "end": 1},
					{"start": 2, "end": 3},
					{"start": 4, "end": 5}
				]
			}
		],
		"edges": [{"from": "P", "to": "A"}]
	}`)
	if err != nil {
		t.Fatalf("cpmChartDataToKernelTasks: %v", err)
	}

	task := tasks["A"]
	if task == nil {
		t.Fatal("task A was not mapped")
		return
	}
	if len(task.PlannedWorkSegments) != 3 {
		t.Fatalf("PlannedWorkSegments = %+v, want 3 persisted segments", task.PlannedWorkSegments)
	}

	kernel.CalculateCPM(tasks)
	if task.ES != 2 {
		t.Fatalf("split task ES = %v, want 2 after predecessor", task.ES)
	}
	got, err := kernel.ComputeEVM(tasks, 3.5)
	if err != nil {
		t.Fatal(err)
	}
	if got.PVMinorUnits != 10000 {
		t.Fatalf("PVMinorUnits during split gap = %d, want 10000", got.PVMinorUnits)
	}
}

func TestCpmChartDataToKernelTasksRejectsOverlappingSplitSegments(t *testing.T) {
	t.Parallel()
	_, err := cpmChartDataToKernelTasks(`{
		"nodes": [{
			"id": "A",
			"duration": 3,
			"work_segments": [
				{"start": 0, "end": 2},
				{"start": 1, "end": 3}
			]
		}]
	}`)
	if err == nil {
		t.Fatal("cpmChartDataToKernelTasks accepted overlapping work_segments")
	}
	if !strings.Contains(err.Error(), `task "A"`) || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("error = %q, want task-scoped overlap explanation", err)
	}
}

func TestLoadCurrentProjectScheduleRejectsInvalidCurrentChart(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "invalid-split.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	project, err := d.UpsertProject(db.Project{ID: "project-1", Name: "Invalid Split"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	_, err = d.SaveChart(db.Chart{
		ProjectID: project.ID,
		Kind:      "cpm",
		Title:     "Current Schedule",
		Data: `{
			"nodes": [{
				"id": "A",
				"duration": 3,
				"work_segments": [
					{"start": 0, "end": 2},
					{"start": 1, "end": 3}
				]
			}]
		}`,
	})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}

	_, err = loadCurrentProjectSchedule(d, project.ID)
	if err == nil {
		t.Fatal("loadCurrentProjectSchedule silently fell back from an invalid current CPM chart")
	}
	if !strings.Contains(err.Error(), "Current Schedule") || !strings.Contains(err.Error(), "overlaps") {
		t.Fatalf("error = %q, want chart title and overlap explanation", err)
	}
}

// A project without a CPM chart takes its schedule from the old tasks table.
// Losing a task's precedents there would shorten the schedule without a sign.
func TestOldTaskTablePrecedents(t *testing.T) {
	t.Parallel()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "old-tasks.gopmgr"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })
	if _, err := d.Conn.Exec(`INSERT INTO tasks (id, title, duration, precedents) VALUES
		('a', 'Design', 2, ''), ('b', 'Build', 3, '["a"]')`); err != nil {
		t.Fatal(err)
	}
	tasks, err := loadCurrentProjectSchedule(d, "no-chart")
	if err != nil {
		t.Fatalf("loadCurrentProjectSchedule: %v", err)
	}
	if got := tasks["a"].Precedents; len(got) != 0 {
		t.Errorf("precedents of a = %v, want none", got)
	}
	if got := tasks["b"].Precedents; len(got) != 1 || got[0] != "a" {
		t.Errorf("precedents of b = %v, want [a]", got)
	}

	if _, err := d.Conn.Exec(`UPDATE tasks SET precedents = '["a"' WHERE id = 'b'`); err != nil {
		t.Fatal(err)
	}
	if tasks, err := loadCurrentProjectSchedule(d, "no-chart"); err == nil || !strings.Contains(err.Error(), `"b"`) {
		t.Errorf("damaged precedents: tasks %v, error %v, want an error that names task b", tasks, err)
	}
}

// The task map keeps one task per ID, so a repeated one would leave a task out
// of earned value, risk and every report without a word.
func TestCpmChartDataToKernelTasksRefusesARepeatedID(t *testing.T) {
	tasks, err := cpmChartDataToKernelTasks(`{"nodes":[{"id":"a","label":"Dig","duration":4},{"id":"a","label":"Pour","duration":5}],"edges":[]}`)
	if tasks != nil || !errors.Is(err, itemid.ErrRepeated) {
		t.Fatalf("tasks, error = %v, %v; want none and itemid.ErrRepeated", tasks, err)
	}
}
