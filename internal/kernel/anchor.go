// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package kernel

import (
	"math"
	"sort"
	"time"
)

// WorkdayFunc reports whether a calendar date is a working day. The
// kernel stays pure by taking the calendar as an injected predicate
// (internal/calendar provides one per country); no calendar data
// lives in this package.
type WorkdayFunc func(t time.Time) bool

// DateLayout is the format AnchorSchedule writes into
// Task.StartDate / Task.FinishDate.
const DateLayout = "2006-01-02"

// maxNonWorkdayRun is a defensive bound: if an injected WorkdayFunc
// rejects this many consecutive days, AnchorSchedule treats the next
// day as working rather than walking the calendar forever.
const maxNonWorkdayRun = 366

// AnchorSchedule maps the abstract CPM day-offsets produced by
// CalculateCPM onto real calendar dates. Offset 0 is the first
// working day on or after projectStart; each subsequent offset is the
// next working day. Results are written to Task.StartDate and
// Task.FinishDate in DateLayout form.
//
// Semantics per task:
//
//   - StartDate  = working day at offset floor(ES), the day the task
//     starts in (see startOffset)
//   - FinishDate = working day at offset ceil(EF)-1 (the last day the
//     task occupies), clamped to be no earlier than StartDate
//   - zero-duration tasks (milestones) start and finish the same day
//
// isWorkday may be nil, in which case every day counts as working.
// AnchorSchedule must be called after CalculateCPM; it reads ES/EF
// and never mutates them.
//
// The date table it builds has one entry per working day of the schedule.
// If any task's ES or EF is not a finite offset within maxAllocationDays
// (which CalculateCPM never produces), no table is built and every task's
// dates are cleared instead.
func AnchorSchedule(tasks map[string]*Task, projectStart time.Time, isWorkday WorkdayFunc) {
	if len(tasks) == 0 {
		return
	}
	for _, t := range tasks {
		if withinAllocationLimit(t.ES) && withinAllocationLimit(t.EF) {
			continue
		}
		for _, clear := range tasks {
			clear.StartDate, clear.FinishDate = "", ""
		}
		return
	}
	// Walk the calendar once, memoising offset -> date.
	dates := newWorkdayTable(projectStart, isWorkday)
	for _, t := range tasks {
		t.StartDate = dates.date(startOffset(t)).Format(DateLayout)
		t.FinishDate = dates.date(finishOffset(t)).Format(DateLayout)
	}
}

// WorkdayDates returns the dates (DateLayout) of working days 0 to n-1,
// counted as AnchorSchedule counts them: offset 0 is the first working day
// on or after projectStart. isWorkday may be nil (every day working). n
// must be within the kernel's allocation limit.
func WorkdayDates(projectStart time.Time, isWorkday WorkdayFunc, n int) []string {
	dates := newWorkdayTable(projectStart, isWorkday)
	out := make([]string, max(n, 0))
	for k := range out {
		out[k] = dates.date(k).Format(DateLayout)
	}
	return out
}

// DayOffset is the inverse of AnchorSchedule's date mapping: it
// returns the working-day index (offset 0 = first working day on or
// after projectStart) that `date` falls on. A date before the first
// working day maps to 0; a non-working date maps to the index of the
// next working day. The defensive maxNonWorkdayRun cap applies, and a
// date beyond maxDayOffsetWorkdays working days (about 270 years) returns
// false. A caller converting many dates against one start shares a
// workdayTable instead, as ApplyConstraintDates does (KRN-03).
//
// Both arguments are calendar dates: each is read as the date it shows in
// its own zone, and its time of day is ignored, as AnchorSchedule does when
// it formats dates. Comparing the instants instead let a start stored with
// a time and offset move every offset by a day (KRN-02), and counted a
// status time after midnight as one more completed day.
func DayOffset(projectStart, date time.Time, isWorkday WorkdayFunc) (float64, bool) {
	return newWorkdayTable(projectStart, isWorkday).dayOffset(date)
}

// StatusDay is the earned-value status day for statusDate: the number of
// working days on or before it, counted from projectStart. A status date
// counts through the end of that day
// (docs/review/evm-status-date-owner-decision.md), so this is the
// day index after it, which a weekend or holiday status date does not move.
// Pass the result to ComputeEVM.
func StatusDay(projectStart, statusDate time.Time, isWorkday WorkdayFunc) (float64, bool) {
	return DayOffset(projectStart, calendarDate(statusDate).AddDate(0, 0, 1), isWorkday)
}

