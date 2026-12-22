// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import "os"

// The runtime poller serves both ends of a Unix pipe, so the host's end
// honors deadlines.
func openWorkerInput() (reader, writer *os.File, err error) { return os.Pipe() }

func openWorkerOutput() (reader, writer *os.File, err error) { return os.Pipe() }
