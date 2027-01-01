// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"time"
	"unicode/utf8"

	"gopmgr/internal/calendar"
	"gopmgr/internal/charts"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/export"
	"gopmgr/internal/kernel"
	sigmacharts "gopmgr/internal/sigma/charts"
	"gopmgr/internal/sigma/domain"
	"gopmgr/internal/sigma/service"
	"gopmgr/internal/sigma/stats"
	"gopmgr/internal/sigma/tollgate"
)

// =========================================================
// Process Excellence Suite (Six Sigma) — MVP 1
// =========================================================

func (a *App) SigmaCreateProject(title, description string, beltLevel string) (domain.Project, error) {
	svc := a.requireSigmaSvc()
	if svc == nil {
		return domain.Project{}, fmt.Errorf("sigma: no project open")
	}
	d := a.requireDB()
	if d == nil {
		return domain.Project{}, fmt.Errorf("sigma: no project open")
	}
	openProject, err := d.GetProject()
	if err != nil {
		return domain.Project{}, fmt.Errorf("sigma: resolve open project: %w", err)
	}
	input := domain.Project{
		GopmgrProjectID: openProject.ID,
		Title:           title,
		Description:     description,
		BeltLevel:       domain.BeltLevel(beltLevel),
	}
	p, err := svc.CreateProject(input)
	if err != nil {
		return domain.Project{}, err
	}
	return *p, nil
}

func (a *App) SigmaListProjects() ([]domain.Project, error) {
	svc := a.requireSigmaSvc()
	if svc == nil {
		return nil, fmt.Errorf("sigma: no project open")
	}
	d := a.requireDB()
	if d == nil {
		return nil, fmt.Errorf("sigma: no project open")
	}
	openProject, err := d.GetProject()
	if err != nil {
		return nil, fmt.Errorf("sigma: resolve open project: %w", err)
	}
	return svc.ListProjects(openProject.ID)
}

// requireSigmaProjectInOpenFile verifies that the Sigma project identified
// by sigmaProjectID belongs to the currently open GoPMgr project, and
// returns it if so. Every Sigma App method keyed by a bare Sigma project id
// must call this before touching that project's data: sigma_charters/
// sigma_fishbones/etc.'s own FOREIGN KEY constraints only prove the Sigma
// project row exists (they reference sigma_projects(id), not project(id)),
// not that it belongs to the file that's currently open -- an id from
// another GoPMgr file's Sigma project would otherwise resolve, and for the
// Save methods write, against the wrong tenant's data. A Sigma project id
// from a stale session.editingId (left over from a previously open file)
// hitting this returns the same not-found error a genuinely bad id would.
func (a *App) requireSigmaProjectInOpenFile(sigmaProjectID string) (*domain.Project, error) {
	svc := a.requireSigmaSvc()
	if svc == nil {
		return nil, fmt.Errorf("sigma: no project open")
	}
	d := a.requireDB()
	if d == nil {
		return nil, fmt.Errorf("sigma: no project open")
	}
	openProject, err := d.GetProject()
	if err != nil {
		return nil, fmt.Errorf("sigma: resolve open project: %w", err)
	}
	p, err := svc.GetProject(sigmaProjectID)
	if err != nil {
		return nil, err
	}
	if p.GopmgrProjectID != openProject.ID {
		return nil, fmt.Errorf("sigma: project %q not found", sigmaProjectID)
	}
	return p, nil
}

func (a *App) SigmaGetProject(id string) (domain.Project, error) {
	p, err := a.requireSigmaProjectInOpenFile(id)
	if err != nil {
		return domain.Project{}, err
	}
	return *p, nil
}

// SigmaSaveCharter stores the charter that was opened as base and returns it
// as stored. This and the other section saves are refused with
// db.ErrRecordChanged when another save came first.
func (a *App) SigmaSaveCharter(c, base domain.Charter) (domain.Charter, error) {
	if _, err := a.requireSigmaProjectInOpenFile(c.ProjectID); err != nil {
		return domain.Charter{}, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveCharter(c, base)
}

func (a *App) SigmaGetCharter(projectID string) (domain.Charter, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.Charter{}, err
	}
	svc := a.requireSigmaSvc()
	c, err := svc.GetCharter(projectID)
	if err != nil {
		return domain.Charter{}, err
	}
	return *c, nil
}

