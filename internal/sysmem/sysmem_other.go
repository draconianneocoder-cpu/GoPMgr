// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux && !windows

package sysmem

import "errors"

func read() (Info, error) {
	return Info{}, errors.New("sysmem: this operating system's memory cannot be read")
}
