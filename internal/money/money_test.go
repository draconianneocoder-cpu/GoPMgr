// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package money

import (
	"errors"
	"math"
	"math/big"
	"testing"
)

func TestParseAndFormatDecimal(t *testing.T) {
	for _, minorUnits := range []int64{math.MinInt64, -9_900, -1, 0, 1, 12_345, 150_000, math.MaxInt64 - 7, math.MaxInt64} {
		amount := Amount{MinorUnits: minorUnits}
		for _, formatted := range []string{amount.Decimal(), amount.DecimalFor("JPY")} {
			parsed, err := ParseDecimal(formatted)
			if err != nil || parsed != amount {
				t.Fatalf("ParseDecimal(%q) for %d = %+v, %v; want %+v, nil", formatted, minorUnits, parsed, err, amount)
			}
		}
	}

	for input, want := range map[string]int64{"7": 700, "12.5": 1_250, "-12.5": -1_250, "12.05": 1_205} {
		if got, err := ParseDecimal(input); err != nil || got.MinorUnits != want {
			t.Errorf("ParseDecimal(%q) = %d, %v; want %d, nil", input, got.MinorUnits, err, want)
		}
	}

	for _, input := range []string{
		"", " 1", "1 ", "+1", "01", "01.00", "1.", ".1", "1.234",
		"1e2", "1,000", "-0", "-0.00", "92233720368547758.08",
	} {
		if _, err := ParseDecimal(input); err == nil {
			t.Errorf("ParseDecimal(%q) accepted invalid input", input)
		}
	}

	// Whole-yen amounts omit ".00"; fractional yen and two-decimal currencies keep two digits (ADR-009).
	for _, c := range []struct {
		minor    int64
		currency string
		want     string
	}{
		{150_000, "JPY", "1500"},
		{150_000, " jpy ", "1500"},
		{-150_000, "JPY", "-1500"},
		{0, "JPY", "0"},
		{12_345, "JPY", "123.45"},
		{-5, "JPY", "-0.05"},
		{math.MinInt64, "JPY", "-92233720368547758.08"},
		{150_000, "USD", "1500.00"},
		{150_000, "EUR", "1500.00"},
		{150_000, "", "1500.00"},
	} {
		if got := (Amount{MinorUnits: c.minor}).DecimalFor(c.currency); got != c.want {
			t.Errorf("DecimalFor(%d, %q) = %q, want %q", c.minor, c.currency, got, c.want)
		}
	}
	for _, code := range []string{"USD", "EUR", "GBP", "CAD", "AUD", "CHF"} {
		if WholeUnitCurrency(code) {
			t.Errorf("WholeUnitCurrency(%q) = true, want false", code)
		}
	}
}

func TestFromMajorFloatAndMajorFloat(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   float64
		want int64
	}{
		{"whole dollars", 42, 4200},
		{"positive half-cent rounds away from zero", 10.235, 1024},
		{"negative half-cent rounds away from zero", -7.255, -726},
		{"NaN becomes zero", math.NaN(), 0},
		{"+Inf becomes zero", math.Inf(1), 0},
		{"-Inf becomes zero", math.Inf(-1), 0},
		{"positive overflow saturates to MaxInt64", 1e18, math.MaxInt64},
		{"negative overflow saturates to MinInt64", -1e18, math.MinInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := FromMajorFloat(tc.in).MinorUnits; got != tc.want {
				t.Fatalf("FromMajorFloat(%v).MinorUnits = %d, want %d", tc.in, got, tc.want)
			}
		})
	}

	for _, major := range []float64{0, 12.34, -7.25, 1000000.01, 0.01, -0.01} {
		minor := FromMajorFloat(major).MinorUnits
		if roundTripped := FromMajorFloat((Amount{MinorUnits: minor}).MajorFloat()).MinorUnits; roundTripped != minor {
			t.Errorf("FromMajorFloat(%v).MajorFloat() round-trip = %d, want %d", major, roundTripped, minor)
		}
	}
}

func TestCheckedAddSubAccumulatorAndPositive(t *testing.T) {
	charge := Amount{MinorUnits: 1000}
	refund := Amount{MinorUnits: -2500}
	if sum, err := charge.Add(refund); err != nil || sum.MinorUnits != -1500 {
		t.Fatalf("1000 + (-2500) = %d, %v; want -1500, nil", sum.MinorUnits, err)
	}
	if diff, err := charge.Sub(refund); err != nil || diff.MinorUnits != 3500 {
		t.Fatalf("1000 - (-2500) = %d, %v; want 3500, nil", diff.MinorUnits, err)
	}

	for _, tt := range []struct {
		name string
		fn   func() (Amount, error)
	}{
		{"add positive", func() (Amount, error) { return Amount{MinorUnits: math.MaxInt64}.Add(Amount{MinorUnits: 1}) }},
		{"add negative", func() (Amount, error) { return Amount{MinorUnits: math.MinInt64}.Add(Amount{MinorUnits: -1}) }},
		{"subtract negative", func() (Amount, error) { return Amount{MinorUnits: math.MaxInt64}.Sub(Amount{MinorUnits: -1}) }},
		{"subtract MinInt64", func() (Amount, error) { return Amount{}.Sub(Amount{MinorUnits: math.MinInt64}) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if _, err := tt.fn(); !errors.Is(err, ErrOverflow) {
				t.Fatalf("error = %v, want ErrOverflow", err)
			}
		})
	}

	for _, amounts := range [][]Amount{
		{{MinorUnits: math.MaxInt64}, {MinorUnits: 1}, {MinorUnits: -1}},
		{{MinorUnits: 1}, {MinorUnits: -1}, {MinorUnits: math.MaxInt64}},
		{{MinorUnits: -1}, {MinorUnits: math.MaxInt64}, {MinorUnits: 1}},
	} {
		var total Accumulator
		for _, a := range amounts {
			total.Add(a)
		}
		if got, err := total.Amount(); err != nil || got.MinorUnits != math.MaxInt64 {
			t.Fatalf("Accumulator(%v) = %d, %v; want %d, nil", amounts, got.MinorUnits, err, int64(math.MaxInt64))
		}
	}

	for _, tc := range []struct {
		minor int64
		want  bool
	}{{-100, false}, {0, false}, {100, true}} {
		if got := (Amount{MinorUnits: tc.minor}).Positive(); got != tc.want {
			t.Errorf("Amount{%d}.Positive() = %v, want %v", tc.minor, got, tc.want)
		}
	}
}

