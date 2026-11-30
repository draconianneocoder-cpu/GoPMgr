// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"math"
	"path/filepath"
	"testing"
	"time"

	"gopmgr/internal/analytics"
	"gopmgr/internal/db"
	"gopmgr/internal/money"
)

func newPortfolioEVMTestProject(t *testing.T, startDate string) (*db.Database, db.Project) {
	t.Helper()
	d, err := db.InitDB(filepath.Join(t.TempDir(), "portfolio.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() { _ = d.Close() })

	project, err := d.UpsertProject(db.Project{
		ID:               "project-1",
		Name:             "Delivery",
		StartDate:        startDate,
		BudgetMinorUnits: 100_000,
		CountryCode:      "US",
		TimeZone:         "America/Chicago",
	})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	if _, err := d.SaveStakeholder(db.Stakeholder{
		ProjectID:               project.ID,
		Name:                    "Supplier",
		Category:                db.StakeholderVendor,
		ContractValueMinorUnits: 20_000,
	}); err != nil {
		t.Fatalf("SaveStakeholder: %v", err)
	}
	return d, project
}

func savePortfolioEVMChart(t *testing.T, d *db.Database, projectID, data string) {
	t.Helper()
	if _, err := d.SaveChart(db.Chart{
		ProjectID: projectID,
		Kind:      "cpm",
		Title:     "Current schedule",
		Data:      data,
	}); err != nil {
		t.Fatalf("SaveChart: %v", err)
	}
}

func mustPortfolioProjectMetrics(
	t *testing.T,
	d *db.Database,
	project db.Project,
	asOf time.Time,
) analytics.ProjectMetrics {
	t.Helper()
	got, err := portfolioProjectMetrics(d, project, "", asOf)
	if err != nil {
		t.Fatalf("portfolioProjectMetrics: %v", err)
	}
	return got
}

func TestPortfolioProjectMetricsPreservesCostsWithoutAddingAMissingStakeholderColumn(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	omitAppSQLiteColumn(t, d, "stakeholders", "hourly_rate_minor_units")
	got, err := portfolioProjectMetrics(d, project, "", time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if got.CommittedCostMinorUnits != 20_000 {
		t.Fatalf("CommittedCostMinorUnits = %d, want the existing 20000-unit contract", got.CommittedCostMinorUnits)
	}
	var n int
	if err := d.Conn.QueryRow(`SELECT COUNT(*) FROM pragma_table_info('stakeholders') WHERE name = 'hourly_rate_minor_units'`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatal("hourly_rate_minor_units was added")
	}
}

func TestPortfolioProjectMetricsKeepsCommittedAndEVMActualCostSeparate(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	savePortfolioEVMChart(t, d, project.ID, `{
		"nodes":[{
			"id":"task-1",
			"label":"Build",
			"duration":10,
			"percent_complete":50,
			"budgeted_cost_minor_units":10000,
			"actual_cost_minor_units":4000
		}],
		"edges":[]
	}`)

	got := mustPortfolioProjectMetrics(
		t,
		d,
		project,
		time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC),
	)

	if got.CommittedCostMinorUnits != 20_000 {
		t.Fatalf("CommittedCostMinorUnits = %d, want 20000", got.CommittedCostMinorUnits)
	}
	if got.ActualCostMinorUnits != 4_000 {
		t.Fatalf("ActualCostMinorUnits = %d, want task AC 4000", got.ActualCostMinorUnits)
	}
	if got.EarnedValueMinorUnits != 5_000 || got.PlannedValueMinorUnits != 5_000 {
		t.Fatalf(
			"EV/PV minor units = %d/%d, want 5000/5000",
			got.EarnedValueMinorUnits,
			got.PlannedValueMinorUnits,
		)
	}
	if !got.EVMAvailable {
		t.Fatal("EVMAvailable = false, want true for an anchored costed schedule")
	}
}

func TestPortfolioProjectMetricsMarksUnanchoredScheduleUnavailable(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "")
	savePortfolioEVMChart(t, d, project.ID, `{
		"nodes":[{
			"id":"task-1",
			"label":"Build",
			"duration":10,
			"percent_complete":50,
			"budgeted_cost_minor_units":10000,
			"actual_cost_minor_units":4000
		}],
		"edges":[]
	}`)

	got := mustPortfolioProjectMetrics(
		t,
		d,
		project,
		time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC),
	)

	if got.EVMAvailable {
		t.Fatal("EVMAvailable = true, want false without a project start date")
	}
	if got.ActualCostMinorUnits != 0 || got.EarnedValueMinorUnits != 0 || got.PlannedValueMinorUnits != 0 {
		t.Fatalf(
			"unavailable EVM values = AC:%d EV:%d PV:%d, want all zero",
			got.ActualCostMinorUnits,
			got.EarnedValueMinorUnits,
			got.PlannedValueMinorUnits,
		)
	}
	if got.CommittedCostMinorUnits != 20_000 {
		t.Fatalf("CommittedCostMinorUnits = %d, want committed estimate preserved", got.CommittedCostMinorUnits)
	}
}

