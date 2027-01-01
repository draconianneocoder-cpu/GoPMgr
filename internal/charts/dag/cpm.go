// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package dag

import (
	"errors"
	"strconv"
	"strings"
	"time"

	"gopmgr/internal/kernel"
)

// CPM (Critical Path Method) annotates each node with ES/EF/LS/LF,
// computes Float, and marks IsCritical=true for any node whose float
// is zero. The math lives in internal/kernel, so this file is a thin
// adapter between the LayeredDocument shape (used by the chart layer)
// and the kernel.Task shape (used by the scheduler).
//
// LayoutCPM mutates the input document in place. Date-bearing
// constraints (SNET, SNLT, MSO, FNET, FNLT, MFO) are ignored on this
// un-anchored path and marked unapplied (no_start); use
// LayoutCPMScheduledWithPlan when a project start date is available.
func LayoutCPM(doc LayeredDocument) (Layout, error) {
	tasks, err := scheduleWithoutDates(doc)
	if err != nil {
		return Layout{}, err
	}
	kernel.DetectOverallocations(tasks, kernel.ResourceCapacityPlan{}, nil)
	copyCPMResults(doc, tasks)
	return layoutCPMBoxes(doc)
}

// scheduleWithoutDates runs the CPM passes on a document without a project
// start, so its date constraints do not apply.
func scheduleWithoutDates(doc LayeredDocument) (map[string]*kernel.Task, error) {
	tasks := cpmTasksFromDoc(doc)
	kernel.MarkConstraintsUnapplied(tasks, kernel.ConstraintNoStart)
	return tasks, scheduleCPM(tasks)
}

// CheckSchedule returns the error that LayoutCPM and LayoutGantt give for the
// document, without making a layout.
func CheckSchedule(doc LayeredDocument) error {
	_, err := scheduleWithoutDates(doc)
	return err
}

// LayoutCPMScheduledWithPlan is LayoutCPM with full schedule context:
// date constraints are armed against the project start + work calendar,
// the CPM passes honour them, and every node additionally gets
// calendar-anchored StartDate/FinishDate. isWorkday may be nil (every day
// working); plan carries resource capacities, named resource calendars,
// and per-day capacity overrides.
func LayoutCPMScheduledWithPlan(doc LayeredDocument, projectStart time.Time, isWorkday kernel.WorkdayFunc, plan kernel.ResourceCapacityPlan) (Layout, error) {
	tasks := cpmTasksFromDoc(doc)
	kernel.ApplyConstraintDates(tasks, projectStart, isWorkday)
	if err := scheduleCPM(tasks); err != nil {
		return Layout{}, err
	}
	kernel.DetectOverallocations(tasks, plan, nil)
	kernel.AnchorSchedule(tasks, projectStart, isWorkday)
	copyCPMResults(doc, tasks)
	return layoutCPMBoxes(doc)
}

// layoutCPMBoxes places the boxes and names the link labels the schedule
// could not read.
func layoutCPMBoxes(doc LayeredDocument) (Layout, error) {
	out, err := LayoutLayered(doc, DefaultLayeredOptions())
	if err != nil {
		return Layout{}, err
	}
	for i, e := range doc.Edges { // LayoutLayered keeps the edges in order
		out.Edges[i].UnreadLabel = unreadLabel(e.Label)
	}
	return out, nil
}

// scheduleCPM runs the kernel's CPM passes and restores the working days
// of tasks levelling split (kernel.RebuildSplitDays), so detection and the
// dates see them as levelled. A cyclic network is reported as this
// package's ErrCycle, as it always has been; any other refusal
// (kernel.ErrScheduleTooLong) is returned as the kernel gave it.
func scheduleCPM(tasks map[string]*kernel.Task) error {
	err := kernel.ScheduleCPM(tasks)
	if errors.Is(err, kernel.ErrSchedulingCycle) {
		return ErrCycle
	}
	if err == nil {
		kernel.RebuildSplitDays(tasks)
	}
	return err
}

