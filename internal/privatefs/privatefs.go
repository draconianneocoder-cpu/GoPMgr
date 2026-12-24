// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package privatefs creates files and folders that only the current user can
// open. On macOS and Linux that is what the modes 0600 and 0700 do. Windows
// ignores those modes and gives a new file the access list of its folder, so
// there the package sets an access list of its own.
package privatefs
