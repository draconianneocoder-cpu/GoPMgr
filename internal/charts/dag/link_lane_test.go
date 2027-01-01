// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package dag

import (
	"fmt"
	"math/rand"
	"testing"
)

// A link that skips a column was drawn straight through the boxes between its
// ends: in A→B→C with A→C, the link A→C lay behind B and could not be seen.
// Its lane is the height at which it passes those columns.
func TestLinksPassBetweenTheBoxes(t *testing.T) {
	skipping := 0
	for seed := range int64(200) {
		rng := rand.New(rand.NewSource(seed))
		n := 3 + rng.Intn(25)
		var doc LayeredDocument
		for i := range n {
			doc.Nodes = append(doc.Nodes, LayeredNode{ID: fmt.Sprintf("n%02d", i)})
			for j := range i {
				if rng.Intn(6) == 0 || j == i-1 && rng.Intn(2) == 0 {
					doc.Edges = append(doc.Edges, LayeredEdge{From: doc.Nodes[j].ID, To: doc.Nodes[i].ID})
				}
			}
		}
		out, err := LayoutLayered(doc, DefaultLayeredOptions())
		if err != nil {
			t.Fatal(err)
		}
		at := map[string]NodeLayout{}
		for _, b := range out.Nodes {
			at[b.ID] = b
		}
		for _, e := range out.Edges {
			from, to := at[e.From], at[e.To]
			if to.Depth-from.Depth == 1 {
				if e.LaneY != 0 {
					t.Errorf("seed %d: %s→%s joins neighbouring columns and has a lane", seed, e.From, e.To)
				}
				continue
			}
			skipping++
			if e.LaneY <= 0 || e.LaneY > out.Height {
				t.Errorf("seed %d: lane %v of %s→%s is outside the chart's height %v", seed, e.LaneY, e.From, e.To, out.Height)
			}
			for _, b := range out.Nodes {
				if b.X > from.X && b.X < to.X && e.LaneY >= b.Y && e.LaneY <= b.Y+b.Height {
					t.Errorf("seed %d: %s→%s passes through %s", seed, e.From, e.To, b.ID)
				}
			}
		}
	}
	if skipping < 100 {
		t.Fatalf("only %d links skip a column", skipping)
	}
}
