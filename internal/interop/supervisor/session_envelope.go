// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"io"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

// transportMessageLimit is the largest message that gRPC sends or accepts here.
const transportMessageLimit = 4 << 20

var (
	errWorkerJobFailed = errors.New("worker reported a failed job")
	// errJobFinished is nobody's fault: the worker's final result can arrive
	// while the host is still sending.
	errJobFinished = errors.New("worker job has already finished")
)

type jobState uint8

const (
	jobIdle jobState = iota
	jobRunning
	jobFinished
)

// credit counts what one side may still send: message data and messages.
type credit struct{ bytes, messages uint64 }

// messageCost charges at least one byte, so that credit for any message can be
// granted again: a grant without bytes is invalid.
func messageCost(size int) credit { return credit{bytes: uint64(max(size, 1)), messages: 1} }

func (c *credit) add(grant *v1.StreamCredit) bool {
	bytes, messages := c.bytes+grant.GetBytes(), c.messages+grant.GetMessages()
	if bytes <= c.bytes || messages <= c.messages {
		return false // Zero, or more than the counter can hold.
	}
	c.bytes, c.messages = bytes, messages
	return true
}

func (c *credit) take(cost credit) bool {
	if cost.bytes > c.bytes || cost.messages > c.messages {
		return false
	}
	c.bytes -= cost.bytes
	c.messages -= cost.messages
	return true
}

// blame says whose fault ended a stream.
type blame uint8

const (
	blameNone       blame = iota
	blameHost             // The host sent, or tried to send, something invalid.
	blameProtocol         // The worker sent something invalid.
	blameWorkerLeft       // The worker closed the stream or its connection.
)

// jobStream gives the continuation only the validated message interface.
// Like gRPC, it allows one sender and one receiver concurrently.
type jobStream struct {
	stream   contract.SessionStream
	jobID    string
	rejected chan<- error // Nil until READY is confirmed.
	// startGrace is called before a cancel command is sent, which can block.
	startGrace func()
	settle     func(completed bool) // Called with the final result, before it is released.
	// disconnect closes the worker's connection, which releases a blocked send.
	disconnect func()
	maxMessage int    // The limit that the host stated. Zero means the transport's.
	sent       uint64 // Owned by the sender.
	received   uint64 // Owned by the receiver.

	mu           sync.Mutex
	err          error
	state        jobState
	dispatching  chan struct{}
	blame        blame
	cancelSent   v1.CancelReason
	sourceCredit credit // Granted by the worker for source blocks.
	recordCredit credit // Granted by the host for records.
	jobFailed    bool
	jobError     v1.JobError
}

func (s *jobStream) Context() context.Context { return s.stream.Context() }

func (s *jobStream) Send(command *v1.HostCommand) error {
	if err := s.failure(); err != nil {
		return err
	}
	if err := validateEnvelope(command.GetSequence(), s.sent, command.GetJobId(), s.expectedJob(s.sent == 0)); err != nil {
		return s.reject(blameHost, err)
	}
	if command.GetCommand() == nil || (s.sent != 0 && command.GetHello() != nil) {
		return s.reject(blameHost, status.Error(codes.InvalidArgument, "invalid host command envelope"))
	}
	if proto.Size(command) > s.messageLimit() {
		return s.reject(blameHost, status.Error(codes.ResourceExhausted, "host command is over the message limit"))
	}
	if err := s.bookCredit(command); err != nil {
		return err
	}
	_, execute := command.GetCommand().(*v1.HostCommand_Execute)
	if execute {
		if err := s.beginExecute(); err != nil {
			return err
		}
	}
	if cancel := command.GetCancel(); cancel != nil {
		s.noteCancel(cancel.GetReason())
		if s.startGrace != nil {
			s.startGrace()
		}
	}
	err := s.stream.Send(command)
	if err != nil {
		s.noteUnfinished(sendBlame(err))
	}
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
		s.note(receiveBlame(err))
		return nil, err
	}
	if err := validateEnvelope(event.GetSequence(), s.received, event.GetJobId(), s.expectedJob(s.received < 2)); err != nil {
		return nil, s.reject(blameProtocol, err)
	}
	if event.GetEvent() == nil || (s.received >= 2 &&
		(event.GetHello() != nil || event.GetHealth().GetState() == v1.WorkerState_WORKER_STATE_READY)) {
		return nil, s.reject(blameProtocol, status.Error(codes.InvalidArgument, "invalid worker event envelope"))
	}
	if proto.Size(event) > s.messageLimit() {
		return nil, s.reject(blameProtocol, status.Error(codes.ResourceExhausted, "worker event is over the message limit"))
	}
	if err := s.acceptJobEvent(event); err != nil {
		return nil, err
	}
	s.received = event.GetSequence()
	return event, nil
}

// sendNext numbers a command and sends it.
func (s *jobStream) sendNext(command *v1.HostCommand) error {
	command.JobId, command.Sequence = s.jobID, s.sent+1
	return s.Send(command)
}

