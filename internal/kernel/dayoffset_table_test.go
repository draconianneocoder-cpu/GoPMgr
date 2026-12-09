// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"fmt"
	"math/rand/v2"
	"testing"
	"time"

	"gopmgr/internal/calendar"
)

// KRN-03: DayOffset, latestWorkdayOffset and ApplyConstraintDates now read
// one shared workdayTable instead of walking the calendar from the project
// start for every date. These tests hold them to the walk they replaced,
// copied below unchanged from main at 8cc03778, and show the calendar is
// asked about each day once rather than once per task.

func refDayOffset(projectStart, date time.Time, isWorkday WorkdayFunc) (float64, bool) {
	if isWorkday == nil {
		isWorkday = func(time.Time) bool { return true }
	}
	date = calendarDate(date)

	d := calendarDate(projectStart)
	run := 0
	for !isWorkday(d) && run < maxNonWorkdayRun {
		d = d.AddDate(0, 0, 1)
		run++
	}

	offset := 0
	for i := 0; i < 100000; i++ {
		if !d.Before(date) {
			return float64(offset), true
		}
		d = d.AddDate(0, 0, 1)
		run = 0
		for !isWorkday(d) && run < maxNonWorkdayRun {
			d = d.AddDate(0, 0, 1)
			run++
		}
		offset++
	}
	return 0, false
}

func refLatestWorkdayOffset(projectStart, date time.Time, isWorkday WorkdayFunc) (float64, bool) {
	if isWorkday == nil {
		isWorkday = func(time.Time) bool { return true }
	}
	date = calendarDate(date)
	first := calendarDate(projectStart)
	run := 0
	for !isWorkday(first) && run < maxNonWorkdayRun {
		first = first.AddDate(0, 0, 1)
		run++
	}

	if !date.Before(first) {
		d := date
		run = 0
		for d.After(first) && !isWorkday(d) && run < maxNonWorkdayRun {
			d = d.AddDate(0, 0, -1)
			run++
		}
		return refDayOffset(projectStart, d, isWorkday)
	}

	d := first
	for index := -1; index >= -100000; index-- {
		d = d.AddDate(0, 0, -1)
		run = 0
		for !isWorkday(d) && run < maxNonWorkdayRun {
			d = d.AddDate(0, 0, -1)
			run++
		}
		if !d.After(date) {
			return float64(index), true
		}
	}
	return 0, false
}

// refApplyConstraintDates is ApplyConstraintDates as it was, on the
// reference walks.
func refApplyConstraintDates(tasks map[string]*Task, projectStart time.Time, isWorkday WorkdayFunc) {
	for _, t := range tasks {
		t.ConstraintArmed = false
		t.ConstraintDay = 0
		t.ConstraintLateShift = 0
		t.ConstraintUnapplied = ""
		t.LevelStartArmed, t.LevelStartDay = false, 0
		if t.LevelStart != "" {
			if date, err := time.Parse(DateLayout, t.LevelStart); err == nil {
				if day, ok := refDayOffset(projectStart, date, isWorkday); ok {
					t.LevelStartDay, t.LevelStartArmed = day+dayFraction(t.LevelStartFraction), true
				}
			}
		}
		if !IsDateConstraint(t.Constraint) {
			continue
		}
		date, err := time.Parse(DateLayout, t.ConstraintDate)
		if err != nil {
			t.ConstraintUnapplied = ConstraintInvalidDate
			continue
		}
		day, ok := refDayOffset(projectStart, date, isWorkday)
		if !ok {
			t.ConstraintUnapplied = ConstraintOutOfRange
			continue
		}
		late, ok := refLatestWorkdayOffset(projectStart, date, isWorkday)
		if !ok {
			t.ConstraintUnapplied = ConstraintOutOfRange
			continue
		}
		if isFinishConstraint(t.Constraint) {
			day++
			late++
		}
		t.ConstraintDay = day
		t.ConstraintLateShift = day - late
		t.ConstraintArmed = true
	}
}

// offsetCalendars are the calendars the table must agree with the walk on:
// weekends only, real holidays, a random holiday list, and one with no
// working day at all, which exercises the defensive maxNonWorkdayRun cap.
func offsetCalendars() map[string]WorkdayFunc {
	rng := rand.New(rand.NewPCG(3, 11)) // #nosec G404 -- reproducible test data, not security
	random := map[time.Time]bool{}
	base := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	for range 400 {
		random[base.AddDate(0, 0, rng.IntN(4000))] = true
	}
	return map[string]WorkdayFunc{
		"weekdays":        weekdaysOnly,
		"US holidays":     calendar.For("US").IsWorkday,
		"JP holidays":     calendar.For("JP").IsWorkday,
		"random holidays": func(t time.Time) bool { return weekdaysOnly(t) && !random[t] },
		"no working day":  func(time.Time) bool { return false },
		"nil":             nil,
	}
}

