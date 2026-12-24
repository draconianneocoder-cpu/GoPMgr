// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package exportfs

import (
	"path/filepath"
	"testing"

	"gopmgr/internal/privatefs/acltest"
)

// A user can save a report in a folder that everyone on the computer can open.
func TestExportsInAnOpenFolderArePrivate(t *testing.T) {
	open := acltest.OpenDir(t)
	linked := filepath.Join(open, "linked.pdf")
	if err := WriteNewPrivate(linked, []byte("report")); err != nil {
		t.Fatal(err)
	}
	copied := filepath.Join(open, "copied.pdf")
	if err := copyToNewFile(linked, copied); err != nil {
		t.Fatal(err)
	}
	acltest.RequirePrivate(t, linked)
	acltest.RequirePrivate(t, copied)
}
