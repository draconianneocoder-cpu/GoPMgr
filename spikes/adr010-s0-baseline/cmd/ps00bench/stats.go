// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package main

import (
	"math"
	"math/rand/v2"
	"slices"
)

// bootstrapRounds and bootstrapSeed fix the session-clustered bootstrap, so
// the same samples always give the same interval.
const (
	bootstrapRounds = 2000
	bootstrapSeed   = 20261216
)

// summarize applies the OWN-10 §3 rule to one operation's sessions. Every
// planned sample stays in the denominator: a failed, missing or timed-out
// sample counts against the completion rate. p95 is nearest rank over the
// pooled valid samples; its 95% interval resamples whole sessions with
// replacement, because samples within one session are not independent.
func summarize(sessions [][]float64, planned int) map[string]any {
	var pooled []float64
	for _, s := range sessions {
		pooled = append(pooled, s...)
	}
	out := map[string]any{
		"n_planned":       planned,
		"n_valid":         len(pooled),
		"n_failed":        planned - len(pooled),
		"completion_rate": round3(float64(len(pooled)) / float64(planned)),
		"sessions":        len(sessions),
	}
	if len(pooled) == 0 {
		return out
	}
	out["p50_ms"] = nearestRank(pooled, 0.50)
	out["p95_ms"] = nearestRank(pooled, 0.95)
	out["max_ms"] = slices.Max(pooled)
	r := rand.New(rand.NewPCG(bootstrapSeed, uint64(len(pooled))))
	estimates := make([]float64, 0, bootstrapRounds)
	for range bootstrapRounds {
		var draw []float64
		for range sessions {
			draw = append(draw, sessions[r.IntN(len(sessions))]...)
		}
		if len(draw) > 0 {
			estimates = append(estimates, nearestRank(draw, 0.95))
		}
	}
	if len(estimates) > 0 {
		out["p95_ci_low_ms"] = nearestRank(estimates, 0.025)
		out["p95_ci_high_ms"] = nearestRank(estimates, 0.975)
	}
	return out
}

// nearestRank is the smallest sample with at least q of the samples at or
// below it.
func nearestRank(v []float64, q float64) float64 {
	s := slices.Clone(v)
	slices.Sort(s)
	rank := int(math.Ceil(q * float64(len(s))))
	return s[max(rank, 1)-1]
}
