// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package charts

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"gopmgr/internal/charts/dag"
	"gopmgr/internal/charts/flow"
	"gopmgr/internal/charts/itemid"
	"gopmgr/internal/kernel"
)

// --- registry ---

func TestAll_Returns22Definitions(t *testing.T) {
	all := All()
	if len(all) != 22 {
		t.Errorf("All() = %d definitions, want 22", len(all))
	}
}

func TestAll_ReturnsCopy_NotMutable(t *testing.T) {
	all := All()
	original := all[0].Kind
	all[0] = Definition{}
	all2 := All()
	if all2[0].Kind != original {
		t.Error("All() returned a reference to the registry instead of a copy")
	}
}

func TestAll_KindsMatchGetLookup(t *testing.T) {
	for _, d := range All() {
		got, ok := Get(d.Kind)
		if !ok {
			t.Errorf("Get(%q) = false, but kind is in All()", d.Kind)
			continue
		}
		if got.Engine != d.Engine {
			t.Errorf("Get(%q).Engine = %q, want %q", d.Kind, got.Engine, d.Engine)
		}
	}
}

func TestGet_KnownKind_ReturnsDefinition(t *testing.T) {
	def, ok := Get(KindWBS)
	if !ok {
		t.Fatal("Get(KindWBS) returned ok=false, want true")
	}
	if def.Kind != KindWBS {
		t.Errorf("def.Kind = %q, want %q", def.Kind, KindWBS)
	}
	if def.Engine != EngineDAG {
		t.Errorf("def.Engine = %q, want %q", def.Engine, EngineDAG)
	}
	if def.Name == "" {
		t.Error("def.Name is empty")
	}
}

func TestGet_UnknownKind_ReturnsFalse(t *testing.T) {
	_, ok := Get("does_not_exist")
	if ok {
		t.Error("Get(\"does_not_exist\") returned ok=true, want false")
	}
}

// byEngine returns every registered Definition handled by engine e. It
// lives here because only these registry pins need the grouping.
func byEngine(e Engine) []Definition {
	var out []Definition
	for _, d := range registry {
		if d.Engine == e {
			out = append(out, d)
		}
	}
	return out
}

func TestByEngine_DAG_Returns7Kinds(t *testing.T) {
	defs := byEngine(EngineDAG)
	if len(defs) != 7 {
		t.Errorf("byEngine(EngineDAG) = %d, want 7", len(defs))
	}
}

func TestByEngine_Stats_Returns8Kinds(t *testing.T) {
	defs := byEngine(EngineStats)
	if len(defs) != 8 {
		t.Errorf("byEngine(EngineStats) = %d, want 8", len(defs))
	}
}

func TestByEngine_Matrix_Returns5Kinds(t *testing.T) {
	defs := byEngine(EngineMatrix)
	if len(defs) != 5 {
		t.Errorf("byEngine(EngineMatrix) = %d, want 5", len(defs))
	}
}

func TestByEngine_Flow_Returns2Kinds(t *testing.T) {
	defs := byEngine(EngineFlow)
	if len(defs) != 2 {
		t.Errorf("byEngine(EngineFlow) = %d, want 2", len(defs))
	}
}

func TestByEngine_UnknownEngine_ReturnsEmpty(t *testing.T) {
	defs := byEngine("nonexistent")
	if len(defs) != 0 {
		t.Errorf("byEngine(\"nonexistent\") = %d, want 0", len(defs))
	}
}

func TestByEngine_SumEqualsAll(t *testing.T) {
	total := len(byEngine(EngineDAG)) + len(byEngine(EngineStats)) +
		len(byEngine(EngineMatrix)) + len(byEngine(EngineFlow))
	all := len(All())
	if total != all {
		t.Errorf("sum of ByEngine counts = %d, want %d (len(All()))", total, all)
	}
}

// --- dispatcher (Layout) ---

