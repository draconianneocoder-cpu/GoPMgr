// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package export

import (
	"bytes"
	"encoding/xml"
	"fmt"
)

// DefaultMSPDITaskLimit is the most tasks an MSPDI import takes unless the
// user raises it (owner decision 2026-12-01). A parse allocates about
// 2.4 kB per minimal task (docs/testing/mspdi-import-limits.md), so a
// file under the 64 MiB byte cap could otherwise allocate gigabytes.
const DefaultMSPDITaskLimit = 100_000

// MaxMSPDITaskLimit is the highest limit a user can set. A 64 MiB file of
// the smallest tasks holds about 2.3 million, so a higher limit would
// never be reached.
const MaxMSPDITaskLimit = 2_500_000

// MSPDITaskLimitStep is the increment a user raises or lowers the limit by.
const MSPDITaskLimitStep = 50_000

// MSPDIAssignmentsPerTask sets the assignment cap from the task limit
// (owner decision 2026-12-01): a schedule may give each task two
// resources on average, so a 100,000-task file may carry 200,000.
const MSPDIAssignmentsPerTask = 2

// MSPDILinksPerTask sets the predecessor-link cap from the task limit.
// Schedules carry one to three links per task; four leaves room for dense
// networks while a file of ten tasks cannot bring millions of links.
const MSPDILinksPerTask = 4

// MSPDILimits bounds how many elements of each list an MSPDI import
// decodes. The task limit is the one setting; assignments follow it at
// MSPDIAssignmentsPerTask per task, resources one to one, and links at
// MSPDILinksPerTask per task. The zero value means the default.
type MSPDILimits struct {
	Tasks int
}

// TaskLimit returns the task limit in force, never above MaxMSPDITaskLimit.
func (l MSPDILimits) TaskLimit() int {
	switch {
	case l.Tasks <= 0:
		return DefaultMSPDITaskLimit
	case l.Tasks > MaxMSPDITaskLimit:
		return MaxMSPDITaskLimit
	}
	return l.Tasks
}

// ImportTooLargeError refuses an MSPDI file with more of one element than
// the limits allow. Count is the file's full count of that element.
type ImportTooLargeError struct {
	Element string // "tasks", "assignments", "resources" or "predecessor links"
	Count   int
	Limit   int
}

func (e *ImportTooLargeError) Error() string {
	return fmt.Sprintf("this file has %d %s; GoPMgr imports up to %d", e.Count, e.Element, e.Limit)
}

// mspdiCounts is the number of each list element mspdiImport decodes.
type mspdiCounts struct {
	tasks, links, resources, assignments int
}

// countMSPDI counts, by streaming and without keeping them, the elements
// xml.Unmarshal would decode into mspdiImport's lists. It matches each by
// its parent's local name and its own, at any depth, so it counts at least
// as many as Unmarshal decodes (FuzzFromMSPDI checks this) and never fewer.
// At a syntax error it stops and returns what it has counted; the parse
// that follows reports the error.
func countMSPDI(data []byte) mspdiCounts {
	// One byte per open element, naming only the parents that matter, so
	// a deeply nested file does not make this keep a string per level.
	const (
		other byte = iota
		tasksEl
		taskEl
		resourcesEl
		assignmentsEl
	)
	var c mspdiCounts
	d := xml.NewDecoder(bytes.NewReader(data))
	var stack []byte
	for {
		tok, err := d.Token()
		if err != nil {
			return c
		}
		switch t := tok.(type) {
		case xml.StartElement:
			parent := other
			if len(stack) > 0 {
				parent = stack[len(stack)-1]
			}
			name := t.Name.Local
			switch {
			case parent == tasksEl && name == "Task":
				c.tasks++
			case parent == taskEl && name == "PredecessorLink":
				c.links++
			case parent == resourcesEl && name == "Resource":
				c.resources++
			case parent == assignmentsEl && name == "Assignment":
				c.assignments++
			}
			code := other
			switch name {
			case "Tasks":
				code = tasksEl
			case "Task":
				code = taskEl
			case "Resources":
				code = resourcesEl
			case "Assignments":
				code = assignmentsEl
			}
			stack = append(stack, code)
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// check refuses counts over the limits, naming the first list over.
func (l MSPDILimits) check(c mspdiCounts) error {
	n := l.TaskLimit()
	for _, x := range []struct {
		element      string
		count, limit int
	}{
		{"tasks", c.tasks, n},
		{"assignments", c.assignments, n * MSPDIAssignmentsPerTask},
		{"resources", c.resources, n},
		{"predecessor links", c.links, n * MSPDILinksPerTask},
	} {
		if x.count > x.limit {
			return &ImportTooLargeError{Element: x.element, Count: x.count, Limit: x.limit}
		}
	}
	return nil
}
