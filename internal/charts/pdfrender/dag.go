// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"encoding/json"

	"github.com/go-pdf/fpdf"

	"gopmgr/internal/charts"
	"gopmgr/internal/pdfdoc"
)

// nodeLayout mirrors dag.NodeLayout / flow.NodeLayout. We redeclare
// it here (rather than importing) so the JSON parser doesn't pull
// in the dag package's full surface. The wire format is stable.
type nodeLayout struct {
	ID     string  `json:"id"`
	Number string  `json:"number,omitempty"`
	Title  string  `json:"title"`
	Note   string  `json:"note,omitempty"`
	Owner  string  `json:"owner,omitempty"`
	Depth  int     `json:"depth"`
	X      float64 `json:"x"`
	Y      float64 `json:"y"`
	Width  float64 `json:"width"`
	Height float64 `json:"height"`
}

type edgeLayout struct {
	From        string  `json:"from"`
	To          string  `json:"to"`
	UnreadLabel string  `json:"unread_label"`
	LaneY       float64 `json:"lane_y"`
}

type layoutPayload struct {
	Nodes  []nodeLayout `json:"nodes"`
	Edges  []edgeLayout `json:"edges"`
	Width  float64      `json:"width"`
	Height float64      `json:"height"`
}

// renderDAG handles every DAG-family kind (WBS, Network, PERT, CPM,
// Cause-and-Effect). Fishbone has its own renderer because its body
// shape is different.
//
// Behaviour:
//
//   - WBS / Cause-Effect: layout body is a layoutPayload directly.
//   - Network / PERT / CPM: layout body is
//     {"layout": layoutPayload, "doc": LayeredDocument}. We only need
//     the layout for drawing.
//
// We attempt to unmarshal as the wrapped form first; if that fails
// or yields no nodes we fall back to the plain form.
func renderDAG(pdf *pdfdoc.PDF, kind string, body json.RawMessage, frame Frame) error {
	layout, err := unwrapLayout(body)
	if err != nil {
		return err
	}
	if len(layout.Nodes) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	scale, ox, oy := fit(layout.Width, layout.Height, frame.W, frame.H)
	if titlesTooSmall(pdf, layout.Nodes, scale, dagTitle) {
		frame.H -= drawPageNotice(pdf, frame, tooSmallNotice)
		scale, ox, oy = fit(layout.Width, layout.Height, frame.W, frame.H)
	}

	// Draw edges first so nodes overlay them.
	drawDAGEdges(pdf, kind, layout, frame, scale, ox, oy)

	// Nodes.
	for _, n := range layout.Nodes {
		drawDAGNode(pdf, kind, n, frame, scale, ox, oy)
	}
	return nil
}

// drawDAGEdges draws each link as an orthogonal connector through the
// midpoint. A work breakdown runs from top to bottom; every other kind runs
// from left to right, and there an arrowhead shows the direction, as on
// screen (LayeredDiagram.svelte).
func drawDAGEdges(pdf *pdfdoc.PDF, kind string, layout layoutPayload, frame Frame, scale, ox, oy float64) {
	pdf.SetDrawColor(110, 120, 140)
	pdf.SetFillColor(110, 120, 140)
	pdf.SetLineWidth(0.3)
	byID := indexNodes(layout.Nodes)
	for _, e := range layout.Edges {
		from, fok := byID[e.From]
		to, tok := byID[e.To]
		if !fok || !tok {
			continue
		}
		if kind == string(charts.KindWBS) {
			x1 := frame.X + ox + (from.X+from.Width/2)*scale
			y1 := frame.Y + oy + (from.Y+from.Height)*scale
			x2 := frame.X + ox + (to.X+to.Width/2)*scale
			y2 := frame.Y + oy + to.Y*scale
			midY := (y1 + y2) / 2
			pdf.Line(x1, y1, x1, midY)
			pdf.Line(x1, midY, x2, midY)
			pdf.Line(x2, midY, x2, y2)
			continue
		}
		if from.X > to.X {
			from, to = to, from // a cause tree lists the effect first
		}
		x1 := frame.X + ox + (from.X+from.Width)*scale
		y1 := frame.Y + oy + (from.Y+from.Height/2)*scale
		x2 := frame.X + ox + to.X*scale
		y2 := frame.Y + oy + (to.Y+to.Height/2)*scale
		if e.LaneY > 0 {
			// Up or down in the gaps beside the two boxes, which are 56
			// units wide (dag.DefaultLayeredOptions).
			lane := frame.Y + oy + e.LaneY*scale
			out, in := x1+28*scale, x2-28*scale
			pdf.Line(x1, y1, out, y1)
			pdf.Line(out, y1, out, lane)
			pdf.Line(out, lane, in, lane)
			pdf.Line(in, lane, in, y2)
			pdf.Line(in, y2, x2, y2)
		} else {
			midX := (x1 + x2) / 2
			pdf.Line(x1, y1, midX, y1)
			pdf.Line(midX, y1, midX, y2)
			pdf.Line(midX, y2, x2, y2)
		}
		head := min(1.6, (x2-x1)/3)
		pdf.Polygon([]fpdf.PointType{{X: x2, Y: y2}, {X: x2 - head, Y: y2 - head/2}, {X: x2 - head, Y: y2 + head/2}}, "F")
	}
}

