// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package users

import (
	"os"
	"path/filepath"
	"testing"

	"gopmgr/internal/privatefs/acltest"
)

// XDG_DATA_HOME can put the data folder on a drive that everyone on the
// computer can open. SQLite and the log create their files there themselves.
func TestDataFolderInAnOpenPlaceIsPrivate(t *testing.T) {
	root := acltest.OpenDir(t)
	earlier := filepath.Join(root, "ann", "projects", "earlier.gopmgr")
	if err := os.MkdirAll(filepath.Dir(earlier), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(earlier, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(root)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close() })
	later := filepath.Join(root, "ann", "projects", "later.gopmgr")
	if err := os.WriteFile(later, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{root, earlier, later, filepath.Join(root, "system.db"), filepath.Join(root, "system.db-wal")} {
		acltest.RequirePrivate(t, path)
	}
}
