// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package exportfs

import (
	"errors"

	"golang.org/x/sys/windows"
)

// linkUnsupportedByPlatform reports CreateHardLink's "Incorrect function"
// on an exFAT volume. Not yet run on Windows.
func linkUnsupportedByPlatform(err error) bool {
	return errors.Is(err, windows.ERROR_INVALID_FUNCTION)
}
