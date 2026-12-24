// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !unix

package users

import "testing"

// Without a pipe, the caller's check that none was copied holds trivially.
func makeFIFO(*testing.T, string) {}
