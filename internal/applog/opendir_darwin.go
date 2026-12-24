// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin

package applog

import (
	"context"
	"os/exec"
	"time"
)

// OpenFolder opens path in the macOS Finder. The path is passed as a
// discrete argv value, never interpolated into a shell string. Returns
// any exec error so the caller can surface it to the user.
func OpenFolder(path string) error {
	// open returns once it has handed the path over, so a longer wait means
	// that macOS is not answering.
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, "/usr/bin/open", path).Run() // #nosec G204 -- fixed binary; path passed as argv.
}
