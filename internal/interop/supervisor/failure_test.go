// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// endFixtureJob ends a running job in one of the ways that the host must tell
// apart. The process exits as soon as this returns, without closing the RPC.
func endFixtureJob(stream v1.WorkerSession_ConnectClient, role string) int {
	event := &v1.WorkerEvent{JobId: "fixture-job", Sequence: 3}
	switch role {
	case "worker-test-grpc-ends-crash":
		return 37
	case "worker-test-grpc-ends-memory":
		return 3
	case "worker-test-grpc-ends-scratch":
		if !fillFixtureScratch() {
			return 92
		}
		time.Sleep(30 * time.Second) // Leaves only when the host ends it.
		return 21
	case "worker-test-grpc-ends-overuse":
		// The worker stays small. What it started does not.
		if exec.Command(os.Args[0], "worker-test-memory-growing").Start() != nil {
			return 92
		}
		time.Sleep(30 * time.Second)
		return 21
	case "worker-test-grpc-ends-ignores":
		time.Sleep(30 * time.Second) // Reads no command. Only the host ends it.
		return 21
	case "worker-test-grpc-ends-burst":
		// Too fast for the host to see, and gone before it looks again.
		holdFixtureMemory(fixtureMemoryBudget * 2)
		return 23
	case "worker-test-grpc-ends-completed-scratch":
		event.Event = &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}
		if err := stream.Send(event); err != nil {
			return 90
		}
		if command, err := stream.Recv(); err != nil || command.GetSource() == nil || !fillFixtureScratch() {
			return 92
		}
		_, _ = stream.Recv()
		return 21
	case "worker-test-grpc-ends-reported":
		event.Event = &v1.WorkerEvent_Failed{Failed: &v1.JobFailed{Code: v1.JobError_JOB_ERROR_PASSWORD_REQUIRED}}
	case "worker-test-grpc-ends-oversize":
		event.Event = &v1.WorkerEvent_Hello{Hello: &v1.WorkerHello{WorkerId: string(make([]byte, 5<<20))}}
	case "worker-test-grpc-ends-completed", otherWorkerRole:
		event.Event = &v1.WorkerEvent_Completed{Completed: &v1.JobCompleted{}}
	case "worker-test-grpc-ends-waiting":
		event.Event = &v1.WorkerEvent_Progress{Progress: &v1.JobProgress{}}
	}
	if err := stream.Send(event); err != nil {
		return 90
	}
	// The next command, or the end of the session.
	command, err := stream.Recv()
	if event.GetCompleted() != nil && err == nil {
		return 0 // The host has the result, so this is only an early exit.
	}
	if command.GetCancel() == nil {
		return 23
	}
	if err := stream.Send(&v1.WorkerEvent{JobId: "fixture-job", Sequence: 4,
		Event: &v1.WorkerEvent_Failed{Failed: &v1.JobFailed{Code: v1.JobError_JOB_ERROR_CANCELLED}}}); err != nil {
		return 91
	}
	_, _ = stream.Recv()
	return 21
}

