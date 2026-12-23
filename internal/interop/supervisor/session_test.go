// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"math"
	"net"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

func workerProof(credential []byte, operationID, workerID string) string {
	auth := hmac.New(sha256.New, credential)
	_, _ = io.WriteString(auth, "gopmgr-g0spike/connect/v1\x00"+operationID+"\x00"+workerID)
	return hex.EncodeToString(auth.Sum(nil))
}

func grpcFixtureWorker(role string) int {
	bootstrap := readFixtureBootstrap()
	if bootstrap == nil {
		return 80
	}
	defer clear(bootstrap.Credential)
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()
	conn, err := grpc.NewClient("passthrough:///worker-fixture",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return dialFixture(ctx, bootstrap.Address)
		}))
	if err != nil {
		return 81
	}
	defer func() { _ = conn.Close() }()
	if role != "worker-test-grpc-no-proof" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-g0-proof",
			workerProof(bootstrap.Credential, bootstrap.OperationId, bootstrap.WorkerId))
	}
	stream, err := v1.NewWorkerSessionClient(conn).Connect(ctx)
	if err != nil {
		return 82
	}
	nonce := [32]byte{3, 7}
	if err := stream.Send(&v1.WorkerEvent{Sequence: 1, Event: &v1.WorkerEvent_Hello{Hello: &v1.WorkerHello{
		WorkerId: bootstrap.WorkerId, NonceHex: hex.EncodeToString(nonce[:]),
		MinimumProtocol: bootstrap.MinimumProtocol, MaximumProtocol: bootstrap.MaximumProtocol,
		RecordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
	}}}); err != nil && (role != "worker-test-grpc-no-proof" || !errors.Is(err, io.EOF)) {
		return 83
	}
	reply, err := stream.Recv()
	if role == "worker-test-grpc-disjoint" {
		if reply == nil && err != nil && ctx.Err() == nil {
			return 21
		}
		return 84
	}
	if role == "worker-test-grpc-no-proof" {
		if status.Code(err) == codes.Unauthenticated {
			return 21
		}
		return 84
	}
	if err != nil {
		return 84
	}
	host := hmac.New(sha256.New, bootstrap.Credential)
	_, _ = io.WriteString(host, "GoPMgr/interop/v1/host-proof\x00")
	host.Write(nonce[:])
	_, _ = io.WriteString(host, bootstrap.OperationId)
	hello := reply.GetHello()
	if hello.GetProofHex() != hex.EncodeToString(host.Sum(nil)) || hello.GetOperationId() != bootstrap.OperationId {
		return 85
	}
	if role == "worker-test-grpc-half-close" {
		// Leave the handshake but stay alive until the host ends the session.
		if err := stream.CloseSend(); err != nil {
			return 90
		}
		if _, err := stream.Recv(); err == nil || ctx.Err() != nil {
			return 91
		}
		return 21
	}
	if role == "worker-test-grpc-stall" {
		if _, err := stream.Recv(); err == nil || ctx.Err() != nil {
			return 86
		}
		return 21
	}
	ready := fixtureHealth(v1.WorkerState_WORKER_STATE_READY)
	ready.Sequence = 2
	if role == "worker-test-grpc-early-gap" {
		ready.Sequence = 3
	}
	if err := stream.Send(ready); err != nil {
		return 87
	}
	if role == "worker-test-grpc-lifecycle-early-record" || role == "worker-test-grpc-lifecycle-early-completed" {
		return sendLifecycleFixtureEvents(stream, role)
	}
	reply, err = stream.Recv()
	if role == "worker-test-grpc-bad-host" || role == "worker-test-grpc-early-gap" {
		if reply == nil && err != nil && ctx.Err() == nil {
			return 21
		}
		return 88
	}
	capability := "schedule.inspect"
	if role == otherWorkerRole {
		capability = "schedule.import"
	}
	if err != nil || reply.GetExecute().GetCapabilityId() != capability {
		return 88
	}
	if strings.HasPrefix(role, "worker-test-grpc-lifecycle-") {
		if grant, err := stream.Recv(); err != nil || grant.GetRecordCredit() == nil {
			return 89
		}
		return sendLifecycleFixtureEvents(stream, role)
	}
	if mode, ok := strings.CutPrefix(role, "worker-test-grpc-flow-"); ok {
		return flowFixtureWorker(stream, conn, mode, hello.GetLimits().GetMaxMessageBytes())
	}
	if strings.HasPrefix(role, "worker-test-grpc-ends-") {
		return endFixtureJob(stream, role)
	}
	event := fixtureHealth(v1.WorkerState_WORKER_STATE_DRAINING)
	event.JobId, event.Sequence = "fixture-job", 3
	switch role {
	case "worker-test-grpc-wrong-job":
		event.JobId = "other-job"
	case "worker-test-grpc-missing-job":
		event.JobId = ""
	case "worker-test-grpc-duplicate":
		event.Sequence = 2
	case "worker-test-grpc-gap":
		event.Sequence = 4
	}
	if err := stream.Send(event); err != nil {
		return 89
	}
	if role == "worker-test-grpc-ready" {
		if err := stream.Send(&v1.WorkerEvent{JobId: "fixture-job", Sequence: 4,
			Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}},
		}); err != nil {
			return 90
		}
	} else {
		next := fixtureHealth(v1.WorkerState_WORKER_STATE_DRAINING)
		next.JobId, next.Sequence = "fixture-job", 3
		_ = stream.Send(next)
	}
	_, _ = stream.Recv()
	return 21
}

