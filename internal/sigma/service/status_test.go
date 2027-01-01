// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"path/filepath"
	"testing"

	"gopmgr/internal/db"
	"gopmgr/internal/sigma/domain"
)

// newStatusTestSvc returns a ProjectService backed by a real temp database
// with one seeded project ("p1"), so GetToolStatus's DB-touching branches
// (define/analyze/improve/control) can be exercised end-to-end rather than
// relying on the nil-DB shortcut the input-validation tests in
// service_test.go use.
func newStatusTestSvc(t *testing.T) *ProjectService {
	t.Helper()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "status.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Conn.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})
	if _, err := d.Conn.Exec(`INSERT INTO project (id, name) VALUES (?, ?)`, "p1", "Status Test"); err != nil {
		t.Fatalf("insert project: %v", err)
	}
	if _, err := d.Conn.Exec(`INSERT INTO sigma_projects (id, project_id, title) VALUES (?, ?, ?)`, "p1", "p1", "Status Test"); err != nil {
		t.Fatalf("insert sigma project: %v", err)
	}
	return &ProjectService{DB: d}
}

func toolStatus(t *testing.T, tools []ToolStatus, name string) string {
	t.Helper()
	for _, tool := range tools {
		if tool.Name == name {
			return tool.Status
		}
	}
	t.Fatalf("tool %q not found in %#v", name, tools)
	return ""
}

// --- define phase ---

func TestGetToolStatus_DefinePhase_NothingSaved_BothNotStarted(t *testing.T) {
	svc := newStatusTestSvc(t)
	result, err := svc.GetToolStatus("p1", "define")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Project Charter"); got != "not_started" {
		t.Errorf("Project Charter = %q, want not_started", got)
	}
	if got := toolStatus(t, result.Tools, "SIPOC Diagram"); got != "not_started" {
		t.Errorf("SIPOC Diagram = %q, want not_started", got)
	}
	if got := toolStatus(t, result.Tools, "Voice of Customer"); got != "not_started" {
		t.Errorf("Voice of Customer = %q, want not_started", got)
	}
}

func TestGetToolStatus_DefinePhase_PartialContent_Active(t *testing.T) {
	svc := newStatusTestSvc(t)
	// ProblemStatement under the 20-char completion threshold.
	if err := overwriteCharter(svc, domain.Charter{ProjectID: "p1", ProblemStatement: "short"}); err != nil {
		t.Fatalf("SaveCharter: %v", err)
	}
	// Enough elements, but no output and no customer.
	if err := overwriteSIPOC(svc, "p1", domain.SIPOCData{Elements: []domain.SIPOCElement{
		{Category: "supplier"}, {Category: "input"}, {Category: "process"},
		{Category: "process"}, {Category: "process"},
	}}); err != nil {
		t.Fatalf("SaveSIPOC: %v", err)
	}

	result, err := svc.GetToolStatus("p1", "define")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Project Charter"); got != "active" {
		t.Errorf("Project Charter = %q, want active", got)
	}
	if got := toolStatus(t, result.Tools, "SIPOC Diagram"); got != "active" {
		t.Errorf("SIPOC Diagram = %q, want active", got)
	}
}