// SigmaAdvancePhase moves a project on from the phase its screen shows. It is
// refused when the project has meanwhile left that phase.
func (a *App) SigmaAdvancePhase(projectID, from, phase string) error {
	svc := a.requireSigmaSvc()
	if svc == nil {
		return fmt.Errorf("sigma: no project open")
	}
	// Check readiness of the CURRENT phase before allowing advance.
	// For MVP, we check Define readiness if moving FROM Define. The
	// ownership guard already fetches the project, so its returned phase
	// is reused here instead of a second, now-redundant svc.GetProject
	// call.
	p, err := a.requireSigmaProjectInOpenFile(projectID)
	if err != nil {
		return err
	}

	// Only gate the Define phase for MVP 1
	if p.Phase == domain.PhaseDefine && phase != string(domain.PhaseDefine) {
		charter, err := svc.GetCharter(projectID)
		if err != nil {
			return err
		}
		sipoc, err := svc.GetSIPOC(projectID)
		if err != nil {
			return err
		}
		voc, err := svc.GetVoC(projectID)
		if err != nil {
			return err
		}
		res := tollgate.CheckDefineReadiness(*charter, sipoc, voc)
		if !res.CanAdvance {
			return fmt.Errorf("sigma: Define phase readiness is %.0f%% (need 80%%). Missing: %s", res.Score, res.MissingList)
		}
	}

	return svc.AdvancePhase(projectID, domain.Phase(from), domain.Phase(phase))
}

// SigmaCalculateDescriptive returns mean, median, std dev, min, max for a dataset.
func (a *App) SigmaCalculateDescriptive(values []float64) (stats.DescriptiveResult, error) {
	return stats.CalculateDescriptive(values)
}

// SigmaCalculateCapability returns Cp, Cpk, Pp, Ppk, Sigma Level, DPMO.
func (a *App) SigmaCalculateCapability(values []float64, usl, lsl float64) (stats.CapabilityResult, error) {
	return stats.CalculateCapability(values, usl, lsl)
}

// SigmaCalculatePareto returns sorted categories with cumulative percentages.
func (a *App) SigmaCalculatePareto(categories []string, counts []int) ([]sigmacharts.ParetoItem, error) {
	return sigmacharts.CalculatePareto(categories, counts)
}

// SigmaCheckReadiness evaluates the current phase tollgate requirements.
func (a *App) SigmaCheckReadiness(projectID, phase string) (tollgate.Result, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return tollgate.Result{}, err
	}
	svc := a.requireSigmaSvc()
	charter, err := svc.GetCharter(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	sipoc, err := svc.GetSIPOC(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	voc, err := svc.GetVoC(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	fb, err := svc.GetFishbone(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	solutions, err := svc.GetSolutions(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	controlPlan, err := svc.GetControlPlan(projectID)
	if err != nil {
		return tollgate.Result{}, err
	}
	return tollgate.CheckPhase(domain.Phase(phase), *charter, sipoc, voc, fb, solutions, controlPlan), nil
}

// SigmaSaveFishbone persists the Fishbone diagram data.
func (a *App) SigmaSaveFishbone(projectID string, fb, base domain.FishboneData) (domain.FishboneData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.FishboneData{}, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveFishbone(projectID, fb, base)
}

// SigmaGetFishbone retrieves the Fishbone diagram data.
func (a *App) SigmaGetFishbone(projectID string) (domain.FishboneData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.FishboneData{}, err
	}
	svc := a.requireSigmaSvc()
	fb, err := svc.GetFishbone(projectID)
	if err != nil {
		return domain.FishboneData{}, err
	}
	return *fb, nil
}

// SigmaSaveSolutions persists the Solution Selection Matrix data.
func (a *App) SigmaSaveSolutions(projectID string, solutions, base []domain.Solution) ([]domain.Solution, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return nil, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveSolutions(projectID, solutions, base)
}

// SigmaGetSolutions retrieves the Solution Selection Matrix data.
func (a *App) SigmaGetSolutions(projectID string) ([]domain.Solution, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return nil, err
	}
	svc := a.requireSigmaSvc()
	return svc.GetSolutions(projectID)
}

// SigmaSaveControlPlan persists the Control Plan data.
func (a *App) SigmaSaveControlPlan(projectID string, items, base []domain.ControlPlanItem) ([]domain.ControlPlanItem, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return nil, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveControlPlan(projectID, items, base)
}

// SigmaGetControlPlan retrieves the Control Plan data.
func (a *App) SigmaGetControlPlan(projectID string) ([]domain.ControlPlanItem, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return nil, err
	}
	svc := a.requireSigmaSvc()
	return svc.GetControlPlan(projectID)
}

// SigmaSaveSIPOC persists the SIPOC diagram data.
func (a *App) SigmaSaveSIPOC(projectID string, data, base domain.SIPOCData) (domain.SIPOCData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.SIPOCData{}, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveSIPOC(projectID, data, base)
}

// SigmaGetSIPOC retrieves the SIPOC diagram data.
func (a *App) SigmaGetSIPOC(projectID string) (domain.SIPOCData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.SIPOCData{}, err
	}
	svc := a.requireSigmaSvc()
	sipoc, err := svc.GetSIPOC(projectID)
	if err != nil {
		return domain.SIPOCData{}, err
	}
	return *sipoc, nil
}

