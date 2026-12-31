// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"gopmgr/internal/charts"
	"gopmgr/internal/db"
	"gopmgr/internal/documents"
	"gopmgr/internal/export"
	"gopmgr/internal/kernel"
	"gopmgr/internal/reporting"
	"gopmgr/internal/sysmem"
)

// A large task may use a share of the computer's memory, and is refused
// before it loads anything if it is estimated to need more (owner decisions,
// docs/review/heavy-work-memory-owner-decision-2026-12-28.md and
// docs/review/heavy-work-share-owner-decision-2026-12-29.md). heavyQueue
// runs one at a time, so each may use the whole share.
const (
	// heavyShare is the most of the installed memory, or of a lower limit set
	// for this program (sysmem.Info), that a large task may use, and
	// heavyAvailShare the most of what the system says is available, where it
	// does.
	heavyShare      = 0.25
	heavyAvailShare = 0.50
	// saveReserve stays free for saving, where the system says how much is
	// free, except for a task that needs no more than smallWork.
	saveReserve = 1_000_000_000
	smallWork   = 64_000_000
	// heavyUnreadLimit is the most it may use where the computer's memory
	// cannot be read (sysmem.Supported), or a limit set for this program
	// cannot.
	heavyUnreadLimit = 1 << 30
)

// memoryLimit is the memory a large task may use, in bytes.
type memoryLimit struct {
	allowed uint64 // at most, on this computer
	now     uint64 // less than allowed if little is free
	unread  bool   // the computer's memory is not known
	limited uint64 // the limit that the computer sets for GoPMgr, 0 if none
}

// memoryLimitFor gives the limit for a reading of the computer's memory.
// A failed reading, or one of no memory, never means that there is no limit,
// and never allows more than what could be read does.
func memoryLimitFor(mem sysmem.Info, err error) memoryLimit {
	if mem.Total == 0 {
		return memoryLimit{allowed: heavyUnreadLimit, now: heavyUnreadLimit, unread: true}
	}
	l := memoryLimit{allowed: uint64(heavyShare * float64(mem.Total))}
	l.now = l.allowed
	if mem.Limited {
		l.limited = mem.Total
	}
	if mem.AvailableKnown {
		free := mem.Available - min(mem.Available, saveReserve)
		free = min(free, uint64(heavyAvailShare*float64(mem.Available)))
		l.now = min(l.allowed, max(free, smallWork))
	}
	if err != nil {
		l.unread = true
		l.allowed, l.now = min(l.allowed, heavyUnreadLimit), min(l.now, heavyUnreadLimit)
	}
	return l
}

// heavyRefusal is how a refusal of a kind of task starts, and what to do
// about a task that is too large for the computer.
var heavyRefusal = map[heavyKind]struct{ outcome, advice string }{
	heavySimulation:     {"the simulation did not run", "Split the schedule into smaller charts"},
	heavyRiskReport:     {"the simulation did not run", "Split the schedule into smaller charts"},
	heavyScheduleImport: {"this file was not imported", "Split it into smaller files"},
	heavyMeasurement:    {"this computer was not measured", "Set the import limit by hand"},
	heavyTableImport:    {"this file was not read", "Split it into smaller files"},
	heavyLevelling:      {"the schedule was not levelled", "Split it into smaller charts"},
	heavySplitPreview:   {"splitting was not previewed", "Split the schedule into smaller charts"},
	heavyHistogram:      {"the resource histogram was not made", "Split the schedule into smaller charts"},
	heavyScheduleAudit:  {"the schedule was not audited", "Split it into smaller charts"},
	heavyScheduleExport: {"the schedule was not exported", "Split it into smaller charts"},
	heavyCalendarExport: {"the calendar was not exported", "Split the largest schedule into smaller charts"},
	heavyReportCheck:    {"the report was not checked", "Choose fewer sections, or smaller charts"},
	heavyReport:         {"the report was not made", "Choose fewer sections, or smaller charts"},
}

// admit refuses a task that needs more memory than it may use.
func (l memoryLimit) admit(kind heavyKind, need uint64) error {
	if need <= l.now {
		return nil
	}
	return l.refuse(kind, need)
}

