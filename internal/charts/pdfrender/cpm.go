// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"gopmgr/internal/pdfdoc"
)

// cpmNode is what the page shows of a dag.LayeredNode.
type cpmNode struct {
	ID                  string   `json:"id"`
	Duration            *float64 `json:"duration"`
	ES                  float64  `json:"es"`
	EF                  float64  `json:"ef"`
	LS                  float64  `json:"ls"`
	LF                  float64  `json:"lf"`
	Float               float64  `json:"float"`
	IsCritical          bool     `json:"is_critical"`
	StartDate           string   `json:"start_date"`
	FinishDate          string   `json:"finish_date"`
	ConstraintViolated  bool     `json:"constraint_violated"`
	ConstraintUnapplied string   `json:"constraint_unapplied"`
	PercentComplete     float64  `json:"percent_complete"`
	Milestone           bool     `json:"milestone"`
	Overallocated       bool     `json:"overallocated"`
}

// The height of a box of dag.DefaultLayeredOptions. The text is placed in
// these units, as CPMEditor.svelte places it, and shrinks with the box.
const cpmBoxH = 80.0

// renderCPM draws a critical-path chart with the figures its editor shows in
// each box: duration, float, early dates, late offsets and the marks for a
// constraint, a missing duration, progress and overbooking.
func renderCPM(pdf *pdfdoc.PDF, body json.RawMessage, capacityUnread bool, frame Frame) error {
	layout, err := unwrapLayout(body)
	if err != nil {
		return err
	}
	if len(layout.Nodes) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}
	var wrapped struct {
		Doc struct {
			Nodes []cpmNode `json:"nodes"`
		} `json:"doc"`
	}
	if err := json.Unmarshal(body, &wrapped); err != nil {
		return err
	}
	tasks := make(map[string]cpmNode, len(wrapped.Doc.Nodes))
	for _, n := range wrapped.Doc.Nodes {
		tasks[n.ID] = n
	}

	unread := 0
	for _, e := range layout.Edges {
		if e.UnreadLabel != "" {
			unread++
		}
	}
	frame.H -= drawScheduleNotices(pdf, frame, capacityUnread, unread)

	scale, ox, oy := fit(layout.Width, layout.Height, frame.W, frame.H)
	// The figures are set at 9 units, below the title's 11.
	if 9*scale*72/25.4 < smallestType || titlesTooSmall(pdf, layout.Nodes, scale, cpmTitle) {
		frame.H -= drawPageNotice(pdf, frame, tooSmallNotice)
		scale, ox, oy = fit(layout.Width, layout.Height, frame.W, frame.H)
	}
	drawDAGEdges(pdf, "cpm", layout, frame, scale, ox, oy)
	for _, n := range layout.Nodes {
		drawCPMBox(pdf, n, tasks[n.ID], frame.X+ox+n.X*scale, frame.Y+oy+n.Y*scale, scale)
	}
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// cpmTitle is the height of a task name, and the width it has, in a box.
func cpmTitle(w, h float64) (height, width float64) {
	unit := h / cpmBoxH
	return 11 * unit, w - 16*unit
}

