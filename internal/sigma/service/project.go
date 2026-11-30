// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import (
	"fmt"
	"time"

	"gopmgr/internal/db"
	"gopmgr/internal/sigma/domain"
)

// ProjectService wraps the DB methods for Sigma projects.
type ProjectService struct {
	DB *db.Database
}

func NewProjectService(d *db.Database) *ProjectService {
	return &ProjectService{DB: d}
}

func (s *ProjectService) CreateProject(input domain.Project) (*domain.Project, error) {
	if input.Title == "" {
		return nil, fmt.Errorf("sigma: title required")
	}
	if input.GopmgrProjectID == "" {
		return nil, fmt.Errorf("sigma: gopmgr project id required")
	}
	input.CreatedAt = time.Now().UTC()
	input.UpdatedAt = time.Now().UTC()
	input.Phase = domain.PhaseDefine
	input.Status = domain.StatusActive

	created, err := s.DB.SigmaCreateProject(input)
	if err != nil {
		return nil, err
	}
	return &created, nil
}

func (s *ProjectService) GetProject(id string) (*domain.Project, error) {
	return s.DB.SigmaGetProject(id)
}

func (s *ProjectService) ListProjects(gopmgrProjectID string) ([]domain.Project, error) {
	return s.DB.SigmaListProjects(gopmgrProjectID)
}

func (s *ProjectService) SaveCharter(c domain.Charter) error {
	if c.ProjectID == "" {
		return fmt.Errorf("sigma: project_id required")
	}
	if c.ID == "" {
		c.ID = fmt.Sprintf("charter-%s", c.ProjectID)
	}
	return s.DB.SigmaSaveCharter(c)
}

func (s *ProjectService) GetCharter(projectID string) (*domain.Charter, error) {
	return s.DB.SigmaGetCharter(projectID)
}

func (s *ProjectService) AdvancePhase(projectID string, phase domain.Phase) error {
	return s.DB.SigmaAdvancePhase(projectID, phase)
}

func (s *ProjectService) SaveFishbone(fb domain.FishboneData, projectID string) error {
	return s.DB.SigmaSaveFishbone(fb, projectID)
}

func (s *ProjectService) GetFishbone(projectID string) (*domain.FishboneData, error) {
	return s.DB.SigmaGetFishbone(projectID)
}

func (s *ProjectService) SaveSolutions(projectID string, solutions []domain.Solution) error {
	if projectID == "" {
		return fmt.Errorf("sigma: project_id required")
	}
	assignRowIDs("sol", projectID, len(solutions), func(i int) *string { return &solutions[i].ID })
	return s.DB.SigmaSaveSolutions(projectID, solutions)
}

func (s *ProjectService) GetSolutions(projectID string) ([]domain.Solution, error) {
	solutions, err := s.DB.SigmaGetSolutions(projectID)
	if err != nil {
		return nil, err
	}
	assignRowIDs("sol", projectID, len(solutions), func(i int) *string { return &solutions[i].ID })
	return solutions, nil
}

func (s *ProjectService) SaveControlPlan(projectID string, items []domain.ControlPlanItem) error {
	if projectID == "" {
		return fmt.Errorf("sigma: project_id required")
	}
	assignRowIDs("cp", projectID, len(items), func(i int) *string { return &items[i].ID })
	return s.DB.SigmaSaveControlPlan(projectID, items)
}

func (s *ProjectService) GetControlPlan(projectID string) ([]domain.ControlPlanItem, error) {
	items, err := s.DB.SigmaGetControlPlan(projectID)
	if err != nil {
		return nil, err
	}
	assignRowIDs("cp", projectID, len(items), func(i int) *string { return &items[i].ID })
	return items, nil
}

func (s *ProjectService) SaveSIPOC(projectID string, data domain.SIPOCData) error {
	if projectID == "" {
		return fmt.Errorf("sigma: project_id required")
	}
	assignRowIDs("sipoc", projectID, len(data.Elements), func(i int) *string { return &data.Elements[i].ID })
	return s.DB.SigmaSaveSIPOC(projectID, data)
}

func (s *ProjectService) GetSIPOC(projectID string) (*domain.SIPOCData, error) {
	data, err := s.DB.SigmaGetSIPOC(projectID)
	if err != nil || data == nil {
		return data, err
	}
	assignRowIDs("sipoc", projectID, len(data.Elements), func(i int) *string { return &data.Elements[i].ID })
	return data, nil
}

func (s *ProjectService) SaveVoC(projectID string, data domain.VoCData) error {
	if projectID == "" {
		return fmt.Errorf("sigma: project_id required")
	}
	assignRowIDs("voc", projectID, len(data.Entries), func(i int) *string { return &data.Entries[i].ID })
	return s.DB.SigmaSaveVoC(projectID, data)
}

func (s *ProjectService) GetVoC(projectID string) (*domain.VoCData, error) {
	data, err := s.DB.SigmaGetVoC(projectID)
	if err != nil || data == nil {
		return data, err
	}
	assignRowIDs("voc", projectID, len(data.Entries), func(i int) *string { return &data.Entries[i].ID })
	return data, nil
}

// assignRowIDs gives every row of a tool's list an ID no other row in the
// list has (SIG-01). A row keeps its ID unless an earlier row already has it;
// a row with no ID, or a repeated one, gets the smallest
// "<prefix>-<project>-<n>" not taken. Rows used to get their list index,
// which collided after a saved row above them was deleted, and the SIPOC and
// VoC lists are keyed by ID on screen. Get applies it too, so lists already
// stored with repeated IDs read back unique and are fixed on the next save.
// Nothing refers to these IDs, so renumbering a repeat changes no meaning.
func assignRowIDs(prefix, projectID string, n int, id func(int) *string) {
	taken := make(map[string]bool, n)
	for i := 0; i < n; i++ {
		if v := *id(i); v != "" {
			taken[v] = true
		}
	}
	kept := make(map[string]bool, n)
	next := 0
	for i := 0; i < n; i++ {
		v := id(i)
		if *v != "" && !kept[*v] {
			kept[*v] = true
			continue
		}
		for taken[fmt.Sprintf("%s-%s-%d", prefix, projectID, next)] {
			next++
		}
		*v = fmt.Sprintf("%s-%s-%d", prefix, projectID, next)
		taken[*v] = true
		kept[*v] = true
	}
}
