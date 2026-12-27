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
	"math"
	"math/bits"
	"os"
	"path"
	"path/filepath"
	"strings"
)

const (
	maxBackupEntries            = 34
	backupSizeWithoutSpaceCheck = 1 << 30
	maxBackupManifest           = 1 << 20
	maxBackupCertSize           = 16 << 20
	maxBackupTotalSize          = backupSizeWithoutSpaceCheck + 32*maxBackupCertSize + maxBackupManifest
)

// RestoreArchivalBundle validates a GoPMgr archive and publishes only its
// project database at destPath. Certificates are integrity-checked but never
// imported automatically because an archive may contain private key material.
//
// destPath's folder must be one the caller has just created for this
// restore, readable only by the user: on a file system without a
// no-replace rename or hard links (ExFAT, FAT), publication falls back to
// a rename after checking the name is free, which another process writing
// to the same folder could race (see publishRestoredFile).
func RestoreArchivalBundle(archivePath, destPath string) (manifest BackupManifest, err error) {
	zr, err := zip.OpenReader(archivePath) // #nosec G304 -- selected by the signed-in user and parsed as an untrusted archive below.
	if err != nil {
		return manifest, fmt.Errorf("open backup archive: %w", err)
	}
	archiveClosed := false
	defer func() {
		if !archiveClosed {
			if closeErr := zr.Close(); closeErr != nil {
				err = errors.Join(err, fmt.Errorf("close backup archive: %w", closeErr))
			}
		}
	}()
	if len(zr.File) == 0 || len(zr.File) > maxBackupEntries {
		return manifest, fmt.Errorf("backup archive has an invalid entry count")
	}

	entries := make(map[string]*zip.File, len(zr.File))
	var ancillarySize uint64
	for _, f := range zr.File {
		if !validBackupEntryName(f.Name) || !f.Mode().IsRegular() {
			return manifest, fmt.Errorf("backup archive contains unsafe entry %q", f.Name)
		}
		if _, exists := entries[f.Name]; exists {
			return manifest, fmt.Errorf("backup archive contains duplicate entry %q", f.Name)
		}
		limit := uint64(maxBackupCertSize)
		switch f.Name {
		case entryProjectV1, entryProjectV2:
			// Apply the project limit after the manifest selects the entry.
			entries[f.Name] = f
			continue
		case "manifest.json":
			limit = maxBackupManifest
		}
		if f.UncompressedSize64 > limit {
			return manifest, fmt.Errorf("backup entry %q exceeds its size limit", f.Name)
		}
		ancillarySize += f.UncompressedSize64
		entries[f.Name] = f
	}

	manifestFile := entries["manifest.json"]
	if manifestFile == nil {
		return manifest, errors.New("backup archive is missing manifest.json")
	}
	manifestBytes, err := readZipEntry(manifestFile, maxBackupManifest)
	if err != nil {
		return manifest, fmt.Errorf("read backup manifest: %w", err)
	}
	if err := json.Unmarshal(manifestBytes, &manifest); err != nil {
		return manifest, fmt.Errorf("parse backup manifest: %w", err)
	}
	// The project entry's name is a function of schema_version, not
	// something to sniff from the zip: a v1 archive (pre-2026-08-04) always
	// names it "project.pmforge", a v2 archive always "project.gopmgr". Look
	// it up by the name the manifest itself commits to, so the hash lookup
	// below (manifest.EntrySHA256[name]) and the extracted entry always
	// agree — sniffing "whichever name is present" would let a tampered
	// archive swap in the wrong entry under the wrong version's name.
	projectEntryName, ok := schemaProjectEntry(manifest.SchemaVersion)
	if !ok {
		return manifest, fmt.Errorf("unsupported backup schema version %d", manifest.SchemaVersion)
	}
	projectFile := entries[projectEntryName]
	if projectFile == nil {
		return manifest, fmt.Errorf("backup archive is missing %s", projectEntryName)
	}
	if manifest.EntrySHA256[projectEntryName] == "" {
		return manifest, errors.New("backup manifest is missing the project digest")
	}
	// The other schema's entry, if present, keeps its former bound.
	for _, name := range []string{entryProjectV1, entryProjectV2} {
		if f := entries[name]; name != projectEntryName && f != nil {
			if f.UncompressedSize64 > backupSizeWithoutSpaceCheck {
				return manifest, fmt.Errorf("backup entry %q exceeds its size limit", name)
			}
			ancillarySize += f.UncompressedSize64
		}
	}
	// Only the selected project's bytes above the old ceiling are exempt.
	projectCharge := min(projectFile.UncompressedSize64, backupSizeWithoutSpaceCheck)
	if ancillarySize+projectCharge > maxBackupTotalSize {
		return manifest, errors.New("backup archive exceeds its total size limit")
	}

	dir := filepath.Dir(destPath)
	if err := checkRestoreSpace(dir, projectFile.UncompressedSize64); err != nil {
		return manifest, err
	}
	for name, f := range entries {
		if name == "manifest.json" {
			continue
		}
		want := strings.ToLower(manifest.EntrySHA256[name])
		if len(want) != 64 {
			return manifest, fmt.Errorf("backup manifest has no valid digest for %q", name)
		}
		got, hashErr := hashZipEntry(f)
		if hashErr != nil {
			return manifest, fmt.Errorf("hash backup entry %q: %w", name, hashErr)
		}
		if got != want {
			return manifest, fmt.Errorf("backup entry %q failed its SHA-256 check", name)
		}
	}

	if _, err := os.Lstat(destPath); err == nil {
		return manifest, errors.New("restore destination already exists")
	} else if !os.IsNotExist(err) {
		return manifest, err
	}
	staging, err := os.CreateTemp(dir, ".gopmgr-restore-*")
	if err != nil {
		return manifest, restoreSpaceAdvice(fmt.Errorf("create restore staging file: %w", err))
	}
	tempPath := staging.Name()
	defer func() {
		if staging != nil {
			if closeErr := staging.Close(); closeErr != nil {
				err = errors.Join(err, fmt.Errorf("close restore staging file: %w", closeErr))
			}
		}
		if tempPath != "" {
			if cleanupErr := os.Remove(tempPath); cleanupErr != nil && !os.IsNotExist(cleanupErr) {
				err = errors.Join(err, fmt.Errorf("remove restore staging file: %w", cleanupErr))
			}
		}
	}()
	if err := extractZipEntry(projectFile, staging, manifest.EntrySHA256[projectEntryName]); err != nil {
		return manifest, err
	}
	if err := staging.Sync(); err != nil {
		return manifest, restoreSpaceAdvice(fmt.Errorf("sync restore staging file: %w", err))
	}
	closeErr := staging.Close()
	staging = nil
	if closeErr != nil {
		return manifest, restoreSpaceAdvice(fmt.Errorf("close restore staging file: %w", closeErr))
	}
	archiveCloseErr := zr.Close()
	archiveClosed = true
	if archiveCloseErr != nil {
		return manifest, fmt.Errorf("close backup archive: %w", archiveCloseErr)
	}
	if err := publishRestoredFile(tempPath, destPath); err != nil {
		return manifest, fmt.Errorf("publish restored project: %w", err)
	}
	// Publication consumed staging; its former pathname is no longer ours.
	tempPath = ""
	// The restored file survives power loss only once its directory entry
	// does. Nothing has used the restored project yet, so if that cannot be
	// made durable, take it back and fail the restore; the archive is
	// unchanged and the user can restore again.
	if err := SyncDirectory(dir); err != nil {
		if removeErr := os.Remove(destPath); removeErr != nil {
			err = errors.Join(err, fmt.Errorf("remove restored project: %w", removeErr))
			return manifest, fmt.Errorf("make restored project durable: %w", err)
		}
		return manifest, restoreSpaceAdvice(fmt.Errorf("make restored project durable: %w", err))
	}
	return manifest, nil
}