func TestLayout_UnknownKind_ReturnsError(t *testing.T) {
	_, err := Layout("bogus_kind", "{}")
	if err == nil {
		t.Error("Layout(\"bogus_kind\") returned nil error, want error")
	}
}

func TestLayout_WBS_ReturnsLayoutResult(t *testing.T) {
	raw := `{"root":{"id":"1","title":"Project"}}`
	result, err := Layout(KindWBS, raw)
	if err != nil {
		t.Fatalf("Layout(KindWBS) error: %v", err)
	}
	if result.Engine != EngineDAG {
		t.Errorf("Engine = %q, want %q", result.Engine, EngineDAG)
	}
	if result.Kind != KindWBS {
		t.Errorf("Kind = %q, want %q", result.Kind, KindWBS)
	}
	if !json.Valid(result.Body) {
		t.Error("Body is not valid JSON")
	}
}

func TestLayout_Control_ReturnsLayoutResult(t *testing.T) {
	result, err := Layout(KindControl, "{}")
	if err != nil {
		t.Fatalf("Layout(KindControl) error: %v", err)
	}
	if result.Engine != EngineStats {
		t.Errorf("Engine = %q, want %q", result.Engine, EngineStats)
	}
	if result.Kind != KindControl {
		t.Errorf("Kind = %q, want %q", result.Kind, KindControl)
	}
	if !json.Valid(result.Body) {
		t.Error("Body is not valid JSON")
	}
}

func TestLayout_RACI_ReturnsLayoutResult(t *testing.T) {
	result, err := Layout(KindRACI, "{}")
	if err != nil {
		t.Fatalf("Layout(KindRACI) error: %v", err)
	}
	if result.Engine != EngineMatrix {
		t.Errorf("Engine = %q, want %q", result.Engine, EngineMatrix)
	}
	if result.Kind != KindRACI {
		t.Errorf("Kind = %q, want %q", result.Kind, KindRACI)
	}
	if !json.Valid(result.Body) {
		t.Error("Body is not valid JSON")
	}
}

func TestLayout_RiskMatrix_ReturnsLayoutResult(t *testing.T) {
	result, err := Layout(KindRiskMatrix, `{"items":[{"id":"R-1","title":"Delay","probability":4,"impact":5}]}`)
	if err != nil {
		t.Fatalf("Layout(KindRiskMatrix) error: %v", err)
	}
	if result.Engine != EngineMatrix || result.Kind != KindRiskMatrix {
		t.Fatalf("result = engine %q kind %q, want matrix/risk_matrix", result.Engine, result.Kind)
	}
	if !json.Valid(result.Body) {
		t.Error("Body is not valid JSON")
	}
}

func TestLayout_Workflow_ReturnsLayoutResult(t *testing.T) {
	result, err := Layout(KindWorkflow, "{}")
	if err != nil {
		t.Fatalf("Layout(KindWorkflow) error: %v", err)
	}
	if result.Engine != EngineFlow {
		t.Errorf("Engine = %q, want %q", result.Engine, EngineFlow)
	}
	if result.Kind != KindWorkflow {
		t.Errorf("Kind = %q, want %q", result.Kind, KindWorkflow)
	}
	if !json.Valid(result.Body) {
		t.Error("Body is not valid JSON")
	}
}

func TestLayout_Title_MatchesDefinitionName(t *testing.T) {
	raw := `{"root":{"id":"1","title":"Project"}}`
	result, err := Layout(KindWBS, raw)
	if err != nil {
		t.Fatalf("Layout(KindWBS) error: %v", err)
	}
	def, _ := Get(KindWBS)
	if result.Title != def.Name {
		t.Errorf("Title = %q, want %q", result.Title, def.Name)
	}
}

