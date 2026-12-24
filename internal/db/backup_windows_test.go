// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package db

import (
	"path/filepath"
	"testing"

	"gopmgr/internal/privatefs/acltest"
)

// The archive is made in a private folder and then moved out of it.
func TestBackupInAnOpenFolderIsPrivate(t *testing.T) {
	d := newBackupTestDB(t)
	path := filepath.Join(acltest.OpenDir(t), "project.pmba")
	if err := d.CreateArchivalBundle(path, nil); err != nil {
		t.Fatal(err)
	}
	acltest.RequirePrivate(t, path)
}
