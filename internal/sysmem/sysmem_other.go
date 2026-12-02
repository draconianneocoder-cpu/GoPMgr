// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !darwin && !linux

package sysmem

import "errors"

// Supported reports whether Read can read memory on this system.
const Supported = false

// Windows is here too: its memory query (GlobalMemoryStatusEx) needs
// an unsafe pointer conversion, which this codebase's memory-safety gate forbids (owner
// decision 2026-12-02). The measurement then says the memory cannot be
// read, and the limit can still be set by hand.

func read() (Info, error) {
	return Info{}, errors.New("sysmem: this operating system's memory cannot be read")
}