// TestLayout_AllKindsHaveDataExample smoke-tests that each kind's
// DataExample parses and lays out without error. This catches format
// drift between the registry documentation and the actual parsers.
func TestLayout_AllKindsHaveDataExample(t *testing.T) {
	for _, d := range All() {
		t.Run(string(d.Kind), func(t *testing.T) {
			_, err := Layout(d.Kind, d.DataExample)
			if err != nil {
				t.Errorf("Layout(%q, DataExample) error: %v", d.Kind, err)
			}
		})
	}
}

// cycleJSON is a minimal directed graph with a mutual A↔B edge,
// triggering cycle detection in any layered-layout engine.
const cycleJSON = `{"nodes":[{"id":"A"},{"id":"B"}],"edges":[{"from":"A","to":"B"},{"from":"B","to":"A"}]}`

func TestLayout_AllKinds_RejectsBadJSON(t *testing.T) {
	for _, d := range All() {
		t.Run(string(d.Kind), func(t *testing.T) {
			_, err := Layout(d.Kind, "{bad}")
			if err == nil {
				t.Errorf("Layout(%q, bad JSON) returned nil error, want parse error", d.Kind)
			}
		})
	}
}

func TestLayout_Network_CycleError(t *testing.T) {
	_, err := Layout(KindNetworkDiagram, cycleJSON)
	if !errors.Is(err, dag.ErrCycle) {
		t.Errorf("Layout(KindNetworkDiagram, cycle) err = %v, want dag.ErrCycle", err)
	}
}

func TestLayout_PERT_CycleError(t *testing.T) {
	_, err := Layout(KindPERT, cycleJSON)
	if !errors.Is(err, dag.ErrCycle) {
		t.Errorf("Layout(KindPERT, cycle) err = %v, want dag.ErrCycle", err)
	}
}

func TestLayout_CPM_CycleError(t *testing.T) {
	_, err := Layout(KindCPM, cycleJSON)
	if !errors.Is(err, dag.ErrCycle) {
		t.Errorf("Layout(KindCPM, cycle) err = %v, want dag.ErrCycle", err)
	}
}

func TestLayout_CauseAndEffect_NilRootError(t *testing.T) {
	_, err := Layout(KindCauseAndEffect, "{}")
	if !errors.Is(err, dag.ErrNoRoot) {
		t.Errorf("Layout(KindCauseAndEffect, empty doc) err = %v, want dag.ErrNoRoot", err)
	}
}

func TestLayout_Workflow_CycleError(t *testing.T) {
	_, err := Layout(KindWorkflow, cycleJSON)
	if !errors.Is(err, flow.ErrCycle) {
		t.Errorf("Layout(KindWorkflow, cycle) err = %v, want flow.ErrCycle", err)
	}
}

func TestLayout_Activity_CycleError(t *testing.T) {
	_, err := Layout(KindActivity, cycleJSON)
	if !errors.Is(err, flow.ErrCycleActivity) {
		t.Errorf("Layout(KindActivity, cycle) err = %v, want flow.ErrCycleActivity", err)
	}
}