func TestGetToolStatus_DefinePhase_FullContent_Completed(t *testing.T) {
	svc := newStatusTestSvc(t)
	// At-or-over the 20-char completion threshold.
	if err := overwriteCharter(svc, domain.Charter{
		ProjectID:        "p1",
		ProblemStatement: "Twelve panels a day leave the line scratched.",
		BusinessCase:     "Rework costs two hours a day.",
		GoalStatement:    "At most one scratched panel a day.",
		Sponsor:          "Dana",
		ScopeIn:          []string{"Panel line 2"},
	}); err != nil {
		t.Fatalf("SaveCharter: %v", err)
	}
	if err := overwriteVoC(svc, "p1", domain.VoCData{Entries: []domain.VoCEntry{
		{CustomerNeed: "No scratches", CTQ: "Scratch depth", UpperSpec: 0.1},
	}}); err != nil {
		t.Fatalf("SaveVoC: %v", err)
	}
	// An element in every category.
	if err := overwriteSIPOC(svc, "p1", domain.SIPOCData{Elements: []domain.SIPOCElement{
		{Category: "supplier"}, {Category: "input"}, {Category: "process"},
		{Category: "output"}, {Category: "customer"},
	}}); err != nil {
		t.Fatalf("SaveSIPOC: %v", err)
	}

	result, err := svc.GetToolStatus("p1", "define")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Project Charter"); got != "completed" {
		t.Errorf("Project Charter = %q, want completed", got)
	}
	if got := toolStatus(t, result.Tools, "SIPOC Diagram"); got != "completed" {
		t.Errorf("SIPOC Diagram = %q, want completed", got)
	}
	if got := toolStatus(t, result.Tools, "Voice of Customer"); got != "completed" {
		t.Errorf("Voice of Customer = %q, want completed", got)
	}
}

// A tool that meets only some of its tollgate checks is in progress. Each
// case was shown as completed or not started.
func TestGetToolStatus_PartWayToTheTollgate_Active(t *testing.T) {
	for _, tc := range []struct {
		name, phase, tool string
		save              func(*ProjectService) error
	}{
		{"charter with only a problem statement", "define", "Project Charter", func(svc *ProjectService) error {
			return overwriteCharter(svc, domain.Charter{ProjectID: "p1", ProblemStatement: "Twelve panels a day leave the line scratched."})
		}},
		{"charter without a problem statement", "define", "Project Charter", func(svc *ProjectService) error {
			return overwriteCharter(svc, domain.Charter{ProjectID: "p1", ScopeOut: []string{"Paint shop"}})
		}},
		{"customer need without limits", "define", "Voice of Customer", func(svc *ProjectService) error {
			return overwriteVoC(svc, "p1", domain.VoCData{Entries: []domain.VoCEntry{{CustomerNeed: "No scratches", CTQ: "Scratch depth"}}})
		}},
		{"two whys", "analyze", "5 Whys", func(svc *ProjectService) error {
			return overwriteFishbone(svc, fishboneWithWhys("worn belt", "no inspection"), "p1")
		}},
		{"one solution, selected but not scored", "improve", "Solution Matrix", func(svc *ProjectService) error {
			return overwriteSolutions(svc, "p1", []domain.Solution{{Title: "Automate handoff", Selected: true}})
		}},
		{"control item without a response plan", "control", "Control Plan", func(svc *ProjectService) error {
			return overwriteControlPlan(svc, "p1", []domain.ControlPlanItem{{ProcessStep: "Calibration check", Owner: "QA Lead"}})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newStatusTestSvc(t)
			if err := tc.save(svc); err != nil {
				t.Fatalf("save: %v", err)
			}
			result, err := svc.GetToolStatus("p1", tc.phase)
			if err != nil {
				t.Fatalf("GetToolStatus: %v", err)
			}
			if got := toolStatus(t, result.Tools, tc.tool); got != "active" {
				t.Errorf("%s = %q, want active", tc.tool, got)
			}
		})
	}
}

func fishboneWithWhys(whys ...string) domain.FishboneData {
	return domain.FishboneData{Branches: []domain.FishboneBranch{
		{Category: "Machine", Causes: []domain.Cause{{ID: "c1", Description: "worn tooling", FiveWhys: whys}}},
	}}
}

// --- analyze phase: the Fishbone Diagram has no "active" state ---

// GetFishbone never actually returns (nil, nil): on sql.ErrNoRows it
// returns the default 6-M skeleton (db.SigmaGetFishbone), so status.go's
// `fb != nil` check is defensive rather than reachable today. This test
// pins the practical case — an unsaved fishbone still has zero causes.
func TestGetToolStatus_AnalyzePhase_UnsavedFishbone_NotStarted(t *testing.T) {
	svc := newStatusTestSvc(t)
	result, err := svc.GetToolStatus("p1", "analyze")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Fishbone Diagram"); got != "not_started" {
		t.Errorf("Fishbone Diagram = %q, want not_started", got)
	}
}

