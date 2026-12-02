// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import "golang.org/x/sys/unix"

// macOS reports installed memory only; how much is free depends on its
// compressor and caches, which it does not expose as one number.
func read() (Info, error) {
	total, err := unix.SysctlUint64("hw.memsize")
	if err != nil {
		return Info{}, err
	}
	return Info{Total: total}, nil
}
