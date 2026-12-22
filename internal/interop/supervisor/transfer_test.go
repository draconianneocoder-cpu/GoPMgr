// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/connectivity"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

const flowMessageLimit = 4096

// flowWindow is what the host lets the worker have under way. It is far less
// than what the worker sends, so the host has to return credit.
var flowWindow = credit{bytes: 8192, messages: 3}

func fixtureSource(chunk []byte) *v1.HostCommand {
	return &v1.HostCommand{Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{Chunk: chunk}}}
}

func fixtureRecordCredit(bytes, messages uint64) *v1.HostCommand {
	return &v1.HostCommand{Command: &v1.HostCommand_RecordCredit{RecordCredit: &v1.StreamCredit{Bytes: bytes, Messages: messages}}}
}

func fixtureSourceCredit(bytes, messages uint64) *v1.WorkerEvent {
	return &v1.WorkerEvent{Event: &v1.WorkerEvent_SourceCredit{SourceCredit: &v1.StreamCredit{Bytes: bytes, Messages: messages}}}
}

// fixtureRecord returns a record of the given encoded size, which must be 0,
// or at least 7 and less than 128.
func fixtureRecord(size int) *v1.WorkerEvent {
	record := &v1.ScheduleRecord{}
	if size > 0 {
		record.Body = &v1.ScheduleRecord_Project{Project: &v1.ProjectHeader{ReaderId: strings.Repeat("r", size-4)}}
	}
	return &v1.WorkerEvent{Event: &v1.WorkerEvent_Record{Record: record}}
}

// Each step is a message in one direction. Only the last may be refused.
func TestStreamCreditIsEnforced(t *testing.T) {
	finished := &v1.WorkerEvent{Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}}
	for _, tc := range []struct {
		name  string
		steps []proto.Message
		blame blame
	}{
		{"source within its credit", []proto.Message{fixtureSourceCredit(10, 2), fixtureSource(make([]byte, 9)), fixtureSource(make([]byte, 1))}, blameNone},
		{"credits add up", []proto.Message{fixtureSourceCredit(6, 1), fixtureSourceCredit(4, 1), fixtureSource(make([]byte, 10))}, blameNone},
		{"source without credit", []proto.Message{fixtureSource(nil)}, blameHost},
		{"source over its bytes", []proto.Message{fixtureSourceCredit(10, 2), fixtureSource(make([]byte, 11))}, blameHost},
		{"source over what is left", []proto.Message{fixtureSourceCredit(10, 3), fixtureSource(make([]byte, 9)), fixtureSource(make([]byte, 2))}, blameHost},
		{"source over its messages", []proto.Message{fixtureSourceCredit(10, 1), fixtureSource(make([]byte, 1)), fixtureSource(make([]byte, 1))}, blameHost},
		// Without this, returning the credit would need a grant of zero bytes.
		{"empty block costs one byte", []proto.Message{fixtureSourceCredit(1, 2), fixtureSource(nil), fixtureSource(nil)}, blameHost},

		{"records within their credit", []proto.Message{fixtureRecordCredit(21, 2), fixtureRecord(20), fixtureRecord(0)}, blameNone},
		{"record without credit", []proto.Message{fixtureRecord(0)}, blameProtocol},
		{"record over its bytes", []proto.Message{fixtureRecordCredit(19, 2), fixtureRecord(20)}, blameProtocol},
		{"record over its messages", []proto.Message{fixtureRecordCredit(100, 1), fixtureRecord(20), fixtureRecord(20)}, blameProtocol},
		{"empty record costs one byte", []proto.Message{fixtureRecordCredit(1, 2), fixtureRecord(0), fixtureRecord(0)}, blameProtocol},
		{"one direction's credit is not the other's", []proto.Message{fixtureSourceCredit(100, 9), fixtureRecord(20)}, blameProtocol},

		{"worker grants no bytes", []proto.Message{fixtureSourceCredit(0, 1)}, blameProtocol},
		{"worker grants no messages", []proto.Message{fixtureSourceCredit(1, 0)}, blameProtocol},
		{"worker's bytes overflow", []proto.Message{fixtureSourceCredit(math.MaxUint64, 1), fixtureSourceCredit(1, 1)}, blameProtocol},
		{"worker's messages overflow", []proto.Message{fixtureSourceCredit(1, math.MaxUint64), fixtureSourceCredit(1, 1)}, blameProtocol},
		{"host grants nothing", []proto.Message{fixtureRecordCredit(0, 0)}, blameHost},

		{"message over the stated limit", []proto.Message{fixtureRecordCredit(1000, 9), fixtureRecord(120)}, blameProtocol},
		// The host may still be sending when the worker's result arrives.
		{"grant after the result", []proto.Message{finished, fixtureRecordCredit(1, 1)}, blameNone},
		{"source after the result", []proto.Message{fixtureSourceCredit(1, 1), finished, fixtureSource(nil)}, blameNone},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var event *v1.WorkerEvent
			writes := 0
			stream := &jobStream{jobID: "job", sent: 2, received: 2, state: jobRunning, maxMessage: 100,
				rejected: make(chan error, 1), stream: lifecycleTestStream{
					ctx:  t.Context(),
					send: func(*v1.HostCommand) error { writes++; return nil },
					recv: func() (*v1.WorkerEvent, error) { return event, nil },
				}}
			for i, step := range tc.steps {
				var err error
				before, sends := writes, false
				switch message := proto.Clone(step).(type) {
				case *v1.HostCommand:
					message.JobId, message.Sequence, sends = "job", stream.sent+1, true
					err = stream.Send(message)
				case *v1.WorkerEvent:
					message.JobId, message.Sequence = "job", stream.received+1
					event = message
					var got *v1.WorkerEvent
					if got, err = stream.Recv(); err != nil && got != nil {
						t.Error("refused event was delivered")
					}
				}
				late := sends && stream.state == jobFinished
				refused := i == len(tc.steps)-1 && (tc.blame != blameNone || late)
				if (err != nil) != refused || errors.Is(err, errJobFinished) != late {
					t.Fatalf("step %d = %v, want refused: %t", i, err, refused)
				}
				if sends && (writes > before) == refused {
					t.Fatalf("step %d reached the transport: %t, refused: %t", i, writes > before, refused)
				}
			}
			if stream.blame != tc.blame || (len(stream.rejected) == 1) != (tc.blame != blameNone) {
				t.Fatalf("blame = %d, rejected = %d; want %d", stream.blame, len(stream.rejected), tc.blame)
			}
		})
	}
}

