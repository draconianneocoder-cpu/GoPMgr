// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package exportsafe

import "testing"

func TestCellNeutralizesFormulaTriggers(t *testing.T) {
	for _, in := range []string{
		"=1+1",
		"+1+1",
		"-1+1",
		"@SUM(A1)",
		"\t=1+1",
		"\r=1+1",
		"\n=1+1",
	} {
		if got, want := Cell(in), "'"+in; got != want {
			t.Errorf("Cell(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestCellLeavesSafeValuesUnchanged(t *testing.T) {
	for _, in := range []string{
		"",
		"Project Alpha",
		"123 Main St",
		"already 'quoted",
		"a=b later",
	} {
		if got := Cell(in); got != in {
			t.Errorf("Cell(%q) = %q, want unchanged", in, got)
		}
	}
}