func TestDayOffsetTableMatchesDayByDayWalk(t *testing.T) {
	starts := []time.Time{
		time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC),                       // Monday
		time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC),                     // Saturday after Christmas
		time.Date(2027, 1, 1, 15, 30, 0, 0, time.FixedZone("x", -7*3600)), // New Year's Day, with a time and zone
	}
	for name, isWorkday := range offsetCalendars() {
		for _, start := range starts {
			rng := rand.New(rand.NewPCG(uint64(start.Unix()), 7)) // #nosec G404 -- reproducible test data, not security
			// One table answers every date, in random order, as
			// ApplyConstraintDates shares it across tasks.
			shared := newWorkdayTable(start, isWorkday)
			span := 3000
			if name == "no working day" {
				span = 367 * 40
			}
			for range 200 {
				date := start.AddDate(0, 0, rng.IntN(span+400)-400)
				label := fmt.Sprintf("%s, start %s, date %s", name, start.Format(time.RFC3339), date.Format(DateLayout))

				wantDay, wantOK := refDayOffset(start, date, isWorkday)
				if got, ok := shared.dayOffset(date); got != wantDay || ok != wantOK {
					t.Fatalf("%s: shared table dayOffset = (%v, %v), walk = (%v, %v)", label, got, ok, wantDay, wantOK)
				}
				if got, ok := DayOffset(start, date, isWorkday); got != wantDay || ok != wantOK {
					t.Fatalf("%s: DayOffset = (%v, %v), walk = (%v, %v)", label, got, ok, wantDay, wantOK)
				}
				wantLate, wantLateOK := refLatestWorkdayOffset(start, date, isWorkday)
				if got, ok := shared.latestOffset(date); got != wantLate || ok != wantLateOK {
					t.Fatalf("%s: shared table latestOffset = (%v, %v), walk = (%v, %v)", label, got, ok, wantLate, wantLateOK)
				}
			}
		}
	}
}

// DayOffset still counts to 100,000 working days, past maxAllocationDays.
func TestDayOffsetKeepsItsRange(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	everyDay := func(time.Time) bool { return true }
	shared := newWorkdayTable(start, everyDay)
	for _, c := range []struct {
		days   int
		want   float64
		wantOK bool
	}{
		{maxAllocationDays + 1, maxAllocationDays + 1, true},
		{99_999, 99_999, true},
		{100_000, 0, false},
		{200_000, 0, false},
	} {
		date := start.AddDate(0, 0, c.days)
		wantDay, wantOK := refDayOffset(start, date, everyDay)
		if wantDay != c.want || wantOK != c.wantOK {
			t.Fatalf("reference walk at +%d = (%v, %v); the test's expectation is wrong", c.days, wantDay, wantOK)
		}
		if got, ok := DayOffset(start, date, everyDay); got != c.want || ok != c.wantOK {
			t.Errorf("DayOffset(+%d) = (%v, %v), want (%v, %v)", c.days, got, ok, c.want, c.wantOK)
		}
		if got, ok := shared.dayOffset(date); got != c.want || ok != c.wantOK {
			t.Errorf("shared dayOffset(+%d) = (%v, %v), want (%v, %v)", c.days, got, ok, c.want, c.wantOK)
		}
	}
	// Before the start the range is the same: working day -100,000 is the
	// last one counted (KRN-09).
	for _, c := range []struct {
		days   int
		want   float64
		wantOK bool
	}{
		{-1, -1, true},
		{-99_999, -99_999, true},
		{-100_000, -100_000, true},
		{-100_001, 0, false},
	} {
		date := start.AddDate(0, 0, c.days)
		wantDay, wantOK := refLatestWorkdayOffset(start, date, everyDay)
		if wantDay != c.want || wantOK != c.wantOK {
			t.Fatalf("reference walk at %d = (%v, %v); the test's expectation is wrong", c.days, wantDay, wantOK)
		}
		if got, ok := shared.latestOffset(date); got != c.want || ok != c.wantOK {
			t.Errorf("shared latestOffset(%d) = (%v, %v), want (%v, %v)", c.days, got, ok, c.want, c.wantOK)
		}
	}
	// A fresh table asked first for a day past the limit counts back to the
	// limit in one call and refuses; what it counted still answers nearer
	// days.
	back := newWorkdayTable(start, everyDay)
	if got, ok := back.latestOffset(start.AddDate(0, 0, -100_001)); ok {
		t.Errorf("latestOffset(-100001) on a fresh table = %v, want out of range", got)
	}
	if got, ok := back.latestOffset(start.AddDate(0, 0, -5)); got != -5 || !ok {
		t.Errorf("latestOffset(-5) after a refusal = (%v, %v), want (-5, true)", got, ok)
	}

	// A table grown past the range by other use still refuses it.
	grown := newWorkdayTable(start, everyDay)
	grown.date(100_010)
	if got, ok := grown.dayOffset(start.AddDate(0, 0, 100_000)); ok {
		t.Errorf("grown table dayOffset(+100000) = %v, want out of range", got)
	}
}

