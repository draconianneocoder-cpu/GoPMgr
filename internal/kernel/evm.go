// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"fmt"
	"math"
	"sort"

	"gopmgr/internal/money"
)

// TaskEV is one task's earned-value breakdown at the status date.
type TaskEV struct {
	TaskID        string  `json:"task_id"`
	Title         string  `json:"title"`
	BAC           float64 `json:"bac"`
	PV            float64 `json:"pv"`
	EV            float64 `json:"ev"`
	AC            float64 `json:"ac"`
	BACMinorUnits int64   `json:"bac_minor_units"`
	PVMinorUnits  int64   `json:"pv_minor_units"`
	EVMinorUnits  int64   `json:"ev_minor_units"`
	ACMinorUnits  int64   `json:"ac_minor_units"`
}

// EVMetrics is the project-level earned-value picture at a status
// date, with the standard derived indicators.
//
// Conventions: SV/CV positive is good (ahead of plan / under cost).
// SPI is EV/PV when SPIDefined is true, and 0 when planned value is zero.
// CPI is EV/AC when CPIDefined is true, and 0 when actual cost is zero.
// A defined index of zero is a real result. EAC uses BAC/CPI when both
// earned value and actual cost are positive, and BAC otherwise.
type EVMetrics struct {
	// AsOfDay is the status day: working days completed through the end of
	// StatusDate.
	AsOfDay float64 `json:"as_of_day"`
	// StatusDate is the status date the figures run through (YYYY-MM-DD),
	// set by the caller.
	StatusDate string `json:"status_date,omitempty"`

	BAC           float64 `json:"bac"` // budget at completion (Σ task budgets)
	PV            float64 `json:"pv"`  // planned value (BCWS)
	EV            float64 `json:"ev"`  // earned value (BCWP)
	AC            float64 `json:"ac"`  // actual cost (ACWP)
	BACMinorUnits int64   `json:"bac_minor_units"`
	PVMinorUnits  int64   `json:"pv_minor_units"`
	EVMinorUnits  int64   `json:"ev_minor_units"`
	ACMinorUnits  int64   `json:"ac_minor_units"`

	SV         float64 `json:"sv"`  // schedule variance: EV − PV
	CV         float64 `json:"cv"`  // cost variance:     EV − AC
	SPI        float64 `json:"spi"` // schedule performance index: EV / PV when SPIDefined
	SPIDefined bool    `json:"spi_defined"`
	CPI        float64 `json:"cpi"` // cost performance index: EV / AC when CPIDefined
	CPIDefined bool    `json:"cpi_defined"`

	EAC           float64 `json:"eac"` // estimate at completion: BAC / CPI
	ETC           float64 `json:"etc"` // estimate to complete:   EAC − AC
	VAC           float64 `json:"vac"` // variance at completion: BAC − EAC
	SVMinorUnits  int64   `json:"sv_minor_units"`
	CVMinorUnits  int64   `json:"cv_minor_units"`
	EACMinorUnits int64   `json:"eac_minor_units"`
	ETCMinorUnits int64   `json:"etc_minor_units"`
	VACMinorUnits int64   `json:"vac_minor_units"`

	Tasks []TaskEV `json:"tasks"`
}