func sendLifecycleFixtureEvents(stream v1.WorkerSession_ConnectClient, role string) int {
	record := &v1.WorkerEvent{JobId: "fixture-job", Sequence: 3,
		Event: &v1.WorkerEvent_Record{Record: &v1.ScheduleRecord{}}}
	completed := &v1.WorkerEvent{JobId: "fixture-job", Sequence: 3,
		Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{RecordCount: 1}}}
	failed := &v1.WorkerEvent{JobId: "fixture-job", Sequence: 3,
		Event: &v1.WorkerEvent_Failed{Failed: &v1.JobFailed{}}}
	var events []*v1.WorkerEvent
	switch role {
	case "worker-test-grpc-lifecycle-early-record":
		events = []*v1.WorkerEvent{record}
	case "worker-test-grpc-lifecycle-early-completed":
		events = []*v1.WorkerEvent{completed}
	case "worker-test-grpc-lifecycle-record-and-completed":
		completed.Sequence = 4
		events = []*v1.WorkerEvent{record, completed}
	case "worker-test-grpc-lifecycle-duplicate-terminal":
		failed.Sequence = 4
		events = []*v1.WorkerEvent{completed, failed}
	case "worker-test-grpc-lifecycle-record-after-failure":
		record.Sequence = 4
		events = []*v1.WorkerEvent{failed, record}
	case "worker-test-grpc-lifecycle-incomplete":
		events = []*v1.WorkerEvent{record}
	}
	for _, event := range events {
		if err := stream.Send(event); err != nil {
			return 90
		}
	}
	if err := stream.CloseSend(); err != nil {
		return 91
	}
	_, _ = stream.Recv()
	return 21
}

func TestWorkerSessionEnforcesJobLifecycle(t *testing.T) {
	for _, tc := range []struct {
		name        string
		execute     bool
		accepted    []string
		readCode    codes.Code
		sessionCode codes.Code
	}{
		{"early-record", false, nil, codes.FailedPrecondition, codes.FailedPrecondition},
		{"early-completed", false, nil, codes.FailedPrecondition, codes.FailedPrecondition},
		{"record-and-completed", true, []string{"record", "completed"}, codes.OK, codes.OK},
		{"duplicate-terminal", true, []string{"completed"}, codes.FailedPrecondition, codes.FailedPrecondition},
		{"record-after-failure", true, []string{"failed"}, codes.FailedPrecondition, codes.FailedPrecondition},
		{"incomplete", true, []string{"record"}, codes.OK, codes.FailedPrecondition},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-lifecycle-"+tc.name))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			var accepted []string
			var readErr error
			err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
				recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1}, jobID: "fixture-job",
			}, func(stream *jobStream) error {
				if tc.execute {
					if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
						Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "schedule.inspect"}},
					}); err != nil {
						return err
					}
					if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
						Command: &v1.HostCommand_RecordCredit{RecordCredit: &v1.StreamCredit{Bytes: 1, Messages: 1}},
					}); err != nil {
						return err
					}
				}
				for {
					event, err := stream.Recv()
					if event != nil {
						switch event.GetEvent().(type) {
						case *v1.WorkerEvent_Record:
							accepted = append(accepted, "record")
						case *v1.WorkerEvent_Completed:
							accepted = append(accepted, "completed")
						case *v1.WorkerEvent_Failed:
							accepted = append(accepted, "failed")
						default:
							accepted = append(accepted, "unexpected")
						}
					}
					if err != nil {
						if !errors.Is(err, io.EOF) {
							readErr = err
						}
						return nil
					}
				}
			})
			if !slices.Equal(accepted, tc.accepted) || status.Code(readErr) != tc.readCode || status.Code(err) != tc.sessionCode {
				t.Fatalf("delivered %v, read %v, session %v; want %v, %v, %v",
					accepted, readErr, err, tc.accepted, tc.readCode, tc.sessionCode)
			}
			if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
				t.Fatalf("worker teardown = %v, escalated=%t", run.state, run.escalated)
			}
		})
	}
}

