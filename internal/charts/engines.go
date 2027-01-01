// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package charts

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"gopmgr/internal/charts/dag"
	"gopmgr/internal/charts/flow"
	"gopmgr/internal/charts/matrix"
	"gopmgr/internal/charts/stats"
	"gopmgr/internal/kernel"
)

// LayoutResult is the engine-agnostic shape the Wails bridge passes
// to the Svelte frontend. The frontend reads `Engine` and dispatches
// to the appropriate renderer.
type LayoutResult struct {
	Engine   Engine          `json:"engine"`
	Kind     Kind            `json:"kind"`
	Title    string          `json:"title"`
	TimeZone string          `json:"time_zone,omitempty"`
	Body     json.RawMessage `json:"body"`
	// CapacityUnread is set by the caller when the project's resource capacity
	// could not be read: the dates hold, but overbooking was checked against
	// full-time capacity and levelling cannot run.
	CapacityUnread bool `json:"capacity_unread,omitempty"`
}

// ErrEngineNotImplemented is the defensive default returned by Layout
// when a kind is in the registry (Get succeeds) but has no switch arm
// below. All 22 shipped kinds have arms, so this is unreachable for
// them; it guards against a new registry entry added without a matching
// renderer. main.go treats it as a non-fatal "skip this chart" signal.
var ErrEngineNotImplemented = errors.New("charts: engine renderer not yet implemented")

// LayoutWithSchedulePlan is Layout plus schedule context for the CPM
// and Gantt kinds: when projectStart is non-zero, every node additionally
// carries StartDate/FinishDate (real dates, non-working days skipped via
// isWorkday), date-bearing node constraints (SNET, SNLT, MSO, FNET, FNLT, MFO) are armed and
// honoured by the CPM passes with violations flagged, and resources are
// checked against plan (named calendars and per-day capacity overrides).
// All other kinds — and a zero projectStart — fall through to plain
// Layout, so callers without project context lose nothing by using it.
//
// levellingContext is what resource levelling read from outside the chart
// (project start, work calendar, referenced capacity; see
// dag.LevellingInputsDigest): with it the CPM and Gantt layouts report
// whether the schedule changed since levelling. Plain Layout has no project
// context and never reports it.
func LayoutWithSchedulePlan(kind Kind, rawData string, projectStart time.Time, isWorkday kernel.WorkdayFunc, plan kernel.ResourceCapacityPlan, levellingContext string) (LayoutResult, error) {
	if (kind != KindCPM && kind != KindGantt) || projectStart.IsZero() {
		return Layout(kind, rawData)
	}
	def, ok := Get(kind)
	if !ok {
		return LayoutResult{}, fmt.Errorf("charts: unknown kind %q", kind)
	}
	doc, err := dag.ParseLayered(rawData)
	if err != nil {
		return LayoutResult{}, err
	}
	var layout interface{}
	if kind == KindGantt {
		layout, err = dag.LayoutGanttScheduledWithPlan(doc, projectStart, isWorkday, plan)
	} else {
		layout, err = dag.LayoutCPMScheduledWithPlan(doc, projectStart, isWorkday, plan)
	}
	if err != nil {
		return LayoutResult{}, err
	}
	doc.LevellingStale = dag.LevellingIsStale(doc, levellingContext)
	return wrapWithAnnotated(def, kind, layout, doc)
}