func (l memoryLimit) refuse(kind heavyKind, need uint64) error {
	const mb = 1_000_000
	text := heavyRefusal[kind]
	start := fmt.Sprintf("%s: it needs about %d MB of memory, more than the ", text.outcome, need/mb+1)
	switch {
	case l.unread:
		return fmt.Errorf("%s%d MB allowed where GoPMgr cannot read how much this computer has. %s", start, l.now/mb, text.advice)
	case need > l.allowed && l.limited > 0:
		return fmt.Errorf("%s%d MB allowed. This computer limits GoPMgr to %d MB. %s, or raise that memory limit", start, l.allowed/mb, l.limited/mb, text.advice)
	case need > l.allowed:
		return fmt.Errorf("%s%d MB allowed on this computer. %s, or use a computer with more memory", start, l.allowed/mb, text.advice)
	case l.limited > 0:
		return fmt.Errorf("%s%d MB it may use of what is free now. This computer limits GoPMgr to %d MB. Close other programs or raise that memory limit, then try again", start, l.now/mb, l.limited/mb)
	default:
		return fmt.Errorf("%s%d MB it may use of what is free now. Close other programs, then try again", start, l.now/mb)
	}
}

// workCost is what working on a chart takes, in bytes: for each byte it is
// stored in, each task, each link, and each day that a task books a resource
// for. Each covers the highest readings, on macOS and Ubuntu, of the
// measurements in docs/testing/memory-inventory.md with a tenth to spare.
type workCost struct{ perByte, perTask, perLink, perTaskDay uint64 }

// workBase is what a task takes whatever its size.
const workBase = 10_000_000

var (
	levelCost     = workCost{20, 2500, 550, 25}
	splitCost     = workCost{7, 2200, 450, 25}
	auditCost     = workCost{5, 5200, 270, 25}
	histogramCost = workCost{6, 2500, 300, 0} // and histogramMemory
	exportCost    = workCost{9, 6800, 400, 1} // an ODT file; other formats take less
	calendarCost  = workCost{17, 2500, 260, 1}

	reportAuditCost = workCost{16, 10_000, 0, 100}
	reportChartCost = workCost{16, 3400, 100, 8}
	checkChartCost  = workCost{3, 0, 0, 0} // read, and not kept
)

// of is the cost of one chart, without workBase.
func (c workCost) of(e db.ChartExtent) uint64 {
	// #nosec G115 -- sizes and counts are not negative, and SQLite stores at
	// most 2^31 bytes in one value, so this cannot overflow either.
	return uint64(e.Bytes)*c.perByte + uint64(e.Nodes)*c.perTask + uint64(e.Edges)*c.perLink + uint64(e.TaskDays)*c.perTaskDay
}

// chartMemory is c for a stored chart, which is not loaded. One that is not
// there takes nothing: the task then says so itself.
func (l memoryLimit) chartMemory(d *db.Database, c workCost, chartID string) (uint64, error) {
	// Counting reads the whole chart. One whose bytes alone are too many need
	// not be counted, nor one whose contents cost nothing.
	countUpTo := int64(0)
	if c != (workCost{perByte: c.perByte}) {
		// #nosec G115 -- a third of a uint64 can exceed an int64 only on a
		// computer with exabytes of memory.
		countUpTo = int64(l.now / c.perByte)
	}
	e, err := d.ChartExtent(chartID, countUpTo)
	if errors.Is(err, db.ErrNoChart) {
		return 0, nil
	}
	return c.of(e), err
}

// admitChart refuses a task whose chart is too large for it.
func (l memoryLimit) admitChart(d *db.Database, kind heavyKind, c workCost, chartID string) error {
	need, err := l.chartMemory(d, c, chartID)
	if err != nil {
		return err
	}
	return l.admit(kind, workBase+need)
}

// admitScheduleExport refuses an export of the schedule that
// loadCurrentProjectSchedule would load.
func (l memoryLimit) admitScheduleExport(d *db.Database) error {
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	id, err := d.NewestChartID(p.ID, string(charts.KindCPM))
	switch {
	case errors.Is(err, db.ErrNoChart):
		var old db.ChartExtent
		if err := d.Conn.QueryRow(`SELECT COALESCE(SUM(octet_length(title) + octet_length(precedents)), 0), COUNT(*) FROM tasks`).Scan(&old.Bytes, &old.Nodes); err != nil {
			return err
		}
		return l.admit(heavyScheduleExport, workBase+exportCost.of(old))
	case err != nil:
		return err
	}
	return l.admitChart(d, heavyScheduleExport, exportCost, id)
}

// admitCalendar refuses a calendar export. It lays out one schedule at a
// time, so the largest decides.
func (l memoryLimit) admitCalendar(d *db.Database) error {
	p, err := d.GetProject()
	if err != nil {
		return err
	}
	if _, ok := parseProjectDate(p.StartDate); !ok {
		return nil // no chart is read
	}
	stored, err := d.ListChartSummaries(p.ID, "")
	if err != nil {
		return err
	}
	for _, c := range stored {
		if !isScheduleKind(c.Kind) {
			continue
		}
		if err := l.admitChart(d, heavyCalendarExport, calendarCost, c.ID); err != nil {
			return err
		}
	}
	return nil
}

