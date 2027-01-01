// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package documents

import (
	"slices"
	"strings"
	"testing"

	"gopmgr/internal/kernel"
)

func reportEVMFixture(t *testing.T) *kernel.EVMetrics {
	t.Helper()
	tasks := map[string]*kernel.Task{
		"A": {ID: "A", Title: "Design", Duration: 4,
			BudgetedCost: 400, PercentComplete: 75, ActualCost: 500},
		"B": {ID: "B", Title: "Build", Duration: 4, Precedents: []string{"A"},
			BudgetedCost: 400},
	}
	if !kernel.CalculateCPM(tasks) {
		t.Fatal("cycle in EVM fixture")
	}
	m, err := kernel.ComputeEVM(tasks, 4)
	if err != nil {
		t.Fatal(err)
	}
	return &m
}

func TestEVMSummaryLinesForDocumentReport(t *testing.T) {
	lines := EVMSummaryLines(reportEVMFixture(t), "USD")
	joined := strings.Join(lines, "\n")

	for _, want := range []string{
		"Budget at completion (BAC): 800.00",
		"Planned value (PV): 400.00",
		"Earned value (EV): 300.00",
		"Cost performance index (CPI): 0.60",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

// The summary names the status date its figures run through, as the first
// line, and omits the line when no date is known.
func TestEVMSummaryLinesDistinguishAZeroIndexFromAnUndefinedOne(t *testing.T) {
	zeroEarned := map[string]*kernel.Task{
		"A": {ID: "A", Duration: 2, BudgetedCost: 100, PercentComplete: 0, ActualCost: 40},
	}
	if !kernel.CalculateCPM(zeroEarned) {
		t.Fatal("cycle")
	}
	earned, err := kernel.ComputeEVM(zeroEarned, 2)
	if err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(EVMSummaryLines(&earned, "USD"), "\n")
	for _, want := range []string{
		"Schedule performance index (SPI): 0.00",
		"Cost performance index (CPI): 0.00",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}

	unplanned := map[string]*kernel.Task{
		"A": {ID: "A", Duration: 2, BudgetedCost: 100},
	}
	if !kernel.CalculateCPM(unplanned) {
		t.Fatal("cycle")
	}
	none, err := kernel.ComputeEVM(unplanned, 0)
	if err != nil {
		t.Fatal(err)
	}
	joined = strings.Join(EVMSummaryLines(&none, "USD"), "\n")
	for _, want := range []string{
		"Schedule performance index (SPI): n/a",
		"Cost performance index (CPI): n/a",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("missing %q in:\n%s", want, joined)
		}
	}
}

func TestEVMSummaryLinesNameTheStatusDate(t *testing.T) {
	m := reportEVMFixture(t)
	m.StatusDate = "2026-06-05"
	lines := EVMSummaryLines(m, "USD")
	if len(lines) == 0 || lines[0] != "Status date: through the end of 2026-06-05" {
		t.Fatalf("first line = %q, want the status date", lines)
	}
	m.StatusDate = ""
	for _, line := range EVMSummaryLines(m, "USD") {
		if strings.HasPrefix(line, "Status date") {
			t.Fatalf("line %q printed without a status date", line)
		}
	}
}

func TestBuildCombinedReportAcceptsResolvedEVMForChartRefs(t *testing.T) {
	withDefaultDocumentFont(t) // tagging refuses core fonts
	content := `{"schedule_ref":"chart-1","accomplishments":["Started design"]}`
	_, err := BuildCombinedReport(ReportSpec{
		ReportTitle: "Weekly Pack",
		ProjectName: "Demo",
		ResolvedEVM: map[string]*kernel.EVMetrics{
			"chart-1": reportEVMFixture(t),
		},
	}, []ResolvedSection{{
		Section: ReportSection{DocumentID: "status", Title: "Status"},
		Kind:    KindStatusReport,
		Content: content,
		Version: 1,
		Status:  "draft",
	}})
	if err != nil {
		t.Fatalf("BuildCombinedReport with resolved EVM: %v", err)
	}
}

func TestStatusReportHasScheduleChartRef(t *testing.T) {
	for _, f := range EffectiveFields(KindStatusReport) {
		if f.Key == "schedule_ref" {
			if f.Type != FieldChartRef || !slices.Contains(f.ChartKinds, "cpm") {
				t.Fatalf("schedule_ref = %+v, want a chart_ref that takes a CPM chart", f)
			}
			return
		}
	}
	t.Fatal("Status Report must expose schedule_ref so combined reports can resolve EVM")
}
