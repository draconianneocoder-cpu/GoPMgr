// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package budget

import (
	"errors"
	"math"
	"testing"

	"gopmgr/internal/agile"
	"gopmgr/internal/db"
	"gopmgr/internal/money"
)

func mustCompute(t *testing.T, project db.Project, stakeholders []db.Stakeholder, workItems []agile.WorkItem) Summary {
	t.Helper()
	got, err := Compute(project, stakeholders, workItems)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestComputeVendorAndLabourRollups(t *testing.T) {
	if empty := mustCompute(t, db.Project{Budget: 100_000}, nil, nil); empty.BudgetMinorUnits != 10_000_000 ||
		empty.CommittedMinorUnits != 0 || empty.RemainingMinorUnits != 10_000_000 || len(empty.ByCategoryMinorUnits) != 0 {
		t.Fatalf("empty project summary = %+v", empty)
	}

	vendors := []db.Stakeholder{
		{Name: "Acme Corp", Category: db.StakeholderVendor, ContractValue: 40_000},
		{Name: "Beta LLC", Category: db.StakeholderVendor, ContractValue: 25_000},
		{Name: "Sponsor", Category: db.StakeholderSponsor, ContractValue: 0},
	}
	if got := mustCompute(t, db.Project{Budget: 100_000}, vendors, nil); got.ContractValueMinorUnits != 6_500_000 ||
		got.CommittedMinorUnits != 6_500_000 || got.RemainingMinorUnits != 3_500_000 ||
		got.ByCategoryMinorUnits["vendor"] != 6_500_000 || len(got.ByCategoryMinorUnits) != 1 {
		t.Fatalf("vendor rollup = %+v", got)
	} else if got.Budget != 100_000 || got.ContractValue != 65_000 || got.Committed != 65_000 ||
		got.Remaining != 35_000 || got.ByCategory["vendor"] != 65_000 {
		t.Fatalf("vendor rollup in major units = %+v", got)
	}

	// Case-insensitive assignee match, unmatched assignee ignored, zero rate and zero points excluded.
	team := []db.Stakeholder{
		{Name: "Alice", Category: db.StakeholderTeam, HourlyRate: 120},
		{Name: "Bob", Category: db.StakeholderTeam, HourlyRate: 90},
		{Name: "Unpaid", Category: db.StakeholderTeam, HourlyRate: 0},
	}
	items := []agile.WorkItem{
		{Assignee: "alice", Points: 4},
		{Assignee: "Bob", Points: 3},
		{Assignee: "Bob", Points: 0},
		{Assignee: "Unpaid", Points: 8},
		{Assignee: "Carol", Points: 2},
		{Assignee: "", Points: 5},
	}
	// 4*120 + 3*90 = 750.00 -> 75,000 minor units
	if got := mustCompute(t, db.Project{Budget: 5000}, team, items); got.LabourEstimateMinorUnits != 75_000 ||
		got.LabourEstimate != 750 || got.CommittedMinorUnits != 75_000 || got.RemainingMinorUnits != 425_000 {
		t.Fatalf("labour rollup = %+v", got)
	}
}

func TestComputeExactMinorUnitsAndOverBudget(t *testing.T) {
	// 1.5h at $33.33/h = $49.995 -> rounds half away from zero to 5000 minor units ($50.00).
	got := mustCompute(t,
		db.Project{BudgetMinorUnits: 10_000},
		[]db.Stakeholder{{Name: "Alice", Category: db.StakeholderTeam, HourlyRateMinorUnits: 3333}},
		[]agile.WorkItem{{Assignee: "Alice", Points: 1.5}},
	)
	if got.LabourEstimateMinorUnits != 5000 || got.LabourEstimate != 50 ||
		got.RemainingMinorUnits != 5000 || got.ByCategoryMinorUnits["team"] != 5000 {
		t.Fatalf("fractional minor-unit rollup = %+v", got)
	}

	over := mustCompute(t,
		db.Project{Budget: 100},
		[]db.Stakeholder{{Category: db.StakeholderVendor, ContractValue: 200}},
		nil,
	)
	if over.RemainingMinorUnits != -10_000 || over.Remaining != -100 {
		t.Fatalf("over-budget remaining = %d (%v), want -10000 (-100)", over.RemainingMinorUnits, over.Remaining)
	}
}

func TestComputeReportsAggregateOverflow(t *testing.T) {
	for _, tt := range []struct {
		name         string
		project      db.Project
		stakeholders []db.Stakeholder
		workItems    []agile.WorkItem
	}{
		{
			name:    "contracts",
			project: db.Project{BudgetMinorUnits: math.MaxInt64},
			stakeholders: []db.Stakeholder{
				{Category: db.StakeholderVendor, ContractValueMinorUnits: math.MaxInt64},
				{Category: db.StakeholderVendor, ContractValueMinorUnits: 1},
			},
		},
		{
			name:    "labour",
			project: db.Project{BudgetMinorUnits: math.MaxInt64},
			stakeholders: []db.Stakeholder{
				{Name: "Alice", Category: db.StakeholderTeam, HourlyRateMinorUnits: math.MaxInt64},
			},
			workItems: []agile.WorkItem{{Assignee: "Alice", Points: 1}, {Assignee: "Alice", Points: 1}},
		},
		{
			name:    "committed subtotal",
			project: db.Project{BudgetMinorUnits: math.MaxInt64},
			stakeholders: []db.Stakeholder{
				{Category: db.StakeholderVendor, ContractValueMinorUnits: math.MaxInt64},
				{Name: "Alice", Category: db.StakeholderTeam, HourlyRateMinorUnits: 1},
			},
			workItems: []agile.WorkItem{{Assignee: "Alice", Points: 1}},
		},
		{
			name:    "remaining",
			project: db.Project{BudgetMinorUnits: math.MinInt64},
			stakeholders: []db.Stakeholder{
				{Category: db.StakeholderVendor, ContractValueMinorUnits: 1},
			},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := Compute(tt.project, tt.stakeholders, tt.workItems); !errors.Is(err, money.ErrOverflow) {
				t.Fatalf("error = %v, want ErrOverflow", err)
			}
		})
	}
}
