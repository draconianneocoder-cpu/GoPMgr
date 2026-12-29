// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"fmt"

	"gopmgr/internal/db"
)

// A chart is saved from its editor in one call, and Wails refuses a call of
// more than maxCallBytes (maxAssembledBytes in its transport_http.go). What
// GoPMgr itself stores is not limited by that, so it could make a chart that
// opens and can never be saved again (MI-4). The owner's largest chart is what
// one save can send (docs/review/heavy-work-memory-owner-decision-2026-12-28.md).
//
// maxMadeChartBytes keeps 1 MiB of the call for edits, and for the rest of the
// call, which is under 1 KiB. That room is an engineering choice.
const (
	maxCallBytes      = 64 << 20
	maxMadeChartBytes = maxCallBytes - 1<<20
)

// callTextBytes is how many bytes a text takes in a call from the window,
// which writes it as JSON.stringify does. A chart's data is JSON already, so
// each of its quotes is escaped here a second time.
func callTextBytes(s string) int {
	n := len(s) + 2
	for i := range len(s) {
		switch c := s[i]; {
		case c == '"', c == '\\', c == '\b', c == '\t', c == '\n', c == '\f', c == '\r':
			n++
		case c < 0x20:
			n += 5 // \u001f
		}
	}
	return n
}

// chartCallBytes is about what a save of the chart sends. Go writes <, > and &
// in stored data as \u003c and so on and the window does not, so a chart that
// an editor has saved can take less, not more.
func chartCallBytes(c db.Chart) int {
	return callTextBytes(c.Title) + callTextBytes(c.Data) + callTextBytes(c.Config)
}

// admitMadeChart refuses to store a chart that a task made or changed if its
// editor could then not save it. before is what the chart took until now, 0
// for a new one: a chart that is already past the call's size is not refused,
// because the task takes nothing from it.
func admitMadeChart(kind heavyKind, before int, made db.Chart) error {
	size := chartCallBytes(made)
	if size <= maxMadeChartBytes || size <= before || before > maxCallBytes {
		return nil
	}
	const mb = 1_000_000
	text := heavyRefusal[kind]
	return fmt.Errorf("%s: saving the chart would send about %d MB, more than the %d MB GoPMgr allows, so it could not be saved after an edit. %s",
		text.outcome, size/mb+1, maxMadeChartBytes/mb, text.advice)
}
