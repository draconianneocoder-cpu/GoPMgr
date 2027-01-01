// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"
	"os"
	"slices"
	"testing"

	"gopmgr/internal/charts"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
)

// linkChart puts a chart in the first field of the document that is made for
// its kind and still empty.
func linkChart(t *testing.T, content map[string]string, document documents.Kind, chart db.Chart) {
	t.Helper()
	for _, f := range documents.EffectiveFields(document) {
		if slices.Contains(f.ChartKinds, chart.Kind) && content[f.Key] == "" {
			content[f.Key] = chart.ID
			return
		}
	}
	t.Errorf("a %s document has no free field for a %s chart", document, chart.Kind)
}

// A software report could not be rid of its warnings about a Gantt, burndown
// and cumulative flow chart. Linked, each has a page that says which chart it
// is and what it counts.
func TestSoftwareReportTakesEveryRecommendedChart(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "pass-horse-battery-staple", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	mustOpenProject(t, app, "Delivery")
	proj, err := app.GetProjectMeta()
	if err != nil {
		t.Fatal(err)
	}
	proj.StartDate, proj.CountryCode = "2026-06-01", "US" // a Monday
	if _, err := app.UpdateProjectMeta(proj); err != nil {
		t.Fatal(err)
	}
	save := func(kind charts.Kind, title, data string) db.Chart {
		t.Helper()
		c, err := app.SaveChart(db.Chart{Kind: string(kind), Title: title, Data: data})
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	document := func(kind documents.Kind, linked ...db.Chart) documents.ReportSection {
		t.Helper()
		doc, err := app.NewDocument(string(kind), string(kind))
		if err != nil {
			t.Fatal(err)
		}
		content := map[string]string{}
		for _, c := range linked {
			linkChart(t, content, kind, c)
		}
		doc.Content = mustMarshal(t, content)
		if doc, err = app.SaveDocument(doc); err != nil {
			t.Fatal(err)
		}
		return documents.ReportSection{DocumentID: doc.ID}
	}
	sections := []documents.ReportSection{
		document(documents.KindStatusReport,
			save(charts.KindGantt, "Plan", `{"nodes":[{"id":"A","label":"Design","duration":2},{"id":"B","label":"Permit","duration":2,"constraint":"SNET","constraint_date":"2026-06-08"}],"edges":[]}`),
			save(charts.KindBurnDown, "Sprint 4", `{"y_label":"Story points","days":[1,2,3],"remaining":[20,12,5]}`),
			save(charts.KindCumulativeFlow, "Team flow", `{"y_label":"Work items","days":[1,2],"states":{"todo":[4,2],"done":[0,2]}}`)),
		document(documents.KindProjectPlanWord, save(charts.KindRACI, "Who does what", `{"roles":["Lead"],"tasks":[{"id":"t","title":"Plan"}],"assignments":{"t":{"Lead":"A"}}}`)),
	}
	options := CombinedReportOptions{ProfileID: "software"}
	preflight, err := app.PreflightCombinedReport(sections, options)
	if err != nil {
		t.Fatal(err)
	}
	for _, issue := range preflight.Issues {
		if issue.Code == "recommended_chart_missing" || issue.Code == "linked_chart_missing" {
			t.Errorf("with every recommended chart linked: %s", issue.Message)
		}
	}

	path, err := app.ExportCombinedReportWithOptions("Pack", "", sections, options)
	if err != nil {
		t.Fatal(err)
	}
	pdf, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	shows := reportText(pdf)
	for _, want := range []string{
		"2026-06-08 → 2026-06-09", // the Gantt chart follows the project's dates
		"Gantt Chart", "Burn-Down Chart", "Cumulative Flow Diagram",
		"Linked Burndown Chart: Sprint 4", "Linked Cumulative Flow Chart: Team flow",
		"Story points", "Work items",
	} {
		if !shows(want) {
			t.Errorf("%q is not in the report", want)
		}
	}
}

func mustMarshal(t *testing.T, content map[string]string) string {
	t.Helper()
	out := "{"
	for key, value := range content {
		if out != "{" {
			out += ","
		}
		out += fmt.Sprintf("%q:%q", key, value)
	}
	return out + "}"
}
