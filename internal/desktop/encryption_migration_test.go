// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"gopmgr/internal/db"
)

// createPlaintextProjectForMigration writes a legacy plaintext project into
// the signed-in user's own projects dir (flat layout). It must live there
// because EncryptProjectAtRest/IsProjectEncrypted now confine to that dir.
func createPlaintextProjectForMigration(t *testing.T, app *App) string {
	t.Helper()
	user := app.requireUser()
	if user == nil {
		t.Fatal("createPlaintextProjectForMigration: no signed-in user")
		return ""
	}
	projectsDir := filepath.Join(user.DataDir, "projects")
	if err := os.MkdirAll(projectsDir, 0o700); err != nil {
		t.Fatalf("mkdir projects: %v", err)
	}
	path := filepath.Join(projectsDir, "legacy.pmforge")
	legacy, err := db.InitDB(path)
	if err != nil {
		t.Fatalf("InitDB legacy: %v", err)
	}
	proj, err := legacy.UpsertProject(db.Project{
		Name:  "Legacy Plaintext",
		Owner: "alice",
	})
	if err != nil {
		t.Fatalf("UpsertProject legacy: %v", err)
	}
	if _, err := legacy.SaveChart(db.Chart{
		ProjectID: proj.ID,
		Kind:      "cpm",
		Title:     "Legacy Chart",
		Data:      `{"nodes":[],"edges":[]}`,
	}); err != nil {
		t.Fatalf("SaveChart legacy: %v", err)
	}
	if _, err := legacy.SaveDocument(db.Document{
		ProjectID: proj.ID,
		Kind:      "charter_word",
		Title:     "Legacy Charter",
		Content:   `{"summary":"keep me"}`,
	}); err != nil {
		t.Fatalf("SaveDocument legacy: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy: %v", err)
	}
	return path
}

func TestEncryptProjectAtRestRequiresWrappedRecoveryCodes(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := createPlaintextProjectForMigration(t, app)
	if _, err := app.store.IssueRecoveryCodes("alice", nil); err != nil {
		t.Fatalf("IssueRecoveryCodes legacy: %v", err)
	}

	backup, err := app.EncryptProjectAtRest(path)
	if !errors.Is(err, ErrRecoveryCodesRequireReissue) {
		t.Fatalf("EncryptProjectAtRest err = %v, want ErrRecoveryCodesRequireReissue", err)
	}
	if backup != "" {
		t.Fatalf("backup = %q, want empty on blocked migration", backup)
	}
	encrypted, err := app.IsProjectEncrypted(path)
	if err != nil {
		t.Fatalf("IsProjectEncrypted: %v", err)
	}
	if encrypted {
		t.Fatal("blocked migration encrypted the project")
	}
}

