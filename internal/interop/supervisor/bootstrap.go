// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"crypto/rand"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"google.golang.org/protobuf/proto"

	"gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

const (
	bootstrapVersion  = 1
	bootstrapMaxBytes = 4 << 10
	bootstrapLifetime = 60 * time.Second
)

type bootstrapIdentity struct {
	operationID  string
	workerID     string
	minimumMinor uint32
	maximumMinor uint32
}

func prepareBootstrap(identity bootstrapIdentity, endpoint ipc.Descriptor, expires time.Time) ([]byte, *[32]byte, error) {
	if identity.operationID == "" || identity.workerID == "" ||
		endpoint.TransportID == "" || endpoint.Address == "" ||
		identity.minimumMinor > identity.maximumMinor {
		return nil, nil, errors.New("incomplete worker bootstrap metadata")
	}
	credential := new([32]byte)
	message := &interopv1.Bootstrap{
		Version:         bootstrapVersion,
		OperationId:     identity.operationID,
		WorkerId:        identity.workerID,
		TransportId:     endpoint.TransportID,
		Address:         endpoint.Address,
		Credential:      credential[:],
		ExpiresUnixMs:   expires.UnixMilli(),
		MinimumProtocol: &interopv1.ProtocolVersion{Major: 1, Minor: identity.minimumMinor},
		MaximumProtocol: &interopv1.ProtocolVersion{Major: 1, Minor: identity.maximumMinor},
	}
	size := proto.Size(message)
	if size >= bootstrapMaxBytes {
		return nil, nil, errors.New("worker bootstrap exceeds frame limit")
	}
	var prefix [binary.MaxVarintLen64]byte
	prefixSize := binary.PutUvarint(prefix[:], uint64(size))
	if size+prefixSize > bootstrapMaxBytes {
		return nil, nil, errors.New("worker bootstrap exceeds frame limit")
	}
	if _, err := io.ReadFull(rand.Reader, credential[:]); err != nil {
		clear(credential[:])
		return nil, nil, fmt.Errorf("generate worker bootstrap credential: %w", err)
	}
	frame := make([]byte, prefixSize, size+prefixSize)
	copy(frame, prefix[:prefixSize])
	encoded, err := (proto.MarshalOptions{}).MarshalAppend(frame, message)
	if err != nil {
		clear(frame[:cap(frame)])
		clear(credential[:])
		return nil, nil, fmt.Errorf("encode worker bootstrap: %w", err)
	}
	return encoded, credential, nil
}

func sendBootstrap(writer *os.File, frame []byte, expires time.Time) error {
	if !time.Now().Before(expires) {
		return errBootstrapExpired
	}
	if err := writer.SetWriteDeadline(expires); err != nil {
		return fmt.Errorf("set worker bootstrap deadline: %w", err)
	}
	n, err := writer.Write(frame)
	if err != nil {
		return fmt.Errorf("write worker bootstrap: %w", err)
	}
	if n != len(frame) {
		return fmt.Errorf("write worker bootstrap: %w", io.ErrShortWrite)
	}
	return nil
}

// workerStartupFailure is a classified failure before READY, joined with its
// cause. If cleanup also fails, the error can match errWorkerUnhealthy too.
// That takes precedence, because a startup failure allows a retry.
type workerStartupFailure string

const (
	errBootstrapExpired    workerStartupFailure = "worker bootstrap expired"
	workerBootstrapRefused workerStartupFailure = "worker refused the bootstrap"
	workerBootstrapExpired workerStartupFailure = "worker rejected an expired bootstrap"
	workerEndpointFailed   workerStartupFailure = "worker endpoint did not open"
	workerProcessFailed    workerStartupFailure = "worker process did not start"
	workerAdmissionFailed  workerStartupFailure = "worker could not be admitted"
	workerHandshakeExpired workerStartupFailure = "worker handshake timed out"
	workerNeverReady       workerStartupFailure = "worker failed before it was ready"
	workerScratchFailed    workerStartupFailure = "worker scratch directory was not created"
	workerOverLimitEarly   workerStartupFailure = "worker exceeded a limit before it was ready"
)

func (failure workerStartupFailure) Error() string { return string(failure) }

// The transport contract reserves these process exit codes for bootstrap.
func bootstrapExitFailure(exitCode int) error {
	switch exitCode {
	case 20:
		return workerBootstrapRefused
	case 24:
		return workerBootstrapExpired
	default:
		return nil
	}
}