func TestJobResultWaitsForExecuteSend(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sendErr error
	}{
		{name: "successful send"},
		{name: "failed send", sendErr: status.Error(codes.Unavailable, "fixture send failure")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				started := make(chan struct{})
				allowSend := make(chan struct{}, 1)
				t.Cleanup(func() { close(allowSend) })
				stream := &jobStream{
					jobID: "job", sent: 1, received: 2, rejected: make(chan error, 1),
					stream: lifecycleTestStream{
						ctx: t.Context(),
						send: func(*v1.HostCommand) error {
							close(started)
							<-allowSend
							return tc.sendErr
						},
						recv: func() (*v1.WorkerEvent, error) {
							return &v1.WorkerEvent{JobId: "job", Sequence: 3,
								Event: &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}}, nil
						},
					},
				}
				sendResult := make(chan error, 1)
				go func() {
					sendResult <- stream.Send(&v1.HostCommand{JobId: "job", Sequence: 2,
						Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{}}})
				}()
				<-started
				type outcome struct {
					event *v1.WorkerEvent
					err   error
				}
				result := make(chan outcome, 1)
				go func() {
					event, err := stream.Recv()
					result <- outcome{event, err}
				}()
				synctest.Wait()
				select {
				case got := <-result:
					t.Fatalf("result returned during pending Execute: event=%t err=%v", got.event != nil, got.err)
				default:
				}
				allowSend <- struct{}{}
				got := <-result
				if !errors.Is(got.err, tc.sendErr) || (got.event.GetCompleted() != nil) != (tc.sendErr == nil) {
					t.Fatalf("dispatch result: event=%t err=%v, want err=%v", got.event != nil, got.err, tc.sendErr)
				}
				if err := <-sendResult; !errors.Is(err, tc.sendErr) {
					t.Fatalf("Execute send = %v, want %v", err, tc.sendErr)
				}
			})
		})
	}
}

func TestDuplicateExecuteDoesNotReachTransport(t *testing.T) {
	writes := 0
	stream := &jobStream{
		jobID: "job", sent: 1, received: 2, rejected: make(chan error, 1),
		stream: lifecycleTestStream{ctx: t.Context(), send: func(*v1.HostCommand) error {
			writes++
			return nil
		}},
	}
	for sequence := uint64(2); sequence <= 3; sequence++ {
		err := stream.Send(&v1.HostCommand{JobId: "job", Sequence: sequence,
			Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{}}})
		if sequence == 2 && err != nil || sequence == 3 && status.Code(err) != codes.FailedPrecondition {
			t.Fatalf("Execute sequence %d: %v", sequence, err)
		}
	}
	if writes != 1 {
		t.Fatalf("Execute transport writes = %d, want 1", writes)
	}
}

// lifecycleTestStream controls the transport boundary while exercising the real guard.
type lifecycleTestStream struct {
	ctx  context.Context
	send func(*v1.HostCommand) error
	recv func() (*v1.WorkerEvent, error)
}

func (s lifecycleTestStream) Context() context.Context       { return s.ctx }
func (s lifecycleTestStream) Send(c *v1.HostCommand) error   { return s.send(c) }
func (s lifecycleTestStream) Recv() (*v1.WorkerEvent, error) { return s.recv() }

func fixtureHealth(state v1.WorkerState) *v1.WorkerEvent {
	return &v1.WorkerEvent{Event: &v1.WorkerEvent_Health{Health: &v1.WorkerHealth{State: state}}}
}