// cpmTasksFromDoc converts a LayeredDocument into the kernel task
// map: nodes become tasks, edges become typed links (ParseLinkLabel),
// and recognised constraint strings pass through.
func cpmTasksFromDoc(doc LayeredDocument) map[string]*kernel.Task {
	tasks := make(map[string]*kernel.Task, len(doc.Nodes))
	for _, n := range doc.Nodes {
		t := &kernel.Task{
			ID:                     n.ID,
			Title:                  n.Label,
			Duration:               orZero(n.Duration),
			DurationEstimate:       n.DurationEstimate.forKernel(),
			PercentComplete:        n.PercentComplete,
			Milestone:              n.Milestone,
			ActualStart:            n.ActualStart,
			ActualFinish:           n.ActualFinish,
			BudgetedCost:           n.BudgetedCost,
			BudgetedCostMinorUnits: n.BudgetedCostMinorUnits,
			ActualCost:             n.ActualCost,
			ActualCostMinorUnits:   n.ActualCostMinorUnits,
			Assignments:            n.Assignments,
			LevelStart:             n.LevelStart,
			LevelStartFraction:     n.LevelStartFraction,
		}
		for _, seg := range n.WorkSegments {
			t.PlannedWorkSegments = append(t.PlannedWorkSegments, kernel.WorkSegment{Start: seg.Start, End: seg.End})
		}
		switch c := kernel.ConstraintType(strings.ToUpper(strings.TrimSpace(n.Constraint))); {
		case c == kernel.AsLateAsPossible:
			t.Constraint = kernel.AsLateAsPossible
		case kernel.IsDateConstraint(c):
			t.Constraint, t.ConstraintDate = c, n.ConstraintDate
		}
		tasks[n.ID] = t
	}
	for _, e := range doc.Edges {
		if t, ok := tasks[e.To]; ok {
			typ, lag := ParseLinkLabel(e.Label)
			t.Links = append(t.Links, kernel.Link{
				Pred: e.From,
				Type: typ,
				Lag:  lag,
			})
		}
	}
	return tasks
}

// copyCPMResults writes the kernel's outputs back into the shared
// node slice (LayoutCPM's documented in-place mutation).
func copyCPMResults(doc LayeredDocument, tasks map[string]*kernel.Task) {
	for i := range doc.Nodes {
		t, ok := tasks[doc.Nodes[i].ID]
		if !ok {
			continue
		}
		doc.Nodes[i].ES = t.ES
		doc.Nodes[i].EF = t.EF
		doc.Nodes[i].LS = t.LS
		doc.Nodes[i].LF = t.LF
		doc.Nodes[i].Float = t.Float
		doc.Nodes[i].IsCritical = t.IsCritical
		doc.Nodes[i].StartDate = t.StartDate
		doc.Nodes[i].FinishDate = t.FinishDate
		doc.Nodes[i].ConstraintViolated = t.ConstraintViolated
		doc.Nodes[i].ConstraintUnapplied = string(t.ConstraintUnapplied)
		doc.Nodes[i].Overallocated = t.Overallocated
	}
}

// ParseLinkLabel decodes a layered-edge label like "FS", "SS+2",
// "FF-1.5" into a PDM link type and lag (working days; negative =
// lead). The grammar is:
//
//	label  := [type] [sign number]
//	type   := FS | SS | FF | SF   (case-insensitive)
//	sign   := + | -
//
// An empty or unrecognisable label falls back to plain FS with zero
// lag, which matches the historic behaviour of unlabeled edges. A
// bare "+2" / "-1" is FS with that lag.
func ParseLinkLabel(label string) (kernel.LinkType, float64) {
	typ, lag, _ := readLinkLabel(label)
	return typ, lag
}

// unreadLabel is label when ParseLinkLabel falls back because it cannot read
// it, and "" otherwise.
func unreadLabel(label string) string {
	if _, _, ok := readLinkLabel(label); !ok {
		return label
	}
	return ""
}

func readLinkLabel(label string) (typ kernel.LinkType, lag float64, ok bool) {
	s := strings.ToUpper(strings.ReplaceAll(strings.TrimSpace(label), " ", ""))
	if s == "" {
		return kernel.FinishToStart, 0, true
	}

	typ = kernel.FinishToStart
	switch {
	case strings.HasPrefix(s, "FS"):
		s = s[2:]
	case strings.HasPrefix(s, "SS"):
		typ, s = kernel.StartToStart, s[2:]
	case strings.HasPrefix(s, "FF"):
		typ, s = kernel.FinishToFinish, s[2:]
	case strings.HasPrefix(s, "SF"):
		typ, s = kernel.StartToFinish, s[2:]
	}

	if s == "" {
		return typ, 0, true
	}
	if s[0] != '+' && s[0] != '-' {
		// Unrecognised suffix (or a label that never was a link spec,
		// e.g. a free-text annotation): fail soft to FS+0.
		return kernel.FinishToStart, 0, false
	}
	lag, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return kernel.FinishToStart, 0, false
	}
	return typ, lag, true
}

// FormatLinkLabel is ParseLinkLabel's inverse: it renders a typed
// link as an edge label. Plain FS with zero lag yields "" (the
// historic unlabeled-edge form); lag is formatted without trailing
// zeros ("SS+2", "FF-1.5").
func FormatLinkLabel(typ kernel.LinkType, lag float64) string {
	name := string(typ)
	switch typ {
	case kernel.StartToStart, kernel.FinishToFinish, kernel.StartToFinish:
	default:
		name = string(kernel.FinishToStart)
	}
	if lag == 0 {
		if name == string(kernel.FinishToStart) {
			return ""
		}
		return name
	}
	sign := "+"
	if lag < 0 {
		sign = "" // strconv keeps the minus
	}
	return name + sign + strconv.FormatFloat(lag, 'f', -1, 64)
}