// The worker may answer before the host's Send returns.
func TestCreditCountsBeforeItIsSent(t *testing.T) {
	var stream *jobStream
	var received error
	stream = &jobStream{jobID: "job", sent: 2, received: 2, state: jobRunning, stream: lifecycleTestStream{
		ctx: t.Context(),
		send: func(*v1.HostCommand) error {
			_, received = stream.Recv()
			return nil
		},
		recv: func() (*v1.WorkerEvent, error) {
			record := fixtureRecord(20)
			record.JobId, record.Sequence = "job", 3
			return record, nil
		},
	}}
	grant := fixtureRecordCredit(20, 1)
	grant.JobId, grant.Sequence = "job", 3
	if err := stream.Send(grant); err != nil || received != nil {
		t.Fatalf("grant = %v, the record it allows = %v", err, received)
	}
}

// A worker's result can close the connection while the host is sending.
func TestLostConnectionAfterTheResultIsNobodysFault(t *testing.T) {
	for _, resultFirst := range []bool{true, false} {
		stream := &jobStream{jobID: "job", sent: 2, received: 2, state: jobRunning, sourceCredit: credit{1, 1}}
		receive := func() {
			if _, err := stream.Recv(); err != nil {
				t.Errorf("result: %v", err)
			}
		}
		stream.stream = lifecycleTestStream{ctx: t.Context(),
			send: func(*v1.HostCommand) error {
				if resultFirst {
					receive()
				}
				return status.Error(codes.Unavailable, "fixture connection closed")
			},
			recv: func() (*v1.WorkerEvent, error) {
				return &v1.WorkerEvent{JobId: "job", Sequence: 3,
					Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}}, nil
			},
		}
		block := fixtureSource(nil)
		block.JobId, block.Sequence = "job", 3
		err := stream.Send(block)
		if !resultFirst {
			receive()
		}
		if err == nil || stream.blame != blameNone {
			t.Errorf("result first %t: send = %v, blame = %d; want an error and no blame", resultFirst, err, stream.blame)
		}
	}
}

