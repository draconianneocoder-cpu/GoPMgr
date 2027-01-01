// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"

	"gopmgr/internal/charts"
	"gopmgr/internal/pdfdoc"
)

func TestRenderChartToPDF_Gantt(t *testing.T) {
	pdf := pdfdoc.New("L", "mm", "A4", "")
	pdf.AddPage()

	data := `{
		"nodes": [
			{"id":"A","label":"Design","duration":2,"percent_complete":50},
			{"id":"B","label":"Build","duration":3},
			{"id":"M","label":"Ship","duration":0}
		],
		"edges": [
			{"from":"A","to":"B","label":"FS+1"},
			{"from":"B","to":"M"}
		]
	}`
	frame := Frame{X: 10, Y: 10, W: 260, H: 180}

	if err := RenderChartToPDF(pdf, "gantt", data, "Schedule", frame); err != nil {
		t.Fatalf("RenderChartToPDF(gantt): %v", err)
	}
	if pdf.Err() {
		t.Fatalf("fpdf error state: %v", pdf.Error())
	}
}

// A task without a duration is drawn like a milestone, so the printed chart
// says that none was entered. An entered 0 and a milestone get no such text.
func TestRenderChartToPDF_GanttMarksAnEmptyDuration(t *testing.T) {
	for _, tc := range []struct {
		name, task string
		marked     bool
	}{
		{"empty", `{"id":"A","label":"A","duration":null}`, true},
		{"zero", `{"id":"A","label":"A","duration":0}`, false},
		{"milestone", `{"id":"A","label":"A","milestone":true}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf := newTestPDF()
			if err := RenderChartToPDF(pdf, "gantt", `{"nodes":[`+tc.task+`],"edges":[]}`, "Schedule", Frame{X: 10, Y: 10, W: 260, H: 180}); err != nil {
				t.Fatalf("RenderChartToPDF: %v", err)
			}
			if got := bytes.Contains(outputBytes(t, pdf), []byte("no duration entered")); got != tc.marked {
				t.Errorf("marked = %v, want %v", got, tc.marked)
			}
		})
	}
}

// The note beside a diamond started underneath it, and that of a task which
// ends the schedule was printed to the right of the frame, where the page
// cuts it off.
func TestRenderChartToPDF_GanttKeepsNotesReadable(t *testing.T) {
	// The chart area is 135 mm wide, from 55 to 190 mm. A diamond reaches
	// 2 mm to each side, and the note's 30 characters of 6-point Helvetica are
	// at least 23 mm wide.
	for name, tc := range map[string]struct {
		last     string // duration of the task after the empty one
		from, to float64
	}{
		"mid-schedule": {"4", 122.5 + 2, 190},
		"at the end":   {"0", 55, 190 - 2},
	} {
		t.Run(name, func(t *testing.T) {
			pdf := newTestPDF()
			data := `{"nodes":[{"id":"A","label":"A","duration":4},{"id":"B","label":"B"},{"id":"C","label":"C","duration":` + tc.last + `}],"edges":[{"from":"A","to":"B"},{"from":"B","to":"C"}]}`
			if err := RenderChartToPDF(pdf, "gantt", data, "Schedule", Frame{X: 10, Y: 10, W: 180, H: 180}); err != nil {
				t.Fatalf("RenderChartToPDF: %v", err)
			}
			m := regexp.MustCompile(`BT ([0-9.]+) [0-9.]+ Td \(critical · no duration entered\)`).FindSubmatch(outputBytes(t, pdf))
			if m == nil {
				t.Fatal("the note is missing")
			}
			points, err := strconv.ParseFloat(string(m[1]), 64)
			if err != nil {
				t.Fatal(err)
			}
			if x := points * 25.4 / 72; x < tc.from || x+23 > tc.to {
				t.Errorf("the note starts at %.1f mm; want it between %.1f and %.1f mm", x, tc.from, tc.to)
			}
		})
	}
}

// TestRenderChartToPDF_GanttSplit renders a task carrying split work_segments
// and confirms the interrupted-bar path draws without error.
func TestRenderChartToPDF_GanttSplit(t *testing.T) {
	pdf := pdfdoc.New("L", "mm", "A4", "")
	pdf.AddPage()

	// S is a 3-day task interrupted across relative days 0,2,4.
	data := `{
		"nodes": [
			{"id":"S","label":"Long task","duration":3,
			 "work_segments":[{"start":0,"end":1},{"start":2,"end":3},{"start":4,"end":5}]}
		],
		"edges": []
	}`
	frame := Frame{X: 10, Y: 10, W: 260, H: 180}
	if err := RenderChartToPDF(pdf, "gantt", data, "Schedule", frame); err != nil {
		t.Fatalf("RenderChartToPDF(gantt split): %v", err)
	}
	if pdf.Err() {
		t.Fatalf("fpdf error state: %v", pdf.Error())
	}
}

func TestRenderChartToPDF_GanttEmpty(t *testing.T) {
	pdf := pdfdoc.New("L", "mm", "A4", "")
	pdf.AddPage()
	frame := Frame{X: 10, Y: 10, W: 260, H: 180}

	if err := RenderChartToPDF(pdf, "gantt", `{"nodes":[],"edges":[]}`, "Schedule", frame); err != nil {
		t.Fatalf("empty gantt must render a placeholder, got %v", err)
	}
}

func TestPickGridStep(t *testing.T) {
	if s := pickGridStep(10, 200); s != 1 {
		t.Errorf("wide chart: step = %v, want 1", s)
	}
	if s := pickGridStep(1000, 100); s == 1 {
		t.Error("dense chart must not use 1-day grid")
	}
	if s := pickGridStep(0, 100); s != 0 {
		t.Errorf("zero horizon: step = %v, want 0", s)
	}
}

// A schedule longer than its frame says how many tasks it leaves out. The
// notice takes the place of a row, so it stays inside the frame.
func TestRenderGantt_SaysHowManyRowsItLeavesOut(t *testing.T) {
	rows := func(n int) json.RawMessage {
		l := ganttLayout{Horizon: 10}
		for i := range n {
			l.Rows = append(l.Rows, ganttRow{ID: fmt.Sprint(i), Label: fmt.Sprintf("Task-%02d", i+1), EF: 1})
		}
		return mustJSON(t, map[string]any{"layout": l})
	}
	for _, tc := range []struct {
		name          string
		n             int
		height        float64 // the axis takes 4 mm, and a row 7 mm
		shown, hidden string
		notice        string
	}{
		{"all fit", 4, 32, "Task-04", "", ""},
		{"one too many", 5, 32, "Task-03", "Task-04", "and 2 more rows"},
		{"no room for a row", 3, 5, "", "Task-01", "and 3 more rows"},
		{"no height left", 3, -10, "", "Task-01", "and 3 more rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf := newTestPDF()
			if err := renderGantt(pdf, rows(tc.n), false, Frame{X: 10, Y: 10, W: 260, H: tc.height}); err != nil {
				t.Fatalf("renderGantt: %v", err)
			}
			out := outputBytes(t, pdf)
			if !bytes.Contains(out, []byte(tc.shown)) {
				t.Errorf("%s is missing", tc.shown)
			}
			if tc.hidden != "" && bytes.Contains(out, []byte(tc.hidden)) {
				t.Errorf("%s is drawn, and the notice counts it as left out", tc.hidden)
			}
			if tc.notice == "" && bytes.Contains(out, []byte("more rows")) {
				t.Error("a notice is shown although every row is drawn")
			}
			if !bytes.Contains(out, []byte(tc.notice)) {
				t.Errorf("the notice %q is missing", tc.notice)
			}
		})
	}
}

// A label was cut by bytes, so one with accented letters was cut although it
// fits, or was cut inside a letter.
func TestRenderGantt_CutsALabelBetweenCharacters(t *testing.T) {
	const fits = "Prüfung der Maße"
	const long = "Ausführung der Pläne prüfüng beginnt"
	pdf := newTestPDF()
	body := mustJSON(t, map[string]any{"layout": ganttLayout{Horizon: 1, Rows: []ganttRow{{Label: fits, EF: 1}, {Label: long, EF: 1}}}})
	if err := renderGantt(pdf, body, false, Frame{X: 10, Y: 10, W: 260, H: 50}); err != nil {
		t.Fatalf("renderGantt: %v", err)
	}
	out := outputBytes(t, pdf)
	if !bytes.Contains(out, []byte("("+fits+")")) {
		t.Errorf("%q is cut, and it fits", fits)
	}
	m := regexp.MustCompile(`\((Ausf[^)]*)…\)`).FindSubmatch(out)
	if m == nil {
		t.Fatalf("%q is not cut", long)
	}
	if !utf8.Valid(m[1]) || !strings.HasPrefix(long, string(m[1])) {
		t.Errorf("the name is cut to %q", m[1])
	}
}

// The dates of a task as long as the schedule fit neither beside its end nor
// beside its start, and ran off the page.
func TestReportPage_GanttKeepsEveryNoteOnThePaper(t *testing.T) {
	layout := ganttLayout{Horizon: 10, Rows: []ganttRow{
		{ID: "A", Label: "Whole", EF: 10, StartDate: "2026-06-01", FinishDate: "2026-06-12"},
		{ID: "B", Label: "Late", ES: 8, EF: 10, StartDate: "2026-06-11", FinishDate: "2026-06-12", ConstraintViolated: true, Overallocated: true},
	}}
	pdf := newTestPDF()
	if err := renderGantt(pdf, mustJSON(t, map[string]any{"layout": layout}), false, Frame{X: 20, Y: 20, W: 170, H: 257}); err != nil {
		t.Fatal(err)
	}
	places := textPlaces(outputBytes(t, pdf))
	for note, width := range map[string]float64{
		// Wide enough for 6-point Helvetica, whose digits are 1.18 mm wide.
		"2026-06-01 → 2026-06-12":                                   23,
		"2026-06-11 → 2026-06-12 · constraint not met · overbooked": 52,
	} {
		at, ok := places[note]
		if !ok {
			t.Errorf("%q is missing", note)
		} else if at[0] < 65 || at[0]+width > 190 {
			t.Errorf("%q starts at %.1f mm; the bars have 65 to 190 mm", note, at[0])
		}
	}
}

// What the editor marks on a bar, the page says in words.
func TestRenderGantt_NamesTheMarksOfATask(t *testing.T) {
	for name, tc := range map[string]struct {
		row  ganttRow
		want string
	}{
		"critical":                 {ganttRow{EF: 2, IsCritical: true}, "critical"},
		"constraint missed":        {ganttRow{EF: 2, ConstraintViolated: true}, "constraint not met"},
		"constraint unapplied":     {ganttRow{EF: 2, ConstraintUnapplied: "no_start"}, "constraint not applied"},
		"overbooked":               {ganttRow{EF: 2, Overallocated: true}, "overbooked"},
		"progress":                 {ganttRow{EF: 2, PercentComplete: 40}, "40% done"},
		"progress of a split task": {ganttRow{EF: 3, PercentComplete: 40, WorkSegments: []ganttSegment{{0, 1}, {2, 3}}}, "40% done"},
	} {
		t.Run(name, func(t *testing.T) {
			for _, marked := range []bool{true, false} {
				row := tc.row
				if !marked {
					row = ganttRow{EF: 2}
				}
				row.Label = "Task"
				pdf := newTestPDF()
				body := mustJSON(t, map[string]any{"layout": ganttLayout{Horizon: 5, Rows: []ganttRow{row}}})
				if err := renderGantt(pdf, body, false, Frame{X: 20, Y: 20, W: 170, H: 100}); err != nil {
					t.Fatal(err)
				}
				if _, got := textPlaces(outputBytes(t, pdf))[tc.want]; got != marked {
					t.Errorf("marked = %v, and the page says %q = %v", marked, tc.want, got)
				}
			}
		})
	}
}

// A link label the schedule cannot read, and an unread capacity, change what
// the bars show; the critical path page says so, and this one did not.
func TestReportPage_GanttSaysWhatCouldNotBeRead(t *testing.T) {
	const notice = "1 link label could not be read and counts as a plain finish-to-start link."
	for label, want := range map[string]bool{"FS+2d": true, "FS+2": false} {
		out := drawOnReportPage(t, "gantt", `{"nodes":[{"id":"A","duration":1},{"id":"B","duration":1}],"edges":[{"from":"A","to":"B","label":"`+label+`"}]}`)
		if got := bytes.Contains(out, []byte(notice)); got != want {
			t.Errorf("label %q: the page says it could not be read = %v, want %v", label, got, want)
		}
	}
	layout, err := charts.Layout("gantt", `{"nodes":[{"id":"A","duration":1}],"edges":[]}`)
	if err != nil {
		t.Fatal(err)
	}
	for _, unread := range []bool{true, false} {
		layout.CapacityUnread = unread
		pdf := newTestPDF()
		if err := RenderLayoutToPDF(pdf, layout, "Linked chart", Frame{X: 20, Y: 20, W: 170, H: 257}); err != nil {
			t.Fatal(err)
		}
		if got := bytes.Contains(outputBytes(t, pdf), []byte("capacity could not be read")); got != unread {
			t.Errorf("capacity unread = %v, and the page says so = %v", unread, got)
		}
	}
}

// Without a start date the page has no dates, and nothing said what the grid
// lines stand for.
func TestReportPage_GanttNumbersItsDays(t *testing.T) {
	places := textPlaces(drawOnReportPage(t, "gantt", `{"nodes":[{"id":"A","label":"A","duration":10}],"edges":[]}`))
	if _, ok := places["Working day"]; !ok {
		t.Error("the page does not say what the numbers count")
	}
	// Ten days take the 125 mm from 65 to 190 mm, less what the notes need.
	zero, five, ten := places["0"], places["5"], places["10"]
	if zero[0] < 63 || five[0] <= zero[0] || ten[0] <= five[0] {
		t.Errorf("days 0, 5 and 10 are at %.1f, %.1f and %.1f mm", zero[0], five[0], ten[0])
	}
}

// The links the editor draws were not printed. Each runs from the end of a
// task to the start of the next, and one to a row that is left out is not
// drawn.
func TestRenderGantt_DrawsTheLinksBetweenItsRows(t *testing.T) {
	row := func(id string, es, ef float64) ganttRow { return ganttRow{ID: id, Label: id, ES: es, EF: ef} }
	layout := ganttLayout{Horizon: 4, Rows: []ganttRow{row("A", 0, 1), row("B", 1, 2), row("C", 2, 3), row("D", 3, 4)}}
	// A vertical line between the middles of two rows, 7 mm apart.
	links := func(deps []ganttDep, height float64) []float64 {
		layout.Deps = deps
		pdf := newTestPDF()
		if err := renderGantt(pdf, mustJSON(t, map[string]any{"layout": layout}), false, Frame{X: 20, Y: 20, W: 170, H: height}); err != nil {
			t.Fatal(err)
		}
		var at []float64
		for _, m := range strokeOp.FindAllSubmatch(outputBytes(t, pdf), -1) {
			var v [4]float64
			for i := range v {
				v[i], _ = strconv.ParseFloat(string(m[i+1]), 64)
			}
			if v[0] == v[2] && math.Abs(math.Abs(v[1]-v[3])*25.4/72-7) < 0.1 {
				at = append(at, v[0]*25.4/72)
			}
		}
		return at
	}
	deps := []ganttDep{{From: "A", To: "B"}, {From: "B", To: "C"}, {From: "C", To: "D"}, {From: "gone", To: "B"}}
	got := links(deps, 100)
	if len(got) != 3 {
		t.Fatalf("%d links are drawn, want 3", len(got))
	}
	// A day is 31.25 mm wide, from 65 mm on.
	for i, x := range got {
		if end := 65 + float64(i+1)*31.25; x < end || x > end+3 {
			t.Errorf("link %d goes down at %.1f mm, want just after its task ends at %.1f mm", i+1, x, end)
		}
	}
	// Room for three rows: two tasks and the notice that two are left out.
	if got := len(links(deps, 26)); got != 1 {
		t.Errorf("%d links are drawn between the two printed rows, want 1", got)
	}
}

// 28 capitals are wider than the column of names and ran into the bars.
func TestReportPage_GanttNamesStayInTheirColumn(t *testing.T) {
	out := drawOnReportPage(t, "gantt", `{"nodes":[{"id":"A","label":"WWWWWWWWWWWWWWWWWWWWWWWWWWWW","duration":1}],"edges":[]}`)
	m := regexp.MustCompile(`\((W+)…\)`).FindSubmatch(out)
	if m == nil {
		t.Fatal("the name is not cut")
	}
	// A W of 8-point Helvetica is 0.944 of 8 points wide, 2.66 mm.
	if w := float64(len(m[1])) * 2.66; w > 45 {
		t.Errorf("the name is at least %.0f mm wide, and its column is 45 mm", w)
	}
}

// A note that the bars left room for ends exactly at the edge, and for some
// lengths of schedule rounding sent it to the other side, over the names.
func TestRenderGantt_KeepsTheRoomItMadeForANote(t *testing.T) {
	for horizon := 1; horizon <= 300; horizon++ {
		for _, row := range []ganttRow{
			{IsCritical: true},
			{StartDate: "2026-06-01", FinishDate: "2026-06-12"},
			{IsCritical: true, PercentComplete: 37, Overallocated: true},
		} {
			row.Label, row.EF = "Whole", float64(horizon)
			pdf := newTestPDF()
			body := mustJSON(t, map[string]any{"layout": ganttLayout{Horizon: row.EF, Rows: []ganttRow{row}}})
			if err := renderGantt(pdf, body, false, Frame{X: 20, Y: 20, W: 170, H: 50}); err != nil {
				t.Fatal(err)
			}
			at, ok := textPlaces(outputBytes(t, pdf))[row.notes()]
			if !ok || at[0] < 65 || at[0] > 185 {
				t.Errorf("%d days: %q starts at %.1f mm, want it right of its bar", horizon, row.notes(), at[0])
			}
		}
	}
}
