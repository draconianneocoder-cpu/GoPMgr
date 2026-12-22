// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"time"

	"gopmgr/internal/interop/contract"
	"gopmgr/internal/interop/ipc"
)

// runJob launches a worker and runs one job on it. A worker that fails to
// start is replaced once, as plan B.9 allows: nothing was sent to it, so the
// continuation runs at most once. Each attempt gets its own process, endpoint,
// credential and handshake time. ctx bounds both attempts together.
//
// If every slot is in use, the job waits for one, for at most slotWait.
func (s *supervisor) runJob(ctx context.Context, transport ipc.Transport, launch workerLaunch,
	slotWait, handshake time.Duration, offer sessionOffer, continueSession func(contract.SessionStream) error) error {
	attempt := func(slotWait time.Duration) error {
		run, err := s.start(ctx, slotWait, transport, launch)
		if err != nil {
			return err
		}
		return run.serveNegotiatedSession(ctx, time.Now().Add(handshake), offer, continueSession)
	}
	err := attempt(slotWait)
	// A failed start also covers a caller's deadline that passed before READY.
	if isFailure(err, FailureStart) && ctx.Err() == nil {
		// Another worker may have taken the slot. The first failure then says
		// more than a full host does, so the retry does not wait again.
		if second := attempt(0); !isFailure(second, FailureBusy) {
			err = second
		}
	}
	// A launch does not watch ctx, so it can fail after the caller canceled. A
	// cancel also ends the wait for a slot.
	if (isFailure(err, FailureStart) || isFailure(err, FailureBusy)) && errors.Is(ctx.Err(), context.Canceled) {
		return &Failure{Kind: FailureCanceled, ExitCode: -1, cause: errors.Join(context.Cause(ctx), err)}
	}
	return err
}

func isFailure(err error, kind FailureKind) bool {
	var failure *Failure
	return errors.As(err, &failure) && failure.Kind == kind
}
