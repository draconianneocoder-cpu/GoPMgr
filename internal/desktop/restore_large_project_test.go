// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package desktop

import (
	"archive/zip"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"gopmgr/internal/db"
)

// The fixture holds a live encrypted database, its backup and the restored
// database at once. Run on a disk with at least 6 GiB free.
func TestRestoreLargeEncryptedProject(t *testing.T) {
	if os.Getenv("GOPMGR_TEST_LARGE_RESTORE") != "1" {
		t.Skip("set GOPMGR_TEST_LARGE_RESTORE=1 to run the large encrypted restore")
	}
	app := newEncryptionProjectTestApp(t)
	if _, err := app.CreateAccount("ada", "Ada", "ada-strong-password", false); err != nil {
		t.Fatal(err)
	}
	acceptNoRecoveryCodes(t, app)
	session := app.currentSession()
	key, err := app.sessionDEK(session)
	if err != nil {
		t.Fatal(err)
	}
	defer zeroBytes(key)

	dir := t.TempDir()
	src, err := db.InitEncryptedDB(filepath.Join(dir, "source.gopmgr"), key)
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	project, err := src.UpsertProject(db.Project{Name: "Large recovery fixture"})
	if err != nil {
		t.Fatal(err)
	}
	chart := db.Chart{ProjectID: project.ID, Kind: "cpm", Title: "Original"}
	notes := strings.Repeat("x", 16<<20)
	payload := func(label string) string {
		return fmt.Sprintf(`{"nodes":[{"id":"task-1","label":"%s","duration":4,"note":"%s"}],"edges":[]}`, label, notes)
	}
	wantData := payload("Revision 36")
	for revision := 1; revision <= 36; revision++ {
		chart.Title = fmt.Sprintf("Revision %d", revision)
		chart.Data = payload(chart.Title)
		chart, err = src.SaveChart(chart)
		if err != nil {
			t.Fatalf("save revision %d: %v", revision, err)
		}
	}

	archive := filepath.Join(dir, "backup.pmba")
	if err := src.CreateArchivalBundle(archive, nil); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.OpenReader(archive)
	if err != nil {
		t.Fatal(err)
	}
	var snapshotSize uint64
	for _, entry := range zr.File {
		if entry.Name == "project.gopmgr" {
			snapshotSize = entry.UncompressedSize64
			break
		}
	}
	if err := zr.Close(); err != nil {
		t.Fatal(err)
	}
	if snapshotSize <= 1<<30 {
		t.Fatalf("fixture snapshot = %d bytes, want over 1 GiB", snapshotSize)
	}

	restored, err := app.restoreProjectArchiveFrom(archive, session)
	if err != nil {
		entries, readErr := os.ReadDir(filepath.Join(session.user.DataDir, "projects"))
		if readErr != nil || len(entries) != 0 {
			t.Errorf("failed restore left project entries %v, listing error %v", entries, readErr)
		}
		t.Fatalf("restore %d-byte snapshot: %v", snapshotSize, err)
	}
	if restored.Name != "Large recovery fixture (restored)" {
		t.Fatalf("restored project name = %q", restored.Name)
	}
	listed, err := app.ListProjects()
	if err != nil || len(listed) != 1 || listed[0].Path != restored.Path || listed[0].Name != restored.Name {
		t.Fatalf("project picker listing = %v, error %v", listed, err)
	}
	encrypted, err := db.IsEncryptedFile(restored.Path)
	if err != nil || !encrypted {
		t.Fatalf("restored project encryption = %v, error %v", encrypted, err)
	}
	opened, err := app.OpenProject(restored.Path)
	if err != nil {
		t.Fatal(err)
	}
	if opened.ID != project.ID {
		t.Fatalf("restored project ID = %q, want %q", opened.ID, project.ID)
	}
	got, err := app.GetChart(chart.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.Title != "Revision 36" || got.Version != 36 || got.Data != wantData {
		t.Fatalf("restored chart differs: title %q, version %d, data match %v", got.Title, got.Version, got.Data == wantData)
	}
	t.Logf("restored and opened %d-byte encrypted snapshot", snapshotSize)
}
