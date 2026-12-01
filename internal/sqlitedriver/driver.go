// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package sqlitedriver centralises SQLite driver registration.
package sqlitedriver

import (
	"errors"

	sqlite3 "github.com/mutecomm/go-sqlcipher/v4"
)

const Name = "sqlite3"

// IsBusySnapshot reports whether err is SQLite refusing a write because
// another connection committed after the transaction began reading (WAL
// mode). Retrying the whole transaction reads the newer data.
func IsBusySnapshot(err error) bool {
	var e sqlite3.Error
	return errors.As(err, &e) && e.ExtendedCode == sqlite3.ErrBusySnapshot
}
