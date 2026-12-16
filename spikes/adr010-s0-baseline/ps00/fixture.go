// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package ps00 holds the PS-00 automated baseline's synthetic fixtures and
// the independent oracles every measured result is checked against.
//
// The oracles are written from the definitions in the OWN-10 plan and the
// kernel's documented contracts, not from the production code: a
// forward-pass scheduler for typed links with lag, and an interval sweep
// for the D-TIME overallocation rule. They cover only what these fixtures
// contain (no calendars beyond working-day offsets, no constraints, no
// split days, default capacity 1).
package ps00

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"math/rand/v2"
)

// Seed is the S0 seed the OWN-10 plan names for the synthetic cohort.
const Seed = 20261024

// StreamLength is the number of tasks in each parallel workstream.
const StreamLength = 100

// Spine bounds. Every task off the spine has a duration of at most
// MaxDuration and every link a lag of at most MaxLag, so no path off the
// spine can finish later than StreamLength*(MaxDuration+MaxLag) = 2,300
// working days. The spine is StreamLength serial finish-to-start tasks of
// SpineDuration days, finishing on day 2,500, so it is the only critical
// path by construction.
const (
	MaxDuration   = 20
	MaxLag        = 3
	SpineDuration = 25
	SpineResource = "SPINE"
)

// Cohort names a fixture generator.
type Cohort string

const (
	// S0v2 is the S0 task shape (owner decision 2026-12-16) in parallel
	// workstreams, so T2 and T3 fit inside the 18,250-working-day limit.
	S0v2 Cohort = "s0v2"
	// S0v2PartDay is S0v2 with durations in eighths of a day and half or
	// full assignment units, so resource checks take the part-day (D-TIME)
	// interval path. It is the part-day half of the plan's split- and
	// calendar-heavy cohort; split days and resource calendars are not in
	// it yet.
	S0v2PartDay Cohort = "s0v2-partday"
)

// Cohorts lists the generators in the order a run measures them.
func Cohorts() []Cohort { return []Cohort{S0v2, S0v2PartDay} }

// Link is one predecessor link as the oracle reads it.
type Link struct {
	Pred string
	Type string // "FS", "SS" or "FF"
	Lag  float64
}

// Assignment is one resource assignment.
type Assignment struct {
	Resource string  `json:"resource"`
	Units    float64 `json:"units"`
}

// Task is one fixture task. Index order is a topological order: every
// link points to an earlier task.
type Task struct {
	ID          string
	Label       string
	Duration    float64
	Milestone   bool
	Assignments []Assignment
	Links       []Link
	Spine       bool
}

// Fixture is one generated schedule plus the chart JSON it is stored as.
type Fixture struct {
	Cohort    Cohort
	Tasks     []Task
	ChartJSON string
	Digest    string // SHA-256 of ChartJSON
}

var words = []string{"survey", "design", "procure", "install", "commission", "inspect", "review", "approve", "fabricate", "test", "pour", "frame", "wire", "paint", "hand over"}

// Generate builds n tasks (n a positive multiple of StreamLength) for a
// cohort. Task i belongs to stream i mod (n/StreamLength) at position
// i div (n/StreamLength); stream 0 is the spine.
func Generate(cohort Cohort, n int) (Fixture, error) {
	if n <= 0 || n%StreamLength != 0 {
		return Fixture{}, fmt.Errorf("task count %d is not a positive multiple of %d", n, StreamLength)
	}
	partDay := false
	switch cohort {
	case S0v2:
	case S0v2PartDay:
		partDay = true
	default:
		return Fixture{}, fmt.Errorf("unknown cohort %q", cohort)
	}
	streams := n / StreamLength
	r := rand.New(rand.NewPCG(Seed, Seed^0x9e3779b97f4a7c15))
	tasks := make([]Task, n)
	for i := range n {
		pos := i / streams
		t := Task{ID: fmt.Sprintf("T%06d", i)}
		t.Label = fmt.Sprintf("Activity %d %s %s", i, words[r.IntN(len(words))], words[r.IntN(len(words))])
		if i%streams == 0 {
			t.Spine = true
			t.Duration = SpineDuration
			t.Assignments = []Assignment{{Resource: SpineResource, Units: 1}}
			if pos > 0 {
				t.Links = []Link{{Pred: tasks[i-streams].ID, Type: "FS"}}
			}
			tasks[i] = t
			continue
		}
		if partDay {
			t.Duration = float64(1+r.IntN(MaxDuration*8)) / 8
		} else {
			t.Duration = float64(1 + r.IntN(MaxDuration))
		}
		if r.IntN(50) == 0 {
			t.Milestone, t.Duration = true, 0
		}
		for range 1 + r.IntN(2) {
			units := 1.0
			if partDay && r.IntN(2) == 0 {
				units = 0.5
			}
			t.Assignments = append(t.Assignments, Assignment{Resource: fmt.Sprintf("R%03d", r.IntN(300)), Units: units})
		}
		// S0's link mix: 60% one predecessor, 30% two, 10% three, drawn from
		// the previous three tasks of the same stream; 85% FS, 10% SS, 5% FF;
		// 10% carry a lag of 1 to MaxLag days.
		k := 1
		switch x := r.IntN(10); {
		case x >= 9:
			k = 3
		case x >= 6:
			k = 2
		}
		k = min(k, pos)
		seen := map[int]bool{}
		for len(seen) < k {
			back := 1 + r.IntN(min(pos, 3))
			if seen[back] {
				continue
			}
			seen[back] = true
			l := Link{Pred: tasks[i-back*streams].ID, Type: "FS"}
			switch x := r.IntN(20); {
			case x == 0:
				l.Type = "FF"
			case x <= 2:
				l.Type = "SS"
			}
			if r.IntN(10) == 0 {
				l.Lag = float64(1 + r.IntN(MaxLag))
			}
			t.Links = append(t.Links, l)
		}
		tasks[i] = t
	}
	raw, err := chartJSON(tasks)
	if err != nil {
		return Fixture{}, err
	}
	sum := sha256.Sum256([]byte(raw))
	return Fixture{Cohort: cohort, Tasks: tasks, ChartJSON: raw, Digest: hex.EncodeToString(sum[:])}, nil
}

// chartJSON writes the tasks in the stored layered-chart shape
// (dag.LayeredDocument): nodes, then edges labelled "FS", "SS+2" and so on.
func chartJSON(tasks []Task) (string, error) {
	type node struct {
		ID          string       `json:"id"`
		Label       string       `json:"label"`
		Owner       string       `json:"owner,omitempty"`
		Duration    float64      `json:"duration,omitempty"`
		Milestone   bool         `json:"milestone,omitempty"`
		Assignments []Assignment `json:"assignments,omitempty"`
	}
	type edge struct {
		From  string `json:"from"`
		To    string `json:"to"`
		Label string `json:"label"`
	}
	doc := struct {
		Nodes []node `json:"nodes"`
		Edges []edge `json:"edges"`
	}{Nodes: make([]node, 0, len(tasks))}
	for _, t := range tasks {
		doc.Nodes = append(doc.Nodes, node{ID: t.ID, Label: t.Label, Owner: t.Assignments[0].Resource,
			Duration: t.Duration, Milestone: t.Milestone, Assignments: t.Assignments})
		for _, l := range t.Links {
			label := l.Type
			if l.Lag != 0 {
				label += fmt.Sprintf("+%g", l.Lag)
			}
			doc.Edges = append(doc.Edges, edge{From: l.Pred, To: t.ID, Label: label})
		}
	}
	b, err := json.Marshal(doc)
	return string(b), err
}
