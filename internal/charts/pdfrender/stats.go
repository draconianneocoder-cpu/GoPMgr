// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/go-pdf/fpdf"

	"gopmgr/internal/charts/stats"
	"gopmgr/internal/pdfdoc"
)

// Local mirrors of stats.StatsLayout. The values keep the stats type, in
// which an empty number is NaN: a gap that every drawing helper must skip.
type statsSeries struct {
	Name   string        `json:"name"`
	Values stats.Numbers `json:"values"`
	Type   string        `json:"type,omitempty"`
	Color  string        `json:"color,omitempty"`
	YAxis  string        `json:"y_axis,omitempty"`
	Dashed bool          `json:"dashed,omitempty"`
}
type axisConfig struct {
	Label string   `json:"label,omitempty"`
	Type  string   `json:"type,omitempty"`
	Min   *float64 `json:"min,omitempty"`
	Max   *float64 `json:"max,omitempty"`
}
type annotation struct {
	Type   string  `json:"type"`
	Value  float64 `json:"value"`
	Label  string  `json:"label,omitempty"`
	Color  string  `json:"color,omitempty"`
	Dashed bool    `json:"dashed,omitempty"`
}
type pointFlag struct {
	Series int    `json:"series"`
	Point  int    `json:"point"`
	Color  string `json:"color"`
	Reason string `json:"reason,omitempty"`
}
type pieSlice struct {
	Label string  `json:"label"`
	Value float64 `json:"value"`
	Pct   float64 `json:"pct"`
	Color string  `json:"color,omitempty"`
}
type statsLayout struct {
	Kind        string        `json:"kind"`
	Title       string        `json:"title,omitempty"`
	XAxis       axisConfig    `json:"x_axis"`
	YAxis       axisConfig    `json:"y_axis"`
	YAxisRight  *axisConfig   `json:"y_axis_right,omitempty"`
	Categories  []string      `json:"categories,omitempty"`
	Series      []statsSeries `json:"series,omitempty"`
	Stacked     bool          `json:"stacked,omitempty"`
	Slices      []pieSlice    `json:"slices,omitempty"`
	Annotations []annotation  `json:"annotations,omitempty"`
	Flags       []pointFlag   `json:"flags,omitempty"`
}

func renderStats(pdf *pdfdoc.PDF, kind string, body json.RawMessage, frame Frame) error {
	var l statsLayout
	if err := parseBody(body, &l); err != nil {
		return err
	}
	if kind == "pie" {
		return renderPie(pdf, l, frame)
	}
	return renderCartesian(pdf, l, frame)
}

// ---------- Pie ----------