func TestPortfolioProjectMetricsRejectsCyclicSchedule(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	savePortfolioEVMChart(t, d, project.ID, `{
		"nodes":[
			{"id":"a","label":"A","duration":1,"budgeted_cost_minor_units":1000},
			{"id":"b","label":"B","duration":1,"budgeted_cost_minor_units":1000}
		],
		"edges":[
			{"from":"a","to":"b"},
			{"from":"b","to":"a"}
		]
	}`)

	got := mustPortfolioProjectMetrics(
		t,
		d,
		project,
		time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC),
	)

	if got.EVMAvailable {
		t.Fatal("EVMAvailable = true, want false for a cyclic schedule")
	}
}

func TestPortfolioProjectMetricsReportsEVMOverflow(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	savePortfolioEVMChart(t, d, project.ID, `{
		"nodes":[
			{"id":"a","label":"A","duration":1,"budgeted_cost_minor_units":9223372036854775807},
			{"id":"b","label":"B","duration":1,"budgeted_cost_minor_units":1}
		],
		"edges":[]
	}`)

	_, err := portfolioProjectMetrics(d, project, "", time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC))
	if !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("portfolioProjectMetrics error = %v, want ErrOverflow", err)
	}
}

// TestPortfolioProjectMetricsReportsCommittedCostOverflow proves
// portfolioProjectMetrics checks and propagates budget.Compute's overflow
// error (the "compute committed cost" wrap) rather than silently
// continuing with wrong committed-cost figures. This is a separate check
// from the EVM overflow cases above: it fires before portfolioScheduleEVM
// is ever called, so no schedule chart is needed here.
func TestPortfolioProjectMetricsReportsCommittedCostOverflow(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	// newPortfolioEVMTestProject already saves one vendor stakeholder with
	// ContractValueMinorUnits=20_000; add a second whose contract value
	// alone pushes the aggregate contract-value sum past int64 range.
	if _, err := d.SaveStakeholder(db.Stakeholder{
		ProjectID:               project.ID,
		Name:                    "Overflowing Supplier",
		Category:                db.StakeholderVendor,
		ContractValueMinorUnits: math.MaxInt64,
	}); err != nil {
		t.Fatalf("SaveStakeholder: %v", err)
	}

	_, err := portfolioProjectMetrics(d, project, "", time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC))
	if !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("portfolioProjectMetrics error = %v, want ErrOverflow", err)
	}
}

func TestPortfolioProjectMetricsReportsEVMEstimateOverflow(t *testing.T) {
	t.Parallel()
	d, project := newPortfolioEVMTestProject(t, "2026-01-05")
	savePortfolioEVMChart(t, d, project.ID, `{
		"nodes":[{
			"id":"a","label":"A","duration":1,"percent_complete":50,
			"budgeted_cost_minor_units":2,"actual_cost_minor_units":9223372036854775807
		}],
		"edges":[]
	}`)

	_, err := portfolioProjectMetrics(d, project, "", time.Date(2026, 1, 12, 12, 0, 0, 0, time.UTC))
	if !errors.Is(err, money.ErrOverflow) {
		t.Fatalf("portfolioProjectMetrics error = %v, want ErrOverflow", err)
	}
}
