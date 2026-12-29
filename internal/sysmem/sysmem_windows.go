// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package sysmem

/*
#include <stdint.h>
#include <windows.h>

static uint32_t gopmgr_memory(uint64_t *total, uint64_t *physical, uint64_t *commit) {
	MEMORYSTATUSEX status;
	DWORD failure;

	ZeroMemory(&status, sizeof status);
	status.dwLength = sizeof status;
	if (GlobalMemoryStatusEx(&status)) {
		*total = status.ullTotalPhys;
		*physical = status.ullAvailPhys;
		*commit = status.ullAvailPageFile;
		return 0;
	}
	failure = GetLastError();
	return failure != 0 ? failure : ERROR_GEN_FAILURE;
}
*/
import "C"

import (
	"fmt"
	"syscall"
)

// Supported reports whether Read can read memory on this system.
const Supported = true

// The query fills a C structure, whose address Go can pass only as an unsafe
// pointer. The repository forbids those, so C owns the structure.
func read() (Info, error) {
	var total, physical, commit C.uint64_t
	if code := C.gopmgr_memory(&total, &physical, &commit); code != 0 {
		return Info{}, fmt.Errorf("sysmem: GlobalMemoryStatusEx: %w", syscall.Errno(code))
	}
	return Info{Total: uint64(total), Available: freeMemory(uint64(physical), uint64(commit)), AvailableKnown: true}, nil
}