func renderPie(pdf *pdfdoc.PDF, l statsLayout, frame Frame) error {
	if len(l.Slices) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}
	var total float64
	for _, s := range l.Slices {
		total += s.Value
	}
	if total <= 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(no values)")
		return nil
	}

	// Pie circle on the left half, legend on the right.
	pieW := frame.W * 0.55
	legW := frame.W - pieW
	cx := frame.X + pieW/2
	cy := frame.Y + frame.H/2
	r := math.Min(pieW, frame.H) / 2 * 0.85

	// Approximate wedges with thin triangular polygons. 48 segments
	// per wedge is plenty smooth at typical print sizes.
	startAngle := -math.Pi / 2 // start at 12 o'clock
	// A white edge (the paper) keeps neighbouring slices apart.
	pdf.SetDrawColor(255, 255, 255)
	pdf.SetLineWidth(0.5)
	for i, s := range l.Slices {
		fr, fg, fb := paletteRGB(i, s.Color)
		pdf.SetFillColor(fr, fg, fb)
		sweep := (s.Value / total) * 2 * math.Pi
		drawPieWedge(pdf, cx, cy, r, startAngle, startAngle+sweep)
		startAngle += sweep
	}

	// Legend.
	pdf.SetFont("Helvetica", "", 7)
	// Centre the legend on the pie; a legend taller than the frame starts
	// at the top and stops at the bottom edge.
	yCursor := math.Max(frame.Y+4, cy-float64(len(l.Slices))*7/2)
	for i, s := range l.Slices {
		// The last entry that fits gives way to a notice if more follow.
		if left := len(l.Slices) - i; left > 1 && yCursor+7 > frame.Y+frame.H-4 {
			setText(pdf, inkMuted)
			pdf.SetXY(frame.X+pieW+7, yCursor-0.5)
			pdf.CellFormat(legW-10, 3, fmt.Sprintf("… and %d more", left), "", 0, "L", false, 0, "")
			break
		}
		fr, fg, fb := paletteRGB(i, s.Color)
		pdf.SetFillColor(fr, fg, fb)
		pdf.Rect(frame.X+pieW+2, yCursor, 3, 3, "F")
		setText(pdf, inkPrimary)
		pdf.SetXY(frame.X+pieW+7, yCursor-0.5)
		label := pdfdoc.Truncate(s.Label, 22)
		pdf.CellFormat(legW-10, 3, label, "", 0, "L", false, 0, "")
		pdf.SetXY(frame.X+pieW+7, yCursor+2.5)
		pdf.SetFont("Helvetica", "I", 6)
		setText(pdf, inkMuted)
		pdf.CellFormat(legW-10, 2.5,
			gpct(s.Pct), "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 7)
		yCursor += 7
	}
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// drawPieWedge draws a single pie wedge as a many-sided polygon
// going from `start` to `end` (radians, 0 = 3 o'clock).
func drawPieWedge(pdf *pdfdoc.PDF, cx, cy, r, start, end float64) {
	const segs = 48
	pts := []fpdf.PointType{{X: cx, Y: cy}}
	step := (end - start) / segs
	for i := 0; i <= segs; i++ {
		a := start + step*float64(i)
		pts = append(pts, fpdf.PointType{
			X: cx + math.Cos(a)*r,
			Y: cy + math.Sin(a)*r,
		})
	}
	pdf.Polygon(pts, "FD")
}

// ---------- Cartesian (line / bar / pareto / burnup / burndown /
// cumulative_flow / control) ----------

func renderCartesian(pdf *pdfdoc.PDF, l statsLayout, frame Frame) error {
	if len(l.Series) == 0 || len(l.Categories) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	// Plot area: leave room for axis labels.
	padL, padR, padT, padB := 12.0, 8.0, 4.0, 10.0
	if l.YAxisRight != nil {
		padR = 14
	}
	plot := Frame{
		X: frame.X + padL,
		Y: frame.Y + padT,
		W: frame.W - padL - padR,
		H: frame.H - padT - padB,
	}

	// Y-axis bounds: scan all left-axis series.
	yMin, yMax := scanYBounds(l.Series, l.Stacked, "left")
	if l.YAxis.Min != nil {
		yMin = *l.YAxis.Min
	}
	if l.YAxis.Max != nil {
		yMax = *l.YAxis.Max
	}
	// Reference lines on the value axis (control limits, means) widen it
	// unless the user fixed that end, so none is left off the page.
	if l.YAxisRight == nil {
		for _, a := range l.Annotations {
			if a.Type != "horizontal_line" {
				continue
			}
			if l.YAxis.Min == nil && a.Value < yMin {
				yMin = a.Value
			}
			if l.YAxis.Max == nil && a.Value > yMax {
				yMax = a.Value
			}
		}
	}
	yMax = axisTop(yMin, yMax)

	// Plot frame
	setDraw(pdf, frameInk)
	pdf.SetLineWidth(0.2)
	pdf.Rect(plot.X, plot.Y, plot.W, plot.H, "D")

	// Y-axis ticks (4 divisions).
	pdf.SetFont("Helvetica", "", 6)
	setText(pdf, inkMuted)
	setDraw(pdf, gridInk)
	pdf.SetLineWidth(0.1)
	for i := 0; i <= 4; i++ {
		v := yMin + (yMax-yMin)*float64(i)/4
		y := plot.Y + plot.H - (v-yMin)/(yMax-yMin)*plot.H
		pdf.Line(plot.X, y, plot.X+plot.W, y) // gridline
		pdf.SetXY(frame.X, y-1.5)
		pdf.CellFormat(padL-1, 3, gnum(v), "", 0, "R", false, 0, "")
	}

	// X-axis category labels (every ceil(n/10)th label to avoid clutter).
	n := len(l.Categories)
	if n > 0 {
		stride := 1
		if n > 10 {
			stride = (n + 9) / 10
		}
		colW := plot.W / float64(n)
		for i, c := range l.Categories {
			if i%stride != 0 && i != n-1 {
				continue
			}
			x := plot.X + (float64(i)+0.5)*colW
			pdf.SetXY(x-6, plot.Y+plot.H+0.5)
			pdf.CellFormat(12, 3, c, "", 0, "C", false, 0, "")
		}
	}

	// Bar series: drawn first so lines lay on top.
	hasBars := false
	for _, s := range l.Series {
		if s.Type == "bar" {
			hasBars = true
		}
	}
	if hasBars {
		drawBars(pdf, l, plot, yMin, yMax)
	}

	// Stacked area: collapse all series into one stack and fill.
	if l.Stacked {
		drawStackedAreas(pdf, l, plot, yMin, yMax)
	}

	// Line series. On stacked areas each line is the edge of its area.
	stack := make([]float64, n)
	for i, s := range l.Series {
		if s.Type == "bar" {
			continue
		}
		if l.Stacked {
			s.Values = append(stats.Numbers{}, s.Values...)
			for p := 0; p < n && p < len(s.Values); p++ {
				stack[p] += s.Values[p]
				s.Values[p] = stack[p]
			}
		}
		if s.YAxis == "right" {
			drawRightAxisLine(pdf, l, s, plot)
			continue
		}
		drawLineSeries(pdf, s, i, l.Flags, plot, yMin, yMax, len(l.Categories))
	}

	// Annotations (Mean / UCL / LCL, or Pareto's 80% line, which belongs
	// to the percentage axis).
	aMin, aMax := yMin, yMax
	if l.YAxisRight != nil {
		aMin, aMax = rightAxisRange(l.YAxisRight)
	}
	for _, a := range l.Annotations {
		if a.Type != "horizontal_line" {
			continue
		}
		if a.Value < aMin || a.Value > aMax {
			continue
		}
		y := plot.Y + plot.H - (a.Value-aMin)/(aMax-aMin)*plot.H
		r, g, b := neutralRef[0], neutralRef[1], neutralRef[2]
		if a.Color != "" {
			r, g, b = paletteRGB(0, a.Color)
		}
		pdf.SetDrawColor(r, g, b)
		pdf.SetLineWidth(0.25)
		if a.Dashed {
			drawDashedLine(pdf, plot.X, y, plot.X+plot.W, y, 1.2, 0.8)
		} else {
			pdf.Line(plot.X, y, plot.X+plot.W, y)
		}
		if a.Label != "" {
			pdf.SetFont("Helvetica", "", 5)
			setText(pdf, inkMuted) // labels wear text colour; the line carries identity
			pdf.SetXY(plot.X+0.5, y-2.2)
			pdf.CellFormat(20, 2, a.Label, "", 0, "L", false, 0, "")
		}
	}

	// Right-axis (Pareto cumulative %): light grey ticks at 50/100.
	if l.YAxisRight != nil {
		drawRightAxisTicks(pdf, plot, l.YAxisRight)
	}

	// What the axes count: the value axis above its numbers, the other one
	// between its labels and the legend.
	pdf.SetFont("Helvetica", "", 6)
	setText(pdf, inkMuted)
	axisName := func(y, x, w float64, align, name string) {
		if name != "" {
			pdf.SetXY(x, y)
			pdf.CellFormat(w, 3, fitted(pdf, name, w-2*pdf.GetCellMargin()), "", 0, align, false, 0, "")
		}
	}
	axisName(frame.Y+0.3, plot.X, plot.W/2, "L", l.YAxis.Label)
	if l.YAxisRight != nil {
		axisName(frame.Y+0.3, plot.X+plot.W/2, plot.W/2, "R", l.YAxisRight.Label)
	}
	axisName(plot.Y+plot.H+3.5, plot.X, plot.W, "C", l.XAxis.Label)

	// Legend (bottom of the frame, small).
	drawStatsLegend(pdf, l.Series, frame)

	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// ---------- Series drawing helpers ----------

func drawBars(pdf *pdfdoc.PDF, l statsLayout, plot Frame, yMin, yMax float64) {
	n := len(l.Categories)
	if n == 0 {
		return
	}
	colW := plot.W / float64(n)

	// Count bar series; multi-series bars get split into sub-bars.
	var barSeries []statsSeries
	var barSeriesIdx []int
	for i, s := range l.Series {
		if s.Type == "bar" {
			barSeries = append(barSeries, s)
			barSeriesIdx = append(barSeriesIdx, i)
		}
	}
	if len(barSeries) == 0 {
		return
	}
	groupPad := colW * 0.1
	barW := (colW - 2*groupPad) / float64(len(barSeries))

	zeroY := plot.Y + plot.H - (math.Max(0, -yMin))/(yMax-yMin)*plot.H

	for si, s := range barSeries {
		fr, fg, fb := paletteRGB(barSeriesIdx[si], s.Color)
		pdf.SetFillColor(fr, fg, fb)
		pdf.SetDrawColor(fr, fg, fb)
		for i, v := range s.Values {
			if i >= n {
				break
			}
			if math.IsNaN(v) {
				continue
			}
			x := plot.X + float64(i)*colW + groupPad + float64(si)*barW
			y := plot.Y + plot.H - (v-yMin)/(yMax-yMin)*plot.H
			h := zeroY - y
			if h < 0 {
				h = -h
				y = zeroY
			}
			pdf.Rect(x, y, barW*0.85, h, "F")
		}
	}
}

func drawStackedAreas(pdf *pdfdoc.PDF, l statsLayout, plot Frame, yMin, yMax float64) {
	n := len(l.Categories)
	if n == 0 {
		return
	}
	colW := plot.W / float64(n)
	at := func(i int, v float64) fpdf.PointType {
		return fpdf.PointType{X: plot.X + (float64(i)+0.5)*colW, Y: plot.Y + plot.H - (v-yMin)/(yMax-yMin)*plot.H}
	}
	stack := make([]float64, n) // running totals per point
	for si, s := range l.Series {
		fr, fg, fb := paletteRGB(si, s.Color)
		pdf.SetFillColor(fr, fg, fb)
		pdf.SetDrawColor(fr, fg, fb)
		pdf.SetAlpha(0.55, "Normal")
		// One polygon per unbroken run of values: along the bottom, then
		// back along the top. An empty run has no corners and draws nothing.
		end := min(n, len(s.Values))
		for from := 0; from < end; from++ {
			to := from
			for to < end && !math.IsNaN(s.Values[to]) {
				to++
			}
			var pts []fpdf.PointType
			for _, i := range visiblePoints(stack[from:to], colW, nil) {
				pts = append(pts, at(from+i, stack[from+i]))
			}
			for i := from; i < to; i++ {
				stack[i] += s.Values[i]
			}
			top := visiblePoints(stack[from:to], colW, nil)
			for _, i := range slices.Backward(top) {
				pts = append(pts, at(from+i, stack[from+i]))
			}
			pdf.Polygon(pts, "F")
			from = to
		}
		pdf.SetAlpha(1.0, "Normal")
	}
}

func drawLineSeries(pdf *pdfdoc.PDF, s statsSeries, idx int, flags []pointFlag, plot Frame, yMin, yMax float64, nCats int) {
	fr, fg, fb := paletteRGB(idx, s.Color)
	pdf.SetDrawColor(fr, fg, fb)
	pdf.SetLineWidth(0.5)
	n := len(s.Values)
	if n > nCats {
		n = nCats
	}
	colW := plot.W / float64(nCats)
	flagged := make(map[int]bool)
	for _, f := range flags {
		if f.Series == idx {
			flagged[f.Point] = true
		}
	}
	missing := func(i int) bool { return i < 0 || i >= n || math.IsNaN(s.Values[i]) }
	var prevX, prevY float64
	connected := false // to the point before, without a gap between
	dashed := 0.0      // the length of a dashed line so far
	for _, i := range visiblePoints(s.Values[:n], colW, flagged) {
		if missing(i) {
			connected = false
			continue
		}
		x := plot.X + (float64(i)+0.5)*colW
		y := plot.Y + plot.H - (s.Values[i]-yMin)/(yMax-yMin)*plot.H
		if connected {
			if s.Dashed {
				dashed = continueDashedLine(pdf, prevX, prevY, x, y, 1.2, 0.8, dashed)
			} else {
				pdf.Line(prevX, prevY, x, y)
			}
		}
		prevX, prevY, connected = x, y, true
		// Point marker; red for flagged points (Control chart). Where
		// markers would cover each other, only a point that no line reaches
		// has one.
		if colW < 2*pointRadius && !flagged[i] && (!missing(i-1) || !missing(i+1)) {
			continue
		}
		if flagged[i] {
			fr2, fg2, fb2 := paletteRGB(0, "#ef4444")
			pdf.SetFillColor(fr2, fg2, fb2)
		} else {
			pdf.SetFillColor(fr, fg, fb)
		}
		pdf.Circle(x, y, pointRadius, "F")
	}
}

// pointRadius is that of the dot on each point of a line, in millimetres.
const pointRadius = 0.8

// visiblePoints returns which points of a series to draw, in order. Where
// many share a fifth of a millimetre, less than half the width of a line, it
// keeps the first, last, lowest and highest of each fifth and the flagged
// points, so the drawing looks the same and its size does not grow with the
// series.
func visiblePoints(values []float64, colW float64, flagged map[int]bool) []int {
	width := int(0.2 / colW)
	if width < 4 {
		width = 1 // too few to gain by it
	}
	var kept []int
	for from := 0; from < len(values); from += width {
		to := min(from+width, len(values))
		lowest, highest := -1, -1
		for i := from; i < to; i++ {
			if math.IsNaN(values[i]) {
				continue
			}
			if lowest < 0 || values[i] < values[lowest] {
				lowest = i
			}
			if highest < 0 || values[i] > values[highest] {
				highest = i
			}
			if flagged[i] {
				kept = append(kept, i)
			}
		}
		for _, i := range []int{from, to - 1, lowest, highest} {
			if i >= 0 {
				kept = append(kept, i)
			}
		}
	}
	slices.Sort(kept)
	return slices.Compact(kept)
}

// drawRightAxisLine draws a series mapped onto a 0..100 right axis
// (Pareto cumulative percentage).
func drawRightAxisLine(pdf *pdfdoc.PDF, l statsLayout, s statsSeries, plot Frame) {
	rMin, rMax := rightAxisRange(l.YAxisRight)
	fr, fg, fb := paletteRGB(len(printPalette)-1, s.Color) // red when unset
	pdf.SetDrawColor(fr, fg, fb)
	pdf.SetLineWidth(0.5)
	n := len(s.Values)
	nCats := len(l.Categories)
	if nCats == 0 {
		return
	}
	colW := plot.W / float64(nCats)
	var prevX, prevY float64
	for i := 0; i < n && i < nCats; i++ {
		if math.IsNaN(s.Values[i]) {
			continue
		}
		x := plot.X + (float64(i)+0.5)*colW
		y := plot.Y + plot.H - (s.Values[i]-rMin)/(rMax-rMin)*plot.H
		if i > 0 && !math.IsNaN(s.Values[i-1]) {
			pdf.Line(prevX, prevY, x, y)
		}
		prevX, prevY = x, y
		pdf.SetFillColor(fr, fg, fb)
		pdf.Circle(x, y, 0.8, "F")
	}
}

func drawRightAxisTicks(pdf *pdfdoc.PDF, plot Frame, ax *axisConfig) {
	min, max := rightAxisRange(ax)
	pdf.SetFont("Helvetica", "", 6)
	setText(pdf, inkMuted)
	for i := 0; i <= 2; i++ {
		v := min + (max-min)*float64(i)/2
		y := plot.Y + plot.H - (v-min)/(max-min)*plot.H
		pdf.SetXY(plot.X+plot.W+0.5, y-1.5)
		pdf.CellFormat(12, 3, gnum(v)+"%", "", 0, "L", false, 0, "")
	}
}

func drawStatsLegend(pdf *pdfdoc.PDF, series []statsSeries, frame Frame) {
	pdf.SetFont("Helvetica", "", 6)
	cursor := frame.X + 2
	yLegend := frame.Y + frame.H - 3.5
	noticeW := pdf.GetStringWidth("… and 99 more") + 2
	for i, s := range series {
		w := pdf.GetStringWidth(s.Name) + 4
		limit := frame.X + frame.W
		if i < len(series)-1 {
			limit -= noticeW
		}
		if i > 0 && cursor+3+w > limit {
			setText(pdf, inkMuted)
			pdf.SetXY(cursor, yLegend-0.4)
			pdf.CellFormat(noticeW, 3, fmt.Sprintf("… and %d more", len(series)-i), "", 0, "L", false, 0, "")
			break
		}
		fr, fg, fb := paletteRGB(i, s.Color)
		pdf.SetFillColor(fr, fg, fb)
		pdf.Rect(cursor, yLegend, 2.5, 2.5, "F")
		setText(pdf, inkMuted)
		pdf.SetXY(cursor+3, yLegend-0.4)
		pdf.CellFormat(w, 3, s.Name, "", 0, "L", false, 0, "")
		cursor += w + 4
	}
	pdf.SetTextColor(0, 0, 0)
}

// ---------- helpers ----------

func scanYBounds(series []statsSeries, stacked bool, side string) (lo, hi float64) {
	lo, hi = 0, 0
	first := true
	if stacked {
		// For stacked series, the y-bound is the per-point sum.
		var sums []float64
		for _, s := range series {
			if s.YAxis == "right" {
				continue
			}
			for i, v := range s.Values {
				if i >= len(sums) {
					sums = append(sums, 0)
				}
				if !math.IsNaN(v) {
					sums[i] += v
				}
			}
		}
		for _, v := range sums {
			if first || v < lo {
				lo = v
			}
			if first || v > hi {
				hi = v
			}
			first = false
		}
	} else {
		for _, s := range series {
			if (side == "left" && s.YAxis == "right") || (side == "right" && s.YAxis != "right") {
				continue
			}
			for _, v := range s.Values {
				if math.IsNaN(v) {
					continue
				}
				if first || v < lo {
					lo = v
				}
				if first || v > hi {
					hi = v
				}
				first = false
			}
		}
	}
	if first {
		return 0, 1
	}
	if lo > 0 {
		lo = 0 // anchor y=0 when all values are positive
	}
	if hi < 0 {
		hi = 0 // and when all are negative, as bars hang from it
	}
	return lo, hi
}

// Exported charts are printed on white paper, so they use the light-theme
// steps of the app's series palette (frontend _stats_types.ts
// SERIES_PALETTE.light, checked with the dataviz palette validator) and
// dark ink for text. The former dark-only colours, which the stats
// layouts still send, map to the same hue: cyan #22d3ee measured 1.7:1 on
// white, and legend text 1.5:1.
var (
	inkPrimary = [3]int{15, 23, 42}    // slate-900, 17.9:1 on white
	inkMuted   = [3]int{71, 85, 105}   // slate-600, 7.6:1
	frameInk   = [3]int{148, 163, 184} // slate-400, plot outline
	gridInk    = [3]int{226, 232, 240} // slate-200, recessive gridlines
	neutralRef = [3]int{100, 116, 139} // slate-500, reference lines such as a mean
)

var printPalette = [8][3]int{
	{42, 120, 214},  // blue
	{235, 104, 52},  // orange
	{27, 175, 122},  // aqua
	{237, 161, 0},   // yellow
	{232, 123, 164}, // magenta
	{0, 131, 0},     // green
	{98, 80, 214},   // violet
	{227, 73, 72},   // red
}

// legacySeriesSlots matches frontend LEGACY_SERIES_SLOTS; -1 is the
// neutral reference colour.
var legacySeriesSlots = map[string]int{
	"#22d3ee": 0, "#f59e0b": 1, "#22c55e": 5, "#a855f7": 6,
	"#ef4444": 7, "#0ea5e9": 2, "#eab308": 3, "#94a3b8": -1,
}

// paletteRGB returns the print colour for series idx: its palette slot
// when hex is empty, the print step of the same hue for a former default,
// and any other colour as given.
func paletteRGB(idx int, hex string) (int, int, int) {
	if hex == "" {
		c := printPalette[idx%len(printPalette)]
		return c[0], c[1], c[2]
	}
	if slot, ok := legacySeriesSlots[strings.ToLower(hex)]; ok {
		if slot < 0 {
			return neutralRef[0], neutralRef[1], neutralRef[2]
		}
		c := printPalette[slot]
		return c[0], c[1], c[2]
	}
	c := printPalette[0]
	return hexRGB(hex, c[0], c[1], c[2])
}

// rightAxisRange returns a right axis's bounds, 0..100 by default. The upper
// one is always above the lower one.
func rightAxisRange(ax *axisConfig) (float64, float64) {
	lo, hi := 0.0, 100.0
	if ax != nil && ax.Min != nil {
		lo = *ax.Min
	}
	if ax != nil && ax.Max != nil {
		hi = *ax.Max
	}
	return lo, axisTop(lo, hi)
}

// axisTop returns hi, or a value above lo when hi is not: positions on an
// axis are divided by its span. Next to a very large lo, adding 1 changes
// nothing, so it is then the next number up.
func axisTop(lo, hi float64) float64 {
	if hi > lo {
		return hi
	}
	return max(lo+1, math.Nextafter(lo, math.Inf(1)))
}

func setText(pdf *pdfdoc.PDF, c [3]int) { pdf.SetTextColor(c[0], c[1], c[2]) }
func setDraw(pdf *pdfdoc.PDF, c [3]int) { pdf.SetDrawColor(c[0], c[1], c[2]) }

// hexRGB parses "#RRGGBB". On parse failure it returns the fallback
// triple.
func hexRGB(hex string, fr, fg, fb int) (int, int, int) {
	if hex == "" {
		return fr, fg, fb
	}
	s := hex
	if s[0] == '#' {
		s = s[1:]
	}
	if len(s) != 6 {
		return fr, fg, fb
	}
	var r, g, b int
	if _, err := fmtSscanfHex(s, &r, &g, &b); err != nil {
		return fr, fg, fb
	}
	return r, g, b
}

// fmtSscanfHex parses a 6-char hex string into three ints. We avoid
// the strconv/fmt boilerplate of three separate parses.
func fmtSscanfHex(s string, r, g, b *int) (int, error) {
	parse := func(t string) (int, error) {
		var v int
		for _, c := range t {
			v *= 16
			switch {
			case c >= '0' && c <= '9':
				v += int(c - '0')
			case c >= 'a' && c <= 'f':
				v += int(c-'a') + 10
			case c >= 'A' && c <= 'F':
				v += int(c-'A') + 10
			default:
				return 0, errInvalidHex
			}
		}
		return v, nil
	}
	rr, err := parse(s[0:2])
	if err != nil {
		return 0, err
	}
	gg, err := parse(s[2:4])
	if err != nil {
		return 0, err
	}
	bb, err := parse(s[4:6])
	if err != nil {
		return 0, err
	}
	*r, *g, *b = rr, gg, bb
	return 3, nil
}

type errHexT struct{}

func (errHexT) Error() string { return "invalid hex" }

var errInvalidHex = errHexT{}

// gnum is the compact text of an axis value: a whole number, or one decimal,
// which usually fits the width of a tick label.
func gnum(v float64) string {
	switch {
	case math.IsNaN(v) || math.IsInf(v, 0):
		return "—"
	case math.Abs(v) >= 1e15: // too wide for a label
		return strconv.FormatFloat(v, 'g', 3, 64)
	case v == math.Trunc(v):
		return strconv.FormatFloat(v+0, 'f', 0, 64) // + 0 turns -0 into 0
	}
	return strconv.FormatFloat(math.Round(v*10)/10+0, 'f', 1, 64)
}

func gpct(v float64) string {
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return "—%"
	}
	return strconv.FormatFloat(math.Round(v*10)/10+0, 'f', 1, 64) + "%"
}

func drawDashedLine(pdf *pdfdoc.PDF, x1, y1, x2, y2, dash, gap float64) {
	continueDashedLine(pdf, x1, y1, x2, y2, dash, gap, 0)
}

// continueDashedLine draws one part of a dashed line that began done
// millimetres before, and returns how long the line is at its end.
func continueDashedLine(pdf *pdfdoc.PDF, x1, y1, x2, y2, dash, gap, done float64) float64 {
	length := math.Hypot(x2-x1, y2-y1)
	if length == 0 {
		return done
	}
	at := func(d float64) (x, y float64) { return x1 + (x2-x1)*d/length, y1 + (y2-y1)*d/length }
	for start := -math.Mod(done, dash+gap); start < length; start += dash + gap {
		if start+dash <= 0 {
			continue // this dash ended before this part
		}
		fromX, fromY := at(max(start, 0))
		toX, toY := at(min(start+dash, length))
		pdf.Line(fromX, fromY, toX, toY)
	}
	return done + length
}
