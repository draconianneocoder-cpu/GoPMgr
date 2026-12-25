// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package stats

import (
	"encoding/json"
	"fmt"
	"math"
)

// ControlDocument is the JSON shape stored in db.charts.data for a
// Control Chart. X is the sample index (often time), Y is the
// measured value. Mean / UCL / LCL can be supplied explicitly. A Mean that
// is 0 or empty is computed from the samples, and UCL and LCL that are both
// 0 or empty become mean ± 3σ (see LayoutControl).
type ControlDocument struct {
	Title  string  `json:"title,omitempty"`
	YLabel string  `json:"y_label,omitempty"`
	X      Numbers `json:"x"`
	Y      Numbers `json:"y"`
	Mean   Number  `json:"mean,omitempty"`
	UCL    Number  `json:"ucl,omitempty"`
	LCL    Number  `json:"lcl,omitempty"`
}

// ParseControl decodes the JSON blob.
func ParseControl(raw string) (ControlDocument, error) {
	if raw == "" || raw == "{}" {
		return ControlDocument{}, nil
	}
	var doc ControlDocument
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return ControlDocument{}, err
	}
	return doc, nil
}

// LayoutControl produces a single-series line chart annotated with
// horizontal lines for Mean, UCL, and LCL. Points that fall outside
// [LCL, UCL] are flagged with a red marker and an explanatory reason
// (used by the frontend to render an outlier badge).
//
// When the user hasn't supplied Mean/UCL/LCL, we compute mean and the
// standard ±3σ control limits ourselves so the chart is useful right
// after the first data entry.
//
// An empty sample is not a sample: it counts towards nothing and gets no
// flag. An empty limit beside a given one is no limit: no line, no flags.
func LayoutControl(doc ControlDocument) StatsLayout {
	mean := float64(doc.Mean)
	ucl := float64(doc.UCL)
	lcl := float64(doc.LCL)
	if empty(mean) {
		mean = 0
	}
	if (ucl == 0 || empty(ucl)) && (lcl == 0 || empty(lcl)) {
		ucl, lcl = 0, 0
	}
	// A field left at 0 is computed, as the editor says. The two limits are
	// computed together, as mean ± 3σ of the samples, and only when both
	// are 0: one limit of 0 is a real value (a count's LCL). Before, a
	// chart with only a UCL drew its mean line at 0.
	if samples := doc.Y.given(); len(samples) > 0 {
		sampleMean := computeMean(samples)
		if mean == 0 {
			mean = sampleMean
		}
		if ucl == 0 && lcl == 0 {
			sigma := computeStdDev(samples, sampleMean)
			ucl = mean + 3*sigma
			lcl = mean - 3*sigma
		}
	}

	flags := make([]PointFlag, 0)
	// Comparisons with an empty sample or limit are false.
	for i, y := range doc.Y {
		switch {
		case y > ucl:
			flags = append(flags, PointFlag{
				Series: 0,
				Point:  i,
				Color:  "#ef4444",
				Reason: fmt.Sprintf("Above UCL (%.3g)", ucl),
			})
		case y < lcl:
			flags = append(flags, PointFlag{
				Series: 0,
				Point:  i,
				Color:  "#ef4444",
				Reason: fmt.Sprintf("Below LCL (%.3g)", lcl),
			})
		}
	}

	lines := []Annotation{{Type: "horizontal_line", Value: mean, Label: "Mean", Color: "#94a3b8"}}
	if !empty(ucl) {
		lines = append(lines, Annotation{Type: "horizontal_line", Value: ucl, Label: "UCL", Color: "#ef4444", Dashed: true})
	}
	if !empty(lcl) {
		lines = append(lines, Annotation{Type: "horizontal_line", Value: lcl, Label: "LCL", Color: "#ef4444", Dashed: true})
	}

	return StatsLayout{
		Kind:       "control",
		Title:      doc.Title,
		XAxis:      AxisConfig{Type: "category"},
		YAxis:      AxisConfig{Label: doc.YLabel, Type: "linear"},
		Categories: floatsToStrings(doc.X),
		Series: []Series{
			{Name: "Measurement", Values: append([]float64{}, doc.Y...), Type: "line", Color: "#22d3ee"},
		},
		Annotations: lines,
		Flags:       flags,
	}
}

func computeMean(xs []float64) float64 {
	if len(xs) == 0 {
		return 0
	}
	var sum float64
	for _, x := range xs {
		sum += x
	}
	return sum / float64(len(xs))
}

func computeStdDev(xs []float64, mean float64) float64 {
	if len(xs) <= 1 {
		return 0
	}
	var sq float64
	for _, x := range xs {
		d := x - mean
		sq += d * d
	}
	return math.Sqrt(sq / float64(len(xs)-1))
}
