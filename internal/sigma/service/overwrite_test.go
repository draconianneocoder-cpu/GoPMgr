// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package service

import "gopmgr/internal/sigma/domain"

// The overwrite helpers save a section from what is stored now, for tests
// that are not about two copies of the application.

func overwriteCharter(s *ProjectService, c domain.Charter) error {
	base, err := s.GetCharter(c.ProjectID)
	if err == nil {
		_, err = s.SaveCharter(c, *base)
	}
	return err
}

func overwriteFishbone(s *ProjectService, fb domain.FishboneData, projectID string) error {
	base, err := s.GetFishbone(projectID)
	if err == nil {
		_, err = s.SaveFishbone(projectID, fb, *base)
	}
	return err
}

func overwriteSolutions(s *ProjectService, projectID string, solutions []domain.Solution) error {
	base, err := s.GetSolutions(projectID)
	if err == nil {
		_, err = s.SaveSolutions(projectID, solutions, base)
	}
	return err
}

func overwriteControlPlan(s *ProjectService, projectID string, items []domain.ControlPlanItem) error {
	base, err := s.GetControlPlan(projectID)
	if err == nil {
		_, err = s.SaveControlPlan(projectID, items, base)
	}
	return err
}

func overwriteSIPOC(s *ProjectService, projectID string, data domain.SIPOCData) error {
	base, err := s.GetSIPOC(projectID)
	if err == nil {
		_, err = s.SaveSIPOC(projectID, data, *base)
	}
	return err
}

func overwriteVoC(s *ProjectService, projectID string, data domain.VoCData) error {
	base, err := s.GetVoC(projectID)
	if err == nil {
		_, err = s.SaveVoC(projectID, data, *base)
	}
	return err
}
