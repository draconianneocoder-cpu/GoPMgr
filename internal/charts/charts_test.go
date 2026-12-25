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
