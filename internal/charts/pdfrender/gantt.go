// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/go-pdf/fpdf"

	"gopmgr/internal/pdfdoc"
)

// ganttRow / ganttLayout mirror dag.GanttRow / dag.GanttLayout (wire
// format is stable; redeclared to keep the parser dependency-light,
// matching nodeLayout's precedent).
type ganttRow struct {
	ID                  string         `json:"id"`
	Label               string         `json:"label"`
	ES                  float64        `json:"es"`
	EF                  float64        `json:"ef"`
	IsCritical          bool           `json:"is_critical"`
	Milestone           bool           `json:"milestone"`
	NoDuration          bool           `json:"no_duration,omitempty"`
	PercentComplete     float64        `json:"percent_complete"`
	StartDate           string         `json:"start_date,omitempty"`
	FinishDate          string         `json:"finish_date,omitempty"`
	WorkSegments        []ganttSegment `json:"work_segments,omitempty"`
	Overallocated       bool           `json:"overallocated,omitempty"`
	ConstraintViolated  bool           `json:"constraint_violated,omitempty"`
	ConstraintUnapplied string         `json:"constraint_unapplied,omitempty"`
}

// ganttSegment is one absolute working-day run of a split task (same axis
// as ES/EF).
type ganttSegment struct {
	Start float64 `json:"start"`
	End   float64 `json:"end"`
}

// rightEdge is the row's rightmost occupied offset: EF, or the last split
// segment end when the task is interrupted past its contiguous finish.
func (r ganttRow) rightEdge() float64 {
	edge := r.EF
	for _, s := range r.WorkSegments {
		if s.End > edge {
			edge = s.End
		}
	}
	return edge
}

// ganttDep is a link between two rows.
type ganttDep struct {
	From        string `json:"from"`
	To          string `json:"to"`
	UnreadLabel string `json:"unread_label,omitempty"`
}

type ganttLayout struct {
	Rows    []ganttRow `json:"rows"`
	Deps    []ganttDep `json:"deps"`
	Horizon float64    `json:"horizon"`
}

// notes is the text beside the row: its dates, and in words what its color
// and marks stand for, which a page printed in grey does not show.
func (r ganttRow) notes() string {
	var notes []string
	add := func(note string, when bool) {
		if when {
			notes = append(notes, note)
		}
	}
	add(r.StartDate+" → "+r.FinishDate, r.StartDate != "")
	add("critical", r.IsCritical)
	add(dayNumber(min(100, r.PercentComplete))+"% done", r.PercentComplete > 0)
	add("no duration entered", r.NoDuration)
	add("constraint not met", r.ConstraintViolated)
	add("constraint not applied", r.ConstraintUnapplied != "" && !r.ConstraintViolated)
	add("overbooked", r.Overallocated)
	return strings.Join(notes, " · ")
}

// noteGap is the space between the row's bar and its notes, in millimetres.
func (r ganttRow) noteGap() float64 {
	if r.Milestone {
		return 1.5 + ganttBarH/2 // the diamond reaches past its day
	}
	return 1.5
}

const (
	ganttRowH = 7.0
	ganttBarH = 4.0
)