func TestEncryptProjectAtRestMigratesAfterRecoveryCodeReissue(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := createPlaintextProjectForMigration(t, app)
	if encrypted, err := app.IsProjectEncrypted(path); err != nil || encrypted {
		t.Fatalf("IsProjectEncrypted before = %v, %v; want false, nil", encrypted, err)
	}
	if _, err := app.store.IssueRecoveryCodes("alice", nil); err != nil {
		t.Fatalf("IssueRecoveryCodes legacy: %v", err)
	}
	// Replaced as App Settings does, with the current password.
	if _, err := app.PrepareRecoveryCodes("alice-password"); err != nil {
		t.Fatalf("PrepareRecoveryCodes reissue: %v", err)
	}
	if err := app.ConfirmRecoveryCodes(); err != nil {
		t.Fatalf("ConfirmRecoveryCodes reissue: %v", err)
	}

	backup, err := app.EncryptProjectAtRest(path)
	if err != nil {
		t.Fatalf("EncryptProjectAtRest: %v", err)
	}
	if backup != path+".pre-encryption.bak" {
		t.Fatalf("backup = %q, want %q", backup, path+".pre-encryption.bak")
	}
	if _, err := os.Stat(backup); err != nil {
		t.Fatalf("stat backup: %v", err)
	}
	if encrypted, err := app.IsProjectEncrypted(path); err != nil || !encrypted {
		t.Fatalf("IsProjectEncrypted after = %v, %v; want true, nil", encrypted, err)
	}

	proj, err := app.OpenProject(path)
	if err != nil {
		t.Fatalf("OpenProject migrated: %v", err)
	}
	if proj.Name != "Legacy Plaintext" || proj.Owner != "alice" {
		t.Fatalf("project = %#v, want migrated legacy project", proj)
	}
	openDB := app.requireDB()
	charts, err := storedCharts(openDB, proj.ID, "")
	if err != nil {
		t.Fatalf("storedCharts migrated: %v", err)
	}
	if len(charts) != 1 || charts[0].Title != "Legacy Chart" {
		t.Fatalf("charts = %#v, want Legacy Chart preserved", charts)
	}
	docs, err := openDB.ListDocuments(proj.ID, "")
	if err != nil {
		t.Fatalf("ListDocuments migrated: %v", err)
	}
	if len(docs) != 1 || docs[0].Title != "Legacy Charter" {
		t.Fatalf("documents = %#v, want Legacy Charter preserved", docs)
	}
}

// TestEncryptProjectAtRestStaysRefusedUntilNewCodesAreConfirmed walks the
// Project Settings path: legacy codes block encryption, preparing new codes
// changes nothing, and only confirming them lets encryption run.
func TestEncryptProjectAtRestStaysRefusedUntilNewCodesAreConfirmed(t *testing.T) {
	t.Parallel()
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("alice", "Alice", "alice-password", false); err != nil {
		t.Fatalf("CreateAccount: %v", err)
	}
	path := createPlaintextProjectForMigration(t, app)
	if _, err := app.store.IssueRecoveryCodes("alice", nil); err != nil {
		t.Fatalf("IssueRecoveryCodes legacy: %v", err)
	}
	if _, err := app.EncryptProjectAtRest(path); !errors.Is(err, ErrRecoveryCodesRequireReissue) {
		t.Fatalf("EncryptProjectAtRest with legacy codes: err = %v, want ErrRecoveryCodesRequireReissue", err)
	}

	if _, err := app.PrepareRecoveryCodes("alice-password"); err != nil {
		t.Fatalf("PrepareRecoveryCodes: %v", err)
	}
	if _, err := app.EncryptProjectAtRest(path); !errors.Is(err, ErrRecoveryCodesRequireReissue) {
		t.Fatalf("EncryptProjectAtRest with new codes prepared but not saved: err = %v, want ErrRecoveryCodesRequireReissue", err)
	}
	app.DiscardRecoveryCodes()
	if _, err := app.EncryptProjectAtRest(path); !errors.Is(err, ErrRecoveryCodesRequireReissue) {
		t.Fatalf("EncryptProjectAtRest after backing out: err = %v, want ErrRecoveryCodesRequireReissue", err)
	}
	if encrypted, err := app.IsProjectEncrypted(path); err != nil || encrypted {
		t.Fatalf("IsProjectEncrypted after refusals = %v, %v; want false", encrypted, err)
	}

	if _, err := app.PrepareRecoveryCodes("alice-password"); err != nil {
		t.Fatalf("PrepareRecoveryCodes: %v", err)
	}
	if err := app.ConfirmRecoveryCodes(); err != nil {
		t.Fatalf("ConfirmRecoveryCodes: %v", err)
	}
	if _, err := app.EncryptProjectAtRest(path); err != nil {
		t.Fatalf("EncryptProjectAtRest after confirming new codes: %v", err)
	}
	if encrypted, err := app.IsProjectEncrypted(path); err != nil || !encrypted {
		t.Fatalf("IsProjectEncrypted = %v, %v; want true", encrypted, err)
	}
}
