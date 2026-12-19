// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build interop_deps_pin

// Package interop is the root of the ADR-010 worker interop packages.
//
// Go module tidying retains go-winio until the Windows transport imports it
// in G1-4. The preview job compiles this tag separately from the application.
package interop

import _ "github.com/Microsoft/go-winio"
