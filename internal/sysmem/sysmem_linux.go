// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import (
	"os"

	"golang.org/x/sys/unix"
)

// Supported reports whether Read can read memory on this system.
const Supported = true

func read() (Info, error) {
	var si unix.Sysinfo_t
	if err := unix.Sysinfo(&si); err != nil {
		return Info{}, err
	}
	info := Info{Total: uint64(si.Totalram) * uint64(si.Unit)} //nolint:unconvert // Totalram is narrower on 32-bit Linux.
	if f, err := os.Open("/proc/meminfo"); err == nil {
		defer func() { _ = f.Close() }()
		if avail, err := parseMemAvailable(f); err == nil {
			info.Available, info.AvailableKnown = avail, true
		}
	}
	return info.within(os.DirFS("/"))
}