func TestWorkerSessionWaitsForReady(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		handshake  time.Duration
		caller     time.Duration
		selected   bool
		continued  bool
		wantErr    error
		failure    workerStartupFailure // Empty when it is not a startup failure.
	}{
		{"ready continues on admitted stream", "worker-test-grpc-ready", 7 * time.Second, 8 * time.Second, true, true, nil, ""},
		{"stall before ready", "worker-test-grpc-stall", 2 * time.Second, 8 * time.Second, true, false, context.DeadlineExceeded, workerHandshakeExpired},
		{"caller deadline before ready", "worker-test-grpc-stall", 7 * time.Second, 2 * time.Second, true, false, context.DeadlineExceeded, ""},
		{"missing proof", "worker-test-grpc-no-proof", 7 * time.Second, 8 * time.Second, false, false, errWorkerSessionExited, workerNeverReady},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 2}
			run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			selected, continued := false, false
			ctx, cancel := context.WithTimeout(t.Context(), tc.caller)
			defer cancel()
			err = run.serveSession(ctx, time.Now().Add(tc.handshake), "fixture-job",
				func(*v1.WorkerHello) (*v1.HostHello, error) {
					selected = true
					return &v1.HostHello{}, nil
				}, func(stream *jobStream) error {
					continued = true
					if err := stream.Send(&v1.HostCommand{Sequence: 2, JobId: "fixture-job", Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{
						CapabilityId: "schedule.inspect",
					}}}); err != nil {
						return err
					}
					event, err := stream.Recv()
					if event.GetHealth().GetState() != v1.WorkerState_WORKER_STATE_DRAINING {
						return errors.New("worker did not acknowledge the fixture command")
					}
					if err != nil {
						return err
					}
					completed, err := stream.Recv()
					if err != nil {
						return err
					}
					if completed.GetCompleted() == nil {
						return errors.New("fixture job did not send completion")
					}
					return nil
				})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("session result = %v, want %v", err, tc.wantErr)
			}
			var failure workerStartupFailure
			if errors.As(err, &failure); failure != tc.failure {
				t.Fatalf("startup failure = %q, want %q: %v", failure, tc.failure, err)
			}
			if tc.wantErr != nil {
				requireFailure(t, err, Failure{Kind: FailureStart, ExitCode: -1})
			}
			if selected != tc.selected || continued != tc.continued {
				t.Fatalf("callback entry: selected=%t continued=%t", selected, continued)
			}
			if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
				t.Fatalf("worker exit = %v, escalated=%t", run.state, run.escalated)
			}
		})
	}
}

func TestWorkerSessionRejectsInvalidWorkerEnvelope(t *testing.T) {
	for _, tc := range []struct {
		role string
		code codes.Code
	}{
		{"worker-test-grpc-wrong-job", codes.InvalidArgument},
		{"worker-test-grpc-missing-job", codes.InvalidArgument},
		{"worker-test-grpc-duplicate", codes.InvalidArgument},
		{"worker-test-grpc-gap", codes.InvalidArgument},
	} {
		t.Run(tc.role, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			var first, second *v1.WorkerEvent
			var firstErr, secondErr error
			err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
				recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
				jobID:         "fixture-job",
			}, func(stream *jobStream) error {
				if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
					Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "schedule.inspect"}},
				}); err != nil {
					return err
				}
				first, firstErr = stream.Recv()
				if firstErr != nil {
					second, secondErr = stream.Recv()
				}
				// The runner must end the session even if the continuation
				// ignores the error and keeps waiting.
				<-stream.Context().Done()
				return nil
			})
			if first != nil || second != nil || status.Code(firstErr) != tc.code || status.Code(secondErr) != tc.code {
				t.Fatalf("invalid frame reached continuation or rejection was not terminal: first=%t/%v second=%t/%v",
					first != nil, firstErr, second != nil, secondErr)
			}
			var startup workerStartupFailure
			if status.Code(err) != tc.code || errors.As(err, &startup) {
				t.Fatalf("session result = %v, want %s and no startup failure", err, tc.code)
			}
			if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
				t.Fatalf("worker did not exit after refusal: %v, escalated=%t", run.state, run.escalated)
			}
		})
	}
}

func TestWorkerSessionDoesNotSendWrongJobCommand(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-bad-host"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
		jobID:         "fixture-job",
	}, func(stream *jobStream) error {
		return stream.Send(&v1.HostCommand{JobId: "other-job", Sequence: 2,
			Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "schedule.inspect"}},
		})
	})
	if status.Code(err) != codes.InvalidArgument || run.state == nil || run.state.ExitCode() != 21 || run.escalated {
		t.Fatalf("wrong-job command: err=%v, worker exit=%v, escalated=%t", err, run.state, run.escalated)
	}
}

