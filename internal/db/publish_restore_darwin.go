// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package db

import (
	"errors"

	"golang.org/x/sys/unix"
)

// RENAME_EXCL leaves a concurrently created destination untouched.
func renameNoReplace(source, destination string) error {
	return unix.RenamexNp(source, destination, unix.RENAME_EXCL)
}

// renameNoReplaceUnsupported reports a volume without RENAME_EXCL, such as
// ExFAT or FAT, which returns ENOTSUP.
func renameNoReplaceUnsupported(err error) bool {
	return errors.Is(err, errors.ErrUnsupported)
}
