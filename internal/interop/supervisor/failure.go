// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

// FailureKind says why a launch or session failed, as the host observed it.
type FailureKind uint8

const (
	FailureHost         FailureKind = iota // The host's own fault.
	FailureCanceled                        // The host stopped the worker.
	FailureDeadline                        // The caller's deadline passed after READY.
	FailureUnhealthy                       // The plugin is quarantined.
	FailureIncompatible                    // The worker offered no usable version.
	FailureStart                           // The worker failed before READY.
	FailureProtocol                        // The worker broke the session rules.
	FailureJob                             // The worker reported JobError.
	FailureExit                            // The worker left; see ExitCode.
	FailureBusy                            // No worker slot came free in time.
	FailureLimit                           // The worker used more than its share; see Resource.
	FailureNotInstalled                    // The worker's directory is not there.
	FailureFilesDiffer                     // The worker's files are not those of this release.
	FailureNotAvailable                    // This version of GoPMgr has the release turned off.
)

// Failure holds the facts of one failed launch or session. When several
// apply, a quarantine and absent or changed files come first, then the host's
// own stop, then the order of failureKind. The cause is for diagnostics and
// must not be shown to users.
type Failure struct {
	Kind     FailureKind
	JobError v1.JobError // For FailureJob.
	ExitCode int         // For FailureExit; -1 if there is none.
	Resource Resource    // For FailureLimit.
	cause    error
}

func (f *Failure) Error() string { return f.cause.Error() }
func (f *Failure) Unwrap() error { return f.cause }

// launchFailure classifies an error from a launch.
func launchFailure(err error) error {
	if err == nil {
		return nil
	}
	var startup workerStartupFailure
	kind := FailureHost
	switch {
	case errors.Is(err, errWorkerUnhealthy):
		kind = FailureUnhealthy
	case errors.Is(err, errWorkerCapacity):
		kind = FailureBusy
	case errors.Is(err, ErrNotInstalled):
		kind = FailureNotInstalled
	case errors.Is(err, ErrFilesDiffer):
		kind = FailureFilesDiffer
	case errors.As(err, &startup):
		kind = FailureStart
	}
	return &Failure{Kind: kind, cause: err}
}

// The stream arguments below are nil if no worker was admitted. The handler
// that owned the stream has returned.

// hostStop reports whether the host ended the session, and how. It must run
// before the session's own shutdown, which looks the same afterwards.
func (w *worker) hostStop(ctx context.Context, stream *jobStream) (FailureKind, bool) {
	w.supervisor.mu.Lock()
	ready := w.bootstrapReady
	stopped := !w.deadline.IsZero() && !w.bootstrapTimedOut && w.enforced == nil
	w.supervisor.mu.Unlock()
	switch {
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		if !ready {
			// Nothing was sent, so this is not a limit that the job reached.
			return FailureStart, true
		}
		return FailureDeadline, true
	case ctx.Err() != nil:
		return FailureCanceled, true
	// Before stopped: a cancel command can end in a shutdown of its own.
	case stream != nil && stream.cancelSent == v1.CancelReason_CANCEL_REASON_DEADLINE:
		return FailureDeadline, true
	case stopped || (stream != nil && stream.cancelSent != v1.CancelReason_CANCEL_REASON_UNSPECIFIED):
		return FailureCanceled, true
	}
	return 0, false
}

// sessionFailure runs after the worker's owner has finished, or has given up.
func (w *worker) sessionFailure(err error, stream *jobStream) *Failure {
	failure := &Failure{ExitCode: -1, cause: err}
	failure.Kind = w.failureKind(err, stream)
	if failure.Kind == FailureExit && w.leftOverMemory {
		return &Failure{Kind: FailureLimit, Resource: ResourceMemory, ExitCode: -1, cause: err}
	}
	switch failure.Kind {
	case FailureJob:
		failure.JobError = stream.jobError
	case FailureExit:
		if w.state != nil {
			failure.ExitCode = w.state.ExitCode()
		}
	case FailureLimit:
		failure.Resource = w.exceeded
	}
	return failure
}

func (w *worker) failureKind(err error, stream *jobStream) FailureKind {
	w.supervisor.mu.Lock()
	unhealthy := w.unhealthy
	w.supervisor.mu.Unlock()
	var incompatible *contract.IncompatibleWorkerError
	var startup workerStartupFailure
	switch {
	case unhealthy || errors.Is(err, errWorkerUnhealthy):
		return FailureUnhealthy
	case errors.As(err, &incompatible):
		return FailureIncompatible
	case errors.As(err, &startup):
		return FailureStart
	case errors.Is(err, errWorkerOverLimit):
		return FailureLimit
	case errors.Is(err, errWorkerServer), errors.Is(err, errWorkerUnmeasured):
		return FailureHost
	case stream != nil && stream.blame == blameProtocol:
		return FailureProtocol
	case stream != nil && stream.jobFailed:
		return FailureJob
	case stream != nil && stream.blame == blameWorkerLeft:
		return FailureExit
	}
	return FailureHost
}
