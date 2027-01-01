// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"encoding/json"
	"fmt"
	"strings"

	"gopmgr/internal/charts"
	"gopmgr/internal/pdfdoc"
)

// renderMatrix dispatches on kind because each matrix kind has its
// own layout payload shape (RACI cells, SWOT quadrants, Stakeholder
// plot points, generic m×n grid).
func renderMatrix(pdf *pdfdoc.PDF, kind string, body json.RawMessage, frame Frame) error {
	switch charts.Kind(kind) {
	case charts.KindRACI:
		return renderRACI(pdf, body, frame)
	case charts.KindSWOT:
		return renderSWOT(pdf, body, frame)
	case charts.KindStakeholder:
		return renderStakeholder(pdf, body, frame)
	case charts.KindMatrixDiagram:
		return renderGenericMatrix(pdf, body, frame)
	case charts.KindRiskMatrix:
		return renderRiskMatrix(pdf, body, frame)
	}
	return ErrUnsupportedKind
}

// ---------- Risk Matrix ----------

type riskMatrixItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"`
}
type riskMatrixCell struct {
	Probability int              `json:"probability"`
	Impact      int              `json:"impact"`
	Band        string           `json:"band"`
	Items       []riskMatrixItem `json:"items"`
}
type riskMatrixBody struct {
	Cells      []riskMatrixCell `json:"cells"`
	Validation struct {
		ErrorCount int `json:"error_count"`
	} `json:"validation"`
}

func renderRiskMatrix(pdf *pdfdoc.PDF, body json.RawMessage, frame Frame) error {
	var layout riskMatrixBody
	if err := parseBody(body, &layout); err != nil {
		return err
	}
	if len(layout.Cells) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	// Each error is one item the layout left out of the grid.
	if n := layout.Validation.ErrorCount; n > 0 {
		verb := " are"
		if n == 1 {
			verb = " is"
		}
		frame.H -= drawPageNotice(pdf, frame, countOf(n, "item")+verb+" not shown. Open the risk matrix to see what to correct.")
	}

	const axis = 9.0
	cellW := (frame.W - axis) / 5
	cellH := (frame.H - axis) / 5
	pdf.SetFont("Helvetica", "B", 7)
	pdf.SetDrawColor(226, 232, 240)
	pdf.SetLineWidth(0.25)

	for _, cell := range layout.Cells {
		col := cell.Impact - 1
		row := 5 - cell.Probability
		x := frame.X + axis + float64(col)*cellW
		y := frame.Y + float64(row)*cellH
		setRiskBandFill(pdf, cell.Band)
		pdf.Rect(x, y, cellW, cellH, "FD")

		pdf.SetTextColor(255, 255, 255)
		pdf.SetXY(x+1, y+1)
		pdf.CellFormat(cellW-2, 3, fmt.Sprintf("%d", cell.Probability*cell.Impact), "", 0, "R", false, 0, "")
		if len(cell.Items) > 0 {
			labels := make([]string, 0, len(cell.Items))
			for _, item := range cell.Items {
				prefix := ""
				switch item.Kind {
				case "opportunity":
					prefix = "+"
				case "issue":
					prefix = "!"
				}
				labels = append(labels, prefix+item.ID)
			}
			drawCellLabels(pdf, labels, x+1, y+4.5, cellW-2, cellH-5.5)
		}
	}

	pdf.SetTextColor(71, 85, 105)
	for i := 1; i <= 5; i++ {
		pdf.SetXY(frame.X+axis+float64(i-1)*cellW, frame.Y+5*cellH)
		pdf.CellFormat(cellW, axis, fmt.Sprintf("I%d", i), "", 0, "C", false, 0, "")
		pdf.SetXY(frame.X, frame.Y+float64(5-i)*cellH)
		pdf.CellFormat(axis-1, cellH, fmt.Sprintf("P%d", i), "", 0, "C", false, 0, "")
	}
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// drawCellLabels writes labels from the top of a cell, as many on a line as
// fit. When the cell is full, the last line says how many are left out.
func drawCellLabels(pdf *pdfdoc.PDF, labels []string, x, y, w, h float64) {
	const lineH = 3.5
	type textLine struct {
		text  string
		count int
	}
	var lines []textLine
	for _, label := range labels {
		if n := len(lines); n > 0 {
			if joined := lines[n-1].text + ", " + label; pdf.GetStringWidth(joined) <= w {
				lines[n-1] = textLine{joined, lines[n-1].count + 1}
				continue
			}
		}
		lines = append(lines, textLine{fitted(pdf, label, w), 1})
	}
	if room := max(1, int(h/lineH)); len(lines) > room {
		left := 0
		for _, l := range lines[room-1:] {
			left += l.count
		}
		lines = append(lines[:room-1], textLine{text: fmt.Sprintf("… and %d more", left)})
	}
	for i, l := range lines {
		pdf.SetXY(x, y+float64(i)*lineH)
		pdf.CellFormat(w, lineH, l.text, "", 0, "C", false, 0, "")
	}
}

func setRiskBandFill(pdf *pdfdoc.PDF, band string) {
	switch band {
	case "extreme":
		pdf.SetFillColor(127, 29, 29)
	case "severe":
		pdf.SetFillColor(185, 28, 28)
	case "high":
		pdf.SetFillColor(180, 83, 9)
	case "medium":
		pdf.SetFillColor(14, 116, 144)
	default:
		pdf.SetFillColor(71, 85, 105)
	}
}

// ---------- RACI ----------

type raciTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}
type raciCell struct {
	TaskID string `json:"task_id"`
	Role   string `json:"role"`
	Value  string `json:"value"`
}
type raciLayoutBody struct {
	Roles []string   `json:"roles"`
	Tasks []raciTask `json:"tasks"`
	Cells []raciCell `json:"cells"`
}

