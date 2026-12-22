// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package job

import (
	"testing"

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/supervisor"
)

// The expected codes and keys are copied from plan B.9 and transport design §5.
func TestCodeForFollowsPlanTables(t *testing.T) {
	reported := func(code v1.JobError) supervisor.Failure {
		return supervisor.Failure{Kind: supervisor.FailureJob, JobError: code}
	}
	exited := func(code int) supervisor.Failure {
		return supervisor.Failure{Kind: supervisor.FailureExit, ExitCode: code}
	}
	for _, tc := range []struct {
		name      string
		failure   supervisor.Failure
		code, key string
	}{
		{"unclassified", supervisor.Failure{}, "INTERNAL", "interop.error.internal"},
		{"canceled", supervisor.Failure{Kind: supervisor.FailureCanceled}, "USER_CANCELLED", "interop.status.cancelled"},
		{"deadline", supervisor.Failure{Kind: supervisor.FailureDeadline}, "RESOURCE_LIMIT", "interop.error.resourceLimit"},
		{"quarantined", supervisor.Failure{Kind: supervisor.FailureUnhealthy}, "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"not installed", supervisor.Failure{Kind: supervisor.FailureNotInstalled}, "PLUGIN_NOT_INSTALLED", "interop.error.notInstalled"},
		{"files differ", supervisor.Failure{Kind: supervisor.FailureFilesDiffer}, "PLUGIN_SIGNATURE_INVALID", "interop.error.signature"},
		{"incompatible", supervisor.Failure{Kind: supervisor.FailureIncompatible}, "PLUGIN_INCOMPATIBLE", "interop.error.incompatible"},
		{"release is off", supervisor.Failure{Kind: supervisor.FailureNotAvailable}, "PLUGIN_NOT_AVAILABLE", "interop.error.notAvailable"},
		{"never ready", supervisor.Failure{Kind: supervisor.FailureStart}, "PLUGIN_START_FAILED", "interop.error.startFailed"},
		{"no free slot", supervisor.Failure{Kind: supervisor.FailureBusy}, "PLUGIN_BUSY", "interop.error.busy"},
		{"over a limit", supervisor.Failure{Kind: supervisor.FailureLimit, Resource: supervisor.ResourceScratch}, "RESOURCE_LIMIT", "interop.error.resourceLimit"},
		{"broke the protocol", supervisor.Failure{Kind: supervisor.FailureProtocol}, "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},

		{"reported nothing", reported(0), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"unsupported format", reported(1), "INPUT_UNSUPPORTED", "interop.error.unsupported"},
		{"unreadable source", reported(2), "INPUT_INVALID", "interop.error.invalid"},
		{"invalid record", reported(3), "INPUT_INVALID", "interop.error.invalid"},
		{"resource limit", reported(4), "RESOURCE_LIMIT", "interop.error.resourceLimit"},
		{"cancel the host never sent", reported(5), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"deadline the host never set", reported(6), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"worker failure", reported(7), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"password", reported(8), "INPUT_PROTECTED", "interop.error.protected"},
		{"unsupported capability", reported(9), "PLUGIN_INCOMPATIBLE", "interop.error.incompatible"},
		{"unsupported record schema", reported(10), "PLUGIN_INCOMPATIBLE", "interop.error.incompatible"},
		{"unknown reason", reported(99), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},

		{"ended by the host", exited(-1), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"exit 0 without a result", exited(0), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"exit 3", exited(3), "RESOURCE_LIMIT", "interop.error.resourceLimit"},
		{"exit 20 after READY", exited(20), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"exit 21 without a cancel", exited(21), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"exit 22", exited(22), "INTERNAL", "interop.error.internal"},
		{"exit 23", exited(23), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
		{"exit 24 after READY", exited(24), "PLUGIN_UNHEALTHY", "interop.error.unhealthy"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := CodeFor(&tc.failure)
			if string(got) != tc.code || got.Key() != tc.key {
				t.Fatalf("code = %s, key = %s; want %s, %s", got, got.Key(), tc.code, tc.key)
			}
		})
	}
}
