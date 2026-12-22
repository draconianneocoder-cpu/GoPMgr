// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && !cgo

package supervisor

import (
	"errors"

	"golang.org/x/sys/windows"
)

// GoPMgr requires cgo. Without it a worker could not be contained, so every
// launch is refused.
func setKillOnJobClose(windows.Handle) error {
	return errors.New("worker containment requires a cgo build")
}