// SigmaSaveVoC persists the Voice of Customer data.
func (a *App) SigmaSaveVoC(projectID string, data, base domain.VoCData) (domain.VoCData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.VoCData{}, err
	}
	svc := a.requireSigmaSvc()
	return svc.SaveVoC(projectID, data, base)
}

// SigmaGetVoC retrieves the Voice of Customer data.
func (a *App) SigmaGetVoC(projectID string) (domain.VoCData, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return domain.VoCData{}, err
	}
	svc := a.requireSigmaSvc()
	voc, err := svc.GetVoC(projectID)
	if err != nil {
		return domain.VoCData{}, err
	}
	return *voc, nil
}

// SigmaGetToolStatus returns the completion status of tools for the given phase.
func (a *App) SigmaGetToolStatus(projectID, phase string) (service.PhaseTools, error) {
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return service.PhaseTools{}, err
	}
	svc := a.requireSigmaSvc()
	return svc.GetToolStatus(projectID, phase)
}

// SigmaExportProjectReport generates a PDF report of all phase deliverables.
// The report is written under the signed-in user's own exports/ folder, the
// same location every other export in the app uses.
func (a *App) SigmaExportProjectReport(projectID string) (string, error) {
	u := a.requireUser()
	if u == nil {
		return "", fmt.Errorf("sigma: not signed in or no project open")
	}
	if _, err := a.requireSigmaProjectInOpenFile(projectID); err != nil {
		return "", err
	}
	svc := a.requireSigmaSvc()

	data, err := svc.GetProjectReportData(projectID)
	if err != nil {
		return "", err
	}
	d := a.requireDB()
	if d == nil {
		return "", fmt.Errorf("sigma: no project open")
	}
	// Solution costs are in the open project's reporting currency.
	owner, err := d.GetProject()
	if err != nil {
		return "", fmt.Errorf("sigma: read the project's reporting currency: %w", err)
	}

	pdfBytes, err := export.GenerateSigmaReportPDF(data, owner.CurrencyCode)
	if err != nil {
		return "", err
	}
	filename := fmt.Sprintf("sigma_report_%s_%s.pdf", sanitizeFilename(data.Project.Title), time.Now().UTC().Format("20060102_150405"))
	path, err := a.selectExportDestination(filepath.Join(u.DataDir, "exports"), filename, ".pdf", "Export Six Sigma project report")
	if err != nil {
		return "", err
	}
	if err := writeNewPrivateExport(path, pdfBytes); err != nil {
		return "", err
	}
	return path, nil
}

func trimExt(name string) string {
	ext := filepath.Ext(name)
	return name[:len(name)-len(ext)]
}

func combinedReportCheckpointID(projectID, reportTitle, subtitle string, sections []documents.ReportSection) string {
	payload := struct {
		ProjectID   string                    `json:"project_id"`
		ReportTitle string                    `json:"report_title"`
		Subtitle    string                    `json:"subtitle"`
		Sections    []documents.ReportSection `json:"sections"`
	}{
		ProjectID:   projectID,
		ReportTitle: reportTitle,
		Subtitle:    subtitle,
		Sections:    append([]documents.ReportSection(nil), sections...),
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return "report_invalid"
	}
	sum := sha256.Sum256(data)
	return "report_" + hex.EncodeToString(sum[:])
}