// ComputeEVM derives earned-value metrics from a scheduled task map at
// status day asOfDay: the number of working days completed, in the same
// indexing as ES/EF. Convert a status date with StatusDay, which counts it
// through the end of the day; planned value covers the days before
// asOfDay. The caller sets StatusDate on the result.
//
// Per task: PV = BudgetedCost × planned-fraction-complete at asOfDay.
// Ordinary tasks accrue linearly across ES..EF; split tasks accrue only
// inside their persisted PlannedWorkSegments, so planned value pauses
// during idle gaps. A zero-duration milestone is fully planned once
// its own day ES is complete (asOfDay > ES). EV = BudgetedCost × PercentComplete/100.
// AC = ActualCost. CalculateCPM must have run first so ES/EF are
// populated; PercentComplete is assumed clamped. An unrepresentable aggregate,
// derived difference, or EAC ratio returns an error wrapping money.ErrOverflow.
func ComputeEVM(tasks map[string]*Task, asOfDay float64) (EVMetrics, error) {
	m := EVMetrics{AsOfDay: asOfDay}
	var bacTotal, pvTotal, evTotal, acTotal money.Accumulator

	for _, t := range tasks {
		bac := taskBudgetAmount(t)
		ac := taskActualAmount(t)
		pv := money.RateTimesQuantity(bac, plannedFraction(t, asOfDay))
		ev := money.RateTimesQuantity(bac, t.PercentComplete/100)

		bacTotal.Add(bac)
		pvTotal.Add(pv)
		evTotal.Add(ev)
		acTotal.Add(ac)

		m.Tasks = append(m.Tasks, TaskEV{
			TaskID:        t.ID,
			Title:         t.Title,
			BAC:           bac.MajorFloat(),
			PV:            pv.MajorFloat(),
			EV:            ev.MajorFloat(),
			AC:            ac.MajorFloat(),
			BACMinorUnits: bac.MinorUnits,
			PVMinorUnits:  pv.MinorUnits,
			EVMinorUnits:  ev.MinorUnits,
			ACMinorUnits:  ac.MinorUnits,
		})
	}
	sort.Slice(m.Tasks, func(i, j int) bool { return m.Tasks[i].TaskID < m.Tasks[j].TaskID })

	var err error
	if m.BACMinorUnits, err = accumulatedMinorUnits("BAC", &bacTotal); err != nil {
		return EVMetrics{}, err
	}
	if m.PVMinorUnits, err = accumulatedMinorUnits("PV", &pvTotal); err != nil {
		return EVMetrics{}, err
	}
	if m.EVMinorUnits, err = accumulatedMinorUnits("EV", &evTotal); err != nil {
		return EVMetrics{}, err
	}
	if m.ACMinorUnits, err = accumulatedMinorUnits("AC", &acTotal); err != nil {
		return EVMetrics{}, err
	}
	if m.SVMinorUnits, err = subtractMinorUnits("SV", m.EVMinorUnits, m.PVMinorUnits); err != nil {
		return EVMetrics{}, err
	}
	if m.CVMinorUnits, err = subtractMinorUnits("CV", m.EVMinorUnits, m.ACMinorUnits); err != nil {
		return EVMetrics{}, err
	}
	if m.PVMinorUnits > 0 {
		m.SPI = float64(m.EVMinorUnits) / float64(m.PVMinorUnits)
		m.SPIDefined = true
	}
	if m.ACMinorUnits > 0 {
		m.CPI = float64(m.EVMinorUnits) / float64(m.ACMinorUnits)
		m.CPIDefined = true
	}

	if m.EVMinorUnits > 0 && m.ACMinorUnits > 0 {
		eac, err := money.ScaleByRatioChecked(
			money.Amount{MinorUnits: m.BACMinorUnits},
			m.ACMinorUnits,
			m.EVMinorUnits,
		)
		if err != nil {
			return EVMetrics{}, fmt.Errorf("compute EVM EAC: %w", err)
		}
		m.EACMinorUnits = eac.MinorUnits
	} else {
		m.EACMinorUnits = m.BACMinorUnits
	}
	if m.ETCMinorUnits, err = subtractMinorUnits("ETC", m.EACMinorUnits, m.ACMinorUnits); err != nil {
		return EVMetrics{}, err
	}
	if m.VACMinorUnits, err = subtractMinorUnits("VAC", m.BACMinorUnits, m.EACMinorUnits); err != nil {
		// Defensive, not reachable today: EAC is either exactly BAC (the
		// EV<=0||AC<=0 fallback branch above) or BAC scaled by AC/EV with
		// both strictly positive (the ratio branch), which can only
		// preserve or zero BAC's sign, never flip it — confirmed by an
		// exhaustive boundary-value search directly over the three int64
		// inputs to this subtraction (BAC, AC, EV values fed to
		// money.ScaleByRatioChecked: min/max/halves/±1/±2, all combinations
		// with AC,EV>0), not over task-level fixtures, since ComputeEVM
		// does not itself clamp PercentComplete (CalculateCPM's job, per
		// this function's doc comment) and a task-driven sweep would only
		// exercise already-clamped inputs. No combination found where EAC
		// is individually valid but BAC-EAC overflows. BAC and EAC
		// therefore never sit on opposite ends of the int64 range, which
		// is what VAC's subtraction would need to overflow. Kept as a
		// guard in case a future change to the EAC formula breaks that
		// invariant; no portable test reaches it under the current one.
		return EVMetrics{}, err
	}

	m.BAC = money.Amount{MinorUnits: m.BACMinorUnits}.MajorFloat()
	m.PV = money.Amount{MinorUnits: m.PVMinorUnits}.MajorFloat()
	m.EV = money.Amount{MinorUnits: m.EVMinorUnits}.MajorFloat()
	m.AC = money.Amount{MinorUnits: m.ACMinorUnits}.MajorFloat()
	m.SV = money.Amount{MinorUnits: m.SVMinorUnits}.MajorFloat()
	m.CV = money.Amount{MinorUnits: m.CVMinorUnits}.MajorFloat()
	m.EAC = money.Amount{MinorUnits: m.EACMinorUnits}.MajorFloat()
	m.ETC = money.Amount{MinorUnits: m.ETCMinorUnits}.MajorFloat()
	m.VAC = money.Amount{MinorUnits: m.VACMinorUnits}.MajorFloat()

	return m, nil
}

