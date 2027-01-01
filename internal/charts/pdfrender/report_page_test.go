// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"bytes"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"gopmgr/internal/charts"
	"gopmgr/internal/pdfdoc"
)

// drawOnReportPage draws a chart as documents.BuildCombinedReport does, on an
// A4 page with an 18 mm bottom margin, and returns the PDF. It fails when the
// chart does not stay on that one page.
func drawOnReportPage(t *testing.T, kind, data string) []byte {
	t.Helper()
	pdf := pdfdoc.New("P", "mm", "A4", "")
	pdf.SetCompression(false)
	pdf.SetMargins(20, 18, 20)
	pdf.SetAutoPageBreak(true, 18)
	pdf.AddPage()
	if err := RenderChartToPDF(pdf, kind, data, "Linked chart", Frame{X: 20, Y: 20, W: 170, H: 257}); err != nil {
		t.Fatalf("RenderChartToPDF(%s): %v", kind, err)
	}
	out := outputBytes(t, pdf)
	if n := pdf.PageCount(); n != 1 {
		t.Errorf("%s: the chart takes %d pages, want 1", kind, n)
	}
	for _, m := range rectOp.FindAllSubmatch(out, -1) {
		left, _ := strconv.ParseFloat(string(m[1]), 64)
		width, _ := strconv.ParseFloat(string(m[2]), 64)
		if right := (left + width) * 25.4 / 72; right > 190.1 {
			t.Errorf("%s: a box reaches %.1f mm; the frame ends at 190 mm", kind, right)
			break
		}
	}
	return out
}

var (
	rectOp   = regexp.MustCompile(`(?m)^([0-9.]+) [0-9.]+ ([0-9.]+) -?[0-9.]+ re `)
	placedAt = regexp.MustCompile(`BT ([0-9.]+) ([0-9.]+) Td \((.*?)\) ?Tj`)
	strokeOp = regexp.MustCompile(`(?m)^([0-9.]+) ([0-9.]+) m ([0-9.]+) ([0-9.]+) l S`)
)

// textPlaces returns where each text starts, in millimetres from the left and
// from the bottom of the page.
func textPlaces(out []byte) map[string][2]float64 {
	places := map[string][2]float64{}
	for _, m := range placedAt.FindAllSubmatch(out, -1) {
		x, _ := strconv.ParseFloat(string(m[1]), 64)
		y, _ := strconv.ParseFloat(string(m[2]), 64)
		places[string(m[3])] = [2]float64{x * 25.4 / 72, y * 25.4 / 72}
	}
	return places
}

func numbered(n int, format string) string {
	items := make([]string, n)
	for i := range items {
		items[i] = strings.ReplaceAll(format, "#", strconv.Itoa(i+1))
	}
	return strings.Join(items, ",")
}

// From the eleventh role on, the columns of a responsibility matrix were
// printed past the edge of the paper.
func TestReportPage_RACIKeepsEveryRoleOnThePaper(t *testing.T) {
	out := drawOnReportPage(t, "raci", `{"roles":[`+numbered(16, `"Role #"`)+`],"tasks":[{"id":"t1","title":"Plan"}],"assignments":{"t1":{"Role 1":"A","Role 16":"C"}}}`)
	for i := 1; i <= 16; i++ {
		if want := fmt.Sprintf("(Role %d)", i); !bytes.Contains(out, []byte(want)) {
			t.Errorf("%s is missing", want)
		}
	}
	if x := textPlaces(out)["C"][0]; x < 20 || x > 190 {
		t.Errorf("the assignment of the last role starts at %.1f mm, outside the page's 20 to 190 mm", x)
	}
}

// Roles that do not fit are counted, and every role is either printed or in
// the count.
func TestReportPage_RACICountsTheRolesItLeavesOut(t *testing.T) {
	const roles = 60
	out := drawOnReportPage(t, "raci", `{"roles":[`+numbered(roles, `"Role #"`)+`],"tasks":[{"id":"t1","title":"Plan"}],"assignments":{}}`)
	printed := len(regexp.MustCompile(`\(Role \d+\)`).FindAll(out, -1))
	m := regexp.MustCompile(`and (\d+) more roles`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("%d of %d roles are printed and nothing says so", printed, roles)
	}
	if left, _ := strconv.Atoi(string(m[1])); printed == 0 || printed+left != roles {
		t.Errorf("%d roles printed and %d said to be left out, want %d together", printed, left, roles)
	}
}