func renderRACI(pdf *pdfdoc.PDF, body json.RawMessage, frame Frame) error {
	var layout raciLayoutBody
	if err := parseBody(body, &layout); err != nil {
		return err
	}
	if len(layout.Roles) == 0 || len(layout.Tasks) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	// Index cells for O(1) lookup.
	cellMap := make(map[string]string, len(layout.Cells))
	for _, c := range layout.Cells {
		cellMap[c.TaskID+"|"+c.Role] = c.Value
	}

	// The first column holds the task (40% of the frame), and the rest is
	// shared among the roles.
	firstColW := frame.W * 0.4
	columns := planColumns(pdf, layout.Roles, frame, frame.W-firstColW, 4)
	pdf.SetDrawColor(100, 116, 139)
	pdf.SetLineWidth(0.2)
	columns.drawHeader(pdf, "Task", firstColW, frame)

	rows := rowsThatFit(len(layout.Tasks), frame.H-columns.headerH-columns.noticeH)
	y := frame.Y + columns.headerH
	for _, t := range layout.Tasks[:rows] {
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(0, 0, 0)
		pdf.SetXY(frame.X, y)
		pdf.CellFormat(firstColW, matrixRowH, fitted(pdf, t.Title, firstColW-2), "1", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "B", 7)
		pdf.SetTextColor(255, 255, 255) // 10:1 or more on every cell
		for _, role := range columns.shown {
			v := cellMap[t.ID+"|"+role]
			fillRACICell(pdf, v)
			pdf.CellFormat(columns.width, matrixRowH, v, "1", 0, "C", true, 0, "")
		}
		y += matrixRowH
	}
	drawLeftOut(pdf, frame, y, len(layout.Tasks)-rows, "row", columns.leftOut, "role")
	pdf.SetFillColor(255, 255, 255)
	return nil
}

const matrixRowH = 6.0

// matrixColumns says how the columns beside the first one are drawn.
type matrixColumns struct {
	shown   []string
	leftOut int
	width   float64
	upright bool    // the names are turned to fit narrow columns
	headerH float64 // height of the header row
	noticeH float64 // kept free for the line that counts left-out columns
}

// planColumns shares w among the columns. Names wider than their column are
// turned by 90 degrees, and columns that would be narrower than minW are left
// out and counted.
func planColumns(pdf *pdfdoc.PDF, names []string, frame Frame, w, minW float64) matrixColumns {
	c := matrixColumns{shown: names, headerH: matrixRowH}
	if most := max(1, int(w/minW)); len(names) > most {
		c.shown, c.leftOut, c.noticeH = names[:most], len(names)-most, matrixRowH
	}
	c.width = w / float64(len(c.shown))
	pdf.SetFont("Helvetica", "B", 7)
	longest := 0.0
	for _, name := range c.shown {
		longest = max(longest, pdf.GetStringWidth(name))
	}
	if longest+2 > c.width {
		c.upright = true
		c.headerH = max(matrixRowH, min(longest+3, frame.H/5))
	}
	return c
}