// A box left empty in a chart editor is stored as null, and Go read null as
// 0: an empty day printed as "no work left", and an empty item took a share
// of the total. An empty number is a gap; it moves no other point, and it
// must not be an error, because SaveChart lays the chart out before storing
// it and would refuse every other edit too.
func TestLayout_StatsEmptyNumberIsAGap(t *testing.T) {
	cases := []struct {
		name string
		kind Kind
		data string
		want []string // fragments of the layout JSON
	}{
		{"line", KindLine, `{"x":[1,null,3],"series":[{"name":"S","y":[1,null,3]}]}`,
			[]string{`"categories":["1","","3"]`, `"values":[1,null,3]`}},
		{"a whole list without numbers", KindLine, `{"x_str":["a"],"series":[{"name":"S","y":null}]}`,
			[]string{`"values":[]`}},
		{"bar", KindBar, `{"categories":["a","b"],"series":[{"name":"S","values":[null,2]}]}`,
			[]string{`"values":[null,2]`}},
		{"burn-up keeps a real 0", KindBurnUp, `{"days":[1,2],"completed":[0,null],"scope":[null,9]}`,
			[]string{`"values":[0,null]`, `"values":[null,9]`}},
		{"burn-down", KindBurnDown, `{"days":[0,null,2],"remaining":[8,null,0]}`,
			[]string{`"categories":["0","","2"]`, `"values":[8,null,0]`, `"values":[8,4,0]`}},
		{"burn-down without a starting amount has no ideal line", KindBurnDown, `{"days":[0,1,2],"remaining":[null,8,6]}`,
			[]string{`"values":[null,8,6]`, `"name":"Ideal","values":[]`}},
		// The states are stacked, so the height of every state above an
		// unknown one is unknown too.
		{"cumulative flow", KindCumulativeFlow, `{"days":[1,2,3],"states":{"todo":[5,null,1],"doing":[1,2,null],"done":[0,3,4]},"state_order":["todo","doing","done"]}`,
			[]string{`"name":"todo","values":[5,null,1]`, `"name":"doing","values":[1,null,null]`, `"name":"done","values":[0,null,null]`}},
		{"control", KindControl, `{"x":[1,2],"y":[null,4]}`,
			[]string{`"values":[null,4]`, `"value":4,"label":"Mean"`}},
		{"pareto", KindPareto, `{"items":[{"label":"A","count":3},{"label":"B","count":null},{"label":"C","count":1}]}`,
			[]string{`"categories":["A","C"]`, `"values":[3,1]`, `"values":[75,100]`}},
		{"pie", KindPie, `{"slices":[{"label":"A","value":3},{"label":"B","value":null},{"label":"C","value":1}]}`,
			[]string{`"slices":[{"label":"A","value":3,"pct":75},{"label":"C","value":1,"pct":25}]`}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			res, err := Layout(tc.kind, tc.data)
			if err != nil {
				t.Fatal(err)
			}
			for _, want := range tc.want {
				if !strings.Contains(string(res.Body), want) {
					t.Errorf("layout has no %s\n got %s", want, res.Body)
				}
			}
		})
	}
}

// An empty duration is calculated as 0 and stays empty, so the editors can
// mark it (owner decision 2026-12-24). An entered 0 comes back as 0: the
// editors take the document from the layout, and lost it.
func TestLayout_ScheduleTellsAnEmptyDurationFromZero(t *testing.T) {
	layout := func(t *testing.T, kind Kind, data string) (nodes, rows map[string]map[string]any) {
		t.Helper()
		res, err := Layout(kind, data)
		if err != nil {
			t.Fatalf("Layout: %v", err)
		}
		var body struct {
			Doc    struct{ Nodes []map[string]any }
			Layout struct{ Rows []map[string]any }
		}
		if err := json.Unmarshal(res.Body, &body); err != nil {
			t.Fatal(err)
		}
		byID := func(list []map[string]any) map[string]map[string]any {
			m := map[string]map[string]any{}
			for _, n := range list {
				m[n["id"].(string)] = n
			}
			return m
		}
		return byID(body.Doc.Nodes), byID(body.Layout.Rows)
	}
	check := func(t *testing.T, got map[string]any, field string, want any) {
		t.Helper()
		if v, ok := got[field]; v != want || ok != (want != nil) {
			t.Errorf("%s of %v = %v (present: %v), want %v", field, got["id"], v, ok, want)
		}
	}
	const schedule = `{"nodes":[
		{"id":"first","label":"","duration":2},
		{"id":"zero","label":"","duration":0,"duration_estimate":{"optimistic":0,"most_likely":3,"pessimistic":null}},
		{"id":"null","label":"","duration":null},
		{"id":"absent","label":""},
		{"id":"milestone","label":"","milestone":true},
		{"id":"last","label":"","duration":3}],
		"edges":[{"from":"first","to":"null"},{"from":"null","to":"last"}]}`

	t.Run("cpm", func(t *testing.T) {
		nodes, _ := layout(t, KindCPM, schedule)
		check(t, nodes["zero"], "duration", 0.0)
		check(t, nodes["null"], "duration", nil)
		check(t, nodes["absent"], "duration", nil)
		check(t, nodes["last"], "duration", 3.0)
		// The empty task takes no time: the last one still runs from 2 to 5.
		check(t, nodes["null"], "ef", 2.0)
		check(t, nodes["last"], "es", 2.0)
		check(t, nodes["last"], "ef", 5.0)
		estimate, _ := nodes["zero"]["duration_estimate"].(map[string]any)
		check(t, estimate, "optimistic", 0.0)
		check(t, estimate, "most_likely", 3.0)
		check(t, estimate, "pessimistic", nil)
	})
	t.Run("gantt", func(t *testing.T) {
		_, rows := layout(t, KindGantt, schedule)
		for id, want := range map[string]any{"first": nil, "zero": nil, "null": true, "absent": true, "milestone": nil} {
			check(t, rows[id], "no_duration", want)
			// Every zero-length task keeps its diamond.
			check(t, rows[id], "milestone", id != "first")
		}
	})
	t.Run("pert", func(t *testing.T) {
		nodes, _ := layout(t, KindPERT, `{"nodes":[
			{"id":"zero","label":"","o":0,"m":3,"p":6},
			{"id":"gap","label":"","o":2,"m":null,"p":8},
			{"id":"empty","label":""}],"edges":[]}`)
		check(t, nodes["zero"], "o", 0.0)
		check(t, nodes["zero"], "expected", 3.0)
		check(t, nodes["gap"], "m", nil)
		check(t, nodes["gap"], "expected", 10.0/6)
		check(t, nodes["empty"], "o", nil)
		check(t, nodes["empty"], "expected", nil)
	})
}

