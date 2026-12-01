// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sqlitedriver

import (
	"errors"
	"fmt"
	"testing"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"
)

func TestIsBusySnapshot(t *testing.T) {
	t.Parallel()
	snapshot := sqlite3.Error{Code: sqlite3.ErrBusy, ExtendedCode: sqlite3.ErrBusySnapshot}
	for name, tc := range map[string]struct {
		err  error
		want bool
	}{
		"busy snapshot":         {snapshot, true},
		"wrapped busy snapshot": {fmt.Errorf("save chart: %w", snapshot), true},
		"plain busy":            {sqlite3.Error{Code: sqlite3.ErrBusy, ExtendedCode: sqlite3.ErrBusy.Extend(0)}, false},
		"other SQLite error":    {sqlite3.Error{Code: sqlite3.ErrConstraint, ExtendedCode: sqlite3.ErrConstraintUnique}, false},
		"not a SQLite error":    {errors.New("database is locked"), false},
		"nil":                   {nil, false},
	} {
		if got := IsBusySnapshot(tc.err); got != tc.want {
			t.Errorf("%s: IsBusySnapshot = %v, want %v", name, got, tc.want)
		}
	}
}