func TestRateTimesQuantityAndRoundingBounds(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rate     int64
		quantity float64
		want     int64
	}{
		{"positive half-cent tie rounds away from zero", 3333, 1.5, 5000},
		{"negative half-cent tie rounds away from zero", -3333, 1.5, -5000},
		{"repeating fraction", 1000, 1.0 / 3.0, 333},
		{"zero rate", 0, 1.5, 0},
		{"zero quantity", 3333, 0, 0},
		{"negative quantity", 3333, -1, 0},
		{"NaN quantity", 3333, math.NaN(), 0},
		{"Inf quantity", 3333, math.Inf(1), 0},
		{"exact MaxInt64", math.MaxInt64, 1, math.MaxInt64},
		{"exact MinInt64", math.MinInt64, 1, math.MinInt64},
		{"positive overflow saturates", math.MaxInt64, 2, math.MaxInt64},
		{"negative overflow saturates", math.MinInt64, 2, math.MinInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := RateTimesQuantity(Amount{MinorUnits: tc.rate}, tc.quantity).MinorUnits; got != tc.want {
				t.Fatalf("RateTimesQuantity(%d, %v) = %d, want %d", tc.rate, tc.quantity, got, tc.want)
			}
		})
	}

	// Half-unit ties adjacent to int64 bounds cannot be expressed via float64's
	// 53-bit mantissa; verify roundRat rounds before clamping at both endpoints.
	two := big.NewInt(2)
	for _, tc := range []struct {
		name string
		num  *big.Int
		want int64
	}{
		{"MaxInt64 - 0.5 rounds to MaxInt64", new(big.Int).Sub(new(big.Int).Mul(big.NewInt(math.MaxInt64), two), big.NewInt(1)), math.MaxInt64},
		{"MaxInt64 + 0.5 clamps to MaxInt64", new(big.Int).Add(new(big.Int).Mul(big.NewInt(math.MaxInt64), two), big.NewInt(1)), math.MaxInt64},
		{"MinInt64 + 0.5 rounds to MinInt64", new(big.Int).Add(new(big.Int).Mul(big.NewInt(math.MinInt64), two), big.NewInt(1)), math.MinInt64},
		{"MinInt64 - 0.5 clamps to MinInt64", new(big.Int).Sub(new(big.Int).Mul(big.NewInt(math.MinInt64), two), big.NewInt(1)), math.MinInt64},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := roundRat(new(big.Rat).SetFrac(tc.num, two)); got != tc.want {
				t.Fatalf("roundRat(%s/2) = %d, want %d", tc.num, got, tc.want)
			}
		})
	}
}

func TestScaleByRatioChecked(t *testing.T) {
	for _, tc := range []struct {
		name            string
		amount, num, de int64
		want            int64
		wantErr         error
	}{
		{"EAC whole-number ratio", 10_000, 6_000, 3_000, 20_000, nil},
		{"repeating-decimal ratio rounds to nearest cent", 1_000, 1, 3, 333, nil},
		{"ratio greater than one", 500, 7, 2, 1_750, nil},
		{"zero amount", 0, 5, 10, 0, nil},
		{"zero numerator", 1_000, 0, 10, 0, nil},
		{"zero denominator does not panic", 1_000, 5, 0, 0, nil},
		{"exact MaxInt64", math.MaxInt64, 1, 1, math.MaxInt64, nil},
		{"exact MinInt64", math.MinInt64, 1, 1, math.MinInt64, nil},
		{"positive overflow", math.MaxInt64, 2, 1, 0, ErrOverflow},
		{"negative overflow", math.MinInt64, 2, 1, 0, ErrOverflow},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := ScaleByRatioChecked(Amount{MinorUnits: tc.amount}, tc.num, tc.de)
			if !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && got.MinorUnits != tc.want) {
				t.Fatalf("ScaleByRatioChecked(%d, %d, %d) = %d, %v; want %d, %v",
					tc.amount, tc.num, tc.de, got.MinorUnits, err, tc.want, tc.wantErr)
			}
		})
	}
}
