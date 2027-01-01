// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package documents

import (
	"slices"
	"strings"
	"testing"
)

func TestPreflightCertifiedBlocksMissingRequiredDocuments(t *testing.T) {
	profile := ReportProfileFor("software", "")
	result := Preflight(profile, ReportModeCertified, []ReportInput{{ID: "req", Kind: KindRequirements, Status: "approved"}})
	if result.Ready {
		t.Fatal("certified preflight unexpectedly passed without charter, schedule, and status report")
	}
	found := false
	for _, issue := range result.Issues {
		if issue.Code == "required_document_missing" && issue.Severity == "error" {
			found = true
		}
	}
	if !found {
		t.Fatalf("issues = %#v, want required-document error", result.Issues)
	}
}

func TestPreflightCustomProfileAllowsIntentionalSelection(t *testing.T) {
	profile := ReportProfileFor("custom", "")
	result := Preflight(profile, ReportModeCertified, []ReportInput{{ID: "note", Kind: KindProjectBrief, Status: "approved"}})
	if !result.Ready {
		t.Fatalf("custom approved report unexpectedly blocked: %#v", result.Issues)
	}
}

// A profile warned that a Gantt, burndown or cumulative flow chart was not
// linked, and no field of any document could link one. Each kind it
// recommends must fit a field of some document.
func TestEveryRecommendedChartCanBeLinked(t *testing.T) {
	for _, profile := range ReportProfiles() {
		for _, kind := range profile.RecommendedChartKinds {
			fits := false
			for _, document := range All() {
				for _, f := range document.Fields {
					fits = fits || f.Type == FieldChartRef && slices.Contains(f.ChartKinds, kind)
				}
			}
			if !fits {
				t.Errorf("%s: recommends a %s chart, and no document can link one", profile.ID, kind)
			}
		}
	}
}

// A status report's own PDF left its linked charts out, while its DOCX and
// ODT name them.
func TestStatusReportPDFNamesItsLinkedCharts(t *testing.T) {
	links := map[string]interface{}{"schedule_ref": "plan-1", "burndown_ref": "sprint-4", "cumulative_flow_ref": ""}
	for name, content := range map[string]map[string]interface{}{"linked": links, "not linked": {}} {
		raw, err := RenderStatusReportPDF(content, "Demo")
		if err != nil {
			t.Fatal(err)
		}
		text := streamText(t, raw)
		for _, want := range []string{"Linked Schedule Chart: plan-1", "Linked Burndown Chart: sprint-4"} {
			if got := strings.Contains(text, want); got != (name == "linked") {
				t.Errorf("%s: the page shows %q = %v", name, want, got)
			}
		}
		if strings.Contains(text, "Cumulative Flow") {
			t.Errorf("%s: the page names a chart that is not linked", name)
		}
	}
}
