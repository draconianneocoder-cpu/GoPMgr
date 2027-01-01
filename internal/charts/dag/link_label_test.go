// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package dag

import (
	"testing"

	"gopmgr/internal/kernel"
)

func TestParseLinkLabel(t *testing.T) {
	cases := []struct {
		in  string
		typ kernel.LinkType
		lag float64
	}{
		{"", kernel.FinishToStart, 0},
		{"FS", kernel.FinishToStart, 0},
		{"fs", kernel.FinishToStart, 0},
		{"FS+2", kernel.FinishToStart, 2},
		{"SS-1", kernel.StartToStart, -1},
		{"ss + 1.5", kernel.StartToStart, 1.5},
		{"FF+0.5", kernel.FinishToFinish, 0.5},
		{"SF-2", kernel.StartToFinish, -2},
		{"+3", kernel.FinishToStart, 3},
		{"-1", kernel.FinishToStart, -1},
		{"hello", kernel.FinishToStart, 0},  // free text fails soft
		{"FS+abc", kernel.FinishToStart, 0}, // bad number fails soft
		{"SS2", kernel.FinishToStart, 0},    // missing sign fails soft
	}
	for _, c := range cases {
		typ, lag := ParseLinkLabel(c.in)
		if typ != c.typ || lag != c.lag {
			t.Errorf("ParseLinkLabel(%q) = (%s, %v), want (%s, %v)",
				c.in, typ, lag, c.typ, c.lag)
		}
	}
}

func TestLayoutCPM_HonoursEdgeLabels(t *testing.T) {
	nodes := []LayeredNode{
		{ID: "A", Label: "A", Duration: new(5.0)},
		{ID: "B", Label: "B", Duration: new(2.0)},
	}
	doc := LayeredDocument{
		Nodes: nodes,
		Edges: []LayeredEdge{{From: "A", To: "B", Label: "SS+1"}},
	}
	if _, err := LayoutCPM(doc); err != nil {
		t.Fatalf("LayoutCPM: %v", err)
	}

	// SS+1: B starts at A.ES(0)+1, no longer waits for A to finish.
	if nodes[1].ES != 1 {
		t.Errorf("B.ES = %v, want 1 (SS+1 must be honoured)", nodes[1].ES)
	}
	if nodes[1].EF != 3 {
		t.Errorf("B.EF = %v, want 3", nodes[1].EF)
	}
}

// A label that cannot be read keeps counting as FS with no lag, and the
// layout names it, so the editors can say so. The user who typed "FS+2d"
// otherwise sees dates two days early without a word.
func TestSchedulesNameTheLinkLabelsTheyCannotRead(t *testing.T) {
	for label, unread := range map[string]bool{
		"": false, "FS": false, "ss + 1.5": false, "-1": false, "SF-2": false,
		"FS+2d": true, "SS 2": true, "SS+1,5": true, "FS−2": true, "hello": true,
		"FS+NaN": true, "SS+1e999": true,
	} {
		want := ""
		if unread {
			want = label
		}
		doc := LayeredDocument{
			Nodes: []LayeredNode{{ID: "A", Duration: new(5.0)}, {ID: "B", Duration: new(2.0)}},
			Edges: []LayeredEdge{{From: "A", To: "B", Label: label}},
		}
		cpm, err := LayoutCPM(doc)
		if err != nil {
			t.Fatalf("LayoutCPM(%q): %v", label, err)
		}
		if got := cpm.Edges[0].UnreadLabel; got != want {
			t.Errorf("CPM layout of %q: unread label %q, want %q", label, got, want)
		}
		gantt, err := LayoutGantt(doc)
		if err != nil {
			t.Fatalf("LayoutGantt(%q): %v", label, err)
		}
		if got := gantt.Deps[0].UnreadLabel; got != want {
			t.Errorf("Gantt layout of %q: unread label %q, want %q", label, got, want)
		}
	}
}