// entryProjectV1 and entryProjectV2 are the project-snapshot zip entry
// names used by BackupManifest.SchemaVersion 1 (pre-2026-08-04, written as
// "project.pmforge") and 2 (post-rename, written as "project.gopmgr")
// respectively. Kept as literals rather than a shared map with
// CreateArchivalBundle's writer for the same reason backup_test.go pins
// "project.pmforge" as a literal: these name state that already exists,
// byte-identical, inside every .pmba archive already produced by a shipped
// release, and schemaProjectEntry is itself the single place that
// translates a schema version to the name restore trusts.
const (
	entryProjectV1 = "project.pmforge"
	entryProjectV2 = "project.gopmgr"
)

// schemaProjectEntry returns the project-snapshot entry name a given
// schema_version's archives use, or ok=false for a version this build
// doesn't understand.
func schemaProjectEntry(schemaVersion int) (name string, ok bool) {
	switch schemaVersion {
	case 1:
		return entryProjectV1, true
	case 2:
		return entryProjectV2, true
	default:
		return "", false
	}
}

func validBackupEntryName(name string) bool {
	if name == "manifest.json" || name == entryProjectV1 || name == entryProjectV2 {
		return true
	}
	return strings.HasPrefix(name, "certs/") && path.Clean(name) == name &&
		!strings.Contains(name, "\\") && path.Base(name) != "." && path.Base(name) != ".." &&
		path.Dir(name) == "certs"
}