// renderGantt draws schedule bars over a numbered axis of working days: a
// column of names, critical bars in red, progress as a darker inner bar,
// milestones as diamonds, links, and notes beside the bars.
func renderGantt(pdf *pdfdoc.PDF, body json.RawMessage, capacityUnread bool, frame Frame) error {
	// The body is the wrapped {layout, doc} form.
	var wrapped struct {
		Layout ganttLayout `json:"layout"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return err
	}
	layout := wrapped.Layout
	if len(layout.Rows) == 0 {
		pdf.SetFont("Helvetica", "I", 9)
		pdf.Text(frame.X+2, frame.Y+6, "No scheduled tasks.")
		return nil
	}
	if layout.Horizon <= 0 {
		layout.Horizon = 1 // only zero-length tasks: draw them on day 0
	}

	unread := 0
	for _, d := range layout.Deps {
		if d.UnreadLabel != "" {
			unread++
		}
	}
	frame.H -= drawScheduleNotices(pdf, frame, capacityUnread, unread)

	const labelW = 45.0
	const axisH = 4.0
	const rowH = ganttRowH
	const barH = ganttBarH

	axisY := frame.Y
	frame.Y += axisH
	frame.H -= axisH

	maxRows := max(1, int(frame.H/rowH))
	rows := layout.Rows
	if len(rows) > maxRows {
		rows = rows[:maxRows-1] // the last row says how many are left out
	}

	// Notes stand right of their bar, or left of it at the end of the
	// schedule. When one has room on neither side, the bars leave room for
	// the widest on the right.
	chartX := frame.X + labelW
	chartW := frame.W - labelW
	right := chartX + chartW
	scale := chartW / layout.Horizon
	pdf.SetFont("Helvetica", "", 6)
	widest, blocked := 0.0, false
	for _, r := range rows {
		w := pdf.GetStringWidth(r.notes()) + r.noteGap()
		widest = max(widest, w)
		blocked = blocked || (chartX+r.rightEdge()*scale+w > right && r.ES*scale < w)
	}
	if blocked {
		chartW -= widest
		scale = chartW / layout.Horizon
	}

	// Light vertical day grid (skip when days are too dense).
	if step := pickGridStep(layout.Horizon, chartW); step > 0 {
		pdf.SetFont("Helvetica", "", 6)
		setText(pdf, inkMuted)
		pdf.Text(frame.X, axisY+axisH-1, "Working day")
		pdf.SetDrawColor(226, 232, 240)
		for d := 0.0; d <= layout.Horizon; d += step {
			x := chartX + d*scale
			pdf.Line(x, frame.Y, x, frame.Y+float64(len(rows))*rowH)
			number := dayNumber(d)
			pdf.Text(x-pdf.GetStringWidth(number)/2, axisY+axisH-1, number)
		}
	}

	// Links, under the bars: from the end of a task to the start of the next.
	// One to a row that is left out has nowhere to go.
	places := make(map[string]int, len(rows))
	for i, r := range rows {
		places[r.ID] = i
	}
	setDraw(pdf, neutralRef)
	pdf.SetLineWidth(0.2)
	for _, d := range layout.Deps {
		from, fromShown := places[d.From]
		to, toShown := places[d.To]
		if !fromShown || !toShown {
			continue
		}
		x1, x2 := chartX+rows[from].rightEdge()*scale, chartX+rows[to].ES*scale
		y1, y2 := frame.Y+(float64(from)+0.5)*rowH, frame.Y+(float64(to)+0.5)*rowH
		turn := min(max(x1+1.5, x2-1.5), right)
		pdf.Line(x1, y1, turn, y1)
		pdf.Line(turn, y1, turn, y2)
		pdf.Line(turn, y2, x2, y2)
	}

	for i, r := range rows {
		y := frame.Y + float64(i)*rowH
		barY := y + (rowH-barH)/2

		pdf.SetFont("Helvetica", "", 8)
		pdf.SetTextColor(30, 41, 59)
		pdf.Text(frame.X, y+rowH-2.2, fitted(pdf, r.Label, labelW-ganttBarH/2))

		if r.Milestone {
			// Diamond at ES.
			cx := chartX + r.ES*scale
			cy := barY + barH/2
			s := barH / 2
			pdf.SetFillColor(8, 145, 178)
			pdf.Polygon([]fpdf.PointType{
				{X: cx, Y: cy - s}, {X: cx + s, Y: cy},
				{X: cx, Y: cy + s}, {X: cx - s, Y: cy},
			}, "F")
		} else if len(r.WorkSegments) > 0 {
			// Split (interrupted) task: one bar per working-day run, joined
			// by a dashed connector across the gaps.
			if r.IsCritical {
				pdf.SetFillColor(239, 68, 68)
				pdf.SetDrawColor(239, 68, 68)
			} else {
				pdf.SetFillColor(34, 211, 238)
				pdf.SetDrawColor(34, 211, 238)
			}
			connY := barY + barH/2
			pdf.SetDashPattern([]float64{0.6, 0.6}, 0)
			pdf.SetLineWidth(0.2)
			pdf.Line(chartX+r.WorkSegments[0].Start*scale, connY,
				chartX+r.WorkSegments[len(r.WorkSegments)-1].End*scale, connY)
			pdf.SetDashPattern([]float64{}, 0)
			for _, s := range r.WorkSegments {
				x := chartX + s.Start*scale
				w := (s.End - s.Start) * scale
				if w < 0.8 {
					w = 0.8
				}
				pdf.Rect(x, barY, w, barH, "F")
			}
		} else {
			x := chartX + r.ES*scale
			w := (r.EF - r.ES) * scale
			if w < 0.8 {
				w = 0.8
			}
			if r.IsCritical {
				pdf.SetFillColor(239, 68, 68)
			} else {
				pdf.SetFillColor(34, 211, 238)
			}
			pdf.Rect(x, barY, w, barH, "F")
			if r.PercentComplete > 0 {
				pct := r.PercentComplete
				if pct > 100 {
					pct = 100
				}
				pdf.SetFillColor(15, 118, 110)
				pdf.Rect(x, barY+barH-1.2, w*pct/100, 1.2, "F")
			}
		}

		if note := r.notes(); note != "" {
			pdf.SetFont("Helvetica", "", 6)
			setText(pdf, inkMuted)
			w := pdf.GetStringWidth(note)
			x := chartX + r.rightEdge()*scale + r.noteGap()
			if !blocked && x+w > right {
				x = chartX + r.ES*scale - r.noteGap() - w
			}
			// On white, so that no link or grid line crosses the text.
			pdf.SetFillColor(255, 255, 255)
			pdf.Rect(x-0.3, y+rowH-4.6, w+0.3, 2.7, "F")
			pdf.Text(x, y+rowH-2.5, note)
		}
	}

	if left := len(layout.Rows) - len(rows); left > 0 {
		pdf.SetXY(frame.X, frame.Y+float64(len(rows))*rowH)
		pdf.SetFont("Helvetica", "I", 7)
		setText(pdf, inkMuted)
		pdf.CellFormat(frame.W, rowH, fmt.Sprintf("… and %d more rows", left), "", 0, "C", false, 0, "")
	}
	pdf.SetTextColor(0, 0, 0)
	return nil
}

// pickGridStep chooses a day-grid interval that keeps lines at least
// ~6mm apart; 0 disables the grid.
func pickGridStep(horizon, width float64) float64 {
	if horizon <= 0 || width <= 0 {
		return 0
	}
	for _, step := range []float64{1, 5, 10, 20, 50, 100, 200, 500, 1000, 2000, 5000} {
		if step*width/horizon >= 6 {
			return step
		}
	}
	return 0
}
