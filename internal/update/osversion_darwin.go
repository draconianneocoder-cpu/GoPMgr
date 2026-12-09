// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package update

import "golang.org/x/sys/unix"

// osProductVersion reads the running macOS version, such as "27.2.1". It
// is a variable so tests can stand in for an older or unreadable macOS.
var osProductVersion = func() (string, error) {
	return unix.Sysctl("kern.osproductversion")
}
