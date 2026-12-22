// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

type jobState uint8

const (
	jobIdle jobState = iota
	jobRunning
	jobFinished
)

// jobStream gives the continuation only the validated message interface.
// Like gRPC, it allows one sender and one receiver concurrently.
type jobStream struct {
	stream   contract.SessionStream
	jobID    string
	rejected chan<- error // Nil until READY is confirmed.
	sent     uint64       // Owned by the sender.
	received uint64       // Owned by the receiver.

	mu          sync.Mutex
	err         error
	state       jobState
	dispatching chan struct{}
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
	_, execute := command.GetCommand().(*v1.HostCommand_Execute)
	if execute {
		if err := s.beginExecute(); err != nil {
			return err
		}
	}
	err := s.stream.Send(command)
	if execute {
		s.endExecute(err)
	}
	if err != nil {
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
	if err := s.acceptJobEvent(event); err != nil {
		return nil, err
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
	return s.rejectLocked(err)
}

func (s *jobStream) rejectLocked(err error) error {
	if s.err == nil {
		s.err = err
		if s.rejected != nil {
			s.rejected <- err
		}
	}
	return s.err
}

func (s *jobStream) beginExecute() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if s.state != jobIdle {
		return s.rejectLocked(status.Error(codes.FailedPrecondition, "worker job was already dispatched"))
	}
	s.dispatching = make(chan struct{})
	return nil
}

func (s *jobStream) endExecute(err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err == nil {
		s.state = jobRunning
	} else {
		_ = s.rejectLocked(err) // Send returns the transport error itself.
	}
	close(s.dispatching)
	s.dispatching = nil
}

func (s *jobStream) acceptJobEvent(event *v1.WorkerEvent) error {
	if event.GetHello() != nil || event.GetHealth() != nil {
		return s.failure()
	}

	s.mu.Lock()
	if pending := s.dispatching; pending != nil {
		// A fast worker can reply before Send returns. Do not release job
		// data until that send has succeeded. Never hold the lock across I/O.
		s.mu.Unlock()
		select {
		case <-pending:
		case <-s.Context().Done():
			return s.Context().Err()
		}
		s.mu.Lock()
	}
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if s.state != jobRunning {
		return s.rejectLocked(status.Error(codes.FailedPrecondition, "worker job is not running"))
	}
	if event.GetCompleted() != nil || event.GetFailed() != nil {
		s.state = jobFinished
	}
	return nil
}

func (s *jobStream) finishJob() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == jobRunning {
		return status.Error(codes.FailedPrecondition, "worker job ended without a terminal result")
	}
	return nil
}
