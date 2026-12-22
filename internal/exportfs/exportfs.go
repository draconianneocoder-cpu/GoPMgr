// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package exportfs publishes user-requested exports without replacing an
// existing artifact. It is shared by Wails handlers and report services so
// primary PDFs and generated sidecars follow the same file-safety policy.
package exportfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
)

var ErrDestinationExists = errors.New("export destination already exists")

func EnsureAvailable(paths ...string) error {
	for _, path := range paths {
		if path == "" {
			return errors.New("export destination is required")
		}
		_, err := os.Lstat(path)
		switch {
		case err == nil:
			return fmt.Errorf("%w: %s", ErrDestinationExists, filepath.Base(path))
		case errors.Is(err, fs.ErrNotExist):
			continue
		case err != nil:
			return fmt.Errorf("inspect export destination %q: %w", filepath.Base(path), err)
		}
	}
	return nil
}

// WriteNewPrivate writes complete bytes to a 0600 temporary file and then
// publishes it as a new hard link. The no-replacement policy is deliberate:
// a save dialog can confirm only a primary artifact, not its sidecars.
func WriteNewPrivate(path string, data []byte) error {
	return WriteNewPrivateStream(path, func(f *os.File) error {
		_, err := f.Write(data)
		return err
	})
}

// WriteNewPrivateStream is WriteNewPrivate's streaming form: write receives
// an open, 0600 temporary file in the destination's directory and fills it
// however it needs to (e.g. a zip.Writer written incrementally), without
// requiring the caller to hold the complete payload in memory at once. The
// temporary file is synced, closed, and published as a new file only
// after write returns nil -- the no-overwrite guarantee and cleanup-on-error
// behavior are identical to WriteNewPrivate.
func WriteNewPrivateStream(path string, write func(*os.File) error) (err error) {
	if err := EnsureAvailable(path); err != nil {
		return err
	}
	// Split preserves filesystem traversal through symlink/.. components.
	dir, _ := filepath.Split(path)
	if len(dir) == len(filepath.VolumeName(dir)) {
		// A bare Windows volume prefix is drive-relative (for example C:.).
		dir = filepath.Dir(path)
	}
	temporary, err := os.CreateTemp(dir, ".gopmgr-export-*")
	if err != nil {
		return fmt.Errorf("create export temporary file: %w", err)
	}
	temporaryPath := temporary.Name()
	defer func() {
		_ = temporary.Close()
		if err != nil {
			_ = os.Remove(temporaryPath)
		}
	}()
	if err := temporary.Chmod(0o600); err != nil {
		return fmt.Errorf("set export temporary permissions: %w", err)
	}
	if err := write(temporary); err != nil {
		return fmt.Errorf("write export temporary file: %w", err)
	}
	if err := temporary.Sync(); err != nil {
		return fmt.Errorf("sync export temporary file: %w", err)
	}
	if err := temporary.Close(); err != nil {
		return fmt.Errorf("close export temporary file: %w", err)
	}
	if err := os.Link(temporaryPath, path); err != nil {
		if linkUnsupported(err) {
			err = copyToNewFile(temporaryPath, path)
		}
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%w: %s", ErrDestinationExists, filepath.Base(path))
		}
		if err != nil {
			return fmt.Errorf("publish export to %q: %w", filepath.Base(path), err)
		}
	}
	// The export is complete. A leftover copy, readable only by its owner, is
	// no reason to report that it failed.
	if err := os.Remove(temporaryPath); err != nil {
		log.Printf("export %q was saved, but its temporary copy was not deleted: %v", filepath.Base(path), err)
	}
	return nil
}

// linkUnsupported reports a file system without hard links: ExFAT and FAT
// answer ENOTSUP on macOS and EPERM on Linux, which for a file this process
// just created means exactly that. Windows answers FAT32 with
// ERROR_NOT_SUPPORTED, which errors.ErrUnsupported matches, and exFAT with
// ERROR_INVALID_FUNCTION (linkUnsupportedByPlatform).
func linkUnsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported) || errors.Is(err, fs.ErrPermission) || linkUnsupportedByPlatform(err)
}

// copyToNewFile publishes source's bytes at path on a file system without
// hard links (owner decision of 2026-12-08). An exclusive create keeps the
// no-overwrite guarantee; the file is visible while it is written, and is
// removed again if writing it fails.
func copyToNewFile(source, path string) (err error) {
	src, err := os.Open(source) // #nosec G304 -- source is this package's own temporary file.
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- path is the user-chosen export destination.
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			_ = os.Remove(path)
		}
	}()
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		return err
	}
	return dst.Close()
}