func (s *jobStream) messageLimit() int {
	if s.maxMessage == 0 {
		return transportMessageLimit
	}
	return s.maxMessage
}

// sourceRoom is what the sender may still send. Only the sender reduces it.
func (s *jobStream) sourceRoom() credit {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sourceCredit
}

// bookCredit runs before the command is sent, because the worker can use a
// grant before Send returns. It refuses a block without credit and never
// waits: the caller may be the one that has to grant the worker its own credit.
func (s *jobStream) bookCredit(command *v1.HostCommand) error {
	source, grant := command.GetSource(), command.GetRecordCredit()
	if source == nil && grant == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	switch {
	case s.err != nil:
		return s.err
	case s.state == jobFinished:
		return errJobFinished
	case source != nil && !s.sourceCredit.take(messageCost(len(source.GetChunk()))):
		return s.rejectLocked(blameHost, status.Error(codes.ResourceExhausted, "host sent source data without credit"))
	case grant != nil && !s.recordCredit.add(grant):
		return s.rejectLocked(blameHost, status.Error(codes.InvalidArgument, "invalid record credit"))
	}
	return nil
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

// sendBlame tells a message that the host could not send from a worker that is
// gone. gRPC reports the first with one of these codes before any write.
func sendBlame(err error) blame {
	switch status.Code(err) {
	case codes.ResourceExhausted, codes.Internal:
		return blameHost
	}
	return blameWorkerLeft
}

// receiveBlame tells a worker that is gone from one whose message could not be
// accepted, such as one over the size limit. The stream's context cannot tell:
// gRPC ends it in both cases.
func receiveBlame(err error) blame {
	if errors.Is(err, io.EOF) {
		return blameWorkerLeft
	}
	switch status.Code(err) {
	case codes.Canceled, codes.DeadlineExceeded, codes.Unavailable:
		return blameWorkerLeft
	}
	return blameProtocol
}

func (s *jobStream) note(who blame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.noteLocked(who)
}

// noteLocked keeps the first fault. A worker that left is a weaker reason:
// refusing a message in one direction ends the stream, and the other direction
// can report that as a departure first.
func (s *jobStream) noteLocked(who blame) {
	if s.blame == blameNone || s.blame == blameWorkerLeft {
		s.blame = who
	}
}

// noteDeparture records a worker that left before the continuation started or
// while it was not using the stream. After a final result that ended nothing,
// so what fails next is not the worker's fault.
func (s *jobStream) noteDeparture() { s.noteUnfinished(blameWorkerLeft) }

func (s *jobStream) noteUnfinished(who blame) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state != jobFinished {
		s.noteLocked(who)
	}
}

func (s *jobStream) noteCancel(reason v1.CancelReason) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if reason == v1.CancelReason_CANCEL_REASON_UNSPECIFIED {
		reason = v1.CancelReason_CANCEL_REASON_REQUESTED // It is still a cancel.
	}
	if s.cancelSent == v1.CancelReason_CANCEL_REASON_UNSPECIFIED {
		s.cancelSent = reason
	}
}

func (s *jobStream) reject(who blame, err error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.rejectLocked(who, err)
}

func (s *jobStream) rejectLocked(who blame, err error) error {
	if s.err == nil {
		s.err = err
		s.noteLocked(who)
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
		return s.rejectLocked(blameHost, status.Error(codes.FailedPrecondition, "worker job was already dispatched"))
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
		_ = s.rejectLocked(sendBlame(err), err) // Send returns the transport error itself.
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
			s.note(blameWorkerLeft)
			return s.Context().Err()
		}
		s.mu.Lock()
	}
	defer s.mu.Unlock()
	if s.err != nil {
		return s.err
	}
	if s.state != jobRunning {
		return s.rejectLocked(blameProtocol, status.Error(codes.FailedPrecondition, "worker job is not running"))
	}
	if record := event.GetRecord(); record != nil && !s.recordCredit.take(messageCost(proto.Size(record))) {
		return s.rejectLocked(blameProtocol, status.Error(codes.ResourceExhausted, "worker sent a record without credit"))
	}
	if grant := event.GetSourceCredit(); grant != nil && !s.sourceCredit.add(grant) {
		return s.rejectLocked(blameProtocol, status.Error(codes.InvalidArgument, "invalid source credit"))
	}
	if event.GetCompleted() != nil || event.GetFailed() != nil {
		s.state = jobFinished
		if s.blame == blameWorkerLeft {
			s.blame = blameNone // A send can fail before this result is read.
		}
		if s.settle != nil {
			s.settle(event.GetCompleted() != nil)
		}
	}
	if failed := event.GetFailed(); failed != nil {
		s.jobFailed, s.jobError = true, failed.GetCode()
	}
	return nil
}

func (s *jobStream) finishJob() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.state == jobRunning {
		return status.Error(codes.FailedPrecondition, "worker job ended without a terminal result")
	}
	if s.jobFailed {
		return errWorkerJobFailed
	}
	return nil
}
