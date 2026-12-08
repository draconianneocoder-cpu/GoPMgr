// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package db

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var publishStrategies = map[string]func(source, destination string) error{
	"no-replace rename": publishRestoredFile,
	"hard link":         publishByLink,
	"checked rename":    publishByCheckedRename,
}

// A restore whose directory entry cannot be made durable fails and leaves
// nothing at the destination. A folder without read permission still lets
// the file be created and renamed into it, but cannot be opened to sync.
func TestRestoreArchivalBundleFailsWhenItCannotBeMadeDurable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	d := newBackupTestDB(t)
	if _, err := d.UpsertProject(Project{Name: "Durable"}); err != nil {
		t.Fatal(err)
	}
	archivePath := filepath.Join(t.TempDir(), "source.pmba")
	if err := d.CreateArchivalBundle(archivePath, nil); err != nil {
		t.Fatal(err)
	}
	folder := filepath.Join(t.TempDir(), "project")
	if err := os.Mkdir(folder, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	destPath := filepath.Join(folder, "project.gopmgr")

	_, err := RestoreArchivalBundle(archivePath, destPath)
	if err == nil || !errors.Is(err, os.ErrPermission) {
		t.Fatalf("RestoreArchivalBundle = %v, want a permission error from syncing the folder", err)
	}
	if _, err := os.Lstat(destPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restored file left behind: %v", err)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	if entries, err := os.ReadDir(folder); err != nil || len(entries) != 0 {
		t.Fatalf("folder holds %v, %v; want nothing", entries, err)
	}
}

// Encrypting a project never replaces the plaintext database before its
// backup's name is durable: when the folder cannot be synced, migration
// fails, keeps the plaintext project, and leaves no backup behind.
func TestMigratePlaintextToEncryptedRequiresADurableBackupFirst(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root ignores directory permissions")
	}
	path := newPlaintextMigrationFixture(t)
	folder := filepath.Dir(path)
	if err := os.Chmod(folder, 0o300); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })

	_, err := MigratePlaintextToEncrypted(path, testDEK(t, 0x53))
	if err == nil || !strings.Contains(err.Error(), "make plaintext backup durable") {
		t.Fatalf("MigratePlaintextToEncrypted = %v, want the backup durability error", err)
	}
	if err := os.Chmod(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	requireReadablePlaintextMigrationSource(t, path)
	if _, err := os.Stat(PlaintextBackupPath(path)); !os.IsNotExist(err) {
		t.Fatalf("backup stat = %v, want not exist", err)
	}
}
