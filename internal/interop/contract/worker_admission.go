// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"crypto/hmac"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"sync"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// NewWorkerAdmission returns the stream interceptor for one worker launch on
// a dedicated gRPC server behind OS peer admission. The IDs must come from the
// trusted launch record. The caller owns the key and the server lifetime.
// The interceptor retains the expected proof until the first admission.
func NewWorkerAdmission(key *[32]byte, operationID, workerID string) (grpc.StreamServerInterceptor, error) {
	if key == nil {
		return nil, errors.New("missing worker launch credential")
	}
	// ADR-010 preserves the G0 worker-to-host transcript and metadata.
	mac := hmac.New(sha256.New, key[:])
	mac.Write([]byte("gopmgr-g0spike/connect/v1\x00"))
	mac.Write([]byte(operationID))
	mac.Write([]byte{0})
	mac.Write([]byte(workerID))
	var expected [sha256.Size * 2]byte
	hex.Encode(expected[:], mac.Sum(nil))

	var mu sync.Mutex
	used := false
	denied := status.Error(codes.Unauthenticated, "worker connection proof refused")
	return func(srv any, stream grpc.ServerStream, info *grpc.StreamServerInfo, handler grpc.StreamHandler) error {
		if info.FullMethod != v1.WorkerSession_Connect_FullMethodName {
			return denied
		}
		values := metadata.ValueFromIncomingContext(stream.Context(), "x-g0-proof")
		if len(values) != 1 {
			return denied
		}

		mu.Lock()
		accepted := !used && subtle.ConstantTimeCompare([]byte(values[0]), expected[:]) == 1
		if accepted {
			used = true
			clear(expected[:])
		}
		mu.Unlock()
		if !accepted {
			return denied
		}
		return handler(srv, stream)
	}, nil
}