func (c matrixColumns) drawHeader(pdf *pdfdoc.PDF, corner string, firstColW float64, frame Frame) {
	pdf.SetFont("Helvetica", "B", 7)
	pdf.SetFillColor(30, 41, 59)
	pdf.SetTextColor(241, 245, 249)
	pdf.SetXY(frame.X, frame.Y)
	pdf.CellFormat(firstColW, c.headerH, fitted(pdf, corner, firstColW-2), "1", 0, "L", true, 0, "")
	for i, name := range c.shown {
		if !c.upright {
			pdf.CellFormat(c.width, c.headerH, name, "1", 0, "C", true, 0, "")
			continue
		}
		x := frame.X + firstColW + float64(i)*c.width
		pdf.Rect(x, frame.Y, c.width, c.headerH, "FD")
		// The text starts at the foot of the cell and runs upwards; 0.9 mm
		// is about half the height of a 7-point capital.
		tx, ty := x+c.width/2+0.9, frame.Y+c.headerH-1.5
		pdf.TransformBegin()
		pdf.TransformRotate(90, tx, ty)
		pdf.Text(tx, ty, fitted(pdf, name, c.headerH-3))
		pdf.TransformEnd()
	}
	pdf.SetTextColor(0, 0, 0)
}

// rowsThatFit is how many of n rows fit in h. When not all do, the last place
// is kept for the line that says so.
func rowsThatFit(n int, h float64) int {
	fit := max(1, int(h/matrixRowH))
	if n <= fit {
		return n
	}
	return max(1, fit-1)
}

// drawLeftOut writes a line that counts the rows and the columns the page has
// no room for.
func drawLeftOut(pdf *pdfdoc.PDF, frame Frame, y float64, rows int, row string, cols int, col string) {
	var parts []string
	for _, p := range []struct {
		n    int
		name string
	}{{rows, row}, {cols, col}} {
		if p.n > 0 {
			parts = append(parts, strings.Replace(countOf(p.n, p.name), " ", " more ", 1))
		}
	}
	if len(parts) == 0 {
		return
	}
	pdf.SetXY(frame.X, y)
	pdf.SetFont("Helvetica", "I", 7)
	setText(pdf, inkMuted)
	pdf.CellFormat(frame.W, matrixRowH, "… and "+strings.Join(parts, " and "), "", 0, "C", false, 0, "")
	pdf.SetTextColor(0, 0, 0)
}

// fillRACICell sets the cell fill colour based on the assignment
// letter so the printed matrix matches the on-screen tint scheme.
func fillRACICell(pdf *pdfdoc.PDF, v string) {
	switch v {
	case "R":
		pdf.SetFillColor(22, 78, 99) // cyan-900
	case "A":
		pdf.SetFillColor(6, 78, 59) // emerald-900
	case "C":
		pdf.SetFillColor(120, 53, 15) // amber-900
	case "I":
		pdf.SetFillColor(51, 65, 85)
	default:
		pdf.SetFillColor(15, 23, 42)
	}
}

// ---------- SWOT ----------

type swotQuadrant struct {
	Key   string   `json:"key"`
	Title string   `json:"title"`
	Items []string `json:"items"`
	Row   int      `json:"row"`
	Col   int      `json:"col"`
	Tone  string   `json:"tone"`
}
type swotLayoutBody struct {
	Quadrants []swotQuadrant `json:"quadrants"`
}

