// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package sysmem reads how much memory this program can use, for the limit on
// large tasks and the MSPDI import-capacity measurement. It reads; it never
// allocates or limits memory.
package sysmem

import (
	"bufio"
	"errors"
	"io"
	"strconv"
	"strings"
)

// Info is the computer's physical memory in bytes, or less where a limit is
// set for this program (Linux). Available is what the operating system says
// it could give a program now without swapping; AvailableKnown is false where
// it does not say (macOS), and then Available is 0.
type Info struct {
	Total          uint64
	Available      uint64
	AvailableKnown bool
	// Limited says that Total is not what is installed but less: the limit
	// that the computer sets for this program and others in its group.
	Limited bool
}

// Read returns the memory. Only macOS and Linux are read; elsewhere, Windows
// included, Supported is false and Read returns an error, so callers check
// Supported first. An error with a Total means that a limit is set for this
// program that cannot be read. It is a variable so tests can give a machine
// of any size.
var Read = read

// parseMemAvailable reads MemAvailable from Linux's /proc/meminfo, in bytes.
func parseMemAvailable(r io.Reader) (uint64, error) {
	s := bufio.NewScanner(io.LimitReader(r, 64<<10))
	for s.Scan() {
		fields := strings.Fields(s.Text())
		if len(fields) == 3 && fields[0] == "MemAvailable:" && fields[2] == "kB" {
			kb, err := strconv.ParseUint(fields[1], 10, 64)
			if err != nil || kb > (1<<64-1)/1024 {
				return 0, errors.New("sysmem: MemAvailable is not a number of kB")
			}
			return kb * 1024, nil
		}
	}
	if err := s.Err(); err != nil {
		return 0, err
	}
	return 0, errors.New("sysmem: no MemAvailable line")
}
