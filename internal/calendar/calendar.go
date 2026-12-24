// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package calendar is a thin wrapper around github.com/rickar/cal/v2
// that exposes the holiday lookup GoPMgr needs (timeline markers,
// working-day skipping in iCal export) without leaking the rickar
// API surface into other packages.
//
// Why a wrapper
//
//   - rickar/cal needs per-country imports (cal/v2/us, cal/v2/gb, ...)
//     that resolve to its various holiday packs. Funneling them
//     through one factory lets GoPMgr map ISO country codes to
//     rickar packs in one place.
//   - The wrapper API is stdlib-time-only, so callers don't import
//     rickar transitively.
package calendar

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/rickar/cal/v2"
	"github.com/rickar/cal/v2/aa" // generic / business-day defaults
	"github.com/rickar/cal/v2/au"
	"github.com/rickar/cal/v2/be"
	"github.com/rickar/cal/v2/ca"
	"github.com/rickar/cal/v2/de"
	"github.com/rickar/cal/v2/fr"
	"github.com/rickar/cal/v2/gb"
	"github.com/rickar/cal/v2/jp"
	"github.com/rickar/cal/v2/nl"
	"github.com/rickar/cal/v2/us"
)

// Calendar is the GoPMgr-facing handle. Construct one per project
// via For(countryCode); reuse it for as many queries as needed —
// rickar/cal is safe for read-only reuse.
type Calendar struct {
	bc          *cal.BusinessCalendar
	CountryCode string
}

// Policy is a supported jurisdictional business-calendar policy and its
// selectable IANA time zones. These initial policies cover the United States,
// Western European countries, and Japan requested for schedule and time-series
// reporting. CountryCode remains the calendar key stored on a project.
type Policy struct {
	CountryCode string   `json:"country_code"`
	Name        string   `json:"name"`
	TimeZones   []string `json:"time_zones"`
}

var supportedPolicies = []Policy{
	{CountryCode: "US", Name: "United States", TimeZones: []string{"America/New_York", "America/Chicago", "America/Denver", "America/Los_Angeles"}},
	{CountryCode: "CA", Name: "Canada", TimeZones: []string{"America/Toronto", "America/Vancouver"}},
	{CountryCode: "GB", Name: "United Kingdom", TimeZones: []string{"Europe/London"}},
	{CountryCode: "FR", Name: "France", TimeZones: []string{"Europe/Paris"}},
	{CountryCode: "DE", Name: "Germany", TimeZones: []string{"Europe/Berlin"}},
	{CountryCode: "BE", Name: "Belgium", TimeZones: []string{"Europe/Brussels"}},
	{CountryCode: "NL", Name: "Netherlands", TimeZones: []string{"Europe/Amsterdam"}},
	{CountryCode: "JP", Name: "Japan", TimeZones: []string{"Asia/Tokyo"}},
	{CountryCode: "AU", Name: "Australia", TimeZones: []string{"Australia/Sydney"}},
}

func SupportedPolicies() []Policy {
	out := make([]Policy, len(supportedPolicies))
	for i, policy := range supportedPolicies {
		out[i] = policy
		// Callers receive an ownership-safe catalogue. A shallow struct copy
		// would still expose the package-level TimeZones backing arrays.
		out[i].TimeZones = append([]string(nil), policy.TimeZones...)
	}
	return out
}

// policyFor finds the policy for a country code. For accepts "UK" for "GB",
// so the time zones do too.
func policyFor(countryCode string) (Policy, bool) {
	code := strings.ToUpper(strings.TrimSpace(countryCode))
	if code == "UK" {
		code = "GB"
	}
	for _, policy := range supportedPolicies {
		if policy.CountryCode == code {
			return policy, true
		}
	}
	return Policy{}, false
}

// DefaultTimeZone returns the first time zone of the country's policy, or
// UTC for a country without one.
func DefaultTimeZone(countryCode string) string {
	if policy, ok := policyFor(countryCode); ok {
		return policy.TimeZones[0]
	}
	return "UTC"
}

func ValidTimeZone(countryCode, timeZone string) bool {
	if timeZone == "" {
		return true
	}
	policy, ok := policyFor(countryCode)
	if !ok {
		return timeZone == "UTC"
	}
	return slices.Contains(policy.TimeZones, timeZone)
}

// For returns a Calendar populated with the holiday list for the
// given ISO 3166-1 alpha-2 country code. Unknown codes fall back to
// the generic / weekend-only calendar so the rest of GoPMgr keeps
// working in an unsupported region.
func For(countryCode string) *Calendar {
	bc := cal.NewBusinessCalendar()
	// Default workweek (Mon–Fri 09:00–17:00) is set by cal v2's
	// constructor; no extra config needed.

	code := strings.ToUpper(strings.TrimSpace(countryCode))
	switch code {
	case "US":
		bc.AddHoliday(us.Holidays...)
	case "GB", "UK":
		bc.AddHoliday(gb.Holidays...)
	case "CA":
		bc.AddHoliday(ca.Holidays...)
	case "DE":
		bc.AddHoliday(de.Holidays...)
	case "FR":
		bc.AddHoliday(fr.Holidays...)
	case "AU":
		bc.AddHoliday(au.HolidaysNSW...)
	case "BE":
		bc.AddHoliday(be.Holidays...)
	case "NL":
		bc.AddHoliday(nl.Holidays...)
	case "JP":
		bc.AddHoliday(jp.Holidays...)
	default:
		bc.AddHoliday(
			aa.NewYear,
			aa.GoodFriday,
			aa.Easter,
			aa.EasterMonday,
			aa.WorkersDay,
			aa.ChristmasDay,
			aa.ChristmasDay2,
		)
	}
	return &Calendar{bc: bc, CountryCode: code}
}

// IsWorkday reports whether t is a normal working day (workweek and
// not a holiday).
func (c *Calendar) IsWorkday(t time.Time) bool {
	return c.bc.IsWorkday(t)
}

const maxHolidayYears = 200

// HolidayEvent is one public holiday.
type HolidayEvent struct {
	Date time.Time `json:"date"`
	Name string    `json:"name"`
}

// HolidaysIn returns every (actual or observed) holiday between from
// and to inclusive, ordered ascending. Used by the Timeline view to
// overlay holiday markers and by the iCal exporter when a project
// option asks for holidays to be included.
//
// It walks the range one day at a time and asks
// BusinessCalendar.IsHoliday for the underlying Holiday struct so we
// can surface its name. The implementation is O(days) which is fine
// for the project-scale ranges (typically < 730 days). It refuses a range
// over maxHolidayYears, which only a mistyped date produces.
func (c *Calendar) HolidaysIn(from, to time.Time) ([]HolidayEvent, error) {
	if to.Before(from) {
		from, to = to, from
	}
	if to.After(from.AddDate(maxHolidayYears, 0, 0)) {
		return nil, fmt.Errorf("holidays from %s to %s: more than %d years; check the project's dates",
			from.Format(time.DateOnly), to.Format(time.DateOnly), maxHolidayYears)
	}
	out := []HolidayEvent{}
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		actual, observed, h := c.bc.IsHoliday(d)
		if (actual || observed) && h != nil {
			out = append(out, HolidayEvent{Date: d, Name: h.Name})
		}
	}
	return out, nil
}