// A chart's estimate is checked against the schedule limit, whichever of its
// numbers is beyond it.
func TestLayout_CPMRefusesAnEstimateBeyondTheScheduleLimit(t *testing.T) {
	for _, field := range []string{"optimistic", "most_likely", "pessimistic"} {
		data := `{"nodes":[{"id":"a","label":"a","duration":1,"duration_estimate":{"` + field + `":18251,"distribution":"triangular"}}],"edges":[]}`
		if _, err := Layout(KindCPM, data); !errors.Is(err, kernel.ErrScheduleTooLong) {
			t.Errorf("%s of 18,251 days: error = %v, want ErrScheduleTooLong", field, err)
		}
	}
}

// Every layout and every link finds an item by its ID. A repeated one made the
// layered charts report a dependency cycle that was not there, and made the
// Gantt chart draw one task with the other's length.
func TestLayout_RefusesARepeatedItemID(t *testing.T) {
	const layered = `{"nodes":[{"id":"a","label":"Dig","duration":4},{"id":"b","label":"Cure","duration":1},{"id":"a","label":"Pour","duration":5}],"edges":[{"from":"a","to":"b"}]}`
	for name, tc := range map[string]struct {
		kind Kind
		data string
	}{
		"network":             {KindNetworkDiagram, layered},
		"pert":                {KindPERT, layered},
		"cpm":                 {KindCPM, layered},
		"gantt":               {KindGantt, layered},
		"wbs, in other limbs": {KindWBS, `{"root":{"id":"r","title":"Site","children":[{"id":"x","title":"North","children":[{"id":"a","title":"Dig"}]},{"id":"a","title":"Pour"}]}}`},
		"cause and effect":    {KindCauseAndEffect, `{"effect":"Late","root":{"id":"a","label":"Dig","children":[{"id":"a","label":"Pour"}]}}`},
		"workflow":            {KindWorkflow, `{"nodes":[{"id":"a","label":"Dig","shape":"process"},{"id":"a","label":"Pour","shape":"process"}],"edges":[]}`},
		"activity node":       {KindActivity, `{"swimlanes":[],"nodes":[{"id":"a","label":"Dig","shape":"action"},{"id":"a","label":"Pour","shape":"action"}],"edges":[]}`},
		"activity swimlane":   {KindActivity, `{"swimlanes":[{"id":"a","name":"Dig"},{"id":"a","name":"Pour"}],"nodes":[],"edges":[]}`},
		"raci":                {KindRACI, `{"roles":["PM"],"tasks":[{"id":"a","title":"Dig"},{"id":"a","title":"Pour"}],"assignments":{}}`},
		"stakeholder":         {KindStakeholder, `{"stakeholders":[{"id":"a","name":"Dig","power":"low","interest":"low"},{"id":"a","name":"Pour","power":"low","interest":"low"}]}`},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := Layout(tc.kind, tc.data)
			if !errors.Is(err, itemid.ErrRepeated) || !strings.Contains(err.Error(), `"Dig" and "Pour" have the same internal ID`) {
				t.Fatalf("Layout error = %v, want both items named", err)
			}
		})
	}
	// A swimlane and a node are looked up apart, so they may share an ID.
	if _, err := Layout(KindActivity, `{"swimlanes":[{"id":"a","name":"Crew"}],"nodes":[{"id":"a","label":"Dig","shape":"action","swimlane_id":"a"}],"edges":[]}`); err != nil {
		t.Fatalf("a swimlane and a node with one ID: %v", err)
	}
}

