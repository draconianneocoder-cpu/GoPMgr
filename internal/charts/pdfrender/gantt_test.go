// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package pdfrender

import (
	"bytes"
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"testing"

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
	// 2 mm to each side, and 19 characters of 6-point Helvetica are at least
	// 15 mm wide.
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
			m := regexp.MustCompile(`BT ([0-9.]+) [0-9.]+ Td \(no duration entered\)`).FindSubmatch(outputBytes(t, pdf))
			if m == nil {
				t.Fatal("the note is missing")
			}
			points, err := strconv.ParseFloat(string(m[1]), 64)
			if err != nil {
				t.Fatal(err)
			}
			if x := points * 25.4 / 72; x < tc.from || x+15 > tc.to {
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
		height        float64 // a row is 7 mm high
		shown, hidden string
		notice        string
	}{
		{"all fit", 4, 28, "Task-04", "", ""},
		{"one too many", 5, 28, "Task-03", "Task-04", "and 2 more rows"},
		{"no room for a row", 3, 5, "", "Task-01", "and 3 more rows"},
		{"no height left", 3, -10, "", "Task-01", "and 3 more rows"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf := newTestPDF()
			if err := renderGantt(pdf, rows(tc.n), Frame{X: 10, Y: 10, W: 260, H: tc.height}); err != nil {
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
	const fits = "Überprüfung der Liefertermin" // 28 characters in 30 bytes
	const long = "Ausführung der Pläne prüfüng beginnt"
	pdf := newTestPDF()
	body := mustJSON(t, map[string]any{"layout": ganttLayout{Horizon: 1, Rows: []ganttRow{{Label: fits, EF: 1}, {Label: long, EF: 1}}}})
	if err := renderGantt(pdf, body, Frame{X: 10, Y: 10, W: 260, H: 50}); err != nil {
		t.Fatalf("renderGantt: %v", err)
	}
	out := outputBytes(t, pdf)
	for _, want := range []string{"(" + fits + ")", "(Ausführung der Pläne prüfün…)"} {
		if !bytes.Contains(out, []byte(want)) {
			t.Errorf("the PDF does not contain %q", want)
		}
	}
}
