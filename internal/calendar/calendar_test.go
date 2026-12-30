// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package calendar

import (
	"testing"
	"time"
)

func TestForCountriesWeekendsAndFallback(t *testing.T) {
	newYear := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)  // Thursday
	weekday := time.Date(2026, 1, 6, 12, 0, 0, 0, time.UTC) // Tuesday
	sat := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC)
	sun := time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC)

	// The fallback also has New Year's Day, so each country needs a weekday
	// holiday of its own to show that its pack is loaded.
	ownHolidays := map[string]time.Time{
		"US": time.Date(2026, 11, 26, 12, 0, 0, 0, time.UTC), // Thanksgiving
		"GB": time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC),  // Summer bank holiday
		"UK": time.Date(2026, 8, 31, 12, 0, 0, 0, time.UTC),
		"CA": time.Date(2026, 7, 1, 12, 0, 0, 0, time.UTC),  // Canada Day
		"DE": time.Date(2025, 10, 3, 12, 0, 0, 0, time.UTC), // German Unity Day
		"FR": time.Date(2026, 7, 14, 12, 0, 0, 0, time.UTC), // Bastille Day
		"AU": time.Date(2026, 1, 26, 12, 0, 0, 0, time.UTC), // Australia Day
		"BE": time.Date(2026, 7, 21, 12, 0, 0, 0, time.UTC), // Belgian National Day
		"NL": time.Date(2026, 4, 27, 12, 0, 0, 0, time.UTC), // King's Day
		"JP": time.Date(2026, 2, 11, 12, 0, 0, 0, time.UTC), // National Foundation Day
	}

	for _, code := range []string{"US", "GB", "UK", "CA", "DE", "FR", "AU", "BE", "NL", "JP", "XX"} {
		t.Run(code, func(t *testing.T) {
			c := For(code)
			if c == nil || c.CountryCode != code {
				t.Fatalf("For(%q) = %+v, want CountryCode %q", code, c, code)
			}
			if c.IsWorkday(newYear) {
				t.Errorf("For(%q): New Year's Day 2026-01-01 should be a holiday", code)
			}
			if c.IsWorkday(sat) || c.IsWorkday(sun) {
				t.Errorf("For(%q): Saturday/Sunday must not be workdays", code)
			}
			if !c.IsWorkday(weekday) {
				t.Errorf("For(%q): 2026-01-06 should be a workday", code)
			}
			for country, day := range ownHolidays {
				if country == code && c.IsWorkday(day) {
					t.Errorf("For(%q): its own holiday %s should not be a workday", code, day.Format(time.DateOnly))
				}
				if code == "XX" && !c.IsWorkday(day) {
					t.Errorf("fallback: %s is a holiday of %s only", day.Format(time.DateOnly), country)
				}
			}
		})
	}
}

func TestTimeZoneDefaultsValidationAndDefensiveCopy(t *testing.T) {
	for country, want := range map[string]string{
		"US":   "America/New_York",
		"GB":   "Europe/London",
		"UK":   "Europe/London",
		" uk ": "Europe/London",
		"FR":   "Europe/Paris",
		"DE":   "Europe/Berlin",
		"JP":   "Asia/Tokyo",
		"ES":   "UTC",
		"":     "UTC",
	} {
		got := DefaultTimeZone(country)
		if got != want || !ValidTimeZone(country, got) || !ValidTimeZone(country, "") {
			t.Errorf("DefaultTimeZone(%q) = %q, valid=%t; want %q, valid", country, got, ValidTimeZone(country, got), want)
		}
	}
	if !ValidTimeZone("US", "America/Chicago") {
		t.Error("US/America/Chicago secondary policy zone should be valid")
	}
	if ValidTimeZone("ES", "America/New_York") || ValidTimeZone("US", "UTC") {
		t.Error("cross-country or unlisted time zone was accepted")
	}

	policies := SupportedPolicies()
	if len(policies) == 0 || len(policies[0].TimeZones) == 0 {
		t.Fatal("SupportedPolicies returned no time zones")
	}
	policies[0].TimeZones[0] = "Etc/Unexpected"
	if got := DefaultTimeZone(policies[0].CountryCode); got == "Etc/Unexpected" {
		t.Fatal("mutating a returned policy changed the package catalogue")
	}
}

func TestHolidaysInWindowAndSpanLimit(t *testing.T) {
	c := For("US")
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 7, 7, 0, 0, 0, 0, time.UTC)
	got, err := c.HolidaysIn(from, to)
	if err != nil || len(got) == 0 {
		t.Fatalf("US July 1-7 holidays = %v, %v; want Independence Day included", got, err)
	}
	if gotRev, err := c.HolidaysIn(to, from); err != nil || len(gotRev) != len(got) {
		t.Errorf("reversed bounds = %d holidays, %v; want %d", len(gotRev), err, len(got))
	}

	base := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if maxSpan, err := c.HolidaysIn(base, base.AddDate(200, 0, 0)); err != nil || len(maxSpan) == 0 {
		t.Errorf("200-year boundary = %d holidays, %v; want accepted", len(maxSpan), err)
	}
	for _, over := range []time.Time{base.AddDate(200, 0, 1), base.AddDate(-1999, 0, 0)} {
		if bad, err := c.HolidaysIn(base, over); err == nil || bad != nil {
			t.Errorf("span to %s = %d holidays, %v; want error", over.Format(time.DateOnly), len(bad), err)
		}
	}
}
