// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package flow

import (
	"cmp"
	"encoding/json"
	"errors"
	"slices"

	"gopmgr/internal/charts/itemid"
)

// Activity Diagram shapes — UML 2.5 vocabulary.
const (
	ShapeInitial   = "initial"    // filled black circle
	ShapeFinal     = "final"      // bullseye (circle within circle)
	ShapeActivity  = "activity"   // rounded rectangle
	ShapeADecision = "a_decision" // diamond (renamed to avoid clash with workflow)
	ShapeFork      = "fork"       // horizontal bar (also used for join)
	ShapeJoin      = "join"       // horizontal bar
)

// Swimlane is one horizontal partition in the diagram. Activities are
// assigned to a swimlane via their Node.SwimlaneID field.
type Swimlane struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// ActivityDocument is the JSON shape stored in db.charts.data for an
// Activity Diagram.
type ActivityDocument struct {
	Swimlanes []Swimlane `json:"swimlanes"`
	Nodes     []Node     `json:"nodes"`
	Edges     []Edge     `json:"edges"`
}

// ErrCycleActivity is returned when the activity graph contains a
// cycle.
var ErrCycleActivity = errors.New("flow: activity diagram contains a cycle")

// ParseActivity decodes JSON into an ActivityDocument.
func ParseActivity(raw string) (ActivityDocument, error) {
	if raw == "" || raw == "{}" {
		return ActivityDocument{}, nil
	}
	var doc ActivityDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return ActivityDocument{}, err
	}
	if err := itemid.RequireUnique(doc.Nodes, describeNode); err != nil {
		return ActivityDocument{}, err
	}
	if err := itemid.RequireUnique(doc.Swimlanes, func(s Swimlane) (string, string) { return s.ID, s.Name }); err != nil {
		return ActivityDocument{}, err
	}
	return doc, nil
}

// LayoutActivity produces a top-to-bottom activity layout with
// swimlanes drawn as horizontal columns.
//
// Geometry:
//
//   - Each swimlane occupies a vertical column, placed left-to-right in
//     the order they appear in Swimlanes. A column is SwimlaneWidth wide
//     for each step that stands beside another in its fullest row.
//   - Nodes are vertically ranked by longest path from any source
//     (same as Workflow). Nodes of one rank and swimlane stand side by
//     side, at most activityColumns in a row, centered in the column.
//   - If a node has no SwimlaneID (or an unknown one), it is placed
//     in a "default" column appended at the right.
//   - Initial and Final nodes are sized smaller (circles); a Fork/Join
//     bar alone in its row spans the full swimlane width minus a margin.
func LayoutActivity(doc ActivityDocument, opt LayoutOptions) (Layout, error) {
	if len(doc.Nodes) == 0 {
		out := newLayout()
		out.Swimlanes = layoutEmptySwimlanes(doc.Swimlanes, opt)
		return out, nil
	}

	_, layers, ok := layerNodes(doc.Nodes, doc.Edges)
	if !ok {
		return Layout{}, ErrCycleActivity
	}

	// Index swimlanes; preserve user-supplied order.
	laneIndex := make(map[string]int, len(doc.Swimlanes))
	for i, s := range doc.Swimlanes {
		laneIndex[s.ID] = i
	}
	defaultLaneIdx := len(doc.Swimlanes)
	totalLanes := len(doc.Swimlanes)
	if hasDefaultLane(doc) {
		totalLanes++
	}

	// Index nodes.
	byID := make(map[string]*Node, len(doc.Nodes))
	for i := range doc.Nodes {
		byID[doc.Nodes[i].ID] = &doc.Nodes[i]
	}

	laneOf := func(n *Node) int {
		if i, ok := laneIndex[n.SwimlaneID]; ok && n.SwimlaneID != "" {
			return i
		}
		return defaultLaneIdx
	}

	// ranks holds the nodes of each rank, those of one lane together. A lane
	// is as wide as its fullest row, and a rank as high as its fullest lane.
	ranks := make([][]*Node, len(layers))
	laneColumns := make([]int, totalLanes)
	for li, layer := range layers {
		for _, id := range layer {
			ranks[li] = append(ranks[li], byID[id])
		}
		slices.SortStableFunc(ranks[li], func(a, b *Node) int { return cmp.Compare(laneOf(a), laneOf(b)) })
		inLane := 0
		for i, n := range ranks[li] {
			lane := laneOf(n)
			if i == 0 || laneOf(ranks[li][i-1]) != lane {
				inLane = 0
			}
			inLane++
			laneColumns[lane] = max(laneColumns[lane], min(inLane, activityColumns))
		}
	}
	// laneX holds the left edge of each lane, then the right edge of the last.
	laneX := []float64{0}
	for i, columns := range laneColumns {
		laneX = append(laneX, laneX[i]+float64(max(columns, 1))*opt.SwimlaneWidth)
	}

	rowStride := opt.NodeHeight + opt.RowGap

	out := newLayout()
	// Swimlane bands first so they render behind nodes on the canvas.
	addLane := func(i int, id, name string) {
		out.Swimlanes = append(out.Swimlanes, SwimlaneLayout{
			ID: id, Name: name, X: laneX[i], Width: laneX[i+1] - laneX[i], // height patched below
		})
	}
	for i, s := range doc.Swimlanes {
		addLane(i, s.ID, s.Name)
	}
	if hasDefaultLane(doc) {
		addLane(defaultLaneIdx, "", "(unassigned)")
	}

	var maxY float64
	top := opt.SwimlaneHeaderH + opt.RowGap/2
	for li, rest := range ranks {
		rows := 1
		for len(rest) > 0 {
			lane := laneOf(rest[0])
			end := slices.IndexFunc(rest, func(n *Node) bool { return laneOf(n) != lane })
			if end < 0 {
				end = len(rest)
			}
			nodes := rest[:end]
			rest = rest[end:]
			laneWidth := laneX[lane+1] - laneX[lane]
			for i, n := range nodes {
				row := i / activityColumns
				rows = max(rows, row+1)
				inRow := min(len(nodes)-row*activityColumns, activityColumns)
				rowLeft := laneX[lane] + (laneWidth-float64(inRow)*opt.SwimlaneWidth)/2

				w, h := activityNodeSize(n.Shape, opt)
				x := rowLeft + float64(i%activityColumns)*opt.SwimlaneWidth + (opt.SwimlaneWidth-w)/2
				if len(nodes) == 1 && (n.Shape == ShapeFork || n.Shape == ShapeJoin) {
					// The bar spans the parallel steps beside each other.
					x, w = laneX[lane]+20, laneWidth-40
				}
				y := top + float64(row)*rowStride
				out.Nodes = append(out.Nodes, NodeLayout{
					ID:         n.ID,
					Label:      n.Label,
					Shape:      resolveActivityShape(n.Shape),
					SwimlaneID: n.SwimlaneID,
					Rank:       li,
					X:          x,
					Y:          y,
					Width:      w,
					Height:     h,
				})
				maxY = max(maxY, y+h)
			}
		}
		top += float64(rows) * rowStride
	}

	for _, e := range doc.Edges {
		out.Edges = append(out.Edges, EdgeLayout(e))
	}

	// Patch swimlane heights.
	bottomY := maxY + opt.RowGap
	for i := range out.Swimlanes {
		out.Swimlanes[i].Height = bottomY
	}

	out.Width = laneX[totalLanes]
	out.Height = bottomY
	return out, nil
}