// DefaultStatusDate is the status date to use when none is entered: the
// last working day before now's calendar date, the last day whose progress
// could have been recorded. StatusDay of it equals the working days before
// today.
func DefaultStatusDate(now time.Time, isWorkday WorkdayFunc) time.Time {
	if isWorkday == nil {
		isWorkday = func(time.Time) bool { return true }
	}
	d := calendarDate(now).AddDate(0, 0, -1)
	for run := 0; !isWorkday(d) && run < maxNonWorkdayRun; run++ {
		d = d.AddDate(0, 0, -1)
	}
	return d
}

// calendarDate is t's date in its own zone, as midnight UTC.
func calendarDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// ApplyConstraintDates arms each task's date-bearing constraint
// (SNET, SNLT, MSO, FNET, FNLT, MFO; see IsDateConstraint) by
// converting ConstraintDate into working-day offsets against the project
// start and work calendar, and arms each task's LevelStart the same way
// (the next working day on or after it, plus LevelStartFraction; an
// unreadable one is ignored, since levelling rewrites it). A levelled
// start on a day that is no longer a working day keeps its fraction on the
// next working day. Tasks with no constraint, ASAP, ALAP, or a
// date that cannot be converted are left unarmed; for the last,
// ConstraintUnapplied says why. Every call first resets
// the fields it sets. Call it BEFORE CalculateCPM; without it, date
// constraints are ignored (un-anchored schedules).
//
// All the dates are converted against one workdayTable, so the calendar is
// asked about each day of the schedule's span once, not once per task
// (KRN-03: walking from the start for each task made a large import's
// time grow with the square of its size). That holds for dates before the
// start too, back to the earliest of them (KRN-09).
//
// Two readings of the date: ConstraintDay is the first working day on or
// after it (DayOffset), which an earliest limit uses; the last working
// day on or before it is ConstraintLateShift working days earlier, and a
// latest limit uses that. They differ only for a non-working day or a
// date before the project's first working day, which then has a negative
// latest index: an SNLT on a Saturday means "by Friday", and an MSO on a
// Saturday cannot be met. A date whose latest reading cannot be
// converted either is left unarmed.
//
// Offset convention: a START constraint (SNET, SNLT, MSO) compares
// against ES, which IS a day index. A FINISH constraint (FNET, FNLT,
// MFO) compares against EF, which is exclusive — a task finishing ON
// day index d has EF = d+1 (AnchorSchedule's finishOffset is
// ceil(EF)-1) — so finish constraints store day+1; the shift is the same
// for both readings. This holds for zero-duration milestones too: a
// milestone sits on the boundary after the work before it (a task ending
// Wednesday puts its successor milestone at the start of Thursday, index
// 3), so a finish date D means "by the end of D" and the milestone meets
// it at index D+1.
func ApplyConstraintDates(tasks map[string]*Task, projectStart time.Time, isWorkday WorkdayFunc) {
	var w *workdayTable // built on first use: most schedules have no dates to convert
	table := func() *workdayTable {
		if w == nil {
			w = newWorkdayTable(projectStart, isWorkday)
		}
		return w
	}
	for _, t := range tasks {
		t.ConstraintArmed = false
		t.ConstraintDay = 0
		t.ConstraintLateShift = 0
		t.ConstraintUnapplied = ""
		t.LevelStartArmed, t.LevelStartDay = false, 0
		if t.LevelStart != "" {
			if date, err := time.Parse(DateLayout, t.LevelStart); err == nil {
				if day, ok := table().dayOffset(date); ok {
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
		day, ok := table().dayOffset(date)
		if !ok {
			t.ConstraintUnapplied = ConstraintOutOfRange
			continue
		}
		late, ok := table().latestOffset(date)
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

// latestWorkdayOffset is the working-day index of the last working day on
// or before date (each read as a calendar date, as DayOffset does).
// Index 0 is the first working day on or after projectStart; working days
// before it count back from -1. It counts at most 100000 working days in
// either direction and then returns false.
func latestWorkdayOffset(projectStart, date time.Time, isWorkday WorkdayFunc) (float64, bool) {
	return newWorkdayTable(projectStart, isWorkday).latestOffset(date)
}

// latestOffset is latestWorkdayOffset on this table. A date before the
// start is found in w.before, grown back only as far as that date, so a
// run of conversions costs the days back to the earliest of them once
// rather than once per task (KRN-09).
func (w *workdayTable) latestOffset(date time.Time) (float64, bool) {
	date = calendarDate(date)
	first := w.dates[0]

	if !date.Before(first) {
		// The last working day on or before date is no earlier than
		// first, which is itself a working day (or the defensive cap's
		// stand-in), so DayOffset gives its index.
		d := date
		for run := 0; d.After(first) && !w.isWorkday(d) && run < maxNonWorkdayRun; run++ {
			d = d.AddDate(0, 0, -1)
		}
		return w.dayOffset(d)
	}

	// Each appended entry is at least a day earlier than the last, so before
	// is strictly decreasing and the first entry on or before date is the
	// answer.
	for len(w.before) == 0 || w.before[len(w.before)-1].After(date) {
		if len(w.before) >= maxDayOffsetWorkdays {
			return 0, false
		}
		d := first
		if len(w.before) > 0 {
			d = w.before[len(w.before)-1]
		}
		d = d.AddDate(0, 0, -1)
		for run := 0; !w.isWorkday(d) && run < maxNonWorkdayRun; run++ {
			d = d.AddDate(0, 0, -1)
		}
		w.before = append(w.before, d)
	}
	k := sort.Search(len(w.before), func(i int) bool { return !w.before[i].After(date) })
	return float64(-(k + 1)), true
}

// dayFraction reads a stored share of a working day: f when 0 <= f < 1,
// else 0 (NaN included).
func dayFraction(f float64) float64 {
	if f >= 0 && f < 1 {
		return f
	}
	return 0
}

// SplitDayOffset splits a working-day offset into the day it falls in (by
// the rule AnchorSchedule shows a start with) and the share of that day
// already passed, 0 within 1e-9 of the day's start: the form a levelled
// start is stored in (LevelStart's date plus LevelStartFraction).
func SplitDayOffset(offset float64) (day int, fraction float64) {
	day = int(math.Floor(offset + 1e-9))
	if fraction = offset - float64(day); fraction < 1e-9 {
		fraction = 0
	}
	return day, fraction
}

// The working day on the clock (2026-11-23): where a time of
// day is shown or exchanged (MSPDI, audit text), a working day follows
// Microsoft Project's standard calendar, 08:00-12:00 and 13:00-17:00, so a
// share f of the day is 8f working hours from 08:00, skipping 12:00-13:00.
const (
	workdayMinutes  = 480
	morningMinutes  = 240
	dayStartMinute  = 8 * 60
	afternoonMinute = 13 * 60
)

// StartClock is the time of day a start f of the way through a working day
// (0 <= f < 1) falls at: the next working minute, so f = 0 is 08:00 and f
// = 0.5 is 13:00, not 12:00. Minutes are rounded.
func StartClock(f float64) (hour, minute int) {
	m := int(math.Round(dayFraction(f) * workdayMinutes))
	if m < morningMinutes {
		return clock(dayStartMinute + m)
	}
	return clock(afternoonMinute + m - morningMinutes)
}

// FinishClock is the time of day work ending f of the way through a
// working day (0 < f <= 1) stops at: the last working minute, so f = 0.5
// is 12:00 and f = 1 is 17:00. Minutes are rounded.
func FinishClock(f float64) (hour, minute int) {
	m := int(math.Round(math.Min(math.Max(f, 0), 1) * workdayMinutes))
	if m <= morningMinutes {
		return clock(dayStartMinute + m)
	}
	return clock(afternoonMinute + m - morningMinutes)
}

func clock(minutes int) (hour, minute int) { return minutes / 60, minutes % 60 }

// startOffset is the working-day index a task begins on: the day its
// start falls in, so a task starting part-way through day d (ES = d+0.5)
// is shown on d. The epsilon absorbs floating-point noise from summed
// fractional durations (2.9999999999 is day 3). Resource-day attribution
// (taskSpan) keeps its own rounding, which the OR-01 contract fixes.
func startOffset(t *Task) int {
	s, _ := SplitDayOffset(t.ES)
	return max(s, 0)
}

// finishOffset is the working-day index of the last day a task
// occupies: the day its exclusive finish EF falls in, less one when EF
// lies on a day boundary. A zero-duration milestone finishes the day it
// starts.
func finishOffset(t *Task) int {
	s := startOffset(t)
	f := int(math.Ceil(t.EF-1e-9)) - 1
	if f < s {
		return s
	}
	return f
}
