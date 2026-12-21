// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"context"
	"errors"
	"io"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// SessionStream exposes the typed messages used by the host handshake and continuation.
type SessionStream interface {
	Context() context.Context
	Send(*v1.HostCommand) error
	Recv() (*v1.WorkerEvent, error)
}

// ExchangeHostReady sends the host proof and waits for READY on the same stream.
// The caller owns transport admission, the handshake deadline, the key lifetime,
// and envelope validation. selectHello supplies the negotiated HostHello and
// its envelope. The caller may release commands only after a successful exchange.
func ExchangeHostReady(stream SessionStream, key *[32]byte, operationID string,
	selectHello func(*v1.WorkerHello) (*v1.HostCommand, error)) error {
	first, err := receiveHandshakeEvent(stream)
	if err != nil {
		return err
	}
	hello := first.GetHello()
	if hello == nil {
		return status.Error(codes.FailedPrecondition, "expected worker hello")
	}
	// Keep the proof bound to the nonce received from the stream, even if
	// selection changes the mutable protobuf offer.
	proof, err := HostProof(key, hello.GetNonceHex(), operationID)
	if err != nil {
		return status.Error(codes.InvalidArgument, "could not form host proof")
	}
	selected, err := selectHello(hello)
	if err != nil {
		return err
	}
	if selected.GetHello() == nil {
		return status.Error(codes.Internal, "host hello was not selected")
	}
	response := proto.CloneOf(selected)
	response.GetHello().OperationId = operationID
	response.GetHello().ProofHex = proof
	if err := stream.Send(response); err != nil {
		return err
	}
	event, err := receiveHandshakeEvent(stream)
	if err != nil {
		return err
	}
	if event.GetHealth().GetState() != v1.WorkerState_WORKER_STATE_READY {
		return status.Error(codes.FailedPrecondition, "expected worker readiness confirmation")
	}
	if err := stream.Context().Err(); err != nil {
		return status.FromContextError(err).Err()
	}
	return nil
}

func receiveHandshakeEvent(stream SessionStream) (*v1.WorkerEvent, error) {
	event, err := stream.Recv()
	if errors.Is(err, io.EOF) {
		return nil, status.Error(codes.FailedPrecondition, "worker closed before completing handshake")
	}
	return event, err
}