func drawCPMBox(pdf *pdfdoc.PDF, n nodeLayout, task cpmNode, x, y, scale float64) {
	w, h := n.Width*scale, n.Height*scale
	unit := h / cpmBoxH

	pdf.SetFillColor(30, 41, 59) // slate-800
	pdf.SetDrawColor(100, 116, 139)
	if task.IsCritical {
		pdf.SetFillColor(127, 29, 29) // red-900; the text says so too
		pdf.SetDrawColor(239, 68, 68)
	}
	pdf.SetLineWidth(0.25)
	pdf.RoundedRect(x, y, w, h, min(1.2, h/8), "1234", "FD")

	line := func(baseline, size float64, style, text string) {
		drawFitted(pdf, x+8*unit, y+baseline*unit, w-16*unit, size*unit, style, text)
	}
	pdf.SetTextColor(241, 245, 249)
	line(18, 11, "B", n.Title)

	schedule := "Dur: " + days(task.Duration) + " · Float: " + dayNumber(task.Float)
	if task.IsCritical {
		schedule += " · Critical"
	}
	line(33, 9, "", schedule)
	if task.StartDate != "" {
		line(46, 9, "", task.StartDate+" → "+task.FinishDate)
	} else {
		line(46, 9, "", "ES "+dayNumber(task.ES)+" · EF "+dayNumber(task.EF))
	}
	line(59, 9, "", "LS "+dayNumber(task.LS)+" · LF "+dayNumber(task.LF))

	var marks []string
	if task.Milestone {
		marks = append(marks, "milestone")
	} else if task.Duration == nil {
		marks = append(marks, "no duration entered")
	}
	if task.PercentComplete > 0 {
		marks = append(marks, dayNumber(min(100, task.PercentComplete))+"% done")
	}
	if task.ConstraintViolated {
		marks = append(marks, "constraint not met")
	} else if task.ConstraintUnapplied != "" {
		marks = append(marks, "constraint not applied")
	}
	if task.Overallocated {
		marks = append(marks, "overbooked")
	}
	if len(marks) > 0 {
		pdf.SetTextColor(253, 230, 138) // amber-200, 7.9:1 on red-900
		line(73, 9, "B", strings.Join(marks, " · "))
	}
}

// days is a duration box: an empty one is a dash, as on screen.
func days(v *float64) string {
	if v == nil {
		return "—"
	}
	return dayNumber(*v)
}

// dayNumber shows at most two decimals and no trailing zeros.
func dayNumber(v float64) string {
	s := strings.TrimRight(strings.TrimRight(strconv.FormatFloat(v, 'f', 2, 64), "0"), ".")
	if s == "-0" {
		return "0"
	}
	return s
}

// drawFitted draws one line of text with its baseline at y, height mm high,
// and sets it smaller when it is wider than w, so nothing of it is cut.
func drawFitted(pdf *pdfdoc.PDF, x, y, w, height float64, style, text string) {
	pdf.SetFont("Helvetica", style, fittedSize(pdf, w, height, style, text))
	pdf.Text(x, y, text)
}

// fittedSize is the size in points drawFitted sets text at.
func fittedSize(pdf *pdfdoc.PDF, w, height float64, style, text string) float64 {
	size := height * 72 / 25.4
	pdf.SetFont("Helvetica", style, size)
	if width := pdf.GetStringWidth(text); width > w {
		return size * w / width
	}
	return size
}

// fitted cuts text to w in the current font and ends a cut text with "…".
func fitted(pdf *pdfdoc.PDF, text string, w float64) string {
	if pdf.GetStringWidth(text) <= w {
		return text
	}
	runes := []rune(text)
	for len(runes) > 0 && pdf.GetStringWidth(string(runes)+"…") > w {
		runes = runes[:len(runes)-1]
	}
	return string(runes) + "…"
}

// drawPageNotice writes one line at the foot of the frame and returns the
// height it takes.
func drawPageNotice(pdf *pdfdoc.PDF, frame Frame, text string) float64 {
	const h = 5.0
	setText(pdf, inkMuted)
	drawFitted(pdf, frame.X, frame.Y+frame.H-1.5, frame.W, 2.5, "I", text)
	pdf.SetTextColor(0, 0, 0)
	return h
}

// drawScheduleNotices says what of a schedule could not be read, and returns
// the height it takes at the bottom of the frame.
func drawScheduleNotices(pdf *pdfdoc.PDF, frame Frame, capacityUnread bool, unreadLabels int) float64 {
	height := frame.H
	if capacityUnread {
		frame.H -= drawPageNotice(pdf, frame, "The project's resource capacity could not be read: overbooking was checked against full-time capacity.")
	}
	if unreadLabels > 0 {
		verb := "counts as a plain finish-to-start link"
		if unreadLabels > 1 {
			verb = "count as plain finish-to-start links"
		}
		frame.H -= drawPageNotice(pdf, frame, countOf(unreadLabels, "link label")+" could not be read and "+verb+".")
	}
	return height - frame.H
}

// countOf is "1 item" or "3 items".
func countOf(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}
