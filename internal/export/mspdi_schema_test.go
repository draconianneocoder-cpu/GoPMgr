// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package export

import (
	"encoding/xml"
	"reflect"
	"testing"
	"time"

	"gopmgr/internal/kernel"
)

// mspdiReader reads an export as another program does, by the types in
// Microsoft's schema: every UID, ID and reference to one is a whole number.
// A text value fails to decode.
type mspdiReader struct {
	ScheduleFromStart string `xml:"ScheduleFromStart"`
	StartDate         string `xml:"StartDate"`
	Tasks             []struct {
		UID   int32  `xml:"UID"`
		ID    int32  `xml:"ID"`
		Name  string `xml:"Name"`
		Links []struct {
			PredecessorUID int32
			LinkLag        int32
			LagFormat      int32
		} `xml:"PredecessorLink"`
	} `xml:"Tasks>Task"`
	Resources []struct {
		UID  int32  `xml:"UID"`
		Name string `xml:"Name"`
	} `xml:"Resources>Resource"`
	Assignments []struct {
		UID, TaskUID, ResourceUID int32
	} `xml:"Assignments>Assignment"`
}

func readMSPDI(t *testing.T, startDate string, tasks map[string]*kernel.Task) mspdiReader {
	t.Helper()
	out, err := toMSPDIAt(time.Date(2026, 6, 1, 8, 0, 0, 0, time.UTC), "Demo", startDate, tasks, nil)
	if err != nil {
		t.Fatal(err)
	}
	var file mspdiReader
	if err := xml.Unmarshal(out, &file); err != nil {
		t.Fatalf("the file does not follow the schema: %v\n%s", err, out)
	}
	return file
}

// The editor gives tasks text IDs ("n_" and a UUID), which the export wrote
// as UIDs until 2026-12-31. Microsoft's schema makes a UID a whole number, so
// a reader that keeps to it cannot tell which tasks the links and assignments
// belong to. "2" came from an earlier import and keeps its number; the others
// take the free numbers around it.
func TestMSPDINumbersTasksResourcesAndAssignments(t *testing.T) {
	const survey, design = "n_019b7a10000070008000000000000001", "n_019b7a10000070008000000000000002"
	file := readMSPDI(t, "2026-06-01", map[string]*kernel.Task{
		survey: {ID: survey, Title: "Survey", Duration: 2, ES: 0, EF: 2,
			Assignments: []kernel.Assignment{{Resource: "alice", Units: 1}, {Resource: "bob", Units: 1}}},
		"2": {ID: "2", Title: "Permit", Duration: 1, ES: 2, EF: 3,
			Links: []kernel.Link{{Pred: survey, Type: kernel.FinishToStart, Lag: 0.5}}},
		// A link to a task that is not in the chart is skipped, as the
		// scheduler skips it: there is no number to write for it.
		design: {ID: design, Title: "Design", Duration: 1, ES: 3, EF: 4, Precedents: []string{"2", "gone"},
			Assignments: []kernel.Assignment{{Resource: "alice", Units: 1}}},
		// Not whole numbers as the schema writes them, or outside its range.
		"007":        {ID: "007", Title: "Leading zeros", ES: 4, EF: 4},
		"0":          {ID: "0", Title: "Project summary number", ES: 5, EF: 5},
		"2147483648": {ID: "2147483648", Title: "Too large", ES: 6, EF: 6},
	})

	got := map[string][]int32{}
	for _, task := range file.Tasks {
		got[task.Name] = []int32{task.UID, task.ID}
		for _, l := range task.Links {
			got[task.Name] = append(got[task.Name], l.PredecessorUID, l.LinkLag, l.LagFormat)
		}
	}
	// UID, row, then for each link its predecessor's UID, the lag in tenths
	// of a minute and its unit (7, days).
	want := map[string][]int32{
		"Survey":                 {5, 1},
		"Permit":                 {2, 2, 5, 2400, 7},
		"Design":                 {6, 3, 2, 0, 7},
		"Project summary number": {1, 5}, "Leading zeros": {3, 4}, "Too large": {4, 6},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("tasks = %v, want %v", got, want)
	}

	resources := map[int32]string{}
	for _, r := range file.Resources {
		resources[r.UID] = r.Name
	}
	if want := map[int32]string{1: "alice", 2: "bob"}; !reflect.DeepEqual(resources, want) {
		t.Errorf("resources = %v, want %v", resources, want)
	}
	var assigned [][3]int32
	for _, a := range file.Assignments {
		assigned = append(assigned, [3]int32{a.UID, a.TaskUID, a.ResourceUID})
	}
	if want := [][3]int32{{1, 5, 1}, {2, 5, 2}, {3, 6, 1}}; !reflect.DeepEqual(assigned, want) {
		t.Errorf("assignments (UID, task, resource) = %v, want %v", assigned, want)
	}
	// Without the flag, a reader takes the project as scheduled back from its
	// finish.
	if file.StartDate != "2026-06-01T08:00:00" || file.ScheduleFromStart != "1" {
		t.Errorf("StartDate = %q, ScheduleFromStart = %q, want 2026-06-01T08:00:00 and 1", file.StartDate, file.ScheduleFromStart)
	}
}

// Moving a task in time must not give it another task's number in the next
// export, or a file updated from it would change the wrong tasks.
func TestMSPDITaskNumbersDoNotFollowTheDates(t *testing.T) {
	numbers := func(aStart, bStart float64) map[string]int32 {
		got := map[string]int32{}
		for _, task := range readMSPDI(t, "", map[string]*kernel.Task{
			"n_a": {ID: "n_a", Title: "A", Duration: 1, ES: aStart, EF: aStart + 1},
			"n_b": {ID: "n_b", Title: "B", Duration: 1, ES: bStart, EF: bStart + 1},
		}).Tasks {
			got[task.Name] = task.UID
		}
		return got
	}
	want := map[string]int32{"A": 1, "B": 2}
	if first, moved := numbers(0, 1), numbers(5, 1); !reflect.DeepEqual(first, want) || !reflect.DeepEqual(moved, want) {
		t.Errorf("numbers = %v, then %v after A moved; want %v both times", first, moved, want)
	}
}
