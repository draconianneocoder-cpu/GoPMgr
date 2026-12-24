// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package calendar

import (
	"testing"
	"time"
)

// TestForDefaultsToFallback: an unknown country code returns a
// usable calendar (with the universal/secular set) rather than nil.
func TestForDefaultsToFallback(t *testing.T) {
	c := For("XX") // not a real ISO code
	if c == nil {
		t.Fatal("For('XX') returned nil; should fall back to generic")
		return
	}
	if c.CountryCode != "XX" {
		t.Errorf("CountryCode: want XX, got %q", c.CountryCode)
	}
}

// TestIsWorkdayWeekend: Saturday and Sunday are non-workdays in
// every country pack we ship.
func TestIsWorkdayWeekend(t *testing.T) {
	c := For("US")
	sat := time.Date(2026, 1, 3, 12, 0, 0, 0, time.UTC) // Saturday
	if c.IsWorkday(sat) {
		t.Error("Saturday should not be a workday")
	}
	sun := time.Date(2026, 1, 4, 12, 0, 0, 0, time.UTC) // Sunday
	if c.IsWorkday(sun) {
		t.Error("Sunday should not be a workday")
	}
}

// TestUSNewYearIsHoliday: the rickar/cal/v2/us pack should mark
// January 1st as a holiday, so Thursday 2026-01-01 is not a workday.
func TestUSNewYearIsHoliday(t *testing.T) {
	c := For("US")
	d := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	if c.IsWorkday(d) {
		t.Error("US New Year's Day 2026 (a Thursday) should not be a workday")
	}
}

// TestFor_AllSupportedCountries exercises every country switch case and
// confirms New Year's Day (2026-01-01, a Thursday) is a holiday, not a
// workday, in each.
func TestFor_AllSupportedCountries(t *testing.T) {
	newYear := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	tests := []struct{ code string }{
		{"GB"},
		{"UK"}, // alias — same holiday pack as GB, distinct CountryCode
		{"CA"},
		{"DE"},
		{"FR"},
		{"AU"},
		{"BE"},
		{"NL"},
		{"JP"},
	}
	for _, tt := range tests {
		t.Run(tt.code, func(t *testing.T) {
			c := For(tt.code)
			if c == nil {
				t.Fatalf("For(%q) returned nil", tt.code)
				return
			}
			if c.CountryCode != tt.code {
				t.Errorf("CountryCode: got %q, want %q", c.CountryCode, tt.code)
			}
			if c.IsWorkday(newYear) {
				t.Errorf("For(%q): New Year's Day 2026-01-01 should be a holiday", tt.code)
			}
		})
	}
}

func TestSupportedPoliciesValidateRequestedRegions(t *testing.T) {
	tests := []struct{ country, timeZone string }{
		{"US", "America/Chicago"},
		{"GB", "Europe/London"},
		{"FR", "Europe/Paris"},
		{"DE", "Europe/Berlin"},
		{"JP", "Asia/Tokyo"},
	}
	for _, tt := range tests {
		if !ValidTimeZone(tt.country, tt.timeZone) {
			t.Errorf("%s/%s should be selectable", tt.country, tt.timeZone)
		}
	}
}

// The default must always be accepted: a project without a chosen time zone
// is stored with it. "UK" is the other name For takes for "GB".
func TestDefaultTimeZoneIsValidForEveryCountry(t *testing.T) {
	for country, want := range map[string]string{
		"US": "America/New_York", "GB": "Europe/London", "UK": "Europe/London", " uk ": "Europe/London", "ES": "UTC", "": "UTC",
	} {
		got := DefaultTimeZone(country)
		if got != want || !ValidTimeZone(country, got) {
			t.Errorf("DefaultTimeZone(%q) = %q, accepted = %t; want %q, accepted", country, got, ValidTimeZone(country, got), want)
		}
	}
	if ValidTimeZone("ES", "America/New_York") || ValidTimeZone("US", "UTC") {
		t.Error("a time zone outside the country's policy was accepted")
	}
}

func TestSupportedPoliciesReturnsIndependentTimeZoneSlices(t *testing.T) {
	policies := SupportedPolicies()
	if len(policies) == 0 || len(policies[0].TimeZones) == 0 {
		t.Fatal("SupportedPolicies returned no time zones")
	}

	policies[0].TimeZones[0] = "Etc/Unexpected"
	if got := DefaultTimeZone(policies[0].CountryCode); got == "Etc/Unexpected" {
		t.Fatal("mutating a returned policy changed the package catalogue")
	}
}

// TestHolidaysInWindow: the US July window includes Independence
// Day; an empty span includes nothing.
func TestHolidaysInWindow(t *testing.T) {
	c := For("US")
	from := time.Date(2026, 7, 1, 0, 0, 0, 0, time.UTC)
	to := time.Date(2026, 7, 7, 0, 0, 0, 0, time.UTC)
	got, err := c.HolidaysIn(from, to)
	if err != nil || len(got) == 0 {
		t.Error("US July 1–7 should include Independence Day")
	}
	// Reversing the bounds should still work — calendar.HolidaysIn
	// is documented to handle swapped from/to.
	gotRev, err := c.HolidaysIn(to, from)
	if err != nil || len(gotRev) != len(got) {
		t.Errorf("reversed bounds: want %d holidays, got %d", len(got), len(gotRev))
	}
}

// One mistyped year must not list holidays for thousands of years.
func TestHolidaysInRefusesAnUnreasonableSpan(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	c := For("US")
	if got, err := c.HolidaysIn(from, from.AddDate(200, 0, 0)); err != nil || len(got) == 0 {
		t.Errorf("200 years: %d holidays, %v; want them listed", len(got), err)
	}
	for _, to := range []time.Time{from.AddDate(200, 0, 1), from.AddDate(-1999, 0, 0)} {
		if got, err := c.HolidaysIn(from, to); err == nil || got != nil {
			t.Errorf("to %s: %d holidays, %v; want a refusal", to.Format(time.DateOnly), len(got), err)
		}
	}
}