func renderSWOT(pdf *pdfdoc.PDF, body json.RawMessage, frame Frame) error {
	var layout swotLayoutBody
	if err := parseBody(body, &layout); err != nil {
		return err
	}
	if len(layout.Quadrants) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	paneW := frame.W / 2
	paneH := frame.H / 2

	for _, q := range layout.Quadrants {
		x := frame.X + float64(q.Col)*paneW
		y := frame.Y + float64(q.Row)*paneH

		// Tone → fill colour.
		switch q.Tone {
		case "positive":
			pdf.SetFillColor(6, 78, 59)
		case "negative":
			pdf.SetFillColor(127, 29, 29)
		case "external_positive":
			pdf.SetFillColor(7, 89, 133)
		case "external_negative":
			pdf.SetFillColor(120, 53, 15)
		default:
			pdf.SetFillColor(30, 41, 59)
		}
		pdf.SetDrawColor(100, 116, 139)
		pdf.SetLineWidth(0.25)
		pdf.Rect(x, y, paneW, paneH, "FD")

		// Pane heading
		pdf.SetFont("Helvetica", "B", 9)
		pdf.SetTextColor(241, 245, 249)
		pdf.SetXY(x+2, y+2)
		pdf.CellFormat(paneW-4, 5, q.Key+" · "+q.Title, "", 0, "L", false, 0, "")

		// Items, bullet-style.
		pdf.SetFont("Helvetica", "", 7)
		cursor := y + 9
		bottom := y + paneH - 2
		for _, item := range q.Items {
			if cursor+3.5 > bottom {
				// Truncation indicator
				pdf.SetXY(x+2, bottom-3)
				pdf.SetFont("Helvetica", "I", 6)
				pdf.SetTextColor(203, 213, 225)
				pdf.CellFormat(paneW-4, 3, "…", "", 0, "L", false, 0, "")
				break
			}
			pdf.SetXY(x+2, cursor)
			pdf.SetFont("Helvetica", "", 7)
			pdf.SetTextColor(241, 245, 249)
			pdf.MultiCell(paneW-4, 3.5, "· "+item, "", "L", false)
			cursor = pdf.GetY()
		}
	}
	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// ---------- Stakeholder Analysis ----------

type stakePoint struct {
	ID       string  `json:"id"`
	Name     string  `json:"name"`
	Power    string  `json:"power"`
	Interest string  `json:"interest"`
	Strategy string  `json:"strategy"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
}
type quadrantLabel struct {
	Power    string `json:"power"`
	Interest string `json:"interest"`
	Title    string `json:"title"`
	Strategy string `json:"strategy"`
}
type stakeLayoutBody struct {
	Points    []stakePoint    `json:"points"`
	Quadrants []quadrantLabel `json:"quadrants"`
}

func renderStakeholder(pdf *pdfdoc.PDF, body json.RawMessage, frame Frame) error {
	var layout stakeLayoutBody
	if err := parseBody(body, &layout); err != nil {
		return err
	}

	// 2×2 quadrant grid in the frame.
	paneW := frame.W / 2
	paneH := frame.H / 2

	for _, q := range layout.Quadrants {
		// Map (power, interest) to (col, row). The chart spec puts:
		//   low power, low interest  → bottom-left   (col=0,row=1)
		//   low power, high interest → bottom-right  (col=1,row=1)
		//   high power, low interest → top-left      (col=0,row=0)
		//   high power, high interest→ top-right     (col=1,row=0)
		col := 0
		if q.Interest == "high" {
			col = 1
		}
		row := 1
		if q.Power == "high" {
			row = 0
		}
		x := frame.X + float64(col)*paneW
		y := frame.Y + float64(row)*paneH

		// Quadrant fill by intensity.
		if q.Power == "high" && q.Interest == "high" {
			pdf.SetFillColor(127, 29, 29) // red
		} else if q.Power == "high" {
			pdf.SetFillColor(120, 53, 15) // amber
		} else if q.Interest == "high" {
			pdf.SetFillColor(22, 78, 99) // cyan
		} else {
			pdf.SetFillColor(30, 41, 59)
		}
		pdf.SetDrawColor(100, 116, 139)
		pdf.SetLineWidth(0.25)
		pdf.Rect(x, y, paneW, paneH, "FD")

		pdf.SetFont("Helvetica", "B", 8)
		pdf.SetTextColor(241, 245, 249)
		pdf.SetXY(x+2, y+2)
		pdf.CellFormat(paneW-4, 4, q.Strategy, "", 0, "L", false, 0, "")
		pdf.SetFont("Helvetica", "", 6)
		pdf.SetTextColor(203, 213, 225)
		pdf.SetXY(x+2, y+6)
		pdf.CellFormat(paneW-4, 3, q.Title, "", 0, "L", false, 0, "")
	}

	// The quadrant is all that a position says, so the page lists the names
	// in their quadrant, where any number of them stays readable.
	inQuadrant := map[[2]int][]string{}
	for _, p := range layout.Points {
		col, row := 0, 0
		if p.X >= 0.5 {
			col = 1
		}
		if p.Y >= 0.5 {
			row = 1
		}
		inQuadrant[[2]int{col, row}] = append(inQuadrant[[2]int{col, row}], p.Name)
	}
	const lineH = 4.5
	room := max(1, int((paneH-13)/lineH))
	for _, at := range [][2]int{{0, 0}, {1, 0}, {0, 1}, {1, 1}} {
		names := inQuadrant[at]
		x := frame.X + float64(at[0])*paneW + 2
		y := frame.Y + float64(at[1])*paneH + 12
		more := ""
		if len(names) > room {
			more = fmt.Sprintf("… and %d more", len(names)-(room-1))
			names = names[:room-1]
		}
		pdf.SetFont("Helvetica", "", 7)
		pdf.SetTextColor(241, 245, 249)
		for i, name := range names {
			pdf.SetFillColor(34, 211, 238)
			pdf.Circle(x+1.5, y+float64(i)*lineH+lineH/2, 0.8, "F")
			pdf.SetXY(x+3, y+float64(i)*lineH)
			pdf.CellFormat(paneW-6, lineH, fitted(pdf, name, paneW-8), "", 0, "L", false, 0, "")
		}
		if more != "" {
			pdf.SetXY(x+3, y+float64(len(names))*lineH)
			pdf.CellFormat(paneW-6, lineH, more, "", 0, "L", false, 0, "")
		}
	}

	pdf.SetTextColor(0, 0, 0)
	pdf.SetFillColor(255, 255, 255)
	return nil
}

// ---------- Generic Matrix ----------

type genericMatrixBody struct {
	Title     string     `json:"title,omitempty"`
	RowsLabel string     `json:"rows_label,omitempty"`
	ColsLabel string     `json:"cols_label,omitempty"`
	Rows      []string   `json:"rows"`
	Cols      []string   `json:"cols"`
	Cells     [][]string `json:"cells"`
}

func renderGenericMatrix(pdf *pdfdoc.PDF, body json.RawMessage, frame Frame) error {
	var layout genericMatrixBody
	if err := parseBody(body, &layout); err != nil {
		return err
	}
	if len(layout.Rows) == 0 || len(layout.Cols) == 0 {
		drawEmptyChartPlaceholder(pdf, frame, "(empty)")
		return nil
	}

	firstColW := frame.W * 0.3
	columns := planColumns(pdf, layout.Cols, frame, frame.W-firstColW, 14)
	pdf.SetDrawColor(100, 116, 139)
	pdf.SetLineWidth(0.2)
	columns.drawHeader(pdf, layout.RowsLabel+" \\ "+layout.ColsLabel, firstColW, frame)

	pdf.SetFont("Helvetica", "", 7)
	rows := rowsThatFit(len(layout.Rows), frame.H-columns.headerH-columns.noticeH)
	y := frame.Y + columns.headerH
	for i, r := range layout.Rows[:rows] {
		pdf.SetXY(frame.X, y)
		pdf.SetFillColor(15, 23, 42)
		pdf.SetTextColor(241, 245, 249)
		pdf.CellFormat(firstColW, matrixRowH, fitted(pdf, r, firstColW-2), "1", 0, "L", true, 0, "")
		pdf.SetTextColor(0, 0, 0)
		for c := range columns.shown {
			cell := ""
			if i < len(layout.Cells) && c < len(layout.Cells[i]) {
				cell = layout.Cells[i][c]
			}
			pdf.CellFormat(columns.width, matrixRowH, fitted(pdf, cell, columns.width-2), "1", 0, "C", false, 0, "")
		}
		y += matrixRowH
	}
	drawLeftOut(pdf, frame, y, len(layout.Rows)-rows, "row", columns.leftOut, "column")
	pdf.SetFillColor(255, 255, 255)
	return nil
}