func TestSessionFailureStatesWhoEndedTheJob(t *testing.T) {
	sendCancel := func(reason v1.CancelReason) func(*jobStream, context.CancelCauseFunc) error {
		return func(stream *jobStream, _ context.CancelCauseFunc) error {
			if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
				Command: &v1.HostCommand_Cancel{Cancel: &v1.CancelCommand{Reason: reason}}}); err != nil {
				return err
			}
			for {
				event, err := stream.Recv()
				if err != nil || event.GetFailed() != nil {
					return err
				}
			}
		}
	}
	errHost := errors.New("fixture host failure")
	errStale := errors.New("fixture stale session")
	errLate := errors.New("fixture deadline")
	for _, tc := range []struct {
		name, role string
		// job runs after Execute was sent. By default the host reads until
		// the stream ends and returns the reason.
		job     func(*jobStream, context.CancelCauseFunc) error
		timeout time.Duration
		schema  uint32
		want    Failure
		cause   error
	}{
		// A disconnect reaches the host as gRPC "Canceled". Nobody canceled.
		{name: "crash", role: "crash", want: Failure{Kind: FailureExit, ExitCode: 37}},
		{name: "crash while the host is busy", role: "crash",
			job: func(stream *jobStream, _ context.CancelCauseFunc) error {
				<-stream.Context().Done()
				return nil
			},
			want: Failure{Kind: FailureExit, ExitCode: 37}},
		{name: "out of memory", role: "memory", want: Failure{Kind: FailureExit, ExitCode: 3}},
		{name: "reported failure", role: "reported",
			job: func(stream *jobStream, _ context.CancelCauseFunc) error {
				_, err := stream.Recv()
				return err
			},
			want: Failure{Kind: FailureJob, JobError: v1.JobError_JOB_ERROR_PASSWORD_REQUIRED, ExitCode: -1}},
		{name: "message over the limit", role: "oversize", want: Failure{Kind: FailureProtocol, ExitCode: -1}},
		{name: "host cannot use the data", role: "waiting",
			job:  func(*jobStream, context.CancelCauseFunc) error { return errHost },
			want: Failure{Kind: FailureHost, ExitCode: -1}, cause: errHost},
		{name: "host leaves early", role: "waiting",
			job:  func(*jobStream, context.CancelCauseFunc) error { return nil },
			want: Failure{Kind: FailureHost, ExitCode: -1}},
		{name: "host command over the limit", role: "waiting",
			job: func(stream *jobStream, _ context.CancelCauseFunc) error {
				stream.sourceCredit = credit{bytes: 5 << 20, messages: 1}
				return stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
					Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{Chunk: make([]byte, 5<<20)}}})
			},
			want: Failure{Kind: FailureHost, ExitCode: -1}},
		{name: "caller cancels", role: "waiting",
			job: func(stream *jobStream, cancel context.CancelCauseFunc) error {
				cancel(errStale)
				<-stream.Context().Done()
				return nil
			},
			want: Failure{Kind: FailureCanceled, ExitCode: -1}, cause: errStale},
		{name: "caller deadline", role: "waiting", timeout: 2 * time.Second,
			want: Failure{Kind: FailureDeadline, ExitCode: -1}, cause: errLate},
		{name: "host sends a cancel", role: "waiting",
			job:  sendCancel(v1.CancelReason_CANCEL_REASON_REQUESTED),
			want: Failure{Kind: FailureCanceled, ExitCode: -1}},
		{name: "host sends a cancel without a reason", role: "waiting",
			job:  sendCancel(v1.CancelReason_CANCEL_REASON_UNSPECIFIED),
			want: Failure{Kind: FailureCanceled, ExitCode: -1}},
		{name: "host ends its own deadline", role: "waiting",
			job:  sendCancel(v1.CancelReason_CANCEL_REASON_DEADLINE),
			want: Failure{Kind: FailureDeadline, ExitCode: -1}},
		{name: "no shared schema", role: "waiting", schema: 2, want: Failure{Kind: FailureIncompatible, ExitCode: -1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run, err := owner.start(t.Context(), 0, fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-ends-"+tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			if tc.timeout == 0 {
				tc.timeout = 8 * time.Second
			}
			// A deadline with its own cause is still a deadline.
			timed, stop := context.WithTimeoutCause(t.Context(), tc.timeout, errLate)
			defer stop()
			ctx, cancel := context.WithCancelCause(timed)
			defer cancel(nil)
			schema := max(tc.schema, 1)
			err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
				recordSchemas: &v1.RecordSchemaRange{Minimum: schema, Maximum: schema}, jobID: "fixture-job",
			}, func(stream *jobStream) error {
				if err := stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 2,
					Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{CapabilityId: "schedule.inspect"}},
				}); err != nil {
					return err
				}
				if tc.job != nil {
					return tc.job(stream, cancel)
				}
				for {
					if _, err := stream.Recv(); err != nil {
						return err
					}
				}
			})
			requireFailure(t, err, tc.want)
			if tc.cause != nil && !errors.Is(err, tc.cause) {
				t.Fatalf("session result = %v, want cause %v", err, tc.cause)
			}
		})
	}
}

// A worker gets the grace period from the cancel command on, not from the end
// of the session. Until then the host stays connected to hear its answer.
func TestCancelCommandStartsTheGracePeriod(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		reason     v1.CancelReason
		answers    bool
		want       FailureKind
	}{
		{"worker answers", "waiting", v1.CancelReason_CANCEL_REASON_REQUESTED, true, FailureCanceled},
		{"worker ignores a cancel", "ignores", v1.CancelReason_CANCEL_REASON_REQUESTED, false, FailureCanceled},
		{"worker ignores a deadline", "ignores", v1.CancelReason_CANCEL_REASON_DEADLINE, false, FailureDeadline},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run := startFixture(t, &owner, "worker-test-grpc-ends-"+tc.role)
			ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
			defer cancel()
			var sent time.Time
			var answer v1.JobError
			err := serveFixtureJob(ctx, run, func(stream *jobStream) error {
				sent = time.Now()
				if err := stream.sendNext(&v1.HostCommand{Command: &v1.HostCommand_Cancel{
					Cancel: &v1.CancelCommand{Reason: tc.reason}}}); err != nil {
					return err
				}
				for {
					event, err := stream.Recv()
					if err != nil || event.GetFailed() != nil {
						answer = event.GetFailed().GetCode()
						return err
					}
				}
			})
			took := time.Since(sent)
			requireFailure(t, err, Failure{Kind: tc.want, ExitCode: -1})
			if tc.answers != (answer == v1.JobError_JOB_ERROR_CANCELLED) {
				t.Errorf("worker's answer = %v, want an answer: %t", answer, tc.answers)
			}
			if run.escalated == tc.answers {
				t.Errorf("escalated = %t although the worker answers = %t", run.escalated, tc.answers)
			}
			if !tc.answers && (took < shutdownGrace || took >= shutdownBound) {
				t.Errorf("worker that ignores the cancel was gone after %v, want %v to %v", took, shutdownGrace, shutdownBound)
			}
			if len(owner.runs) != 0 {
				t.Errorf("%d slots still taken", len(owner.runs))
			}
		})
	}
}

