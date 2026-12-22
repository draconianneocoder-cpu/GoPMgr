// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

// Package job turns the outcome of a worker's job into what the user is told.
package job

import (
	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/supervisor"
)

// Code is a stable error code from ADR-010 plan B.9.
type Code string

const (
	PluginNotAvailable Code = "PLUGIN_NOT_AVAILABLE"
	PluginNotInstalled Code = "PLUGIN_NOT_INSTALLED"
	PluginSignature    Code = "PLUGIN_SIGNATURE_INVALID"
	PluginIncompatible Code = "PLUGIN_INCOMPATIBLE"
	PluginStartFailed  Code = "PLUGIN_START_FAILED"
	PluginUnhealthy    Code = "PLUGIN_UNHEALTHY"
	InputUnsupported   Code = "INPUT_UNSUPPORTED"
	InputInvalid       Code = "INPUT_INVALID"
	InputProtected     Code = "INPUT_PROTECTED"
	ResourceLimit      Code = "RESOURCE_LIMIT"
	UserCancelled      Code = "USER_CANCELLED"
	PluginBusy         Code = "PLUGIN_BUSY"
	Internal           Code = "INTERNAL"
)

// Key returns the code's ADR-008 translation key.
func (c Code) Key() string {
	switch c {
	case PluginNotAvailable:
		return "interop.error.notAvailable"
	case PluginNotInstalled:
		return "interop.error.notInstalled"
	case PluginSignature:
		return "interop.error.signature"
	case PluginIncompatible:
		return "interop.error.incompatible"
	case PluginStartFailed:
		return "interop.error.startFailed"
	case PluginUnhealthy:
		return "interop.error.unhealthy"
	case InputUnsupported:
		return "interop.error.unsupported"
	case InputInvalid:
		return "interop.error.invalid"
	case InputProtected:
		return "interop.error.protected"
	case ResourceLimit:
		return "interop.error.resourceLimit"
	case PluginBusy:
		return "interop.error.busy"
	case UserCancelled:
		return "interop.status.cancelled"
	}
	return "interop.error.internal"
}

// CodeFor returns the code for a failed launch or session. It uses only the
// failure's facts, never text from the worker or gRPC.
func CodeFor(failure *supervisor.Failure) Code {
	switch failure.Kind {
	case supervisor.FailureCanceled:
		return UserCancelled
	case supervisor.FailureDeadline, supervisor.FailureLimit:
		return ResourceLimit
	case supervisor.FailureUnhealthy, supervisor.FailureProtocol:
		return PluginUnhealthy
	case supervisor.FailureNotAvailable:
		return PluginNotAvailable
	case supervisor.FailureNotInstalled:
		return PluginNotInstalled
	case supervisor.FailureFilesDiffer:
		return PluginSignature
	case supervisor.FailureIncompatible:
		return PluginIncompatible
	case supervisor.FailureStart:
		return PluginStartFailed
	case supervisor.FailureBusy:
		return PluginBusy
	case supervisor.FailureJob:
		return reportedCode(failure.JobError)
	case supervisor.FailureExit:
		return exitCode(failure.ExitCode)
	}
	return Internal
}

func reportedCode(reported v1.JobError) Code {
	switch reported {
	case v1.JobError_JOB_ERROR_UNSUPPORTED_FORMAT:
		return InputUnsupported
	case v1.JobError_JOB_ERROR_UNREADABLE_SOURCE, v1.JobError_JOB_ERROR_INVALID_RECORD:
		return InputInvalid
	case v1.JobError_JOB_ERROR_PASSWORD_REQUIRED:
		return InputProtected
	case v1.JobError_JOB_ERROR_RESOURCE_LIMIT:
		return ResourceLimit
	case v1.JobError_JOB_ERROR_UNSUPPORTED_CAPABILITY, v1.JobError_JOB_ERROR_UNSUPPORTED_RECORD_SCHEMA:
		return PluginIncompatible
	}
	// The host did not cancel or set a deadline, or the failure would say so.
	// A worker that claims either is as wrong as one with an unknown reason.
	return PluginUnhealthy
}

// exitCode applies the worker contract of transport design §5 after READY.
func exitCode(code int) Code {
	switch code {
	case 3: // The JVM ran out of memory.
		return ResourceLimit
	case 22: // The worker rejected the host's request.
		return Internal
	}
	return PluginUnhealthy
}
