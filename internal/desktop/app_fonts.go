// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"fmt"
	"gopmgr/internal/agile"
	"gopmgr/internal/calendar"
	"gopmgr/internal/documents"
	"gopmgr/internal/export"
	"gopmgr/internal/fonts"
	"gopmgr/internal/timeline"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// =========================================================
// Fonts
// =========================================================

// fontManager returns a *fonts.Manager scoped to the signed-in user's
// font directory (<DataDir>/fonts). If no user is signed in, the
// manager still serves the bundled catalog but cannot import or list
// user fonts.
func (a *App) fontManager() *fonts.Manager {
	userDir := ""
	if u := a.requireUser(); u != nil {
		userDir = filepath.Join(u.DataDir, "fonts")
	}
	return fonts.NewManager(userDir)
}

// ListFonts returns every font family available for document export:
// the bundled families whose .ttf files are present in the build, plus
// any fonts the user has imported. Each entry reports its origin
// (bundled / user), category, license, and available styles.
func (a *App) ListFonts() []fonts.FamilyInfo {
	return a.fontManager().Available()
}

// ImportFont opens a native file picker for a TrueType (.ttf) font,
// validates it, and copies it into the user's font directory so it
// becomes available for document export. Returns the imported family's
// info. OpenType/CFF (.otf), WOFF, and TrueType Collections are
// rejected with a clear error because the PDF engine embeds TrueType
// outlines only.
func (a *App) ImportFont() (fonts.FamilyInfo, error) {
	if a.ctx == nil {
		return fonts.FamilyInfo{}, errors.New("no context (Wails not started)")
	}
	if a.requireUser() == nil {
		return fonts.FamilyInfo{}, errors.New("not signed in")
	}
	path, err := a.native.openFileDialog(a.ctx, application.OpenFileDialogOptions{
		Title:     "Select a TrueType font (.ttf)",
		Directory: a.userDir(),
		Filters: []application.FileFilter{
			{DisplayName: "TrueType fonts (*.ttf)", Pattern: "*.ttf"},
		},
	})
	if err != nil {
		return fonts.FamilyInfo{}, err
	}
	if path == "" {
		return fonts.FamilyInfo{}, errors.New("no file selected")
	}
	return a.fontManager().ImportFont(path)
}

// GetDefaultFont returns the document-export font family the user has
// chosen, or the catalog default when unset.
func (a *App) GetDefaultFont() (string, error) {
	d := a.requireDB()
	if d == nil {
		return fonts.DefaultFamily, nil
	}
	s, err := d.GetSettings()
	if err != nil {
		return fonts.DefaultFamily, err
	}
	if s.DefaultFont == "" {
		return fonts.DefaultFamily, nil
	}
	return s.DefaultFont, nil
}

// SetDefaultFont persists the document-export font family. The chosen
// family must be available (bundled-and-fetched or user-imported).
func (a *App) SetDefaultFont(family string) error {
	d := a.requireDB()
	if d == nil {
		return errors.New("no project open")
	}
	available := false
	for _, f := range a.fontManager().Available() {
		if f.Name == family {
			available = true
			break
		}
	}
	if !available {
		return fmt.Errorf("font %q is not available", family)
	}
	s, err := d.GetSettings()
	if err != nil {
		return err
	}
	s.DefaultFont = family
	if err := d.SaveSettings(s); err != nil {
		return err
	}
	// Apply immediately so the next export uses the new font.
	documents.UseFont(a.fontManager(), family)
	return nil
}

// ExportProjectICS writes a .ics file with the project's timeline +
// (optionally) the country's holidays to the user's exports/ folder.
// Returns the absolute path. The frontend should open the file in
// the user's default calendar app.
func (a *App) ExportProjectICS(includeHolidays bool) (string, error) {
	scope := a.heavyScope()
	d := scope.db
	u := a.requireUser()
	if d == nil || u == nil {
		return "", errors.New("not signed in or no project open")
	}
	task, err := a.startHeavy(heavyCalendarExport, 0, scope, nil, func(l memoryLimit) error {
		return l.admitCalendar(d)
	})
	if err != nil {
		return "", err
	}
	defer task.leave()
	p, err := d.GetProject()
	if err != nil {
		return "", err
	}
	store := agile.NewStore(d.Conn, p.ID)
	sprints, err := store.ListSprints()
	if err != nil {
		return "", err
	}
	deploys, err := store.ListDeployments(time.Time{})
	if err != nil {
		return "", err
	}
	milestones, err := timelineMilestones(d, p)
	if err != nil {
		return "", err
	}
	entries := timeline.Build(p, sprints, deploys, milestones)

	events := make([]export.ICalEvent, 0, len(entries))
	for _, e := range entries {
		category := string(e.Kind)
		// Distinguish the two milestone sources in the exported category,
		// matching the Timeline view's own charter/chart distinction
		// (TimelineView.svelte). Falls back to the bare "milestone" if
		// MilestoneSource is unset, same as the Timeline view's default.
		if e.Kind == timeline.KindMilestone && e.MilestoneSource != "" {
			category += "_" + e.MilestoneSource
		}
		// e.EndDate is nil for point events (ICalEvent.End's zero value
		// is its own "no end date" sentinel via IsZero()).
		var end time.Time
		if e.EndDate != nil {
			end = *e.EndDate
		}
		events = append(events, export.ICalEvent{
			// UID intentionally keeps the bare Kind, not category:
			// SourceID already differs per milestone source (e.g.
			// "charter-1-0" vs. "chart:gantt-1:task:0:ship"), so UIDs
			// stay unique without it, and changing this scheme would
			// orphan previously-imported calendar events on re-export.
			UID:         e.SourceID + "-" + string(e.Kind),
			Summary:     e.Title,
			Description: e.Description,
			Start:       e.Date,
			End:         end,
			Category:    category,
		})
	}

	spec := export.ICalSpec{
		CalendarName: p.Name,
		ProjectID:    p.ID,
		Events:       events,
	}
	if includeHolidays {
		cal := calendar.For(p.CountryCode)
		from, to := holidayWindow(p.StartDate, p.EndDate, time.Now())
		if spec, err = export.AppendHolidayEvents(spec, cal, from, to); err != nil {
			return "", err
		}
	}

	bytes := export.ICalRender(spec)
	task.leave() // the save dialog may stay open for any time

	stamp := time.Now().UTC().Format("20060102-150405")
	path, err := a.selectExportDestination(
		filepath.Join(u.DataDir, "exports"),
		fmt.Sprintf("%s-%s.ics", sanitizeFilename(p.Name), stamp),
		".ics", "Export project calendar",
	)
	if err != nil {
		return "", err
	}
	if err := writeNewPrivateExport(path, bytes); err != nil {
		return "", err
	}
	return path, nil
}

// helpers ---------------------------------------------------------

func countryCodeOrDefault(c string) string {
	if c == "" {
		return "US"
	}
	return c
}

// holidayWindow returns the days to list holidays for: the project's own.
// A blank end is a year after today or after the start, whichever is later,
// and a blank start a year before today or the end, whichever is earlier.
func holidayWindow(start, end string, now time.Time) (from, to time.Time) {
	now = calendarDay(now)
	from, hasStart := projectCalendarDay(start)
	to, hasEnd := projectCalendarDay(end)
	if !hasStart {
		from = now
		if hasEnd && to.Before(now) {
			from = to
		}
		from = from.AddDate(-1, 0, 0)
	}
	if !hasEnd {
		to = now
		if hasStart && from.After(now) {
			to = from
		}
		to = to.AddDate(1, 0, 0)
	}
	return from, to
}
