// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package export

import (
	"bytes"
	"compress/zlib"
	"fmt"
	"io"
	"regexp"
	"strings"
	"testing"
	"unicode/utf16"

	"gopmgr/internal/pdfdoc"
	"gopmgr/internal/sigma/domain"
)

// GenerateSigmaReportPDF is what the app exports through the save dialog:
// it returns PDF bytes and touches no files.
func TestGenerateSigmaReportPDFReturnsAPDF(t *testing.T) {
	pdfBytes, err := GenerateSigmaReportPDF(domain.ReportData{
		Project: domain.Project{Title: "Line 3 / Scrap", BeltLevel: domain.BeltGreen, Phase: domain.PhaseDefine, Status: domain.StatusActive},
	}, "USD")
	if err != nil {
		t.Fatalf("GenerateSigmaReportPDF: %v", err)
	}
	if !bytes.HasPrefix(pdfBytes, []byte("%PDF-")) {
		t.Fatalf("report does not start with a PDF header: %q", pdfBytes[:min(len(pdfBytes), 8)])
	}
}

// The solution matrix's Cost column names and formats the project's
// reporting currency, as documents do; it used to print "$" for every
// project.
func TestSigmaSolutionRowsUseTheReportingCurrency(t *testing.T) {
	cases := []struct {
		currency string
		cost     float64
		header   string
		cell     string
	}{
		{"EUR", 1284500, "Cost (EUR)", "1,284,500.00"},
		{"USD", 1284500, "Cost (USD)", "1,284,500.00"},
		{"JPY", 1284500, "Cost (JPY)", "1,284,500"},
		{"JPY", 1234.5, "Cost (JPY)", "1,234.50"},
		{"GBP", 0, "Cost (GBP)", "0.00"},
	}
	for _, c := range cases {
		headers := sigmaSolutionHeaders(c.currency)
		row := sigmaSolutionRow(domain.Solution{Title: "Fixture", Impact: 8, Effort: 3, Risk: 2, Cost: c.cost, Status: "pilot", Selected: true}, c.currency)
		if len(row) != len(headers) {
			t.Fatalf("%s: %d cells for %d headers", c.currency, len(row), len(headers))
		}
		if headers[4] != c.header || row[4] != c.cell {
			t.Errorf("%s %v: cost column %q / %q, want %q / %q", c.currency, c.cost, headers[4], row[4], c.header, c.cell)
		}
		if strings.Contains(strings.Join(row, " "), "$") {
			t.Errorf("%s: row %q prints a dollar sign", c.currency, row)
		}
		if row[0] != "Fixture" || row[1] != "8" || row[5] != "pilot" || row[6] != "YES" {
			t.Errorf("%s: other cells changed: %q", c.currency, row)
		}
	}
}

var (
	sigmaPDFStream = regexp.MustCompile(`(?s)stream\r?\n(.*?)\nendstream`)
	sigmaPDFTj     = regexp.MustCompile(`\(((?:\\.|[^\\)])*)\)\s*Tj`)
)

// sigmaPDFText returns a report's shown text: each "(...) Tj" string in an
// inflated content stream, decoded from the UTF-16BE fpdf writes for the
// embedded IBM Plex fonts.
func sigmaPDFText(t *testing.T, pdf []byte) string {
	t.Helper()
	var shown []string
	for _, m := range sigmaPDFStream.FindAllSubmatch(pdf, -1) {
		r, err := zlib.NewReader(bytes.NewReader(m[1]))
		if err != nil {
			continue // not a compressed content stream
		}
		content, err := io.ReadAll(r)
		if err != nil {
			continue
		}
		for _, tj := range sigmaPDFTj.FindAllSubmatch(content, -1) {
			shown = append(shown, decodePDFString(tj[1]))
		}
	}
	return strings.Join(shown, " ")
}

