// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows

package db

// SyncDirectory does nothing on Windows: a directory cannot be flushed
// there, and GoPMgr's Windows renames use MOVEFILE_WRITE_THROUGH, which
// returns only once the move is on disk.
func SyncDirectory(string) error { return nil }