func TestSessionSequenceExhaustion(t *testing.T) {
	if err := validateEnvelope(math.MaxUint64, math.MaxUint64-1, "job", "job"); err != nil {
		t.Fatalf("final sequence value was rejected: %v", err)
	}
	if err := validateEnvelope(0, math.MaxUint64, "job", "job"); status.Code(err) != codes.InvalidArgument {
		t.Fatalf("wrapped sequence zero: err=%v, want InvalidArgument", err)
	}
}

func TestWorkerSessionRejectsDisjointSchemaBeforeHello(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-disjoint"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	continued := false
	err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 2},
		jobID:         "fixture-job",
	}, func(*jobStream) error {
		continued = true
		return nil
	})
	if status.Code(err) != codes.FailedPrecondition || continued {
		t.Fatalf("disjoint schema: err=%v continued=%t", err, continued)
	}
	if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
		t.Fatalf("worker did not observe closure before HostHello: exit=%v escalated=%t", run.state, run.escalated)
	}
}

func TestWorkerSessionReapsChildWhenCallerAlreadyCanceled(t *testing.T) {
	owner := supervisor{maxWorkers: 2}
	run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-raw"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = run.serveSession(ctx, time.Now().Add(10*time.Second), "fixture-job",
		func(*v1.WorkerHello) (*v1.HostHello, error) { return nil, errors.New("unexpected hello") },
		func(*jobStream) error { return errors.New("unexpected continuation") })
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("pre-canceled session = %v, want context.Canceled", err)
	}
	select {
	case <-run.done:
	default:
		t.Fatal("pre-canceled session left the child running")
	}
}

// The host decides the reason before it tears the session down, because
// teardown can make a healthy worker exit too.
func TestWorkerSessionClassifiesStartupFailure(t *testing.T) {
	hello := func(*v1.WorkerHello) (*v1.HostHello, error) {
		return &v1.HostHello{}, nil
	}
	refused, failed := errors.New("fixture version refusal"), errors.New("fixture job failure")
	for _, tc := range []struct {
		name, role  string
		selectHello func(*v1.WorkerHello) (*v1.HostHello, error)
		before      func(*testing.T, *worker)
		canceled    bool
		// The refusal and the cancel are ready together, so either may be
		// noticed first.
		cancelInHello bool
		cause         error
		code          codes.Code           // Checked when set.
		want          workerStartupFailure // Empty when it is not a startup failure.
		kind          FailureKind          // FailureStart when want is set.
		exit          int
	}{
		{name: "exits without connecting", role: "worker-test-exit-after-bootstrap", want: workerNeverReady, exit: 37},
		{name: "already exited", role: "worker-test-exit-after-bootstrap", before: waitForExit, want: workerNeverReady, exit: 37},
		{name: "already exited when the caller gives up", role: "worker-test-exit-after-bootstrap", before: waitForExit,
			canceled: true, cause: context.Canceled, kind: FailureCanceled, exit: 37},
		{name: "already refused the bootstrap", role: "worker-test-bootstrap-refused", before: waitForExit, want: workerBootstrapRefused, exit: 20},
		{name: "leaves the handshake", role: "worker-test-grpc-half-close", code: codes.FailedPrecondition, want: workerNeverReady, exit: 21},
		{name: "breaks the sequence before READY", role: "worker-test-grpc-early-gap", code: codes.InvalidArgument, want: workerNeverReady, exit: 21},
		{name: "host refuses the hello", role: "worker-test-grpc-half-close",
			selectHello: func(*v1.WorkerHello) (*v1.HostHello, error) { return nil, refused }, cause: refused, kind: FailureHost, exit: 84},
		{name: "caller gives up as the handshake fails", role: "worker-test-grpc-half-close", cancelInHello: true, cause: context.Canceled, kind: FailureCanceled, exit: 84},
		{name: "job fails after READY", role: "worker-test-grpc-ready", cause: failed, kind: FailureHost, exit: 88},
		{name: "host already shut it down", role: "worker-test-grpc-raw",
			before: func(t *testing.T, run *worker) {
				if err := run.shutdown(); err != nil {
					t.Fatal(err)
				}
			}, kind: FailureCanceled, exit: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			if tc.before != nil {
				tc.before(t, run)
			}
			if tc.selectHello == nil {
				tc.selectHello = hello
			}
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			if tc.canceled {
				cancel()
			}
			if tc.cancelInHello {
				tc.selectHello = func(*v1.WorkerHello) (*v1.HostHello, error) {
					cancel()
					return nil, refused
				}
			}
			err = run.serveSession(ctx, time.Now().Add(7*time.Second), "fixture-job", tc.selectHello,
				func(*jobStream) error { return failed })
			if err == nil {
				t.Fatal("failed session reported success")
			}
			var failure workerStartupFailure
			if errors.As(err, &failure); failure != tc.want {
				t.Fatalf("startup failure = %q, want %q: %v", failure, tc.want, err)
			}
			if tc.want != "" {
				tc.kind = FailureStart
			}
			requireFailure(t, err, Failure{Kind: tc.kind, ExitCode: -1})
			if tc.code != codes.OK && status.Code(err) != tc.code {
				t.Fatalf("session result = %v, want code %s", err, tc.code)
			}
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("session result = %v, want cause %v", err, tc.cause)
			}
			if run.state == nil || (tc.exit >= 0 && run.state.ExitCode() != tc.exit) {
				t.Fatalf("worker exit = %v, want %d", run.state, tc.exit)
			}
			// None of these is a reason to block the plugin.
			next, err := owner.reserve("fixture")
			if err != nil {
				t.Fatalf("later launch refused: %v", err)
			}
			next.finish(false)
		})
	}
}

