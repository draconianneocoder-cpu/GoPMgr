// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package domain

// ReportData is everything the Six Sigma report prints about one project.
type ReportData struct {
	Project     Project
	Charter     *Charter
	SIPOC       *SIPOCData
	VoC         *VoCData
	Fishbone    *FishboneData
	Solutions   []Solution
	ControlPlan []ControlPlanItem
}
