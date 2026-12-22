// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import "testing"

// Swapped memory and an unreaped leader are hard to produce on demand.
func TestParseProcessMemory(t *testing.T) {
	for name, tc := range map[string]struct {
		status string
		want   int64
		fails  bool
	}{
		"swapped": {"Name:\tworker\nState:\tS (sleeping)\nVmHWM:\t    9000 kB\nVmRSS:\t    1024 kB\nRssAnon:\t     512 kB\nVmSwap:\t       3 kB\n", 1027 * 1024, false},
		"zombie":  {"Name:\tworker\nState:\tZ (zombie)\nThreads:\t1\n", 0, false},
		// Must not pass for a worker that uses nothing.
		"no figure": {"Name:\tworker\nState:\tR (running)\nThreads:\t1\n", 0, true},
		"no number": {"State:\tR (running)\nVmRSS:\tmany kB\n", 0, true},
	} {
		if got, err := parseProcessMemory(tc.status); got != tc.want || (err != nil) != tc.fails {
			t.Errorf("%s = %d, %v; want %d, failure %v", name, got, err, tc.want, tc.fails)
		}
	}
}
