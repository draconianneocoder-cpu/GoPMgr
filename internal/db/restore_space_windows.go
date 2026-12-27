// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"errors"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

func restoreAvailableBytes(dir string) (uint64, error) {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return 0, err
	}
	// GetDiskFreeSpaceEx requires a trailing separator for a UNC share.
	directory, err := windows.UTF16PtrFromString(strings.TrimRight(absolute, `\/`) + `\`)
	if err != nil {
		return 0, err
	}
	var available uint64
	err = windows.GetDiskFreeSpaceEx(directory, &available, nil, nil)
	return available, err
}

func isRestoreDiskFull(err error) bool {
	return errors.Is(err, windows.ERROR_DISK_FULL) || errors.Is(err, windows.ERROR_HANDLE_DISK_FULL)
}
