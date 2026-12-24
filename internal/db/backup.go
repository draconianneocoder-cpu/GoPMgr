// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"time"

	"gopmgr/internal/cli"
	"gopmgr/internal/debug"
	"gopmgr/internal/privatefs"
)

// BackupManifest is the JSON document placed inside every .pmba archive
// at /manifest.json. It records exactly when and how the bundle was
// produced so auditors can verify provenance years later.
type BackupManifest struct {
	// SchemaVersion is 1 for archives written before the 2026-08-04
	// PMForge -> GoPMgr rename (project entry named "project.pmforge") and
	// 2 for archives written after it (entry named "project.gopmgr").
	// RestoreArchivalBundle accepts both; see its schemaProjectEntry.
	SchemaVersion int               `json:"schema_version"`
	CreatedAt     time.Time         `json:"created_at"`
	AppVersion    string            `json:"app_version"`
	DatabaseID    string            `json:"database_id"`
	IncludedCerts []string          `json:"included_certificates"`
	EntrySHA256   map[string]string `json:"entry_sha256"`
}

// CreateArchivalBundle produces a single .pmba file containing:
//   - project.gopmgr   (a fresh snapshot of the live database; named
//     "project.pmforge" and schema_version 1 in archives written before
//     the 2026-08-04 PMForge -> GoPMgr rename — see RestoreArchivalBundle,
//     which still reads both)
//   - certs/*          (every .p12/.pfx certificate file in certPaths that
//     exists; see readBackupCert for what is refused)
//   - manifest.json    (BackupManifest with nanosecond-precision UTC ts)
//
// It refuses to back up a corrupt database — there is no point in
// preserving bad state. Run InformativeSelfHeal first if integrity
// fails.
func (db *Database) CreateArchivalBundle(destPath string, certPaths []string) error {
	if _, err := os.Lstat(destPath); err == nil {
		return fmt.Errorf("backup destination already exists: %w", fs.ErrExist)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("inspect backup destination: %w", err)
	}
	dir, name := filepath.Split(destPath)
	if name == "" {
		return errors.New("backup destination must name a file")
	}
	if len(dir) == len(filepath.VolumeName(dir)) {
		dir = filepath.Dir(destPath)
	}
	parent, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return fmt.Errorf("resolve backup directory: %w", err)
	}
	// Validate storage aliases, then publish to the requested directory
	// entry. A link created at the destination must count as occupied.
	destination := filepath.Join(parent, name)
	if _, err := db.ResolveExportDestination(destination); err != nil {
		return err
	}

	ok, err := db.CheckIntegrity()
	if err != nil {
		return debug.Wrap(err, "BACKUP_INTEGRITY_CHECK_ERROR").ToError()
	}
	if !ok {
		return debug.Wrap(
			fmt.Errorf("integrity_check did not return ok"),
			"REFUSED_BACKUP_OF_CORRUPT_DATABASE",
		).ToError()
	}

	staging, err := privatefs.MkdirTemp(parent, ".gopmgr-backup-*")
	if err != nil {
		return fmt.Errorf("create private backup staging directory: %w", err)
	}
	defer func() {
		if cleanupErr := os.RemoveAll(staging); cleanupErr != nil {
			log.Printf("backup staging cleanup failed: %v", cleanupErr)
		}
	}()

	// Staging names must not be discoverable as projects or backups.
	snapshot := filepath.Join(staging, "snapshot")
	if err := db.CreateSnapshot(snapshot); err != nil {
		return debug.Wrap(err, "BACKUP_SNAPSHOT_FAILED").ToError()
	}
	archive := filepath.Join(staging, "archive")
	if err := db.writeArchivalBundle(archive, snapshot, certPaths); err != nil {
		return err
	}
	if err := os.Remove(snapshot); err != nil {
		return debug.Wrap(err, "BACKUP_SNAPSHOT_CLEANUP_FAILED").ToError()
	}
	if err := publishBackupFile(archive, destination); err != nil {
		return fmt.Errorf("publish backup: %w", err)
	}
	return nil
}

func (db *Database) writeArchivalBundle(archive, snapshot string, certPaths []string) (err error) {
	// The archive leaves the staging folder, so it needs its own protection.
	file, err := privatefs.CreateNew(archive)
	if err != nil {
		return debug.Wrap(err, "BACKUP_FILE_CREATION_FAILED").ToError()
	}
	defer func() {
		if closeErr := file.Close(); err == nil && closeErr != nil {
			err = debug.Wrap(closeErr, "BACKUP_FILE_CLOSE_FAILED").ToError()
		}
	}()
	zipWriter := zip.NewWriter(file)
	projectHash, err := addSnapshotToZip(zipWriter, snapshot)
	if err != nil {
		return debug.Wrap(err, "BACKUP_SNAPSHOT_BUNDLE_FAILED").ToError()
	}

	// Bundle certificates that actually exist on disk. Each is read once,
	// and the same bytes are stored and hashed.
	var backedUpCerts []string
	entryHashes := map[string]string{"project.gopmgr": projectHash}
	for _, certPath := range certPaths {
		if certPath == "" {
			continue
		}
		data, found, err := readBackupCert(certPath)
		if err != nil {
			return debug.Wrap(err, "CERT_BUNDLING_FAILED").ToError()
		}
		if !found {
			// Silently skip missing certs — they may have been moved.
			continue
		}
		fileName := filepath.Base(certPath)
		entry, err := zipWriter.Create("certs/" + fileName)
		if err == nil {
			_, err = entry.Write(data)
		}
		if err != nil {
			return debug.Wrap(err, "CERT_BUNDLING_FAILED").ToError()
		}
		sum := sha256.Sum256(data)
		entryHashes["certs/"+fileName] = hex.EncodeToString(sum[:])
		backedUpCerts = append(backedUpCerts, fileName)
	}

	// Manifest.
	databaseID := ""
	if project, projectErr := db.GetProject(); projectErr == nil {
		databaseID = project.ID
	} else if !errors.Is(projectErr, ErrNoProject) {
		return debug.Wrap(projectErr, "BACKUP_PROJECT_ID_FAILED").ToError()
	}
	manifest := BackupManifest{
		SchemaVersion: 2,
		CreatedAt:     time.Now().UTC(),
		AppVersion:    cli.Version,
		DatabaseID:    databaseID,
		IncludedCerts: backedUpCerts,
		EntrySHA256:   entryHashes,
	}
	manifestData, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return debug.Wrap(err, "MANIFEST_MARSHAL_FAILED").ToError()
	}
	mFile, err := zipWriter.Create("manifest.json")
	if err != nil {
		return debug.Wrap(err, "MANIFEST_CREATE_FAILED").ToError()
	}
	if _, err := mFile.Write(manifestData); err != nil {
		return debug.Wrap(err, "MANIFEST_WRITE_FAILED").ToError()
	}

	if err := zipWriter.Close(); err != nil {
		return debug.Wrap(err, "BACKUP_ZIP_CLOSE_FAILED").ToError()
	}
	if err := file.Sync(); err != nil {
		return debug.Wrap(err, "BACKUP_FILE_SYNC_FAILED").ToError()
	}
	return nil
}

func addSnapshotToZip(zw *zip.Writer, path string) (digest string, err error) {
	src, err := os.Open(path) // #nosec G304 -- snapshot in this attempt's private staging directory.
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := src.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	dst, err := zw.Create("project.gopmgr")
	if err != nil {
		return "", err
	}
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(dst, h), src); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