// A null in a tree's list of children is no item. It stopped the layout, and
// with it a report that included the chart, by a nil dereference.
func TestLayout_TreeIgnoresANullChild(t *testing.T) {
	for kind, data := range map[Kind]string{
		KindWBS:            `{"root":{"id":"r","title":"Site","children":[null,{"id":"a","title":"Dig"}]}}`,
		KindCauseAndEffect: `{"effect":"Late","root":{"id":"r","label":"Root","children":[null,{"id":"a","label":"Dig"}]}}`,
	} {
		res, err := Layout(kind, data)
		if err != nil {
			t.Fatalf("%s: %v", kind, err)
		}
		var body struct {
			Nodes []struct {
				ID string `json:"id"`
			} `json:"nodes"`
		}
		if err := json.Unmarshal(res.Body, &body); err != nil {
			t.Fatal(err)
		}
		if len(body.Nodes) != 2 {
			t.Fatalf("%s laid out %d nodes, want the root and one child", kind, len(body.Nodes))
		}
	}
}

// The window reads these lists without asking whether they are there. A chart
// with no links has none, and null in their place kept its drawing from
// showing (REL-60).
func TestLayoutListsAreNeverNull(t *testing.T) {
	const (
		layered = `{"nodes":[],"edges":[]}|{"nodes":[{"id":"a","label":"A","duration":1}],"edges":[]}|{"nodes":[{"id":"a","label":"A","duration":1}],"edges":null}|{}`
		tree    = `{"root":{"id":"r","label":"R"}}`
		flowing = `{"nodes":[],"edges":[]}|{"nodes":[{"id":"a","label":"A","kind":"process"}],"edges":[]}`
	)
	for kind, docs := range map[Kind]string{
		KindNetworkDiagram: layered, KindPERT: layered, KindCPM: layered, KindGantt: layered,
		KindWBS: tree, KindCauseAndEffect: tree,
		KindFishbone: `{"effect":"","categories":[]}|{"effect":"E","categories":[{"name":"C","causes":[]}]}`,
		KindWorkflow: flowing, KindActivity: flowing,
	} {
		for _, doc := range strings.Split(docs, "|") {
			res, err := Layout(kind, doc)
			if err != nil {
				t.Errorf("%s %s: %v", kind, doc, err)
			}
			for _, list := range []string{"nodes", "edges", "rows", "deps"} {
				if strings.Contains(string(res.Body), `"`+list+`":null`) {
					t.Errorf("%s %s: %s is null in %s", kind, doc, list, res.Body)
				}
			}
		}
	}
}