// decodePDFString decodes a "(...)" string operand: UTF-16BE for the
// embedded IBM Plex fonts, or the bytes as written otherwise.
func decodePDFString(operand []byte) string {
	raw := strings.NewReplacer(`\(`, "(", `\)`, ")", `\\`, `\`, `\r`, "\r").Replace(string(operand))
	if len(raw)%2 != 0 {
		return raw
	}
	units := make([]uint16, len(raw)/2)
	for i := range units {
		units[i] = uint16(raw[2*i])<<8 | uint16(raw[2*i+1])
	}
	return string(utf16.Decode(units))
}

func TestGenerateSigmaReportPDF_PrintsCostsInTheReportingCurrency(t *testing.T) {
	project := domain.Project{Title: "Line 3", BeltLevel: domain.BeltGreen, Phase: domain.PhaseImprove, Status: domain.StatusActive}
	solutions := []domain.Solution{{Title: "New fixture", Impact: 8, Effort: 3, Risk: 2, Cost: 1284500, Status: "pilot"}}
	for _, c := range []struct{ currency, header, cell string }{
		{"EUR", "Cost (EUR)", "1,284,500.00"},
		{"JPY", "Cost (JPY)", "1,284,500"},
	} {
		t.Run(c.currency, func(t *testing.T) {
			pdf, err := GenerateSigmaReportPDF(domain.ReportData{Project: project, Solutions: solutions}, c.currency)
			if err != nil {
				t.Fatalf("GenerateSigmaReportPDF: %v", err)
			}
			text := sigmaPDFText(t, pdf)
			if !strings.Contains(text, "Solution Selection Matrix") {
				t.Fatalf("could not read the report's text; got %q", text)
			}
			if !strings.Contains(text, c.header) || !strings.Contains(text, c.cell) {
				t.Errorf("report lacks %q and %q", c.header, c.cell)
			}
			if strings.Contains(text, "$") {
				t.Errorf("a %s report still prints a dollar sign", c.currency)
			}
			if c.currency == "JPY" && strings.Contains(text, "1,284,500.00") {
				t.Errorf("a yen cost printed decimals")
			}
		})
	}
}

func TestGenerateSigmaReportPDF_RejectsAMalformedCurrency(t *testing.T) {
	for _, code := range []string{"", "eur", "EURO", "$"} {
		if _, err := GenerateSigmaReportPDF(domain.ReportData{Project: domain.Project{Title: "Line 3"}}, code); err == nil || !strings.Contains(err.Error(), "reporting currency") {
			t.Errorf("GenerateSigmaReportPDF(currency %q) error = %v, want a reporting currency error", code, err)
		}
	}
}

// Every charter and fishbone section the user filled in prints, and a
// fishbone category with no causes is left out.
func TestGenerateSigmaReportPDF_PrintsEverySection(t *testing.T) {
	pdf, err := GenerateSigmaReportPDF(domain.ReportData{
		Project: domain.Project{Title: "Line 3", Description: "Stamping scrap pilot", Sponsor: "Di Plant", ProcessOwner: "Ed Press", BeltLead: "Flo Green"},
		Charter: &domain.Charter{ProblemStatement: "Scrap is 8%.", BusinessCase: "Saves 40 hours a month.", GoalStatement: "Scrap under 3% by Q4.",
			Sponsor: "Bea Jones", ScopeIn: []string{"Stamping"}, ScopeOut: []string{"Paint shop"}},
		SIPOC: &domain.SIPOCData{ProcessName: "Press line", ProcessScope: "Coil to bin", StartTrigger: "Coil loaded", EndTrigger: "Bin full",
			Elements: []domain.SIPOCElement{
				{Category: "supplier", Description: "Steel mill", Owner: "Ann Purchasing", Requirements: "Gauge within 1%"},
				{Category: "output", Owner: "Cy Shipping"},
			}},
		VoC: &domain.VoCData{Entries: []domain.VoCEntry{{Priority: 3}, {Source: "Walk-through"}, {CustomerNeed: "No burrs", CTQ: "Burr height", LowerSpec: 0, UpperSpec: 0.125,
			Measurement: "Profilometer", DataCollection: "Five parts a shift", Priority: 2, Source: "Complaint log"}}},
		Fishbone: &domain.FishboneData{ProblemStatement: "Why is scrap high?", Branches: []domain.FishboneBranch{
			{Category: "Material"},
			{Category: "Machine", Causes: []domain.Cause{{Description: "Worn die", IsRootCause: true, Evidence: "Die log of March"}, {Description: "Loose guide"}}},
		}},
		Solutions:   []domain.Solution{{Title: "New die", Description: "Carbide insert"}, {Title: "Shim kit"}},
		ControlPlan: []domain.ControlPlanItem{{ProcessStep: "Blanking", Metric: "Burr", MeasurementMethod: "Dial gauge"}, {ProcessStep: "Piercing"}},
	}, "USD")
	if err != nil {
		t.Fatalf("GenerateSigmaReportPDF: %v", err)
	}
	text := sigmaPDFText(t, pdf)
	for _, want := range []string{
		"Stamping scrap pilot", "Sponsor: Di Plant", "Process Owner: Ed Press", "Belt Lead: Flo Green",
		"Problem Statement:", "Scrap is 8%.",
		"Business Case:", "Saves 40 hours a month.",
		"Goal Statement:", "Scrap under 3% by Q4.",
		"Sponsor: Bea Jones", "In Scope:", "Stamping", "Out of Scope:", "Paint shop",
		"Process: Press line", "Process Scope:", "Coil to bin", "Start Trigger:", "Coil loaded", "End Trigger:", "Bin full",
		"Steel mill", "Owner:", "Ann Purchasing", "Requirements:", "Gauge within 1%", "Outputs", "(no description)", "Cy Shipping",
		"Voice of Customer", "2. (no customer need)", "Walk-through", "3. No burrs", "CTQ:", "Burr height", "Lower Spec: 0", "Upper Spec: 0.125",
		"Measurement:", "Profilometer", "Data Collection Plan:", "Five parts a shift", "Priority (1-5): 2", "Source:", "Complaint log",
		"Problem:", "Why is scrap high?",
		"Machine", "Worn die (root cause)", "Evidence:", "Die log of March", "Loose guide",
		"Descriptions:", "New die: Carbide insert",
		"Measurement Methods:", "Blanking, Burr: Dial gauge",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report is missing %q", want)
		}
	}
	for _, absent := range []string{"Loose guide (root cause)", "Shim kit:", "Piercing:"} {
		if strings.Contains(text, absent) {
			t.Errorf("report prints %q", absent)
		}
	}
	if strings.Contains(text, "Material") {
		t.Error("report prints a fishbone category that has no causes")
	}
}

// A project can leave Define without a problem statement, so the rest of its
// charter must still print. A charter with nothing in it gets no page.
func TestGenerateSigmaReportPDF_PrintsACharterWithoutAProblemStatement(t *testing.T) {
	for _, tc := range []struct {
		name         string
		charter      domain.Charter
		want, absent []string
	}{
		{"goal", domain.Charter{GoalStatement: "Scrap under 3%."}, []string{"Project Charter", "Scrap under 3%."}, []string{"Problem Statement:"}},
		{"sponsor", domain.Charter{Sponsor: "Bea Jones"}, []string{"Project Charter", "Sponsor: Bea Jones"}, []string{"Problem Statement:"}},
		{"out of scope", domain.Charter{ScopeOut: []string{"Paint shop"}}, []string{"Project Charter", "Paint shop"}, []string{"Problem Statement:"}},
		{"empty", domain.Charter{}, nil, []string{"Project Charter"}},
	} {
		pdf, err := GenerateSigmaReportPDF(domain.ReportData{Project: domain.Project{Title: "Line 3"}, Charter: &tc.charter}, "USD")
		if err != nil {
			t.Fatalf("%s: GenerateSigmaReportPDF: %v", tc.name, err)
		}
		text := sigmaPDFText(t, pdf)
		for _, want := range tc.want {
			if !strings.Contains(text, want) {
				t.Errorf("%s: report is missing %q", tc.name, want)
			}
		}
		for _, absent := range tc.absent {
			if strings.Contains(text, absent) {
				t.Errorf("%s: report prints %q", tc.name, absent)
			}
		}
	}
}

// A tool someone only started prints what was typed, and one nobody filled in
// gets no page. A new Voice of Customer entry starts at priority 3 and with
// both limits at 0, which is not an entry.
func TestGenerateSigmaReportPDF_PrintsOnlyToolsWithEntries(t *testing.T) {
	empty := []domain.FishboneBranch{{Category: "Method"}}
	for _, tc := range []struct {
		name         string
		data         domain.ReportData
		want, absent []string
	}{
		{"untouched tools", domain.ReportData{
			SIPOC:    &domain.SIPOCData{Elements: []domain.SIPOCElement{{Category: "input"}}},
			VoC:      &domain.VoCData{Entries: []domain.VoCEntry{{Priority: 3}}},
			Fishbone: &domain.FishboneData{Branches: empty},
		}, nil, []string{"SIPOC Diagram", "Voice of Customer", "Fishbone Diagram"}},
		{"a SIPOC scope alone", domain.ReportData{SIPOC: &domain.SIPOCData{ProcessScope: "Coil to bin"}},
			[]string{"SIPOC Diagram", "Coil to bin"}, []string{"Process:"}},
		{"a fishbone problem alone", domain.ReportData{Fishbone: &domain.FishboneData{ProblemStatement: "Why?", Branches: empty}},
			[]string{"Fishbone Diagram", "Why?"}, []string{"Method"}},
		{"a need without limits", domain.ReportData{VoC: &domain.VoCData{Entries: []domain.VoCEntry{{CustomerNeed: "No burrs", Priority: 3}}}},
			[]string{"Voice of Customer", "No burrs"}, []string{"Spec:", "CTQ:", "Source:"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			pdf, err := GenerateSigmaReportPDF(tc.data, "USD")
			if err != nil {
				t.Fatalf("GenerateSigmaReportPDF: %v", err)
			}
			text := sigmaPDFText(t, pdf)
			for _, want := range tc.want {
				if !strings.Contains(text, want) {
					t.Errorf("report is missing %q", want)
				}
			}
			for _, absent := range tc.absent {
				if strings.Contains(text, absent) {
					t.Errorf("report prints %q", absent)
				}
			}
		})
	}
}

// withEllipsis shortens a full line so the line and its ellipsis still
// fit the cell.
func TestWithEllipsisKeepsTheLineInsideTheCell(t *testing.T) {
	pdf := pdfdoc.New("P", "mm", "A4", "")
	registerPDFABaseline(pdf)
	pdf.AddPage()
	pdf.SetFont("Helvetica", "", 8)
	const width = 30.0
	avail := width - 2*pdf.GetCellMargin()
	full := wrapCellText(pdf, strings.Repeat("Escalate to the plant manager ", 4), width)[0]
	got := withEllipsis(pdf, full, width)
	if !strings.HasSuffix(got, "…") || pdf.GetStringWidth(got) > avail || len(got) >= len(full)+len("…") {
		t.Errorf("withEllipsis(%q) = %q (%.1f of %.1f mm)", full, got, pdf.GetStringWidth(got), avail)
	}
	if got := withEllipsis(pdf, "", width); got != "…" {
		t.Errorf("withEllipsis(\"\") = %q, want a lone ellipsis", got)
	}
}

// fpdf ends a stream's data with "\nendstream". Compressed data can itself
// end in a carriage return; the pattern used to read that byte as part of
// the line ending, so the data failed to inflate and the page's text was
// skipped. Page text includes a timestamp, so this failed about once in a
// few thousand runs (PR #279 CI).
func TestSigmaPDFTextKeepsAStreamEndingInACarriageReturn(t *testing.T) {
	// The data's last byte is the low byte of the text's byte sum (its
	// Adler-32 checksum), so padding with i odd bytes reaches every value.
	for i := 0; i < 512; i++ {
		var z bytes.Buffer
		w := zlib.NewWriter(&z)
		want := fmt.Sprintf("Actual cost %d", i)
		var utf16be []byte // as fpdf writes text for the embedded fonts
		for _, r := range want {
			utf16be = append(utf16be, 0, byte(r))
		}
		fmt.Fprintf(w, "BT (%s) Tj ET %s", utf16be, strings.Repeat("A", i))
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		data := z.Bytes()
		if data[len(data)-1] != '\r' {
			continue
		}
		pdf := append(append([]byte("1 0 obj\nstream\n"), data...), "\nendstream\nendobj\n"...)
		if got := sigmaPDFText(t, pdf); got != want {
			t.Fatalf("text = %q, want %q", got, want)
		}
		return
	}
	t.Fatal("found no compressed stream ending in a carriage return")
}