// The letters were black on cells that are nearly black: 1.4:1 to 2.3:1.
func TestReportPage_RACILettersAreLegible(t *testing.T) {
	out := drawOnReportPage(t, "raci", `{"roles":["a1","a2","a3","a4"],"tasks":[{"id":"t1","title":"Plan"}],"assignments":{"t1":{"a1":"R","a2":"A","a3":"C","a4":"I"}}}`)
	for _, letter := range []string{"R", "A", "C", "I"} {
		r, g, b, ok := textColour(out, letter)
		if !ok {
			t.Errorf("%s is missing", letter)
			continue
		}
		// The lightest cell is slate-700 (51,65,85).
		if ratio := contrastOnWhite(51./255, 65./255, 85./255) / contrastOnWhite(r, g, b); ratio < 4.5 {
			t.Errorf("%s is %.2f:1 on its cell, want >= 4.5", letter, ratio)
		}
	}
}

// With more tasks than fit, the line that says so went to a page of its own.
func TestReportPage_RACIRowNoticeStaysOnThePage(t *testing.T) {
	out := drawOnReportPage(t, "raci", `{"roles":["Lead"],"tasks":[`+numbered(45, `{"id":"t#","title":"Job #"}`)+`],"assignments":{}}`)
	printed := len(regexp.MustCompile(`\(Job \d+\)`).FindAll(out, -1))
	m := regexp.MustCompile(`and (\d+) more rows`).FindSubmatch(out)
	if m == nil {
		t.Fatal("nothing says that rows are left out")
	}
	if left, _ := strconv.Atoi(string(m[1])); printed+left != 45 {
		t.Errorf("%d rows printed and %d said to be left out, want 45 together", printed, left)
	}
}

func TestReportPage_WideMatrixCountsTheColumnsItLeavesOut(t *testing.T) {
	out := drawOnReportPage(t, "matrix", `{"rows":["R1"],"cols":[`+numbered(15, `"Col #"`)+`],"cells":[[]]}`)
	printed := len(regexp.MustCompile(`\(Col \d+\)`).FindAll(out, -1))
	m := regexp.MustCompile(`and (\d+) more columns`).FindSubmatch(out)
	if m == nil {
		t.Fatal("nothing says that columns are left out")
	}
	if left, _ := strconv.Atoi(string(m[1])); printed == 0 || printed+left != 15 {
		t.Errorf("%d columns printed and %d said to be left out, want 15 together", printed, left)
	}
}

// Of several items with the same probability and impact, the cell showed the
// first two or three and "…".
func TestReportPage_RiskMatrixAccountsForEveryItem(t *testing.T) {
	item := `{"id":"RISK-#","title":"t","probability":5,"impact":5}`
	shown := regexp.MustCompile(`RISK-\d+`)
	t.Run("twelve fit", func(t *testing.T) {
		out := drawOnReportPage(t, "risk_matrix", `{"items":[`+numbered(12, item)+`]}`)
		if n := len(shown.FindAll(out, -1)); n != 12 {
			t.Errorf("%d of 12 items are printed", n)
		}
	})
	t.Run("sixty are counted", func(t *testing.T) {
		out := drawOnReportPage(t, "risk_matrix", `{"items":[`+numbered(60, item)+`]}`)
		n := len(shown.FindAll(out, -1))
		m := regexp.MustCompile(`and (\d+) more`).FindSubmatch(out)
		if m == nil {
			t.Fatalf("%d of 60 items are printed and nothing says so", n)
		}
		if left, _ := strconv.Atoi(string(m[1])); n == 0 || n+left != 60 {
			t.Errorf("%d items printed and %d said to be left out, want 60 together", n, left)
		}
	})
}

// An item with an impossible rating is left out of the grid. The editor says
// so, and the report did not.
func TestReportPage_RiskMatrixSaysThatAnItemIsLeftOut(t *testing.T) {
	const notice = "1 item is not shown"
	bad := drawOnReportPage(t, "risk_matrix", `{"items":[{"id":"A","title":"t","probability":9,"impact":5},{"id":"B","title":"t","probability":2,"impact":2}]}`)
	if !bytes.Contains(bad, []byte(notice)) {
		t.Errorf("%q is missing", notice)
	}
	good := drawOnReportPage(t, "risk_matrix", `{"items":[{"id":"B","title":"t","probability":2,"impact":2}]}`)
	if bytes.Contains(good, []byte("not shown")) {
		t.Error("a complete matrix says that an item is not shown")
	}
}