func readZipEntry(f *zip.File, limit int64) (data []byte, err error) {
	r, err := f.Open()
	if err != nil {
		return nil, err
	}
	defer func() {
		if closeErr := r.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	b, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		return nil, errors.New("entry exceeds size limit")
	}
	return b, nil
}

func hashZipEntry(f *zip.File) (digest string, err error) {
	r, err := f.Open()
	if err != nil {
		return "", err
	}
	defer func() {
		if closeErr := r.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	h := sha256.New()
	if _, err := io.Copy(h, r); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func extractZipEntry(f *zip.File, out *os.File, expectedDigest string) (err error) {
	r, err := f.Open()
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := r.Close(); err == nil && closeErr != nil {
			err = closeErr
		}
	}()
	h := sha256.New()
	if _, err := io.Copy(io.MultiWriter(out, h), r); err != nil {
		extractErr := fmt.Errorf("extract project database: %w", err)
		var pathErr *os.PathError
		if errors.As(err, &pathErr) && pathErr.Op == "write" && pathErr.Path == out.Name() {
			return restoreSpaceAdvice(extractErr)
		}
		return extractErr
	}
	if !strings.EqualFold(hex.EncodeToString(h.Sum(nil)), expectedDigest) {
		return errors.New("extracted project failed its SHA-256 check")
	}
	return nil
}

func restoreSpaceAdvice(err error) error {
	if isRestoreDiskFull(err) {
		return fmt.Errorf("%w. Free disk space and try restoring again", err)
	}
	return err
}

// The free-space reading is a snapshot. Concurrent writes and filesystem
// quotas may still cause extraction or sync to fail.
func checkRestoreSpace(dir string, size uint64) error {
	available, err := restoreAvailableBytes(dir)
	if err != nil {
		if size <= backupSizeWithoutSpaceCheck {
			return nil
		}
		return fmt.Errorf("cannot check free disk space for this large backup: %w", err)
	}
	if size > available {
		return fmt.Errorf("restoring this backup needs %d bytes of disk space, with %d bytes available. Free disk space and try restoring again", size, available)
	}
	return nil
}

func availableBlockBytes(blocks, blockSize uint64) uint64 {
	high, low := bits.Mul64(blocks, blockSize)
	if high != 0 {
		return math.MaxUint64
	}
	return low
}