func TestTransferNeedsRoomForOneMessage(t *testing.T) {
	for name, tc := range map[string]struct {
		limit  int
		window credit
	}{
		"window below the message limit": {flowMessageLimit, credit{flowMessageLimit - 1, 1}},
		"window without a message":       {flowMessageLimit, credit{flowMessageLimit, 0}},
		"limit below an empty block":     {20, credit{flowMessageLimit, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			stream := &jobStream{jobID: "job", sent: 1, received: 2, maxMessage: tc.limit, disconnect: func() {}, stream: lifecycleTestStream{
				ctx:  t.Context(),
				send: func(*v1.HostCommand) error { t.Error("host sent a command"); return nil },
				recv: func() (*v1.WorkerEvent, error) { return nil, io.EOF },
			}}
			job := transfer{execute: &v1.ExecuteCommand{}, source: strings.NewReader(""), window: tc.window}
			if _, err := job.run(stream); err == nil || stream.blame != blameHost {
				t.Fatalf("transfer = %v, blame = %d; want the host's fault", err, stream.blame)
			}
		})
	}
}

// flowFixtureWorker keeps its own account of both credits, so it notices a
// host that breaks them. Without another mode it hashes the source and sends
// records for each block.
func flowFixtureWorker(stream v1.WorkerSession_ConnectClient, conn *grpc.ClientConn, mode string, limit uint32) int {
	ctx := stream.Context()
	sequence := uint64(2)
	send := func(event *v1.WorkerEvent) error {
		sequence++
		event.JobId, event.Sequence = "fixture-job", sequence
		return stream.Send(event)
	}
	// Commands stay unread, so the host's writes stop once buffers are full.
	stopReading := func() int {
		for state := conn.GetState(); state == connectivity.Ready; state = conn.GetState() {
			if !conn.WaitForStateChange(ctx, state) {
				return 94
			}
		}
		return 21
	}
	switch mode {
	case "deaf", "fails-early", "half-closes":
		if send(fixtureSourceCredit(1<<30, 1<<20)) != nil {
			return 90
		}
		time.Sleep(200 * time.Millisecond) // The host fills the buffers.
		if mode == "fails-early" && send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Failed{Failed: &v1.JobFailed{
			Code: v1.JobError_JOB_ERROR_UNSUPPORTED_FORMAT}}}) != nil {
			return 90
		}
		if mode == "half-closes" && stream.CloseSend() != nil {
			return 90
		}
		return stopReading()
	case "crashes", "completes-early":
		if send(fixtureSourceCredit(100, 1)) != nil {
			return 90
		}
		for command := (*v1.HostCommand)(nil); command.GetSource() == nil; {
			var err error
			if command, err = stream.Recv(); err != nil {
				return 91
			}
		}
		if mode == "crashes" {
			if send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Progress{Progress: &v1.JobProgress{}}}) != nil {
				return 90
			}
			time.Sleep(200 * time.Millisecond) // The host has it by now.
			return 37
		}
		if send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}}) != nil {
			return 90
		}
		for {
			if _, err := stream.Recv(); err != nil {
				return 21
			}
		}
	}

	const sourceBytes, sourceMessages, recordsPerBlock = 10000, 4, 3
	var (
		mu       sync.Mutex
		changed  = sync.NewCond(&mu)
		unread   = int64(sourceBytes) // What the host may still send.
		blocks   = int64(sourceMessages)
		mayBytes int64 // What this worker may still send.
		maySend  int64
		pending  []int64 // Bytes of each block that was read and not granted again.
		complete bool
		broken   int
		ended    bool
	)
	digest := sha256.New()
	reader := make(chan struct{})
	go func() {
		defer close(reader)
		offset := uint64(0)
		for {
			command, err := stream.Recv()
			mu.Lock()
			switch {
			case err != nil:
				ended = true
			case proto.Size(command) > int(limit):
				broken = 96
			case command.GetSource() != nil:
				block := command.GetSource()
				cost := max(int64(len(block.GetChunk())), 1)
				unread, blocks = unread-cost, blocks-1
				if unread < 0 || blocks < 0 || block.GetOffset() != offset || complete {
					broken = 97
				}
				offset += uint64(len(block.GetChunk()))
				_, _ = digest.Write(block.GetChunk())
				complete = block.GetLast()
				pending = append(pending, cost)
			case command.GetRecordCredit() != nil:
				mayBytes += int64(command.GetRecordCredit().GetBytes())
				maySend += int64(command.GetRecordCredit().GetMessages())
			default:
				broken = 98
			}
			stop := ended || broken != 0
			changed.Broadcast()
			mu.Unlock()
			if stop {
				return
			}
		}
	}()
	record := &v1.ScheduleRecord{Body: &v1.ScheduleRecord_Project{Project: &v1.ProjectHeader{ReaderId: strings.Repeat("r", 3000)}}}
	recordCost := int64(proto.Size(record))
	// wait holds mu on return, and reports a session that has ended.
	wait := func(ready func() bool) bool {
		mu.Lock()
		for !ready() && !ended && broken == 0 {
			changed.Wait()
		}
		return !ended && broken == 0
	}
	exit := func() int {
		mu.Unlock()
		if broken != 0 {
			_ = conn.Close()
			return broken
		}
		return 21
	}
	if send(fixtureSourceCredit(sourceBytes, sourceMessages)) != nil {
		return 90
	}
	records := uint64(0)
	for {
		if !wait(func() bool { return len(pending) > 0 || complete }) {
			return exit()
		}
		if len(pending) == 0 {
			break
		}
		returned := pending[0]
		pending = pending[1:]
		if mode == "keeps-credit" {
			returned = 0
		}
		mu.Unlock()
		// More than the host's window holds, and before the block's credit goes
		// back. A host that waits for that credit first would never move again.
		for range recordsPerBlock {
			if !wait(func() bool { return mayBytes >= recordCost && maySend > 0 }) {
				return exit()
			}
			mayBytes, maySend = mayBytes-recordCost, maySend-1
			mu.Unlock()
			if send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Record{Record: record}}) != nil {
				<-reader
				return 21
			}
			records++
		}
		mu.Lock()
		unread, blocks = unread+returned, blocks+1
		mu.Unlock()
		if returned > 0 && send(fixtureSourceCredit(uint64(returned), 1)) != nil {
			<-reader
			return 21
		}
		if send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Progress{Progress: &v1.JobProgress{Processed: records}}}) != nil {
			<-reader
			return 21
		}
	}
	sum := hex.EncodeToString(digest.Sum(nil))
	mu.Unlock()
	if send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{
		LogicalDigest: &v1.LogicalDigest{Digest: &v1.ArtifactDigest{Sha256Hex: sum}}, RecordCount: records}}}) != nil {
		return 90
	}
	<-reader // Discards what the host sent before it had the result.
	mu.Lock()
	return exit()
}

