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

// SaveCharter and the other section saves take the section as it was opened
// (base) and return it as stored; db.ErrRecordChanged means that another save
// came first.
func (s *ProjectService) SaveCharter(c, base domain.Charter) (domain.Charter, error) {
	if c.ProjectID == "" {
		return domain.Charter{}, fmt.Errorf("sigma: project_id required")
	}
	if c.ID == "" {
		c.ID = fmt.Sprintf("charter-%s", c.ProjectID)
	}
	return s.DB.SigmaSaveCharter(c, base)
}

func (s *ProjectService) GetCharter(projectID string) (*domain.Charter, error) {
	return s.DB.SigmaGetCharter(projectID)
}

func (s *ProjectService) AdvancePhase(projectID string, from, to domain.Phase) error {
	return s.DB.SigmaAdvancePhase(projectID, from, to)
}

func (s *ProjectService) SaveFishbone(projectID string, fb, base domain.FishboneData) (domain.FishboneData, error) {
	return s.DB.SigmaSaveFishbone(projectID, fb, base)
}

func (s *ProjectService) GetFishbone(projectID string) (*domain.FishboneData, error) {
	return s.DB.SigmaGetFishbone(projectID)
}

func (s *ProjectService) SaveSolutions(projectID string, solutions, base []domain.Solution) ([]domain.Solution, error) {
	if projectID == "" {
		return nil, fmt.Errorf("sigma: project_id required")
	}
	return s.DB.SigmaSaveSolutions(projectID, solutions, base)
}

func (s *ProjectService) GetSolutions(projectID string) ([]domain.Solution, error) {
	return s.DB.SigmaGetSolutions(projectID)
}

func (s *ProjectService) SaveControlPlan(projectID string, items, base []domain.ControlPlanItem) ([]domain.ControlPlanItem, error) {
	if projectID == "" {
		return nil, fmt.Errorf("sigma: project_id required")
	}
	return s.DB.SigmaSaveControlPlan(projectID, items, base)
}

func (s *ProjectService) GetControlPlan(projectID string) ([]domain.ControlPlanItem, error) {
	return s.DB.SigmaGetControlPlan(projectID)
}

func (s *ProjectService) SaveSIPOC(projectID string, data, base domain.SIPOCData) (domain.SIPOCData, error) {
	if projectID == "" {
		return domain.SIPOCData{}, fmt.Errorf("sigma: project_id required")
	}
	return s.DB.SigmaSaveSIPOC(projectID, data, base)
}

func (s *ProjectService) GetSIPOC(projectID string) (*domain.SIPOCData, error) {
	return s.DB.SigmaGetSIPOC(projectID)
}

func (s *ProjectService) SaveVoC(projectID string, data, base domain.VoCData) (domain.VoCData, error) {
	if projectID == "" {
		return domain.VoCData{}, fmt.Errorf("sigma: project_id required")
	}
	return s.DB.SigmaSaveVoC(projectID, data, base)
}

func (s *ProjectService) GetVoC(projectID string) (*domain.VoCData, error) {
	return s.DB.SigmaGetVoC(projectID)
}