func accumulatedMinorUnits(label string, total *money.Accumulator) (int64, error) {
	amount, err := total.Amount()
	if err != nil {
		return 0, fmt.Errorf("compute EVM %s: %w", label, err)
	}
	return amount.MinorUnits, nil
}

func subtractMinorUnits(label string, left, right int64) (int64, error) {
	amount, err := (money.Amount{MinorUnits: left}).Sub(money.Amount{MinorUnits: right})
	if err != nil {
		return 0, fmt.Errorf("compute EVM %s: %w", label, err)
	}
	return amount.MinorUnits, nil
}

func taskBudgetAmount(t *Task) money.Amount {
	if t.BudgetedCostMinorUnits != 0 || t.BudgetedCost == 0 {
		return money.Amount{MinorUnits: t.BudgetedCostMinorUnits}
	}
	return money.FromMajorFloat(t.BudgetedCost)
}

func taskActualAmount(t *Task) money.Amount {
	if t.ActualCostMinorUnits != 0 || t.ActualCost == 0 {
		return money.Amount{MinorUnits: t.ActualCostMinorUnits}
	}
	return money.FromMajorFloat(t.ActualCost)
}

// plannedFraction is the share of a task's budget planned to be complete at
// the status day. Persisted split segments are used while they still
// describe the task, by the rule RebuildSplitDays applies (2026-11-23:
// a whole-day start and whole-day segments adding up to
// ceil(Duration)); otherwise, as after a duration edit, the contiguous
// duration is used, as the schedule does.
func plannedFraction(t *Task, asOfDay float64) float64 {
	if t.Duration <= 0 {
		// A milestone is shown on day ES; it is planned once that day is
		// complete, as the status day counts.
		if asOfDay > t.ES {
			return 1
		}
		return 0
	}
	if splitFits(t) {
		if f, ok := splitPlannedFraction(t.PlannedWorkSegments, asOfDay-t.ES); ok {
			return f
		}
	}
	f := (asOfDay - t.ES) / t.Duration
	if f < 0 {
		return 0
	}
	if f > 1 {
		return 1
	}
	return f
}

// splitPlannedFraction integrates elapsed work across ordered, non-overlapping
// half-open segments. Returning ok=false keeps invalid in-memory data from
// producing double-counted EVM; persistence adapters reject that data with a
// task-specific error before it reaches reporting paths.
func splitPlannedFraction(segments []WorkSegment, elapsed float64) (fraction float64, ok bool) {
	if len(segments) == 0 {
		return 0, false
	}

	var completed, total, previousEnd float64
	for i, segment := range segments {
		if math.IsNaN(segment.Start) || math.IsInf(segment.Start, 0) ||
			math.IsNaN(segment.End) || math.IsInf(segment.End, 0) ||
			segment.Start < 0 || segment.End <= segment.Start ||
			(i > 0 && segment.Start < previousEnd) {
			return 0, false
		}

		width := segment.End - segment.Start
		total += width
		if elapsed > segment.Start {
			completed += math.Min(elapsed, segment.End) - segment.Start
		}
		previousEnd = segment.End
	}
	if total <= 0 {
		return 0, false
	}
	if completed <= 0 {
		return 0, true
	}
	if completed >= total {
		return 1, true
	}
	return completed / total, true
}
