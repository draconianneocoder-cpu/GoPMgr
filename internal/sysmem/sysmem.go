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
// it could give a program now without swapping, or less where Windows would
// refuse that much; AvailableKnown is false where
// it does not say (macOS), and then Available is 0.
type Info struct {
	Total          uint64
	Available      uint64
	AvailableKnown bool
	// Limited says that Total is not what is installed but less: the limit
	// that the computer sets for this program and others in its group.
	Limited bool
}

// Read returns the memory. macOS, Linux and Windows are read; elsewhere
// Supported is false and Read returns an error, so callers check Supported
// first. An error with a Total means that a limit is set for this
// program that cannot be read. It is a variable so tests can give a machine
// of any size.
var Read = read

// freeMemory is what Windows can give a program now. It promises programs no
// more than physical memory and page file together hold, and refuses a request
// beyond that even while physical memory is free. commit is what is left of
// that promise.
func freeMemory(physical, commit uint64) uint64 { return min(physical, commit) }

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
