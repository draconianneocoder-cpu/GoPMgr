// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package db

import "errors"

func restoreAvailableBytes(string) (uint64, error) {
	return 0, errors.New("disk space reporting is unavailable on this platform")
}
