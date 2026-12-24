// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func newBackupTestDB(t *testing.T) *Database {
	t.Helper()
	d, err := InitDB(filepath.Join(t.TempDir(), "backup.pmforge"))
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})
	return d
}

func TestCreateSnapshotAcceptsQuotedTargetPath(t *testing.T) {
	d := newBackupTestDB(t)
	snapshotPath := filepath.Join(t.TempDir(), "audit's snapshot.pmforge")

	if err := d.CreateSnapshot(snapshotPath); err != nil {
		t.Fatalf("CreateSnapshot with quoted path: %v", err)
	}

	if _, err := os.Stat(snapshotPath); err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}
}

func TestInitDBCreatesPrivateDatabaseFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	dbPath := filepath.Join(t.TempDir(), "private.pmforge")
	d, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("database mode = %o, want 600", mode)
	}
}

func TestInitDBTightensExistingDatabaseFile(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has no POSIX permission bits; a file takes its folder's access list")
	}
	dbPath := filepath.Join(t.TempDir(), "existing.pmforge")
	if err := os.WriteFile(dbPath, nil, 0o644); err != nil {
		t.Fatalf("write existing db file: %v", err)
	}

	d, err := InitDB(dbPath)
	if err != nil {
		t.Fatalf("InitDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})

	info, err := os.Stat(dbPath)
	if err != nil {
		t.Fatalf("stat database: %v", err)
	}
	if mode := info.Mode().Perm(); mode != 0o600 {
		t.Fatalf("database mode = %o, want 600", mode)
	}
}

func TestCreateArchivalBundleAcceptsQuotedDestination(t *testing.T) {
	d := newBackupTestDB(t)
	destPath := filepath.Join(t.TempDir(), "owner's archive.pmba")

	if err := d.CreateArchivalBundle(destPath, nil); err != nil {
		t.Fatalf("CreateArchivalBundle with quoted path: %v", err)
	}

	info, err := os.Stat(destPath)
	if err != nil {
		t.Fatalf("stat archive: %v", err)
	}
	if mode := info.Mode().Perm(); runtime.GOOS != "windows" && mode != 0o600 {
		t.Fatalf("archive mode = %o, want 600", mode)
	}

	zr, err := zip.OpenReader(destPath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	defer zr.Close()

	// "project.gopmgr" is asserted as a literal, not derived from a
	// constant, because it is a persistence boundary: every .pmba archive
	// this build produces has an entry with exactly this name, and
	// RestoreArchivalBundle (backup_restore.go) looks it up by this same
	// literal for schema_version 2. If a future rebrand or refactor renamed
	// it in lockstep on both sides, a round-trip create+restore test would
	// still pass — only pinning the on-disk name here catches that. Renamed
	// 2026-08-04 from "project.pmforge" (schema_version 1); see
	// TestRestoreArchivalBundleReadsSchemaVersion1Archive below for proof
	// that old-format archives still restore.
	wantEntries := map[string]bool{
		"project.gopmgr": false,
		"manifest.json":  false,
	}
	for _, f := range zr.File {
		if _, ok := wantEntries[f.Name]; ok {
			wantEntries[f.Name] = true
		}
	}
	for name, found := range wantEntries {
		if !found {
			t.Fatalf("archive missing %s", name)
		}
	}
}

func TestRestoreArchivalBundleValidatesAndPublishesProjectOnly(t *testing.T) {
	d := newBackupTestDB(t)
	project, err := d.UpsertProject(Project{Name: "Restore Source"})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	archivePath := filepath.Join(t.TempDir(), "source.pmba")
	if err := d.CreateArchivalBundle(archivePath, nil); err != nil {
		t.Fatalf("CreateArchivalBundle: %v", err)
	}
	destPath := filepath.Join(t.TempDir(), "restored.pmforge")
	manifest, err := RestoreArchivalBundle(archivePath, destPath)
	if err != nil {
		t.Fatalf("RestoreArchivalBundle: %v", err)
	}
	if manifest.SchemaVersion != 2 || manifest.DatabaseID != project.ID {
		t.Fatalf("manifest = %#v, want schema 2 and database %q", manifest, project.ID)
	}
	restored, err := InitDB(destPath)
	if err != nil {
		t.Fatalf("InitDB restored project: %v", err)
	}
	defer restored.Close()
	got, err := restored.GetProject()
	if err != nil || got.ID != project.ID {
		t.Fatalf("restored project = %#v, err %v", got, err)
	}
}

func TestRestoreArchivalBundleRejectsTraversalEntry(t *testing.T) {
	archivePath := filepath.Join(t.TempDir(), "unsafe.pmba")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for name, body := range map[string]string{
		"../outside":      "bad",
		"project.pmforge": "db",
		"manifest.json":   string(mustJSON(t, BackupManifest{SchemaVersion: 1})),
	} {
		w, createErr := zw.Create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := w.Write([]byte(body)); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	_, err = RestoreArchivalBundle(archivePath, filepath.Join(t.TempDir(), "restored.pmforge"))
	if err == nil || !strings.Contains(err.Error(), "unsafe entry") {
		t.Fatalf("RestoreArchivalBundle error = %v, want unsafe entry", err)
	}
}

// TestRestoreArchivalBundleReadsSchemaVersion1Archive proves the dual-read
// compatibility RestoreArchivalBundle claims for pre-2026-08-04 archives.
// CreateArchivalBundle only ever writes the current (schema_version 2,
// "project.gopmgr") format now, so a round-trip create+restore test can
// never exercise the schema_version 1 ("project.pmforge") path — this hand-
// builds a v1 archive byte-for-byte the way a pre-rename release did, using
// the same zip-plus-manifest shape TestRestoreArchivalBundleRejectsTraversalEntry
// uses, but with a correct SHA-256 digest so it passes the integrity check
// and actually restores. If the v1 compatibility branch in
// RestoreArchivalBundle/schemaProjectEntry were ever deleted, this test
// fails — verified by temporarily deleting it and confirming the failure.
func TestRestoreArchivalBundleReadsSchemaVersion1Archive(t *testing.T) {
	const projectBytes = "legacy pre-rename project bytes"
	sum := sha256.Sum256([]byte(projectBytes))
	digest := hex.EncodeToString(sum[:])

	archivePath := filepath.Join(t.TempDir(), "legacy.pmba")
	f, err := os.Create(archivePath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	entries := map[string]string{
		"project.pmforge": projectBytes,
		"manifest.json": string(mustJSON(t, BackupManifest{
			SchemaVersion: 1,
			DatabaseID:    "prj_legacy",
			EntrySHA256:   map[string]string{"project.pmforge": digest},
		})),
	}
	for name, body := range entries {
		w, createErr := zw.Create(name)
		if createErr != nil {
			t.Fatal(createErr)
		}
		if _, writeErr := w.Write([]byte(body)); writeErr != nil {
			t.Fatal(writeErr)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}

	destPath := filepath.Join(t.TempDir(), "restored-legacy.pmforge")
	manifest, err := RestoreArchivalBundle(archivePath, destPath)
	if err != nil {
		t.Fatalf("RestoreArchivalBundle on a v1 archive: %v", err)
	}
	if manifest.SchemaVersion != 1 || manifest.DatabaseID != "prj_legacy" {
		t.Fatalf("manifest = %#v, want schema 1 and database %q", manifest, "prj_legacy")
	}
	got, err := os.ReadFile(destPath)
	if err != nil || string(got) != projectBytes {
		t.Fatalf("restored project bytes = %q err %v, want %q", got, err, projectBytes)
	}
}

func mustJSON(t *testing.T, value any) []byte {
	t.Helper()
	b, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// TestEncryptedArchivalBundleRestoresPreArchiveProjectAfterLiveChange checks
// two contracts of one encrypted v2 archive. The project.gopmgr entry header
// is not the plaintext SQLite signature, and restoring that archive after the
// live project changes reopens the archived name and generated ID. The archive
// is a database snapshot, so this does not require byte equality with the live
// file, and it does not qualify power loss or hostile input.
func TestEncryptedArchivalBundleRestoresPreArchiveProjectAfterLiveChange(t *testing.T) {
	const (
		archivedName = "Archived Historical Name"
		liveName     = "Live Name After Archive"
	)

	dbPath := filepath.Join(t.TempDir(), "encrypted.pmforge")
	dek := testDEK(t, 0x55)
	d, err := InitEncryptedDB(dbPath, dek)
	if err != nil {
		t.Fatalf("InitEncryptedDB: %v", err)
	}
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Fatalf("close db: %v", err)
		}
	})
	project, err := d.UpsertProject(Project{Name: archivedName})
	if err != nil {
		t.Fatalf("UpsertProject: %v", err)
	}
	projectID := project.ID
	if projectID == "" {
		t.Fatal("generated project id is empty")
	}
	requireEncryptedHeader(t, dbPath)

	archivePath := filepath.Join(t.TempDir(), "encrypted.pmba")
	if err := d.CreateArchivalBundle(archivePath, nil); err != nil {
		t.Fatalf("CreateArchivalBundle: %v", err)
	}

	project.Name = liveName
	updated, err := d.UpsertProject(project)
	if err != nil {
		t.Fatalf("update live project: %v", err)
	}
	if updated.ID != projectID || updated.Name != liveName {
		t.Fatalf("live update = id %q name %q, want id %q name %q", updated.ID, updated.Name, projectID, liveName)
	}

	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		t.Fatalf("open archive: %v", err)
	}
	failArchive := func(format string, args ...any) {
		t.Helper()
		_ = zr.Close()
		t.Fatalf(format, args...)
	}
	foundProject := false
	for _, f := range zr.File {
		if f.Name != "project.gopmgr" {
			continue
		}
		foundProject = true
		rc, openErr := f.Open()
		if openErr != nil {
			failArchive("open project.gopmgr entry: %v", openErr)
		}
		header := make([]byte, len(sqliteHeader))
		_, readErr := io.ReadFull(rc, header)
		closeErr := rc.Close()
		if readErr != nil {
			failArchive("read archived project header: %v", readErr)
		}
		if closeErr != nil {
			failArchive("close project.gopmgr entry: %v", closeErr)
		}
		if string(header) == sqliteHeader {
			failArchive("archived project.gopmgr exposes a plaintext SQLite header")
		}
	}
	if err := zr.Close(); err != nil {
		t.Fatalf("close archive: %v", err)
	}
	if !foundProject {
		t.Fatal("archive missing project.gopmgr")
	}

	restorePath := filepath.Join(t.TempDir(), "restored.gopmgr")
	if restorePath == dbPath {
		t.Fatal("restore path is the live database path")
	}
	if _, err := RestoreArchivalBundle(archivePath, restorePath); err != nil {
		t.Fatalf("RestoreArchivalBundle: %v", err)
	}
	liveAfter, err := d.GetProject()
	if err != nil {
		t.Fatalf("read live project after restore: %v", err)
	}
	if liveAfter.ID != projectID || liveAfter.Name != liveName {
		t.Fatalf("live project after restore = id %q name %q, want id %q name %q", liveAfter.ID, liveAfter.Name, projectID, liveName)
	}

	restored, err := OpenEncryptedReadOnly(restorePath, dek)
	if err != nil {
		t.Fatalf("open restored project: %v", err)
	}
	t.Cleanup(func() {
		if err := restored.Close(); err != nil {
			t.Fatalf("close restored project: %v", err)
		}
	})
	got, err := restored.GetProject()
	if err != nil {
		t.Fatalf("read restored project: %v", err)
	}
	if got.ID != projectID || got.Name != archivedName {
		t.Fatalf("restored project = id %q name %q, want id %q name %q", got.ID, got.Name, projectID, archivedName)
	}
}

func TestCreateArchivalBundlePreservesUnownedStagingFiles(t *testing.T) {
	d := newBackupTestDB(t)
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.pmba")
	for _, suffix := range []string{".tmp.snapshot", ".tmp.archive"} {
		if err := os.WriteFile(dest+suffix, []byte(suffix), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := d.CreateArchivalBundle(dest, nil); err != nil {
		t.Fatal(err)
	}
	for _, suffix := range []string{".tmp.snapshot", ".tmp.archive"} {
		got, err := os.ReadFile(dest + suffix)
		if err != nil || string(got) != suffix {
			t.Errorf("unowned staging file %s = %q, %v; want original bytes", suffix, got, err)
		}
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 3 {
		t.Fatalf("destination entries = %v, %v; want archive and two existing files", entries, err)
	}
}

func TestCreateArchivalBundlePreservesExistingBackup(t *testing.T) {
	d := newBackupTestDB(t)
	p, err := d.UpsertProject(Project{Name: "First backup"})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.pmba")
	if err := d.CreateArchivalBundle(dest, nil); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(dest)
	if err != nil {
		t.Fatal(err)
	}
	p.Name = "Later state"
	if _, err := d.UpsertProject(p); err != nil {
		t.Fatal(err)
	}
	if err := d.CreateArchivalBundle(dest, nil); !errors.Is(err, fs.ErrExist) {
		t.Errorf("collision error = %v, want file exists", err)
	}
	after, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("existing archive changed, read error = %v", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("destination entries = %v, %v; want only the existing backup", entries, err)
	}
}

func TestCreateArchivalBundleDoesNotPublishPartialArchiveOnBundleFailure(t *testing.T) {
	d := newBackupTestDB(t)
	dir := t.TempDir()
	destPath := filepath.Join(dir, "partial.pmba")
	unreadableCert := filepath.Join(dir, "certdir.p12")
	if err := os.Mkdir(unreadableCert, 0o700); err != nil {
		t.Fatalf("mkdir cert path: %v", err)
	}

	err := d.CreateArchivalBundle(destPath, []string{unreadableCert})
	if err == nil || !strings.Contains(err.Error(), "CERT_BUNDLING_FAILED") {
		t.Fatalf("CreateArchivalBundle error = %v, want cert bundling failure", err)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 || entries[0].Name() != "certdir.p12" {
		t.Fatalf("destination entries after bundle failure = %v, %v; want only the input", entries, err)
	}
}

func TestConcurrentArchivalBundlesKeepTheWinningProject(t *testing.T) {
	type attempt struct {
		database *Database
		project  Project
	}
	attempts := []attempt{{database: newBackupTestDB(t)}, {database: newBackupTestDB(t)}}
	for i, name := range []string{"Alpha", "Beta"} {
		project, err := attempts[i].database.UpsertProject(Project{Name: name})
		if err != nil {
			t.Fatal(err)
		}
		attempts[i].project = project
	}

	dir := t.TempDir()
	dest := filepath.Join(dir, "backup.pmba")
	start := make(chan struct{})
	type result struct {
		project Project
		err     error
	}
	results := make(chan result, len(attempts))
	for _, candidate := range attempts {
		go func() {
			<-start
			results <- result{candidate.project, candidate.database.CreateArchivalBundle(dest, nil)}
		}()
	}
	close(start)

	var winner Project
	successes, collisions := 0, 0
	for range attempts {
		got := <-results
		switch {
		case got.err == nil:
			winner = got.project
			successes++
		case errors.Is(got.err, fs.ErrExist):
			collisions++
		default:
			t.Errorf("backup of %s failed unexpectedly: %v", got.project.Name, got.err)
		}
	}
	if successes != 1 || collisions != 1 {
		t.Fatalf("successes = %d, collisions = %d; want one each", successes, collisions)
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 1 {
		t.Fatalf("destination entries = %v, %v; want only the winning backup", entries, err)
	}
	restorePath := filepath.Join(t.TempDir(), "restored.gopmgr")
	manifest, err := RestoreArchivalBundle(dest, restorePath)
	if err != nil {
		t.Fatal(err)
	}
	restored, err := OpenReadOnly(restorePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = restored.Close() })
	project, err := restored.GetProject()
	if err != nil || manifest.DatabaseID != winner.ID || project.ID != winner.ID || project.Name != winner.Name {
		t.Fatalf("restored project %q (%q), manifest ID %q, error %v; want %q (%q)",
			project.Name, project.ID, manifest.DatabaseID, err, winner.Name, winner.ID)
	}
}

func TestPublishBackupFileRefusesLateCollision(t *testing.T) {
	dir := t.TempDir()
	staged := filepath.Join(dir, "staged")
	destination := filepath.Join(dir, "backup.pmba")
	if err := os.WriteFile(staged, []byte("new backup"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(destination, []byte("first backup"), 0o600); err != nil {
		t.Fatal(err)
	}

	if err := publishBackupFile(staged, destination); !errors.Is(err, fs.ErrExist) {
		t.Errorf("publish collision error = %v, want file exists", err)
	}
	if got, err := os.ReadFile(destination); err != nil || string(got) != "first backup" {
		t.Fatalf("destination = %q, %v; want the first backup", got, err)
	}
}