// Names of stakeholders in one quadrant were printed over each other.
func TestReportPage_StakeholderNamesDoNotOverlap(t *testing.T) {
	out := drawOnReportPage(t, "stakeholder_analysis", `{"stakeholders":[`+numbered(12, `{"id":"#","name":"Steering member #","power":"high","interest":"high"}`)+`]}`)
	places := textPlaces(out)
	measure := newTestPDF()
	measure.SetFont("Helvetica", "", 6)
	type label struct{ x, y, w float64 }
	var labels []label
	for i := 1; i <= 12; i++ {
		name := fmt.Sprintf("Steering member %d", i)
		at, ok := places[name]
		if !ok {
			t.Fatalf("%s is missing", name)
		}
		labels = append(labels, label{at[0], at[1], measure.GetStringWidth(name)})
	}
	for i, a := range labels {
		for j, b := range labels[:i] {
			if d := a.y - b.y; d < 2 && d > -2 && a.x < b.x+b.w && b.x < a.x+a.w {
				t.Errorf("names %d and %d overlap", i+1, j+1)
			}
		}
	}
}

// A schedule or cause tree runs from left to right. Its links left a box at
// the bottom and entered the next one at the top, across other boxes.
func TestReportPage_LinksRunFromLeftToRight(t *testing.T) {
	// In a cause tree the link goes from the cause, on the left, to its effect.
	for kind, data := range map[string]string{
		"cpm":          `{"nodes":[{"id":"A","label":"A","duration":1},{"id":"B","label":"B","duration":1},{"id":"C","label":"C","duration":1}],"edges":[{"from":"A","to":"B"},{"from":"A","to":"C"}]}`,
		"network":      `{"nodes":[{"id":"A","label":"A"},{"id":"B","label":"B"},{"id":"C","label":"C"}],"edges":[{"from":"A","to":"B"},{"from":"A","to":"C"}]}`,
		"cause_effect": `{"effect":"E","root":{"id":"A","label":"A","children":[{"id":"B","label":"B"},{"id":"C","label":"C"}]}}`,
	} {
		out := drawOnReportPage(t, kind, data)
		strokes := strokeOp.FindAllSubmatch(out, -1)
		if len(strokes) != 6 {
			t.Errorf("%s: %d link segments, want 3 for each of 2 links", kind, len(strokes))
			continue
		}
		// The first segment of a link leaves its box sideways.
		for i := 0; i < len(strokes); i += 3 {
			if x1, x2, y1, y2 := string(strokes[i][1]), string(strokes[i][3]), string(strokes[i][2]), string(strokes[i][4]); x1 == x2 || y1 != y2 {
				t.Errorf("%s: link %d starts with a segment from (%s,%s) to (%s,%s), want a horizontal one", kind, i/3+1, x1, y1, x2, y2)
			}
			start, _ := strconv.ParseFloat(string(strokes[i][1]), 64)
			if end, _ := strconv.ParseFloat(string(strokes[i+2][3]), 64); end <= start {
				t.Errorf("%s: link %d runs from %.0f to %.0f, want left to right", kind, i/3+1, start, end)
			}
		}
	}
}

// The page of a linked schedule showed the names of the tasks and nothing of
// the schedule.
func TestReportPage_CPMShowsTheSchedule(t *testing.T) {
	// A (3 days) then B (2); C (1) runs beside them. A and B are critical,
	// and C can start up to 4 days later.
	out := drawOnReportPage(t, "cpm", `{"nodes":[
		{"id":"A","label":"Design","duration":3,"percent_complete":50},
		{"id":"B","label":"Build","duration":2,"constraint":"SNET","constraint_date":"2026-06-01"},
		{"id":"C","label":"Survey","duration":1},
		{"id":"D","label":"Unknown"}
	],"edges":[{"from":"A","to":"B"}]}`)
	for _, want := range []string{
		"Dur: 3 · Float: 0 · Critical", "ES 0 · EF 3", "LS 0 · LF 3", "50% done",
		"Dur: 2 · Float: 0 · Critical", "ES 3 · EF 5", "constraint not applied",
		"Dur: 1 · Float: 4", "ES 0 · EF 1", "LS 4 · LF 5",
		"no duration entered",
	} {
		if !bytes.Contains(out, []byte("("+want+")")) {
			t.Errorf("%q is missing", want)
		}
	}
	if n := bytes.Count(out, []byte("Critical)")); n != 2 {
		t.Errorf("%d tasks are marked critical, want 2", n)
	}
}

