// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"os"
	"regexp"
	"testing"
	"unicode/utf16"

	"gopmgr/internal/db"
	"gopmgr/internal/documents"
)

// reportText returns whether an exported report holds a text.
func reportText(pdf []byte) func(want string) bool {
	var text bytes.Buffer
	for _, m := range regexp.MustCompile(`(?s)stream\r?\n(.*?)\nendstream`).FindAllSubmatch(pdf, -1) {
		if r, err := zlib.NewReader(bytes.NewReader(m[1])); err == nil {
			_, _ = io.Copy(&text, r)
		}
	}
	// The app's fonts are embedded, so the text is stored as 16-bit codes.
	return func(want string) bool {
		var codes []byte
		for _, c := range utf16.Encode([]rune(want)) {
			codes = append(codes, byte(c>>8), byte(c))
		}
		return bytes.Contains(text.Bytes(), codes)
	}
}

// A combined report shows a linked schedule as the schedule editor does: with
// the project's dates, constraints and levelled starts.
func TestCombinedReportSchedulePageUsesTheProjectSchedule(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Dated Plan")
	proj, err := app.GetProjectMeta()
	if err != nil {
		t.Fatalf("GetProjectMeta: %v", err)
	}
	proj.StartDate = "2026-06-01" // a Monday
	proj.CountryCode = "US"
	if _, err := app.UpdateProjectMeta(proj); err != nil {
		t.Fatalf("UpdateProjectMeta: %v", err)
	}
	chart, err := app.SaveChart(db.Chart{Kind: "cpm", Title: "Plan", Data: `{"nodes":[
		{"id":"A","label":"Design","duration":2},
		{"id":"B","label":"Permit","duration":2,"constraint":"SNET","constraint_date":"2026-06-08"},
		{"id":"C","label":"Build","duration":1,"level_start":"2026-06-16"}
	],"edges":[]}`})
	if err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
	doc, err := app.NewDocument("schedule", "Schedule")
	if err != nil {
		t.Fatalf("NewDocument: %v", err)
	}
	doc.Content = fmt.Sprintf(`{"schedule_ref":%q}`, chart.ID)
	if _, err := app.SaveDocument(doc); err != nil {
		t.Fatalf("SaveDocument: %v", err)
	}

	path, err := app.ExportCombinedReport("Pack", "", []documents.ReportSection{{DocumentID: doc.ID}})
	if err != nil {
		t.Fatalf("ExportCombinedReport: %v", err)
	}
	pdf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	shows := reportText(pdf)
	for task, dates := range map[string]string{
		"A starts with the project": "2026-06-01 → 2026-06-02",
		"B waits for its date":      "2026-06-08 → 2026-06-09",
		"C starts where levelled":   "2026-06-16 → 2026-06-16",
	} {
		if !shows(dates) {
			t.Errorf("%s: %q is not in the report", task, dates)
		}
	}
	if !shows("Critical Path Method Chart") {
		t.Error("the page does not name the kind of chart")
	}
}
