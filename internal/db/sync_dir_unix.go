// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package db

import (
	"errors"
	"fmt"
	"os"
	"syscall"
)

// SyncDirectory makes the entries of dir durable: a file created in it or
// renamed into it survives power loss only once its directory is synced
// too. On macOS (*os.File).Sync issues F_FULLFSYNC, which also empties the
// drive's write cache. A file system that cannot sync a directory (EINVAL,
// or an unsupported-operation error) offers no stronger guarantee, so that
// is not an error.
func SyncDirectory(dir string) error {
	d, err := os.Open(dir) // #nosec G304 -- dir is a folder GoPMgr itself writes to.
	if err != nil {
		return fmt.Errorf("open directory to sync: %w", err)
	}
	syncErr := d.Sync()
	closeErr := d.Close()
	if syncErr != nil && !errors.Is(syncErr, syscall.EINVAL) && !errors.Is(syncErr, errors.ErrUnsupported) {
		return fmt.Errorf("sync directory: %w", syncErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close synced directory: %w", closeErr)
	}
	return nil
}