// constraintTasks builds n tasks whose levelled starts and date
// constraints cycle through the same dates, one or two working days apart
// over about three years, unreadable and far-off dates included.
func constraintTasks(n int) map[string]*Task {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	kinds := []ConstraintType{StartNoEarlierThan, FinishNoLaterThan, MustStartOn, MustFinishOn, AsSoonAsPossible}
	tasks := make(map[string]*Task, n)
	for i := range n {
		id := fmt.Sprintf("T%05d", i)
		t := &Task{ID: id, Duration: 1, Constraint: kinds[i%len(kinds)]}
		switch i % 97 {
		case 0:
			t.ConstraintDate = "not a date"
		case 1:
			t.ConstraintDate = "2499-01-01" // beyond the 100,000-working-day range
		case 2:
			t.ConstraintDate = "2026-05-01" // before the start
		case 3:
			t.ConstraintDate = "2016-05-02" // ten years before the start (KRN-09)
		default:
			t.ConstraintDate = start.AddDate(0, 0, (i*7)%1100).Format(DateLayout)
		}
		if i%10 == 0 {
			t.LevelStart = start.AddDate(0, 0, (i*3)%1100).Format(DateLayout)
			t.LevelStartFraction = 0.25
		}
		tasks[id] = t
	}
	return tasks
}

func TestApplyConstraintDatesMatchesDayByDayWalk(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	for name, isWorkday := range offsetCalendars() {
		if name == "no working day" {
			continue // 367 calendar days per offset makes the reference walk too slow at this size
		}
		got, want := constraintTasks(300), constraintTasks(300)
		ApplyConstraintDates(got, start, isWorkday)
		refApplyConstraintDates(want, start, isWorkday)
		for id, w := range want {
			g := got[id]
			if g.ConstraintArmed != w.ConstraintArmed || g.ConstraintDay != w.ConstraintDay ||
				g.ConstraintLateShift != w.ConstraintLateShift || g.ConstraintUnapplied != w.ConstraintUnapplied ||
				g.LevelStartArmed != w.LevelStartArmed || g.LevelStartDay != w.LevelStartDay {
				t.Fatalf("%s, %s (%s %s, levelled %q): got %+v, walk gave %+v", name, id, w.Constraint, w.ConstraintDate, w.LevelStart, *g, *w)
			}
		}
	}
}

// The calendar is asked about each day of the span about once: the number
// of questions grows by at most a few per task (walking back from a
// non-working constraint date to the working day before it), not by the
// span for every task as the walk did.
func TestApplyConstraintDatesAsksEachDayOnce(t *testing.T) {
	start := time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)
	count := func(n int) int {
		calls := 0
		ApplyConstraintDates(constraintTasks(n), start, func(d time.Time) bool {
			calls++
			return weekdaysOnly(d)
		})
		return calls
	}
	small, large := count(1_000), count(8_000)
	// The table stops at 100,000 working days (the far constraint is beyond
	// them): about 140,000 calendar days, plus the 3,682 days back to the
	// ten-year-old date. The walk asked about that span for every such task,
	// and walked back to the old date for each task that has it (KRN-09).
	const span = 140_100 + 3_700
	if small > span+4*1_000 {
		t.Errorf("1,000 tasks asked the calendar %d times, want at most %d", small, span+4*1_000)
	}
	if perTask := float64(large-small) / 7_000; perTask > 4 {
		t.Errorf("each further task asked the calendar %.1f times, want at most 4 (1,000 tasks: %d, 8,000: %d)", perTask, small, large)
	}
}