// The host can still be working on a result when the worker that sent it is
// already gone. How that work ends decides the job, not the worker's exit.
func TestHostOutlastsTheWorker(t *testing.T) {
	errHost := errors.New("fixture host failure")
	for name, want := range map[string]error{"succeeds": nil, "fails": errHost} {
		t.Run(name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run := startFixture(t, &owner, "worker-test-grpc-ends-completed")
			err := serveFixtureJob(t.Context(), run, func(stream *jobStream) error {
				if _, err := stream.Recv(); err != nil {
					return err
				}
				// The worker leaves once it knows that its result arrived. The
				// guard would hold back such a late command.
				if err := stream.stream.Send(&v1.HostCommand{JobId: "fixture-job", Sequence: 3,
					Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{}}}); err != nil {
					return err
				}
				<-run.done
				time.Sleep(50 * time.Millisecond) // Let the session notice it first.
				return want
			})
			if !errors.Is(err, want) {
				t.Fatalf("session result = %v, want %v", err, want)
			}
			if want != nil {
				requireFailure(t, err, Failure{Kind: FailureHost, ExitCode: -1})
			}
		})
	}
}

// Refusing a message in one direction ends the stream, so the other direction
// may report a lost worker before the refusal itself is recorded.
func TestRefusedMessageOutranksLostWorker(t *testing.T) {
	stream := &jobStream{jobID: "job", sent: 1, received: 2, sourceCredit: credit{bytes: 1, messages: 1}, stream: lifecycleTestStream{
		ctx:  t.Context(),
		send: func(*v1.HostCommand) error { return status.Error(codes.ResourceExhausted, "fixture limit") },
		recv: func() (*v1.WorkerEvent, error) { return nil, status.Error(codes.Canceled, "fixture stream ended") },
	}}
	_, received := stream.Recv()
	sent := stream.Send(&v1.HostCommand{JobId: "job", Sequence: 2,
		Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{}}})
	if received == nil || sent == nil || stream.blame != blameHost {
		t.Fatalf("blame = %d after receive %v and send %v, want the host's refusal", stream.blame, received, sent)
	}
}

func TestLaunchFailureKinds(t *testing.T) {
	missing := makeWorkerLaunch(t, "worker-test-exit")
	missing.path = filepath.Join(t.TempDir(), "missing")
	unnamed := makeWorkerLaunch(t, "worker-test-exit")
	unnamed.bootstrap.operationID = ""
	for name, tc := range map[string]struct {
		launch     workerLaunch
		quarantine bool
		want       FailureKind
	}{
		"missing executable":  {launch: missing, want: FailureStart},
		"incomplete metadata": {launch: unnamed, want: FailureHost},
		"quarantined plugin":  {launch: missing, quarantine: true, want: FailureUnhealthy},
	} {
		t.Run(name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 2}
			if tc.quarantine {
				blocked, err := owner.reserve(tc.launch.pluginID)
				if err != nil {
					t.Fatal(err)
				}
				blocked.finish(true)
			}
			_, err := owner.start(t.Context(), 0, fixtureTransport, tc.launch)
			requireFailure(t, err, Failure{Kind: tc.want})
		})
	}
}

func requireFailure(t *testing.T, err error, want Failure) {
	t.Helper()
	var got *Failure
	if !errors.As(err, &got) {
		t.Fatalf("result = %v, want a classified failure", err)
	}
	if got.Kind != want.Kind || got.JobError != want.JobError || got.ExitCode != want.ExitCode || got.Resource != want.Resource {
		t.Fatalf("failure = kind %d, job error %v, exit %d, resource %d; want %d, %v, %d, %d: %v",
			got.Kind, got.JobError, got.ExitCode, got.Resource, want.Kind, want.JobError, want.ExitCode, want.Resource, err)
	}
}