type endlessSource struct{}

func (endlessSource) Read(p []byte) (int, error) { return len(p), nil }

func TestTransferMovesSourceAndRecords(t *testing.T) {
	content := make([]byte, 1<<20)
	_, _ = rand.NewChaCha8([32]byte{1}).Read(content)
	for name, size := range map[string]int{"empty": 0, "one byte": 1, "many blocks": len(content)} {
		t.Run(name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run := startFixture(t, &owner, "worker-test-grpc-flow-transfers")
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var records uint64
			completed, err := runTransfer(ctx, run, "schedule.inspect", transfer{
				// A source that returns less than was asked for is not at its end.
				source: iotest.HalfReader(bytes.NewReader(content[:size])),
				window: flowWindow,
				accept: func(_ context.Context, event *v1.WorkerEvent) error {
					if event.GetRecord() != nil {
						records++
					}
					return nil
				},
			})
			if err != nil {
				t.Fatalf("transfer: %v (worker exit %v)", err, run.state)
			}
			sum := sha256.Sum256(content[:size])
			if got := completed.GetLogicalDigest().GetDigest().GetSha256Hex(); got != hex.EncodeToString(sum[:]) {
				t.Errorf("worker read a source with digest %s, want %x", got, sum)
			}
			if records == 0 || records != completed.GetRecordCount() {
				t.Errorf("host accepted %d records, worker sent %d", records, completed.GetRecordCount())
			}
			if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
				t.Errorf("worker exit = %v, escalated = %t", run.state, run.escalated)
			}
		})
	}
}