// activityColumns is how many steps of one lane and rank stand beside each
// other. More of them, such as steps not linked yet, continue below.
const activityColumns = 4

// activityNodeSize returns (width, height) for a given Activity shape.
func activityNodeSize(shape string, opt LayoutOptions) (float64, float64) {
	switch shape {
	case ShapeInitial, ShapeFinal:
		return 28, 28
	case ShapeFork, ShapeJoin:
		// A horizontal bar — wide and thin.
		return opt.SwimlaneWidth - 40, 8
	case ShapeADecision:
		return opt.NodeWidth - 30, opt.NodeHeight
	default:
		return opt.NodeWidth - 20, opt.NodeHeight
	}
}

func resolveActivityShape(s string) string {
	switch s {
	case ShapeInitial, ShapeFinal, ShapeActivity, ShapeADecision, ShapeFork, ShapeJoin:
		return s
	default:
		return ShapeActivity
	}
}

func hasDefaultLane(doc ActivityDocument) bool {
	known := make(map[string]struct{}, len(doc.Swimlanes))
	for _, s := range doc.Swimlanes {
		known[s.ID] = struct{}{}
	}
	for _, n := range doc.Nodes {
		if _, ok := known[n.SwimlaneID]; !ok || n.SwimlaneID == "" {
			return true
		}
	}
	return false
}

// layoutEmptySwimlanes returns just the swimlane columns when there
// are no nodes yet — useful so the user can see their swimlanes laid
// out even before placing activities.
func layoutEmptySwimlanes(lanes []Swimlane, opt LayoutOptions) []SwimlaneLayout {
	out := make([]SwimlaneLayout, 0, len(lanes))
	for i, s := range lanes {
		out = append(out, SwimlaneLayout{
			ID:     s.ID,
			Name:   s.Name,
			X:      float64(i) * opt.SwimlaneWidth,
			Y:      0,
			Width:  opt.SwimlaneWidth,
			Height: opt.SwimlaneHeaderH + 200,
		})
	}
	return out
}
