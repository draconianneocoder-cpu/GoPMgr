// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"context"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

// jobStream gives the continuation only the validated message interface.
// Like gRPC, it allows one sender and one receiver concurrently.
type jobStream struct {
	stream   contract.SessionStream
	jobID    string
	rejected chan<- error
	sent     uint64 // Owned by the sender.
	received uint64 // Owned by the receiver.

	mu  sync.Mutex
	err error
}

func (s *jobStream) Context() context.Context { return s.stream.Context() }

func (s *jobStream) Send(command *v1.HostCommand) error {
	if err := s.failure(); err != nil {
		return err
	}
	if err := validateEnvelope(command.GetSequence(), s.sent, command.GetJobId(), s.expectedJob(s.sent == 0)); err != nil {
		return s.reject(err)
	}
	if command.GetCommand() == nil || (s.sent != 0 && command.GetHello() != nil) {
		return s.reject(status.Error(codes.InvalidArgument, "invalid host command envelope"))
	}
	if err := s.stream.Send(command); err != nil {
		return err
	}
	s.sent = command.GetSequence()
	return nil
}

func (s *jobStream) Recv() (*v1.WorkerEvent, error) {
	if err := s.failure(); err != nil {
		return nil, err
	}
	event, err := s.stream.Recv()
	if failure := s.failure(); failure != nil {
		return nil, failure
	}
	if err != nil {
		return nil, err
	}
	if err := validateEnvelope(event.GetSequence(), s.received, event.GetJobId(), s.expectedJob(s.received < 2)); err != nil {
		return nil, s.reject(err)
	}
	if event.GetEvent() == nil || (s.received >= 2 &&
		(event.GetHello() != nil || event.GetHealth().GetState() == v1.WorkerState_WORKER_STATE_READY)) {
		return nil, s.reject(status.Error(codes.InvalidArgument, "invalid worker event envelope"))
	}
	s.received = event.GetSequence()
	return event, nil
}

func (s *jobStream) expectedJob(startup bool) string {
	if startup {
		return ""
	}
	return s.jobID
}

func validateEnvelope(sequence, previous uint64, jobID, expectedJob string) error {
	// Subtract only after checking for zero so a full uint64 range cannot wrap.
	if sequence == 0 || sequence-1 != previous {
		return status.Error(codes.InvalidArgument, "invalid session message sequence")
	}
	if jobID != expectedJob {
		return status.Error(codes.InvalidArgument, "invalid session message job ID")
	}
	return nil
}

func (s *jobStream) failure() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

func (s *jobStream) reject(err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err == nil {
		s.err = err
		s.rejected <- err
	}
	return s.err
}
