// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package ps00

import (
	"fmt"
	"math"
	"sort"
	"strings"
)

// Expected is what a correct schedule of a fixture must show.
type Expected struct {
	ES, EF  map[string]float64
	Horizon float64
	// Critical is the spine: the only zero-float path by construction.
	Critical map[string]bool
	// Overallocated maps each task in use at an overloaded moment to the
	// resources overloaded then.
	Overallocated map[string][]string
	// NoPredecessor and NoSuccessor are the non-milestone tasks without
	// incoming or outgoing links (audit rules SQ-01 and SQ-02).
	NoPredecessor, NoSuccessor map[string]bool
}

// overlapEpsilon matches the kernel's documented boundary tolerance: an
// occupancy is shrunk by it at both ends, so a task ending at 0.1+0.2 and
// one starting at 0.3 do not overlap.
const overlapEpsilon = 1e-9

// Oracle computes the expected schedule of a fixture independently of the
// production scheduler.
func Oracle(f Fixture) Expected {
	exp := Expected{
		ES: map[string]float64{}, EF: map[string]float64{},
		Critical: map[string]bool{}, NoPredecessor: map[string]bool{}, NoSuccessor: map[string]bool{},
	}
	exp.ES, exp.EF = ForwardPass(f.Tasks)
	hasSucc := map[string]bool{}
	for _, t := range f.Tasks {
		exp.Horizon = math.Max(exp.Horizon, exp.EF[t.ID])
		if t.Spine {
			exp.Critical[t.ID] = true
		}
		for _, l := range t.Links {
			hasSucc[l.Pred] = true
		}
	}
	for _, t := range f.Tasks {
		if t.Milestone {
			continue
		}
		if len(t.Links) == 0 {
			exp.NoPredecessor[t.ID] = true
		}
		if !hasSucc[t.ID] {
			exp.NoSuccessor[t.ID] = true
		}
	}
	exp.Overallocated = Overloads(f.Tasks, exp.ES, exp.EF)
	return exp
}

// ForwardPass schedules tasks as early as their links allow, with no
// calendar and no constraints, in working-day offsets from 0:
//
//	FS: ES(succ) >= EF(pred) + lag
//	SS: ES(succ) >= ES(pred) + lag
//	FF: EF(succ) >= EF(pred) + lag
//
// and EF = ES + duration, ES >= 0. Tasks must be in topological order.
func ForwardPass(tasks []Task) (es, ef map[string]float64) {
	es, ef = make(map[string]float64, len(tasks)), make(map[string]float64, len(tasks))
	for _, t := range tasks {
		start := 0.0
		for _, l := range t.Links {
			switch l.Type {
			case "SS":
				start = math.Max(start, es[l.Pred]+l.Lag)
			case "FF":
				start = math.Max(start, ef[l.Pred]+l.Lag-t.Duration)
			default:
				start = math.Max(start, ef[l.Pred]+l.Lag)
			}
		}
		es[t.ID], ef[t.ID] = start, start+t.Duration
	}
	return es, ef
}

// Overloads applies the D-TIME rule with every capacity 1: a task occupies
// each assigned resource at its units over [ES, EF), shrunk by
// overlapEpsilon at both ends; a resource is overloaded at any moment its
// concurrent units exceed 1; every task in use then is reported against
// that resource. A task assigned the same resource twice counts both.
func Overloads(tasks []Task, es, ef map[string]float64) map[string][]string {
	type use struct {
		task       string
		start, end float64
		units      float64
	}
	byResource := map[string][]use{}
	for _, t := range tasks {
		start, end := es[t.ID]+overlapEpsilon, ef[t.ID]-overlapEpsilon
		if end <= start {
			continue
		}
		for _, a := range t.Assignments {
			byResource[a.Resource] = append(byResource[a.Resource], use{t.ID, start, end, a.Units})
		}
	}
	flagged := map[string]map[string]bool{}
	for res, uses := range byResource {
		points := make([]float64, 0, 2*len(uses))
		for _, u := range uses {
			points = append(points, u.start, u.end)
		}
		sort.Float64s(points)
		// Order uses by start so each elementary segment only scans those
		// that have begun.
		sort.Slice(uses, func(i, j int) bool { return uses[i].start < uses[j].start })
		var active []use
		next := 0
		for i := 0; i+1 < len(points); i++ {
			lo, hi := points[i], points[i+1]
			if hi <= lo {
				continue
			}
			for next < len(uses) && uses[next].start <= lo {
				active = append(active, uses[next])
				next++
			}
			kept, total := active[:0], 0.0
			for _, u := range active {
				if u.end > lo {
					kept = append(kept, u)
					total += u.units
				}
			}
			active = kept
			if total <= 1+1e-9 {
				continue
			}
			for _, u := range active {
				if flagged[u.task] == nil {
					flagged[u.task] = map[string]bool{}
				}
				flagged[u.task][res] = true
			}
		}
	}
	out := make(map[string][]string, len(flagged))
	for task, rs := range flagged {
		for r := range rs {
			out[task] = append(out[task], r)
		}
		sort.Strings(out[task])
	}
	return out
}

// Mismatch collects the first few differences between a measured result
// and the oracle, so a failed sample says what was wrong.
type Mismatch struct {
	count int
	first []string
}

// Add records one difference.
func (m *Mismatch) Add(format string, args ...any) {
	m.count++
	if len(m.first) < 5 {
		m.first = append(m.first, fmt.Sprintf(format, args...))
	}
}

// Err is nil when nothing differed.
func (m *Mismatch) Err() error {
	if m.count == 0 {
		return nil
	}
	return fmt.Errorf("%d differences from the oracle, first: %s", m.count, strings.Join(m.first, "; "))
}

// Close reports whether two schedule values are equal within the
// tolerance used for part-day sums.
func Close(a, b float64) bool { return math.Abs(a-b) <= 1e-6 }
