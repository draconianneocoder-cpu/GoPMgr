// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"io"
	"math"
	"sync"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// transfer is one job: it uploads the source while it takes the worker's
// records. Neither direction can hold up the other without end, because each
// side sends only what the other has granted and always keeps reading.
type transfer struct {
	execute *v1.ExecuteCommand
	// source is read to its end. A Read that blocks cannot be interrupted, so
	// it also delays the end of a canceled job.
	source io.Reader
	// window is how much record data the worker may have under way. It must
	// hold at least one message of the session's largest size.
	window credit
	// accept takes everything except credit, health and the final result. The
	// worker gets its credit back when accept returns, so a slow accept slows
	// the worker. When its context ends it must return the context's error:
	// any other error is taken for the host's own failure.
	accept func(context.Context, *v1.WorkerEvent) error
}

// upload is what the receiver tells the sender, and the reverse.
type upload struct {
	wake chan struct{} // Holds one signal: there may be something to send.
	stop chan struct{} // Closed when nothing more may be sent.

	mu       sync.Mutex
	returned credit // Record credit that the host has not granted again yet.
	complete bool   // The last source block is on its way.
}

func (u *upload) signal() {
	select {
	case u.wake <- struct{}{}:
	default:
	}
}

// run is a session's continuation. It returns the worker's result, which the
// caller must still validate. JobFailed is an error.
func (t transfer) run(stream *jobStream) (*v1.JobCompleted, error) {
	limit := stream.messageLimit()
	// The two length prefixes that grow with the chunk need up to 10 bytes.
	largest := limit - 10 - proto.Size(&v1.HostCommand{JobId: stream.jobID, Sequence: math.MaxUint64,
		Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{Offset: math.MaxUint64, Last: true}}})
	if largest < 1 || t.window.bytes < uint64(limit) || t.window.messages < 1 {
		return nil, stream.reject(blameHost, status.Error(codes.Internal, "job limits leave no room for a message"))
	}
	if err := stream.sendNext(&v1.HostCommand{Command: &v1.HostCommand_Execute{Execute: t.execute}}); err != nil {
		return nil, err
	}

	state := &upload{wake: make(chan struct{}, 1), stop: make(chan struct{}), returned: t.window}
	sent := make(chan struct{})
	go func() {
		defer close(sent)
		t.send(stream, state, largest)
	}()
	completed, err := t.receive(stream, state)
	// The worker may have stopped reading, which leaves a send waiting. Only
	// the end of the connection releases it.
	close(state.stop)
	stream.disconnect()
	<-sent
	if failure := stream.failure(); failure != nil {
		return nil, failure
	}
	return completed, err
}

func (t transfer) receive(stream *jobStream, state *upload) (*v1.JobCompleted, error) {
	for {
		event, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		switch message := event.GetEvent().(type) {
		case *v1.WorkerEvent_SourceCredit:
			state.signal()
			continue
		case *v1.WorkerEvent_Health:
			continue
		case *v1.WorkerEvent_Failed:
			return nil, errWorkerJobFailed
		case *v1.WorkerEvent_Completed:
			state.mu.Lock()
			complete := state.complete
			state.mu.Unlock()
			if !complete {
				return nil, stream.reject(blameProtocol,
					status.Error(codes.FailedPrecondition, "worker completed a job before its source ended"))
			}
			return message.Completed, nil
		}
		if err := t.accept(stream.Context(), event); err != nil {
			if ended := stream.Context().Err(); ended != nil && errors.Is(err, ended) {
				return nil, err // The session ended first, and it knows why.
			}
			return nil, stream.reject(blameHost, err)
		}
		if record := event.GetRecord(); record != nil {
			state.mu.Lock()
			state.returned.bytes += messageCost(proto.Size(record)).bytes
			state.returned.messages++
			state.mu.Unlock()
			state.signal()
		}
	}
}

// send is the only sender while it runs. It never waits for source credit with
// a grant in hand: the worker could be waiting for that grant.
func (t transfer) send(stream *jobStream, state *upload, largest int) {
	offset := uint64(0)
	for {
		state.mu.Lock()
		grant, complete := state.returned, state.complete
		state.returned = credit{}
		state.mu.Unlock()

		var command *v1.HostCommand
		room := stream.sourceRoom()
		switch {
		case grant.messages > 0:
			command = &v1.HostCommand{Command: &v1.HostCommand_RecordCredit{
				RecordCredit: &v1.StreamCredit{Bytes: grant.bytes, Messages: grant.messages}}}
		case !complete && room.messages > 0 && room.bytes > 0:
			// gRPC may keep a message after Send, so each block has its own.
			chunk := make([]byte, min(uint64(largest), room.bytes))
			size, last, err := readBlock(t.source, chunk)
			if err != nil {
				_ = stream.reject(blameHost, err)
				return
			}
			command = &v1.HostCommand{Command: &v1.HostCommand_Source{
				Source: &v1.SourceBlock{Offset: offset, Chunk: chunk[:size], Last: last}}}
			offset += uint64(size)
			if last {
				// Before the send: the worker can answer before it returns.
				state.mu.Lock()
				state.complete = true
				state.mu.Unlock()
			}
		default:
			select {
			case <-state.wake:
				continue
			case <-state.stop:
				return
			case <-stream.Context().Done():
				return
			}
		}
		if err := stream.sendNext(command); err != nil {
			if !errors.Is(err, errJobFinished) && sendBlame(err) == blameHost {
				_ = stream.reject(blameHost, err) // Otherwise the receiver would wait on.
			}
			return // The receiver reports a worker that is gone.
		}
	}
}

// readBlock fills block unless the source ends first. Unlike io.ReadFull it
// does not take a source's own io.ErrUnexpectedEOF for its end.
func readBlock(source io.Reader, block []byte) (size int, last bool, err error) {
	for idle := 0; size < len(block); {
		n, err := source.Read(block[size:])
		size += n
		if err == io.EOF {
			return size, true, nil
		}
		if err != nil {
			return size, false, err
		}
		if n > 0 {
			idle = 0
		} else if idle++; idle == 100 {
			return size, false, io.ErrNoProgress
		}
	}
	return size, false, nil
}
