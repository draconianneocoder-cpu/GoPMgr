// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package update

import "syscall"

// osProductVersion reads the running macOS version, such as "27.2.1". It
// is a variable so tests can stand in for an older or unreadable macOS.
// The standard library's sysctl keeps this package's imports the same on
// every platform, which the committed code map records.
var osProductVersion = func() (string, error) {
	return syscall.Sysctl("kern.osproductversion")
}
