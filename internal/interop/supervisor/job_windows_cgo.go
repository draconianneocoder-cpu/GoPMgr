// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build windows && cgo

package supervisor

/*
#include <stdint.h>
#include <windows.h>

// The handle crosses as an integer because cgo maps HANDLE to a Go pointer.
static uint32_t gopmgr_limit_job(uintptr_t job, uint64_t memory) {
	JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits;
	DWORD failure;

	ZeroMemory(&limits, sizeof limits);
	limits.BasicLimitInformation.LimitFlags = JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | JOB_OBJECT_LIMIT_JOB_MEMORY;
	limits.JobMemoryLimit = (SIZE_T)memory;
	if (SetInformationJobObject((HANDLE)job, JobObjectExtendedLimitInformation, &limits, sizeof limits)) {
		return 0;
	}
	failure = GetLastError();
	return failure != 0 ? failure : ERROR_GEN_FAILURE;
}

static uint32_t gopmgr_peak_job_memory(uintptr_t job, int64_t *used) {
	JOBOBJECT_EXTENDED_LIMIT_INFORMATION limits;
	DWORD failure;

	if (QueryInformationJobObject((HANDLE)job, JobObjectExtendedLimitInformation, &limits, sizeof limits, NULL)) {
		*used = (int64_t)limits.PeakJobMemoryUsed;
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

// Both job functions take the address of a C structure, which Go can pass only
// as an unsafe pointer. The repository forbids those, so C owns the structure
// for the length of each call.

// limitWorkerJob ends the job's processes when its last handle closes and
// refuses them memory beyond the given number of bytes. One call sets both,
// because each call replaces the limits set before.
func limitWorkerJob(job windows.Handle, memory int64) error {
	if code := C.gopmgr_limit_job(C.uintptr_t(job), C.uint64_t(memory)); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func peakJobMemory(job windows.Handle) (int64, error) {
	var used C.int64_t
	if code := C.gopmgr_peak_job_memory(C.uintptr_t(job), &used); code != 0 {
		return 0, syscall.Errno(code)
	}
	return int64(used), nil
}