// unwrapLayout tries the wrapped (layout/doc) form first, falls back
// to the bare layoutPayload form. Returns the layout regardless.
func unwrapLayout(body json.RawMessage) (layoutPayload, error) {
	var wrapped struct {
		Layout layoutPayload `json:"layout"`
	}
	if err := json.Unmarshal(body, &wrapped); err == nil && len(wrapped.Layout.Nodes) > 0 {
		return wrapped.Layout, nil
	}
	var plain layoutPayload
	if err := json.Unmarshal(body, &plain); err != nil {
		return layoutPayload{}, err
	}
	return plain, nil
}

func indexNodes(ns []nodeLayout) map[string]nodeLayout {
	m := make(map[string]nodeLayout, len(ns))
	for _, n := range ns {
		m[n.ID] = n
	}
	return m
}

// drawDAGNode renders one node box with its title. WBS-family
// (and Network/CPM/PERT) all use the same box-with-text style; the
// kind argument is reserved for future per-kind styling.
func drawDAGNode(pdf *pdfdoc.PDF, kind string, n nodeLayout, frame Frame, scale, ox, oy float64) {
	x := frame.X + ox + n.X*scale
	y := frame.Y + oy + n.Y*scale
	w := n.Width * scale
	h := n.Height * scale

	pdf.SetFillColor(30, 41, 59) // slate-800
	pdf.SetDrawColor(100, 116, 139)
	pdf.SetLineWidth(0.25)
	pdf.RoundedRect(x, y, w, h, min(1.2, h/8), "1234", "FD")

	pdf.SetTextColor(241, 245, 249) // slate-100
	titleH, titleW := dagTitle(w, h)
	pad := (w - titleW) / 2
	if n.Number != "" {
		drawFitted(pdf, x+pad, y+h*0.3, titleW, min(2.1, h*0.22), "B", n.Number)
	}
	drawFitted(pdf, x+pad, y+h*0.64, titleW, titleH, "B", n.Title)

	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
}

// dagTitle is the height of a title, and the width it has, in a box: 7 points
// in one of the usual size, and smaller in a smaller one.
func dagTitle(w, h float64) (height, width float64) {
	return min(2.47, h*0.3), w - 2*min(1, w/10)
}

// Type smaller than this many points is flagged as too small for paper.
const smallestType = 5.0

const tooSmallNotice = "Some text here is too small to read on paper. Zoom in, or open the chart in GoPMgr."

// titlesTooSmall reports whether a title is set below smallestType at scale.
// place gives the height and width of a title in a box of w by h.
func titlesTooSmall(pdf *pdfdoc.PDF, nodes []nodeLayout, scale float64, place func(w, h float64) (float64, float64)) bool {
	for _, n := range nodes {
		height, width := place(n.Width*scale, n.Height*scale)
		if fittedSize(pdf, width, height, "B", n.Title) < smallestType {
			return true
		}
	}
	return false
}

// truncatePDF trims a label to roughly fit a given pixel width in
// the chosen font size. Conservative; favours showing too little
// rather than overflowing the cell.
func truncatePDF(s string, maxChars int) string {
	if maxChars < 4 {
		maxChars = 4
	}
	return pdfdoc.Truncate(s, maxChars)
}

func drawEmptyChartPlaceholder(pdf *pdfdoc.PDF, frame Frame, label string) {
	pdf.SetFont("Helvetica", "I", 9)
	setText(pdf, inkMuted)
	pdf.SetXY(frame.X, frame.Y+frame.H/2-3)
	pdf.CellFormat(frame.W, 6, label, "", 0, "C", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
}