func waitForExit(t *testing.T, run *worker) {
	t.Helper()
	select {
	case <-run.done:
	case <-time.After(5 * time.Second):
		t.Fatal("worker did not exit")
	}
}

func rawFixtureWorker() int {
	bootstrap := readFixtureBootstrap()
	if bootstrap == nil {
		return 80
	}
	clear(bootstrap.Credential)
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	conn, err := dialFixture(ctx, bootstrap.Address)
	if err != nil {
		return 81
	}
	defer func() { _ = conn.Close() }()
	if err := conn.SetReadDeadline(time.Now().Add(8 * time.Second)); err != nil {
		return 82
	}
	// Drain peer settings without sending a client preface.
	if _, err := io.Copy(io.Discard, conn); !errors.Is(err, net.ErrClosed) && err != nil {
		return 83
	}
	return 21
}

func TestWorkerSessionCancellationClosesAdmittedConnection(t *testing.T) {
	reading := make(chan struct{})
	owner := supervisor{maxWorkers: 2}
	run, err := owner.start(t.Context(), 0, wrappingTransport{fixtureTransport, func(conn net.Conn) net.Conn {
		return &notifyingConn{Conn: conn, reading: reading}
	}}, makeWorkerLaunch(t, "worker-test-grpc-raw"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- run.serveSession(ctx, time.Now().Add(12*time.Second), "fixture-job",
			func(*v1.WorkerHello) (*v1.HostHello, error) { return nil, errors.New("unexpected hello") },
			func(*jobStream) error { return errors.New("unexpected continuation") })
	}()
	select {
	case <-reading:
	case <-time.After(3 * time.Second):
		t.Fatal("server did not begin reading the admitted worker connection")
	}
	cancel()
	select {
	case err := <-result:
		if !errors.Is(err, context.Canceled) || run.state == nil || run.state.ExitCode() != 21 || run.escalated {
			t.Fatalf("session cancellation = %v, exit=%v, escalated=%t", err, run.state, run.escalated)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("session cancellation waited for the HTTP/2 handshake timeout")
	}
}

// wrappingTransport puts a test's own layer around the admitted connection.
type wrappingTransport struct {
	ipc.Transport
	wrap func(net.Conn) net.Conn
}

func (t wrappingTransport) Listen() (ipc.Endpoint, error) {
	endpoint, err := t.Transport.Listen()
	if err != nil {
		return nil, err
	}
	return wrappingEndpoint{endpoint, t.wrap}, nil
}

type wrappingEndpoint struct {
	ipc.Endpoint
	wrap func(net.Conn) net.Conn
}

func (e wrappingEndpoint) Listener() net.Listener {
	return wrappingListener{e.Endpoint.Listener(), e.wrap}
}

type wrappingListener struct {
	net.Listener
	wrap func(net.Conn) net.Conn
}

func (l wrappingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return l.wrap(conn), nil
}

type notifyingConn struct {
	net.Conn
	reading chan struct{}
	once    sync.Once
}

func (c *notifyingConn) Read(p []byte) (int, error) {
	c.once.Do(func() { close(c.reading) })
	return c.Conn.Read(p)
}