// Layout dispatches a (kind, raw-JSON-data) pair to the correct
// engine and returns a LayoutResult the frontend can draw directly.
//
// All four families are fully implemented:
//
//	DAG:    WBS, Network Diagram, PERT, CPM, Fishbone, Cause-and-Effect
//	Flow:   Workflow, Activity
//	Matrix: RACI, SWOT, Stakeholder, Generic, Risk
//	Stats:  Line, Bar, Pareto, Pie, BurnUp, BurnDown, CumulativeFlow, Control
//
// Adding a kind is a self-contained change: add a function next to the
// family's existing layouts (dag.LayoutWBS / flow.LayoutWorkflow /
// matrix.LayoutRACI / stats.LayoutLine) and add a case to the switch.
//
// The PERT and CPM cases also re-encode the input document with the
// computed annotations (Expected/Variance/StdDev or ES/EF/LS/LF/Float)
// embedded inline. This lets the frontend render those overlays
// without performing the math twice.
func Layout(kind Kind, rawData string) (LayoutResult, error) {
	def, ok := Get(kind)
	if !ok {
		return LayoutResult{}, fmt.Errorf("charts: unknown kind %q", kind)
	}

	switch kind {
	// --- DAG family: hierarchical / tree ---
	case KindWBS:
		doc, err := dag.Parse(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		dag.Renumber(&doc)
		layout := dag.LayoutWBS(doc, dag.DefaultLayoutOptions())
		return wrap(def, kind, layout)

	// --- DAG family: layered (Network / PERT / CPM) ---
	case KindNetworkDiagram:
		doc, err := dag.ParseLayered(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := dag.LayoutNetwork(doc)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrapWithAnnotated(def, kind, layout, doc)

	case KindPERT:
		doc, err := dag.ParseLayered(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := dag.LayoutPERT(doc)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrapWithAnnotated(def, kind, layout, doc)

	case KindCPM:
		doc, err := dag.ParseLayered(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := dag.LayoutCPM(doc)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrapWithAnnotated(def, kind, layout, doc)

	case KindGantt:
		doc, err := dag.ParseLayered(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := dag.LayoutGantt(doc)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrapWithAnnotated(def, kind, layout, doc)

	// --- DAG family: radial / causal ---
	case KindFishbone:
		doc, err := dag.ParseFishbone(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout := dag.LayoutFishbone(doc, dag.DefaultFishboneOptions())
		return wrap(def, kind, layout)

	case KindCauseAndEffect:
		doc, err := dag.ParseCausalTree(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := dag.LayoutCausalTree(doc)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, layout)

	// --- Flow family ---
	case KindWorkflow:
		doc, err := flow.ParseWorkflow(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := flow.LayoutWorkflow(doc, flow.DefaultOptions())
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, layout)

	case KindActivity:
		doc, err := flow.ParseActivity(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		layout, err := flow.LayoutActivity(doc, flow.DefaultOptions())
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, layout)

	// --- Matrix family ---
	case KindRACI:
		doc, err := matrix.ParseRACI(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, matrix.LayoutRACI(doc))

	case KindSWOT:
		doc, err := matrix.ParseSWOT(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, matrix.LayoutSWOT(doc))

	case KindStakeholder:
		doc, err := matrix.ParseStakeholder(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, matrix.LayoutStakeholder(doc))

	case KindMatrixDiagram:
		doc, err := matrix.ParseGenericMatrix(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, matrix.LayoutGenericMatrix(doc))

	case KindRiskMatrix:
		doc, err := matrix.ParseRiskMatrix(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, matrix.LayoutRiskMatrix(doc))

	// --- Stats family ---
	case KindLine:
		doc, err := stats.ParseLine(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutLine(doc))

	case KindBar:
		doc, err := stats.ParseBar(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutBar(doc))

	case KindPareto:
		doc, err := stats.ParsePareto(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutPareto(doc))

	case KindPie:
		doc, err := stats.ParsePie(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutPie(doc))

	case KindBurnUp:
		doc, err := stats.ParseBurnUp(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutBurnUp(doc))

	case KindBurnDown:
		doc, err := stats.ParseBurnDown(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutBurnDown(doc))

	case KindCumulativeFlow:
		doc, err := stats.ParseCumFlow(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutCumFlow(doc))

	case KindControl:
		doc, err := stats.ParseControl(rawData)
		if err != nil {
			return LayoutResult{}, err
		}
		return wrap(def, kind, stats.LayoutControl(doc))
	}

	return LayoutResult{
		Engine: def.Engine,
		Kind:   kind,
		Title:  def.Name,
	}, ErrEngineNotImplemented
}

// Validate returns the error that Layout gives for the data. For a schedule
// it makes no layout, which can take many times the memory of the data.
func Validate(kind Kind, rawData string) error {
	if kind != KindCPM && kind != KindGantt {
		_, err := Layout(kind, rawData)
		return err
	}
	doc, err := dag.ParseLayered(rawData)
	if err != nil {
		return err
	}
	return dag.CheckSchedule(doc)
}

// wrap encodes `layout` as JSON and returns a populated LayoutResult.
func wrap(def Definition, kind Kind, layout interface{}) (LayoutResult, error) {
	body, err := json.Marshal(layout)
	if err != nil {
		return LayoutResult{}, err
	}
	return LayoutResult{
		Engine: def.Engine,
		Kind:   kind,
		Title:  def.Name,
		Body:   body,
	}, nil
}

// wrapWithAnnotated bundles the (layout, annotated-document) pair so
// the frontend can read both the geometry and the per-node fields
// (PERT durations, CPM floats) without re-running math.
//
// The body shape on the wire is:
//
//	{ "layout": {...nodes & edges...}, "doc": {...LayeredDocument...} }
func wrapWithAnnotated(def Definition, kind Kind, layout interface{}, doc dag.LayeredDocument) (LayoutResult, error) {
	// A stored chart can have null for a list, and the window needs the list.
	if doc.Nodes == nil {
		doc.Nodes = []dag.LayeredNode{}
	}
	if doc.Edges == nil {
		doc.Edges = []dag.LayeredEdge{}
	}
	body, err := json.Marshal(map[string]interface{}{
		"layout": layout,
		"doc":    doc,
	})
	if err != nil {
		return LayoutResult{}, err
	}
	return LayoutResult{
		Engine: def.Engine,
		Kind:   kind,
		Title:  def.Name,
		Body:   body,
	}, nil
}
