// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package db

import (
	"errors"
	"syscall"
)

func isRestoreDiskFull(err error) bool {
	return errors.Is(err, syscall.ENOSPC)
}
