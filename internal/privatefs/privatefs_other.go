// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !windows

package privatefs

import "os"

// CreateTemp is os.CreateTemp, whose files are private.
func CreateTemp(dir, pattern string) (*os.File, error) { return os.CreateTemp(dir, pattern) }

// CreateNew creates a private file for writing. It fails if path exists.
func CreateNew(path string) (*os.File, error) {
	return os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600) // #nosec G304 -- the caller chooses the path.
}

// MkdirTemp is os.MkdirTemp, whose folders are private.
func MkdirTemp(dir, pattern string) (string, error) { return os.MkdirTemp(dir, pattern) }

// SecureDir makes an existing folder private.
func SecureDir(path string) error {
	return os.Chmod(path, 0o700) // #nosec G302 -- this is a private directory mode, not a file mode.
}
