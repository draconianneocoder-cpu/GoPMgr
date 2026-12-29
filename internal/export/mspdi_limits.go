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
	// Admit, if set, is asked about a file that is within the limits before
	// it is decoded, and refuses it by returning an error.
	Admit func(MSPDIExtent) error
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

// MSPDIExtent is how much an MSPDI file asks an import to decode: the number
// of each list element, and the bytes of text in the fields that are kept.
type MSPDIExtent struct {
	Tasks, Links, Resources, Assignments int
	// Text counts the longest resource name once more for each assignment,
	// because the imported chart names the resource in every one.
	Text int64
}

// keptMSPDIFields are the fields of a task, link, resource or assignment
// that mspdiImport decodes. Files carry many more, which cost no memory.
var keptMSPDIFields = map[string]bool{
	"UID": true, "Name": true, "Duration": true, "Milestone": true, "Summary": true, "IsNull": true,
	"PercentComplete": true, "ConstraintType": true, "ConstraintDate": true,
	"LevelingDelay": true, "LevelingDelayFormat": true,
	"PredecessorUID": true, "Type": true, "LinkLag": true,
	"TaskUID": true, "ResourceUID": true, "Units": true,
}

// countMSPDI counts, by streaming and without keeping them, the elements
// xml.Unmarshal would decode into mspdiImport's lists, and their text. It
// matches each by its parent's local name and its own, at any depth, so it
// counts at least as many as Unmarshal decodes (FuzzFromMSPDI checks this)
// and never fewer. At a syntax error it stops and returns what it has
// counted; the parse that follows reports the error.
func countMSPDI(data []byte) MSPDIExtent {
	// One byte per open element, naming only those that matter, so
	// a deeply nested file does not make this keep a string per level.
	const (
		other byte = iota
		tasksEl
		taskEl
		linkEl
		resourcesEl
		resourceEl
		assignmentsEl
		assignmentEl
		keptEl
		resourceNameEl
	)
	codes := map[string]byte{
		"Tasks": tasksEl, "Task": taskEl, "PredecessorLink": linkEl,
		"Resources": resourcesEl, "Resource": resourceEl,
		"Assignments": assignmentsEl, "Assignment": assignmentEl,
	}
	var c MSPDIExtent
	var name, longestName int64 // of resources
	d := xml.NewDecoder(bytes.NewReader(data))
	var stack []byte
	top := func() byte {
		if len(stack) == 0 {
			return other
		}
		return stack[len(stack)-1]
	}
	for {
		tok, err := d.Token()
		if err != nil {
			c.Text += int64(c.Assignments) * longestName
			return c
		}
		switch t := tok.(type) {
		case xml.StartElement:
			parent, field := top(), t.Name.Local
			switch {
			case parent == tasksEl && field == "Task":
				c.Tasks++
			case parent == taskEl && field == "PredecessorLink":
				c.Links++
			case parent == resourcesEl && field == "Resource":
				c.Resources++
			case parent == assignmentsEl && field == "Assignment":
				c.Assignments++
			}
			code := codes[field]
			switch {
			case parent == resourceEl && field == "Name":
				code, name = resourceNameEl, 0
			case (parent == taskEl || parent == linkEl || parent == resourceEl || parent == assignmentEl) && keptMSPDIFields[field]:
				code = keptEl
			}
			stack = append(stack, code)
		case xml.CharData:
			switch top() {
			case resourceNameEl:
				name += int64(len(t))
				longestName = max(longestName, name)
				c.Text += int64(len(t))
			case keptEl:
				c.Text += int64(len(t))
			}
		case xml.EndElement:
			if len(stack) > 0 {
				stack = stack[:len(stack)-1]
			}
		}
	}
}

// check refuses counts over the limits, naming the first list over, and
// then what the caller does not admit.
func (l MSPDILimits) check(c MSPDIExtent) error {
	n := l.TaskLimit()
	for _, x := range []struct {
		element      string
		count, limit int
	}{
		{"tasks", c.Tasks, n},
		{"assignments", c.Assignments, n * MSPDIAssignmentsPerTask},
		{"resources", c.Resources, n},
		{"predecessor links", c.Links, n * MSPDILinksPerTask},
	} {
		if x.count > x.limit {
			return &ImportTooLargeError{Element: x.element, Count: x.count, Limit: x.limit}
		}
	}
	if l.Admit != nil {
		return l.Admit(c)
	}
	return nil
}
