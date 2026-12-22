// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && cgo

package supervisor

/*
#include <stdint.h>
#include <windows.h>

// The handle crosses as an integer because cgo maps HANDLE to a Go pointer.
static uint32_t gopmgr_kill_on_job_close(uintptr_t job) {
	JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits;
	DWORD failure;

	ZeroMemory(&limits, sizeof limits);
	limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE;
	if (SetInformationJobObject((HANDLE)job, JobObjectExtendedLimitInformation, &limits, sizeof limits)) {
		return 0;
	}
	failure = GetLastError();
	return failure != 0 ? failure : ERROR_GEN_FAILURE;
}
*/
import "C"

import (
	"syscall"

	"golang.org/x/sys/windows"
)

// SetInformationJobObject takes the address of a C structure, which Go can
// pass only as an unsafe pointer. The repository forbids those, so C owns the
// structure for the length of the call.
func setKillOnJobClose(job windows.Handle) error {
	if code := C.gopmgr_kill_on_job_close(C.uintptr_t(job)); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}