func TestGetToolStatus_AnalyzePhase_BranchWithNoCauses_NotStarted(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteFishbone(svc, domain.FishboneData{
		Branches: []domain.FishboneBranch{{Category: "Method"}},
	}, "p1"); err != nil {
		t.Fatalf("SaveFishbone: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "analyze")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Fishbone Diagram"); got != "not_started" {
		t.Errorf("Fishbone Diagram = %q, want not_started (branch has no causes)", got)
	}
}

func TestGetToolStatus_AnalyzePhase_BranchWithCause_Completed(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteFishbone(svc, domain.FishboneData{
		Branches: []domain.FishboneBranch{
			{Category: "Method"},
			{Category: "Machine", Causes: []domain.Cause{{ID: "c1", Description: "worn tooling"}}},
		},
	}, "p1"); err != nil {
		t.Fatalf("SaveFishbone: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "analyze")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Fishbone Diagram"); got != "completed" {
		t.Errorf("Fishbone Diagram = %q, want completed (one branch has a cause)", got)
	}
	if got := toolStatus(t, result.Tools, "5 Whys"); got != "not_started" {
		t.Errorf("5 Whys = %q, want not_started (no cause has a why)", got)
	}

	if err := overwriteFishbone(svc, fishboneWithWhys("worn belt", "no inspection", "no schedule"), "p1"); err != nil {
		t.Fatalf("SaveFishbone: %v", err)
	}
	result, err = svc.GetToolStatus("p1", "analyze")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "5 Whys"); got != "completed" {
		t.Errorf("5 Whys = %q, want completed (three whys)", got)
	}
}

// --- improve phase ---

func TestGetToolStatus_ImprovePhase_NoSolutions_NotStarted(t *testing.T) {
	svc := newStatusTestSvc(t)
	result, err := svc.GetToolStatus("p1", "improve")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Solution Matrix"); got != "not_started" {
		t.Errorf("Solution Matrix = %q, want not_started", got)
	}
}