// Text in a box is no wider than the box, however many tasks the page holds.
func TestReportPage_CPMTextStaysInItsBox(t *testing.T) {
	var nodes, edges []string
	for i := range 60 {
		nodes = append(nodes, fmt.Sprintf(`{"id":"n%d","label":"Long task name number %d","duration":1}`, i, i))
		if i > 0 {
			edges = append(edges, fmt.Sprintf(`{"from":"n%d","to":"n%d"}`, i-1, i))
		}
	}
	out := drawOnReportPage(t, "cpm", `{"nodes":[`+strings.Join(nodes, ",")+`],"edges":[`+strings.Join(edges, ",")+`]}`)
	// 60 boxes of 160 and 59 gaps of 56 units on 170 mm: a box is 2.1 mm wide.
	sizes := regexp.MustCompile(`BT /F\S+ ([0-9.]+) Tf ET`).FindAllSubmatch(out, -1)
	last, _ := strconv.ParseFloat(string(sizes[len(sizes)-1][1]), 64)
	if last > 1 {
		t.Errorf("the last text in a 2.1 mm box is set at %.2f points, which is wider than the box", last)
	}
}

// A wide work breakdown has small boxes. Its titles kept their size and were
// printed across the neighbouring boxes.
func TestReportPage_WBSTitlesStayInTheirBoxes(t *testing.T) {
	out := drawOnReportPage(t, "wbs", `{"root":{"id":"r","title":"Root","children":[`+numbered(14, `{"id":"c#","title":"Work package #"}`)+`]}}`)
	if !bytes.Contains(out, []byte("(Work package 14)")) {
		t.Fatal("the last title is missing or cut")
	}
	sizes := regexp.MustCompile(`BT /F\S+ ([0-9.]+) Tf ET`).FindAllSubmatch(out, -1)
	last, _ := strconv.ParseFloat(string(sizes[len(sizes)-1][1]), 64)
	measure := newTestPDF()
	measure.SetFont("Helvetica", "B", last)
	// 14 boxes beside each other on 170 mm are less than 12.1 mm wide each.
	if w := measure.GetStringWidth("Work package 14"); w > 12.1 {
		t.Errorf("the last title is %.1f mm wide in a box of less than 12.1 mm", w)
	}
}

// A long task name is set smaller, so that it stays in its box whole.
func TestReportPage_LongTaskNameStaysInItsBox(t *testing.T) {
	name := strings.Repeat("Long name ", 15) + "end"
	out := drawOnReportPage(t, "cpm", `{"nodes":[{"id":"A","label":"`+name+`","duration":1},{"id":"B","label":"B","duration":1}],"edges":[{"from":"A","to":"B"}]}`)
	before, _, ok := bytes.Cut(out, []byte("("+name+")"))
	if !ok {
		t.Fatal("the name is missing or cut")
	}
	sizes := regexp.MustCompile(`BT /F\S+ ([0-9.]+) Tf ET`).FindAllSubmatch(before, -1)
	size, _ := strconv.ParseFloat(string(sizes[len(sizes)-1][1]), 64)
	measure := newTestPDF()
	measure.SetFont("Helvetica", "B", size)
	// Two boxes side by side on 170 mm are less than 85 mm wide each.
	if w := measure.GetStringWidth(name); w > 85 {
		t.Errorf("the name is %.0f mm wide in a box of less than 85 mm", w)
	}
}

