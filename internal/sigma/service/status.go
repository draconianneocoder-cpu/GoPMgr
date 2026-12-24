// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"gopmgr/internal/sigma/domain"
	"gopmgr/internal/sigma/tollgate"
)

// ToolStatus represents the completion state of a single tool.
type ToolStatus struct {
	Name   string `json:"name"`
	Icon   string `json:"icon"`
	Status string `json:"status"` // "completed", "active", "not_started"
}

// PhaseTools holds all tool statuses for a given phase.
type PhaseTools struct {
	Phase string       `json:"phase"`
	Tools []ToolStatus `json:"tools"`
}

// GetToolStatus returns the completion status of all tools for the current phase.
// A tool is completed once the phase's tollgate accepts it.
func (s *ProjectService) GetToolStatus(projectID string, phase string) (PhaseTools, error) {
	var tools []ToolStatus

	switch phase {
	case "define":
		charter, err := s.GetCharter(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		if charter == nil {
			charter = &domain.Charter{}
		}
		sipoc, err := s.GetSIPOC(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		voc, err := s.GetVoC(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		checks := tollgate.CheckDefineReadiness(*charter, sipoc, voc).Checks

		tools = []ToolStatus{
			{Name: "Project Charter", Icon: "📝", Status: toolState(charterStarted(*charter), checks,
				"Problem Statement", "Business Case", "Goal Statement", "Sponsor Assigned", "Scope Defined")},
			{Name: "SIPOC Diagram", Icon: "🔄", Status: toolState(sipoc != nil && len(sipoc.Elements) > 0, checks, "SIPOC Diagram")},
			{Name: "Voice of Customer", Icon: "🗣️", Status: toolState(voc != nil && len(voc.Entries) > 0, checks, "CTQs Defined")},
		}

	case "measure":
		tools = []ToolStatus{
			{Name: "Data Collection Plan", Icon: "📊", Status: "not_started"},
			{Name: "Descriptive Statistics", Icon: "📈", Status: "not_started"},
			{Name: "Process Capability", Icon: "📏", Status: "not_started"},
		}

	case "analyze":
		fishbone, err := s.GetFishbone(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		hasCause, hasWhy := false, false
		if fishbone != nil {
			for _, branch := range fishbone.Branches {
				for _, cause := range branch.Causes {
					hasCause = true
					hasWhy = hasWhy || len(cause.FiveWhys) > 0
				}
			}
		}
		checks := tollgate.CheckAnalyzeReadiness(fishbone).Checks

		tools = []ToolStatus{
			{Name: "Pareto Chart", Icon: "📉", Status: "not_started"},
			{Name: "Fishbone Diagram", Icon: "🐟", Status: toolState(hasCause, checks, "Fishbone Diagram")},
			{Name: "5 Whys", Icon: "❓", Status: toolState(hasWhy, checks, "5 Whys Drill-Down")},
		}

	case "improve":
		solutions, err := s.GetSolutions(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		checks := tollgate.CheckImproveReadiness(solutions).Checks

		tools = []ToolStatus{
			{Name: "Solution Matrix", Icon: "✅", Status: toolState(len(solutions) > 0, checks,
				"Solutions Added", "Impact/Effort Scored", "Solution Selected")},
			{Name: "Pilot Plan", Icon: "🧪", Status: "not_started"},
		}

	case "control":
		controlPlan, err := s.GetControlPlan(projectID)
		if err != nil {
			return PhaseTools{}, err
		}
		checks := tollgate.CheckControlReadiness(controlPlan).Checks

		tools = []ToolStatus{
			{Name: "Control Plan", Icon: "🛡️", Status: toolState(len(controlPlan) > 0, checks,
				"Control Items Added", "Owners Assigned", "Response Plans Defined")},
			{Name: "SOP Builder", Icon: "📖", Status: "not_started"},
		}

	default:
		tools = []ToolStatus{}
	}

	return PhaseTools{Phase: phase, Tools: tools}, nil
}

// toolState is "completed" when every named tollgate check passed. A name the
// tollgate did not report counts as not passed.
func toolState(started bool, checks []tollgate.Check, names ...string) string {
	if !started {
		return "not_started"
	}
	passed := map[string]bool{}
	for _, check := range checks {
		passed[check.Name] = check.Passed
	}
	for _, name := range names {
		if !passed[name] {
			return "active"
		}
	}
	return "completed"
}

func charterStarted(c domain.Charter) bool {
	return c.ProblemStatement != "" || c.BusinessCase != "" || c.GoalStatement != "" || c.Sponsor != "" ||
		len(c.ScopeIn) > 0 || len(c.ScopeOut) > 0
}

// GetProjectReportData assembles all phase data for export.
func (s *ProjectService) GetProjectReportData(projectID string) (domain.Project, *domain.Charter, *domain.SIPOCData, *domain.FishboneData, []domain.Solution, []domain.ControlPlanItem, error) {
	project, err := s.GetProject(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}

	charter, err := s.GetCharter(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}
	sipoc, err := s.GetSIPOC(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}
	fishbone, err := s.GetFishbone(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}
	solutions, err := s.GetSolutions(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}
	controlPlan, err := s.GetControlPlan(projectID)
	if err != nil {
		return domain.Project{}, nil, nil, nil, nil, nil, err
	}

	return *project, charter, sipoc, fishbone, solutions, controlPlan, nil
}