// logCombinedReportSignatureFailure records that a report was not signed or
// not completely written. outputPath names the signed file, if one remains.
// There is nothing to hold back here, so a refused entry is only logged.
func logCombinedReportSignatureFailure(d *db.Database, projectID, reportID, reportTitle, subtitle string, sections []documents.ReportSection, details, outputPath string) {
	if err := recordCombinedReportSignature(d, projectID, reportID, reportTitle, subtitle, sections, "failed", details, outputPath); err != nil {
		log.Printf("combined report signature audit event failed: %v", err)
	}
}

// recordCombinedReportSignature appends one signature outcome to the audit
// trail. A signed report may be released only after it succeeds.
func recordCombinedReportSignature(d *db.Database, projectID, reportID, reportTitle, subtitle string, sections []documents.ReportSection, signatureStatus, details, outputPath string) error {
	payload, err := json.Marshal(struct {
		ReportID     string                    `json:"report_id"`
		ReportTitle  string                    `json:"report_title"`
		Subtitle     string                    `json:"subtitle"`
		SectionCount int                       `json:"section_count"`
		Sections     []documents.ReportSection `json:"sections"`
		Status       string                    `json:"status"`
		Details      string                    `json:"details,omitempty"`
		OutputPath   string                    `json:"output_path,omitempty"`
	}{
		ReportID:     reportID,
		ReportTitle:  reportTitle,
		Subtitle:     subtitle,
		SectionCount: len(sections),
		Sections:     append([]documents.ReportSection(nil), sections...),
		Status:       signatureStatus,
		Details:      details,
		OutputPath:   outputPath,
	})
	if err != nil {
		return err
	}
	_, err = d.AppendAuditEvent(db.AuditEventInput{
		ProjectID:       projectID,
		EventType:       "combined_report.signature",
		EntityType:      "combined_report",
		EntityID:        reportID,
		AfterJSON:       string(payload),
		SignatureStatus: signatureStatus,
	})
	return err
}

func resolvedEVMForCharts(proj db.Project, resolvedCharts map[string]documents.ResolvedChart, now time.Time) (map[string]*kernel.EVMetrics, error) {
	if len(resolvedCharts) == 0 {
		return nil, nil
	}
	start, ok := parseProjectDate(proj.StartDate)
	if !ok {
		return nil, nil
	}
	day, date, err := evmStatus(start, "", now, calendar.For(proj.CountryCode).IsWorkday)
	if err != nil {
		return nil, nil
	}

	chartIDs := make([]string, 0, len(resolvedCharts))
	for id := range resolvedCharts {
		chartIDs = append(chartIDs, id)
	}
	sort.Strings(chartIDs)

	out := make(map[string]*kernel.EVMetrics)
	for _, id := range chartIDs {
		c := resolvedCharts[id]
		kind := charts.Kind(c.Kind)
		if kind != charts.KindCPM && kind != charts.KindGantt {
			continue
		}
		tasks, err := cpmChartDataToKernelTasks(c.Data)
		if err != nil || len(tasks) == 0 {
			continue
		}
		if scheduleProjectTasks(proj, tasks) != nil {
			continue // no dates to measure against; the chart's editor reports why
		}
		metrics, err := kernel.ComputeEVM(tasks, day)
		if err != nil {
			return nil, fmt.Errorf("compute EVM for chart %q: %w", id, err)
		}
		if metrics.BAC <= 0 {
			continue
		}
		m := metrics
		m.StatusDate = date
		out[id] = &m
	}
	if len(out) == 0 {
		return nil, nil
	}
	return out, nil
}

// sanitizeFilename strips path separators and disallowed characters
// from a user-supplied project name so it is safe to use as a file
// name on every platform.
func sanitizeFilename(s string) string {
	var b []rune
	for _, r := range s {
		switch r {
		case '/', '\\', ':', '*', '?', '"', '<', '>', '|':
			b = append(b, '_')
		default:
			if r >= 32 {
				b = append(b, r)
			}
		}
	}
	out := string(b)
	if out == "" {
		return ""
	}
	// Bound by bytes but cut on a rune boundary: slicing inside a multibyte
	// rune leaves invalid UTF-8, which APFS rejects as a file name.
	if len(out) > 80 {
		end := 80
		for end > 0 && !utf8.RuneStart(out[end]) {
			end--
		}
		out = out[:end]
	}
	return out
}