// The editor says when overbooking was checked without the project's
// resource capacity (REL-90), and so does the page.
func TestReportPage_CPMSaysThatCapacityWasNotRead(t *testing.T) {
	layout, err := charts.Layout("cpm", `{"nodes":[{"id":"A","label":"A","duration":1}],"edges":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, unread := range []bool{true, false} {
		layout.CapacityUnread = unread
		pdf := newTestPDF()
		if err := RenderLayoutToPDF(pdf, layout, "Plan", Frame{X: 10, Y: 10, W: 200, H: 150}); err != nil {
			t.Fatal(err)
		}
		if got := bytes.Contains(outputBytes(t, pdf), []byte("capacity could not be read")); got != unread {
			t.Errorf("capacity unread = %v, and the page says so = %v", unread, got)
		}
	}
}

// The same chart gives the same page each time.
func TestReportPage_StakeholderPageIsRepeatable(t *testing.T) {
	data := `{"stakeholders":[{"id":"1","name":"A","power":"high","interest":"high"},{"id":"2","name":"B","power":"high","interest":"low"},{"id":"3","name":"C","power":"low","interest":"high"},{"id":"4","name":"D","power":"low","interest":"low"}]}`
	order := func() string {
		var names []string
		for _, d := range textColours(drawOnReportPage(t, "stakeholder_analysis", data)) {
			if len(d.text) == 1 {
				names = append(names, d.text)
			}
		}
		return strings.Join(names, "")
	}
	first := order()
	for range 20 {
		if got := order(); len(got) != 4 || got != first {
			t.Fatalf("names are drawn in the order %q, then %q", first, got)
		}
	}
}

// A link label the schedule cannot read counts as a plain finish-to-start
// link, so the page says that its dates rest on that.
func TestReportPage_CPMSaysThatALinkLabelWasNotRead(t *testing.T) {
	page := func(label string) []byte {
		return drawOnReportPage(t, "cpm", `{"nodes":[{"id":"A","label":"A","duration":1},{"id":"B","label":"B","duration":1}],"edges":[{"from":"A","to":"B","label":"`+label+`"}]}`)
	}
	if !bytes.Contains(page("FS+2d"), []byte("1 link label could not be read")) {
		t.Error("the page does not say that FS+2d was not read")
	}
	if bytes.Contains(page("FS+2"), []byte("could not be read")) {
		t.Error("the page says that FS+2 was not read")
	}
}

// In A→B→C with A→C, the three boxes stand in a row, and the link A→C was
// drawn behind B.
func TestReportPage_ALinkPastABoxGoesAroundIt(t *testing.T) {
	out := drawOnReportPage(t, "cpm", `{"nodes":[{"id":"A","label":"A","duration":1},{"id":"B","label":"B","duration":1},{"id":"C","label":"C","duration":1}],"edges":[{"from":"A","to":"B"},{"from":"B","to":"C"},{"from":"A","to":"C"}]}`)
	const middle = 105 * 72 / 25.4 // of the page, and so of B
	strokes := strokeOp.FindAllSubmatch(out, -1)
	rowY := string(strokes[0][2])
	past := 0
	for _, m := range strokes {
		x1, _ := strconv.ParseFloat(string(m[1]), 64)
		x2, _ := strconv.ParseFloat(string(m[3]), 64)
		if min(x1, x2) < middle && max(x1, x2) > middle {
			past++
			if string(m[2]) == rowY {
				t.Error("a link runs through B")
			}
		}
	}
	if past != 1 {
		t.Errorf("%d links pass B, want 1", past)
	}
}

// Small type is flagged: a large chart keeps every box, but not legibly on
// paper.
func TestReportPage_SaysWhenTextIsTooSmallToRead(t *testing.T) {
	const notice = "too small to read on paper"
	chain := func(n int) string {
		var edges []string
		for i := 2; i <= n; i++ {
			edges = append(edges, fmt.Sprintf(`{"from":"n%d","to":"n%d"}`, i-1, i))
		}
		return `{"nodes":[` + numbered(n, `{"id":"n#","label":"Task #","duration":1}`) + `],"edges":[` + strings.Join(edges, ",") + `]}`
	}
	wbs := func(n int) string {
		return `{"root":{"id":"r","title":"Root","children":[` + numbered(n, `{"id":"c#","title":"Package #"}`) + `]}}`
	}
	for _, tc := range []struct {
		kind, data string
		small      bool
	}{
		{"cpm", chain(3), false}, {"cpm", chain(12), true},
		{"network", chain(3), false}, {"network", chain(40), true},
		{"wbs", wbs(4), false}, {"wbs", wbs(30), true},
	} {
		if got := bytes.Contains(drawOnReportPage(t, tc.kind, tc.data), []byte(notice)); got != tc.small {
			t.Errorf("%s with %d bytes of data: the page says %q = %v, want %v", tc.kind, len(tc.data), notice, got, tc.small)
		}
	}
}