func TestGetToolStatus_ImprovePhase_SolutionsNoneSelected_Active(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteSolutions(svc, "p1", []domain.Solution{
		{Title: "Add inspection step", Selected: false},
	}); err != nil {
		t.Fatalf("SaveSolutions: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "improve")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Solution Matrix"); got != "active" {
		t.Errorf("Solution Matrix = %q, want active", got)
	}
}

func TestGetToolStatus_ImprovePhase_ScoredAndSelected_Completed(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteSolutions(svc, "p1", []domain.Solution{
		{Title: "Add inspection step", Selected: false},
		{Title: "Automate handoff", Selected: true, Impact: 8, Effort: 3},
	}); err != nil {
		t.Fatalf("SaveSolutions: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "improve")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Solution Matrix"); got != "completed" {
		t.Errorf("Solution Matrix = %q, want completed", got)
	}
}

// --- control phase ---

func TestGetToolStatus_ControlPhase_NoControlPlan_NotStarted(t *testing.T) {
	svc := newStatusTestSvc(t)
	result, err := svc.GetToolStatus("p1", "control")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Control Plan"); got != "not_started" {
		t.Errorf("Control Plan = %q, want not_started", got)
	}
}

func TestGetToolStatus_ControlPhase_ItemsNoOwner_Active(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteControlPlan(svc, "p1", []domain.ControlPlanItem{
		{ProcessStep: "Final inspection", Metric: "Defect rate"},
	}); err != nil {
		t.Fatalf("SaveControlPlan: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "control")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Control Plan"); got != "active" {
		t.Errorf("Control Plan = %q, want active", got)
	}
}

func TestGetToolStatus_ControlPhase_OwnerAndResponsePlan_Completed(t *testing.T) {
	svc := newStatusTestSvc(t)
	if err := overwriteControlPlan(svc, "p1", []domain.ControlPlanItem{
		{ProcessStep: "Final inspection", Metric: "Defect rate"},
		{ProcessStep: "Calibration check", Owner: "QA Lead", ResponsePlan: "Stop the line"},
	}); err != nil {
		t.Fatalf("SaveControlPlan: %v", err)
	}
	result, err := svc.GetToolStatus("p1", "control")
	if err != nil {
		t.Fatalf("GetToolStatus: %v", err)
	}
	if got := toolStatus(t, result.Tools, "Control Plan"); got != "completed" {
		t.Errorf("Control Plan = %q, want completed", got)
	}
}

// --- GetProjectReportData ---

func TestGetProjectReportData_AssemblesAllPhaseData(t *testing.T) {
	// newStatusTestSvc already seeds a "p1" project row directly, so this
	// test only needs to attach phase data and read it back.
	svc := newStatusTestSvc(t)
	if err := overwriteCharter(svc, domain.Charter{ProjectID: "p1", ProblemStatement: "widgets ship late"}); err != nil {
		t.Fatalf("SaveCharter: %v", err)
	}
	if err := overwriteSolutions(svc, "p1", []domain.Solution{{Title: "Automate handoff", Selected: true}}); err != nil {
		t.Fatalf("SaveSolutions: %v", err)
	}

	if err := overwriteVoC(svc, "p1", domain.VoCData{Entries: []domain.VoCEntry{{CustomerNeed: "on-time widgets"}}}); err != nil {
		t.Fatalf("SaveVoC: %v", err)
	}

	data, err := svc.GetProjectReportData("p1")
	if err != nil {
		t.Fatalf("GetProjectReportData: %v", err)
	}
	project, charter, sipoc, fishbone, solutions, controlPlan := data.Project, data.Charter, data.SIPOC, data.Fishbone, data.Solutions, data.ControlPlan
	if data.VoC == nil || len(data.VoC.Entries) != 1 || data.VoC.Entries[0].CustomerNeed != "on-time widgets" {
		t.Errorf("voc = %#v, want the saved entry", data.VoC)
	}
	if project.ID != "p1" {
		t.Errorf("project.ID = %q, want p1", project.ID)
	}
	if charter == nil || charter.ProblemStatement != "widgets ship late" {
		t.Errorf("charter = %#v, want ProblemStatement %q", charter, "widgets ship late")
	}
	// SIPOC, Fishbone, and Control Plan are auto-provisioned with default
	// structure the first time a project is read (e.g. Fishbone seeds the
	// 6 M's), so they come back non-nil even though this test never saved
	// them explicitly — only Elements/Causes/rows stay empty.
	if sipoc == nil || len(sipoc.Elements) != 0 {
		t.Errorf("sipoc = %#v, want non-nil with no elements", sipoc)
	}
	if fishbone == nil || len(fishbone.Branches) == 0 {
		t.Errorf("fishbone = %#v, want non-nil with default branches", fishbone)
	}
	for _, b := range fishbone.Branches {
		if len(b.Causes) != 0 {
			t.Errorf("branch %q has causes %#v, want none (never saved)", b.Category, b.Causes)
		}
	}
	if len(solutions) != 1 || !solutions[0].Selected {
		t.Errorf("solutions = %#v, want one selected solution", solutions)
	}
	if len(controlPlan) != 0 {
		t.Errorf("controlPlan = %#v, want empty (never saved)", controlPlan)
	}
}

func TestGetProjectReportData_UnknownProject_ReturnsError(t *testing.T) {
	svc := newStatusTestSvc(t)
	if _, err := svc.GetProjectReportData("does-not-exist"); err == nil {
		t.Fatal("GetProjectReportData(unknown) returned nil error, want error")
	}
}