// Whatever ends a transfer has to end both directions, also when each side is
// waiting for the other or the host's write is stuck in the transport.
func TestEndedTransferLeavesNothingBlocked(t *testing.T) {
	errFixture := errors.New("fixture failure")
	blockUntilDone := func(ctx context.Context, _ *v1.WorkerEvent) error {
		<-ctx.Done()
		return ctx.Err()
	}
	for _, tc := range []struct {
		name, mode string
		source     io.Reader
		accept     func(context.Context, *v1.WorkerEvent) error
		cancel     bool
		want       Failure
		cause      error
	}{
		{name: "caller cancels while both sides wait", mode: "keeps-credit", accept: blockUntilDone, cancel: true,
			want: Failure{Kind: FailureCanceled, ExitCode: -1}},
		{name: "caller cancels while a write is stuck", mode: "deaf", cancel: true,
			want: Failure{Kind: FailureCanceled, ExitCode: -1}},
		{name: "worker fails while a write is stuck", mode: "fails-early",
			want: Failure{Kind: FailureJob, JobError: v1.JobError_JOB_ERROR_UNSUPPORTED_FORMAT, ExitCode: -1}},
		{name: "worker closes its side while a write is stuck", mode: "half-closes",
			want: Failure{Kind: FailureExit, ExitCode: 21}},
		{name: "worker crashes", mode: "crashes", want: Failure{Kind: FailureExit, ExitCode: 37}},
		{name: "worker crashes while the host accepts its data", mode: "crashes", accept: blockUntilDone,
			want: Failure{Kind: FailureExit, ExitCode: 37}},
		{name: "worker completes before the source ends", mode: "completes-early",
			want: Failure{Kind: FailureProtocol, ExitCode: -1}},
		{name: "source is cut short", mode: "transfers",
			source: io.MultiReader(io.LimitReader(endlessSource{}, 50000), iotest.ErrReader(io.ErrUnexpectedEOF)),
			want:   Failure{Kind: FailureHost, ExitCode: -1}, cause: io.ErrUnexpectedEOF},
		{name: "host refuses a record", mode: "transfers",
			accept: func(_ context.Context, event *v1.WorkerEvent) error {
				if event.GetRecord() != nil {
					return errFixture
				}
				return nil
			},
			want: Failure{Kind: FailureHost, ExitCode: -1}, cause: errFixture},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run := startFixture(t, &owner, "worker-test-grpc-flow-"+tc.mode)
			ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
			defer cancel()
			if tc.source == nil {
				tc.source = endlessSource{}
			}
			if tc.accept == nil {
				tc.accept = func(context.Context, *v1.WorkerEvent) error { return nil }
			}
			if tc.cancel {
				// Long enough for both sides to have stopped moving.
				timer := time.AfterFunc(time.Second, cancel)
				defer timer.Stop()
			}
			began := time.Now()
			_, err := runTransfer(ctx, run, "schedule.inspect", transfer{source: tc.source, window: flowWindow, accept: tc.accept})
			requireFailure(t, err, tc.want)
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Errorf("failure = %v, want cause %v", err, tc.cause)
			}
			if took := time.Since(began); took > 6*time.Second {
				t.Errorf("session took %v to end", took)
			}
			if run.state == nil || run.escalated {
				t.Errorf("worker exit = %v, escalated = %t; want it to leave by itself", run.state, run.escalated)
			}
		})
	}
}

func runTransfer(ctx context.Context, run *worker, capability string, job transfer) (completed *v1.JobCompleted, err error) {
	job.execute = &v1.ExecuteCommand{CapabilityId: capability}
	err = run.serveNegotiatedSession(ctx, time.Now().Add(8*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, jobID: "fixture-job",
		limits: &v1.SessionLimits{MaxMessageBytes: flowMessageLimit},
	}, func(stream *jobStream) error {
		var err error
		completed, err = job.run(stream)
		return err
	})
	return completed, err
}

// The transport refuses more, and the worker would be blamed for it.
func TestHostOffersNoMessageLimitAboveTheTransports(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startFixture(t, &owner, "worker-test-grpc-disjoint")
	err := run.serveNegotiatedSession(t.Context(), time.Now().Add(6*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, jobID: "fixture-job",
		limits: &v1.SessionLimits{MaxMessageBytes: transportMessageLimit + 1},
	}, func(*jobStream) error { return errors.New("unexpected job") })
	requireFailure(t, err, Failure{Kind: FailureHost, ExitCode: -1})
}