// admitReport refuses a combined report, or its check. A report keeps every
// section, audit and linked chart until it is written.
func (l memoryLimit) admitReport(d *db.Database, kind heavyKind, sections []documents.ReportSection) error {
	auditing, linked := reportAuditCost, reportChartCost
	if kind == heavyReportCheck {
		auditing, linked = auditCost, checkChartCost
	}
	var need uint64
	charge := func(n uint64) error {
		if n > l.now-need {
			// Stop at the first overrun without wrapping the displayed estimate.
			estimate := need + min(n, ^uint64(0)-need)
			return fmt.Errorf("%w. This estimate covers only the work checked so far", l.refuse(kind, estimate))
		}
		need += n
		return nil
	}
	if err := charge(workBase); err != nil {
		return err
	}
	add := func(c workCost, chartID string) error {
		remaining := l
		remaining.now -= need
		n, err := remaining.chartMemory(d, c, chartID)
		if err != nil {
			return err
		}
		return charge(n)
	}
	seen := make(map[string]bool)
	for _, s := range sections {
		if s.ScheduleAudit != nil {
			if err := add(auditing, s.ScheduleAudit.ChartID); err != nil {
				return err
			}
			continue
		}
		// Measure and select the same row. SQLite can read the byte count
		// of stored UTF-8 text without fetching the document body.
		var size uint64
		var documentKind, content string
		err := d.Conn.QueryRow(`
			SELECT octet_length(content), kind,
				CASE WHEN octet_length(content) <= ? THEN content ELSE '' END
			FROM documents WHERE id = ?`, (l.now-need)/linked.perByte, s.DocumentID).Scan(&size, &documentKind, &content)
		if errors.Is(err, sql.ErrNoRows) {
			continue // the report diagnoses missing documents
		}
		if err != nil {
			return err
		}
		// One SQLite value is at most 2^31 bytes.
		if err := charge(max(size, uint64(len(content))) * linked.perByte); err != nil {
			return err
		}
		for _, id := range reporting.ChartReferences(content, documents.EffectiveFields(documents.Kind(documentKind))) {
			if seen[id] {
				continue
			}
			seen[id] = true
			if err := add(linked, id); err != nil {
				return err
			}
		}
	}
	return nil
}

// importMemory estimates what importing an MSPDI file takes: for each task,
// link, resource, assignment and byte of text it keeps, and the file itself.
func importMemory(e export.MSPDIExtent, fileBytes int) uint64 {
	// #nosec G115 -- none is negative, and the file has at most 64 MiB.
	return workBase + uint64(fileBytes)*2 + uint64(e.Tasks)*2600 + uint64(e.Links)*520 +
		uint64(e.Resources+e.Assignments)*215 + uint64(e.Text)*9
}

// tableMemory estimates what reading a data file takes. The caps on the
// rows, cells and text that are kept bound it whatever the file's size, and a
// Parquet file is compressed, so its size says nothing.
func tableMemory(fileBytes int64, compressed bool) uint64 {
	const most = 200_000_000
	if compressed || fileBytes > most/16 {
		return most
	}
	return workBase + uint64(max(fileBytes, 0))*16
}

// histogramMemory estimates what a histogram takes beyond its schedule: its
// values, and the text they are stored as, which is copied on its way to the
// project file and the window.
func histogramMemory(values, textBytes uint64) uint64 { return values*8 + textBytes*14 }

// admitHistogram refuses a histogram whose resources and days multiply to
// more than fits, before its values are built. text is the length they are
// stored in, or 0 while it is not known: each then takes a digit and a comma.
func (l memoryLimit) admitHistogram(schedule, values, text uint64) error {
	return l.admit(heavyHistogram, workBase+schedule+histogramMemory(values, max(text, 2*values)))
}

// profileTextBytes is the length of the profiles as JSON lists of numbers.
func profileTextBytes(profiles map[string][]float64) uint64 {
	var n uint64
	var buf [32]byte
	for _, p := range profiles {
		for _, v := range p {
			n += uint64(len(strconv.AppendFloat(buf[:0], v, 'g', -1, 64))) + 1
		}
	}
	return n
}

// histogramValues is how many values a histogram of the scheduled tasks has:
// a use and a capacity for each resource on each day.
func histogramValues(tasks map[string]*kernel.Task) uint64 {
	resources, days := kernel.UsageSize(tasks)
	// #nosec G115 -- neither is negative.
	return 2 * uint64(resources) * uint64(days)
}
