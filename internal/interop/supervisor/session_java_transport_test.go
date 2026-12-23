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
	"math/rand/v2"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"

	v1 "gopmgr/internal/interop/contract/interopv1"
	"gopmgr/internal/interop/ipc"
)

// The scenarios of transport design section 8 whose result depends on a real
// Java worker. A bridge or a runtime that hangs shows as an escalation.

// serveJavaJob starts the capability and gives act the stream once the worker
// waits for the host's one source block.
func serveJavaJob(ctx context.Context, run *worker, capability string, act func(*jobStream) error) error {
	return run.serveNegotiatedSession(ctx, time.Now().Add(8*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 1, Maximum: 1},
		jobID:         "fixture-job",
		limits:        &v1.SessionLimits{MaxMessageBytes: 4096},
	}, func(stream *jobStream) error {
		if _, err := startJavaJob(stream, capability, run.scratch); err != nil {
			return err
		}
		return act(stream)
	})
}

func startJavaWorker(t *testing.T, owner *supervisor, transport ipc.Transport) *worker {
	t.Helper()
	return startJavaWorkerIn(t, "ready", owner, transport)
}

func startJavaWorkerIn(t *testing.T, mode string, owner *supervisor, transport ipc.Transport) *worker {
	t.Helper()
	launch := javaLaunch(t, mode)
	launch.limits.Memory = 1 << 30
	run, err := owner.start(t.Context(), 0, transport, launch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	return run
}

func sendLastSource(stream *jobStream) error {
	return stream.sendNext(&v1.HostCommand{Command: &v1.HostCommand_Source{Source: &v1.SourceBlock{Last: true}}})
}

func awaitCompletion(stream *jobStream) error {
	event, err := stream.Recv()
	if err == nil && event.GetCompleted() == nil {
		err = errors.New("Java worker sent something other than its result")
	}
	return err
}

// awaitFile returns the name of a file that the worker makes as a signal.
func awaitFile(ctx context.Context, scratch, pattern string) (string, error) {
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if found, err := filepath.Glob(filepath.Join(scratch, pattern)); err != nil || len(found) > 0 {
			return strings.Join(found, "\n"), err
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return "", errors.Join(errors.New("no signal "+pattern+" from the Java worker"), ctx.Err())
		}
	}
}

func requireJavaExit(t *testing.T, run *worker, code int) {
	t.Helper()
	if run.state == nil || run.state.ExitCode() != code || run.escalated {
		t.Errorf("Java worker exit = %v, escalated = %t, want status %d by itself", run.state, run.escalated, code)
	}
}

// Fifty fresh connections, each canceled by the caller: connect-repeat, cancel
// and cancel-backpressure. The host gives a worker one second to leave, so a
// run without an escalation is within that bound. gRPC holds the writes back
// here, not the pipe: see TestJavaWorkerLeavesWithAStuckWrite.
func TestJavaWorkerLeavesInTimeWhenCanceled(t *testing.T) {
	for _, tc := range []struct {
		name string
		runs int
		run  func(ctx context.Context, run *worker, canceled func()) error
	}{
		{"while data moves", 30, func(ctx context.Context, run *worker, canceled func()) error {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			_, err := runTransfer(ctx, run, "fixture-flow", transfer{source: endlessSource{}, window: flowWindow,
				accept: func(_ context.Context, event *v1.WorkerEvent) error {
					if event.GetRecord() != nil {
						canceled()
						cancel()
					}
					return nil
				}})
			return err
		}},
		// The worker says when none of its writes gets through any more.
		{"while the host reads nothing", 20, func(ctx context.Context, run *worker, canceled func()) error {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			return serveJavaJob(ctx, run, "fixture-flood", func(stream *jobStream) error {
				if err := sendLastSource(stream); err != nil {
					return err
				}
				if _, err := awaitFile(stream.Context(), run.scratch, "blocked"); err != nil {
					return err
				}
				canceled()
				cancel()
				<-stream.Context().Done()
				return stream.Context().Err()
			})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cancelJavaJobs(t, tc.runs, func(t *testing.T, owner *supervisor) *worker {
				return startJavaWorker(t, owner, fixtureTransport)
			}, tc.run)
		})
	}
}

// cancelJavaJobs starts a new worker for each run and requires that it leaves
// by itself, as canceled. The job says when it cancels.
func cancelJavaJobs(t *testing.T, runs int, start func(*testing.T, *supervisor) *worker,
	job func(ctx context.Context, run *worker, canceled func()) error) {
	t.Helper()
	took := make([]time.Duration, 0, runs)
	for i := range runs {
		owner := supervisor{maxWorkers: 1}
		run := start(t, &owner)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		var canceled time.Time
		err := job(ctx, run, sync.OnceFunc(func() { canceled = time.Now() }))
		ended := time.Now()
		cancel()
		if canceled.IsZero() {
			t.Fatalf("run %d ended before the cancel: %v", i, err)
		}
		requireFailure(t, err, Failure{Kind: FailureCanceled, ExitCode: -1})
		requireJavaExit(t, run, 21)
		if t.Failed() {
			return // The next runs would only take as long again.
		}
		took = append(took, ended.Sub(canceled))
	}
	slices.Sort(took)
	at := func(percent int) time.Duration { return took[(percent*len(took)+99)/100-1].Round(time.Millisecond) }
	// Longer than the worker needs: it includes the host's own cleanup.
	t.Logf("%d runs, cancel to end of session: p50 %v, p95 %v, p99 %v", runs, at(50), at(95), at(99))
}

// A worker may not start programs. If it does, they must not outlive it.
func TestJavaWorkerLeavesNoProcess(t *testing.T) {
	for _, tc := range []struct {
		name, capability string
		cancel           bool
		want             Failure
		escalated        bool
	}{
		{"worker crashes", "fixture-child-crash", false, Failure{Kind: FailureExit, ExitCode: 1}, false},
		{"worker ignores the cancel", "fixture-child-lingers", true, Failure{Kind: FailureCanceled, ExitCode: -1}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run := startJavaWorker(t, &owner, fixtureTransport)
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			var ended func(time.Duration) bool
			var setup error
			err := serveJavaJob(ctx, run, tc.capability, func(stream *jobStream) error {
				// The child made this file itself, so it has run.
				var child int
				name, err := awaitFile(stream.Context(), run.scratch, "child-*")
				if err == nil {
					child, err = strconv.Atoi(strings.TrimPrefix(filepath.Base(name), "child-"))
				}
				if err == nil {
					ended, err = watchProcess(t, child)
				}
				if err == nil && ended(0) {
					err = errors.New("the worker's child has already ended")
				}
				if setup = errors.Join(err, sendLastSource(stream)); setup != nil {
					return setup
				}
				if tc.cancel {
					if _, setup = awaitFile(stream.Context(), run.scratch, "lingers"); setup != nil {
						return setup
					}
					cancel()
				}
				_, err = stream.Recv()
				return err
			})
			if setup != nil {
				t.Fatal(setup)
			}
			requireFailure(t, err, tc.want)
			if run.state == nil || run.escalated != tc.escalated {
				t.Errorf("Java worker exit = %v, escalated = %t, want escalated = %t", run.state, run.escalated, tc.escalated)
			}
			if ended == nil || !ended(5*time.Second) {
				t.Error("the worker's child outlived the worker")
			}
		})
	}
}

// intrudedTransport lets a test connect before the worker knows the address.
type intrudedTransport struct {
	ipc.Transport
	intrude func(address string) error
}

func (t intrudedTransport) Listen() (ipc.Endpoint, error) {
	endpoint, err := t.Transport.Listen()
	if err != nil {
		return nil, err
	}
	return intrudedEndpoint{endpoint, t.intrude}, nil
}

type intrudedEndpoint struct {
	ipc.Endpoint
	intrude func(address string) error
}

func (e intrudedEndpoint) Expect(pid int) error {
	return errors.Join(e.Endpoint.Expect(pid), e.intrude(e.Descriptor().Address))
}

// connect-flood and impersonate: a process that is not the worker, here the
// test itself, connects first with a stolen credential and keeps connecting.
// None of that may reach the protocol or keep the worker out.
func TestJavaWorkerConnectsPastIntruders(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	first := make(chan net.Conn, 1)
	var others sync.WaitGroup
	defer others.Wait()
	defer cancel()
	transport := intrudedTransport{fixtureTransport, func(address string) error {
		conn, err := dialFixture(ctx, address)
		if err != nil {
			return err
		}
		first <- conn
		for range 49 {
			others.Go(func() {
				// Windows has one instance, so most of these wait for it.
				conn, err := dialFixture(ctx, address)
				if err != nil {
					return
				}
				giveUp := context.AfterFunc(ctx, func() { _ = conn.Close() })
				defer func() { _ = conn.Close() }()
				n, _ := conn.Read(make([]byte, 1))
				if n != 0 {
					t.Error("an intruder received data")
				}
				if !giveUp() {
					t.Error("the endpoint left an intruder's connection open")
				}
			})
		}
		return nil
	}}
	owner := supervisor{maxWorkers: 1}
	run := startJavaWorker(t, &owner, transport)

	var stolen [32]byte
	owner.mu.Lock()
	alive := run.bootstrap != nil
	if alive {
		stolen = *run.bootstrap
	}
	owner.mu.Unlock()
	if !alive {
		t.Fatal("the worker ended before it could be impersonated")
	}
	defer clear(stolen[:])
	client, err := grpc.NewClient("passthrough:///intruder", grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(context.Context, string) (net.Conn, error) {
			select {
			case conn := <-first:
				return conn, nil
			default:
				return nil, errors.New("the intruder has used its connection")
			}
		}))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = client.Close() }()
	var impersonated error
	others.Go(func() {
		proof := workerProof(stolen[:], run.identity.operationID, run.identity.workerID)
		stream, err := v1.NewWorkerSessionClient(client).Connect(metadata.AppendToOutgoingContext(ctx, "x-g0-proof", proof))
		if err == nil {
			_, err = stream.Recv()
		}
		impersonated = err
	})

	if err := serveJavaJob(ctx, run, "schedule.inspect", func(stream *jobStream) error {
		return errors.Join(sendLastSource(stream), awaitCompletion(stream))
	}); err != nil {
		t.Errorf("the worker's job: %v", err)
	}
	requireJavaExit(t, run, 0)
	cancel()
	others.Wait()
	// A refusal by the server would be Unauthenticated: too late.
	if status.Code(impersonated) != codes.Unavailable {
		t.Errorf("impersonator's call = %v, want its connection closed", impersonated)
	}
	// On Windows the worker takes the one instance from those still waiting.
	refused := run.endpoint.Refused()
	t.Logf("%d of 50 connections refused", refused)
	if refused < 10 {
		t.Error("too few intruders connected before the worker")
	}
}

// TPT-007, TPT-023: the proof counts once, also from the worker itself, and
// the endpoint takes no second connection while the first one lives.
func TestJavaWorkerCannotConnectAgain(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startJavaWorker(t, &owner, fixtureTransport)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	if err := serveJavaJob(ctx, run, "fixture-replay", func(stream *jobStream) error {
		return errors.Join(sendLastSource(stream), awaitCompletion(stream))
	}); err != nil {
		t.Errorf("job after the refused attempts: %v", err)
	}
	requireJavaExit(t, run, 0)
}

// A message over the transport's limit ends the job, and the worker leaves.
func TestJavaWorkerSendsTooLargeMessage(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run := startJavaWorker(t, &owner, fixtureTransport)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	var refusal, readFirst error
	err := serveJavaJob(ctx, run, "fixture-oversize", func(stream *jobStream) error {
		// With this credit only its size is wrong.
		credit := &v1.HostCommand{Command: &v1.HostCommand_RecordCredit{RecordCredit: &v1.StreamCredit{Messages: 1, Bytes: 8 << 20}}}
		if err := errors.Join(sendLastSource(stream), stream.sendNext(credit)); err != nil {
			return err
		}
		_, refusal = stream.Recv()
		readFirst = stream.failure()
		return refusal
	})
	requireFailure(t, err, Failure{Kind: FailureProtocol, ExitCode: -1})
	if status.Code(refusal) != codes.ResourceExhausted {
		t.Errorf("host's refusal = %v, want ResourceExhausted", refusal)
	}
	if readFirst != nil {
		t.Errorf("the host read the whole message before it refused it: %v", readFirst)
	}
	requireJavaExit(t, run, 21)
}

// meetingSource holds the first read until every session has reached it.
type meetingSource struct {
	io.Reader
	arrive func() error
}

func (s *meetingSource) Read(p []byte) (int, error) {
	if s.arrive != nil {
		err := s.arrive()
		s.arrive = nil
		if err != nil {
			return 0, err
		}
	}
	return s.Reader.Read(p)
}

func TestJavaWorkersAtOnce(t *testing.T) {
	const sessions = 4
	owner := supervisor{maxWorkers: sessions}
	// All start first: ending the test here must not leave one in use.
	var runs [sessions]*worker
	addresses := make(map[string]bool)
	for i := range runs {
		runs[i] = startJavaWorker(t, &owner, fixtureTransport)
		addresses[runs[i].endpoint.Descriptor().Address] = true
	}
	if len(addresses) != sessions {
		t.Errorf("%d sessions use %d addresses", sessions, len(addresses))
	}
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	all := make(chan struct{})
	var arrived atomic.Int32
	arrive := func() error {
		if arrived.Add(1) == sessions {
			close(all)
		}
		select {
		case <-all:
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	var running sync.WaitGroup
	for i, run := range runs {
		content := make([]byte, 4<<20)
		_, _ = rand.NewChaCha8([32]byte{3, byte(i)}).Read(content)
		running.Go(func() {
			var records uint64
			completed, err := runTransfer(ctx, run, "fixture-flow", transfer{
				source: &meetingSource{bytes.NewReader(content), arrive}, window: flowWindow,
				accept: func(_ context.Context, event *v1.WorkerEvent) error {
					if event.GetRecord() != nil {
						records++
					}
					return nil
				},
			})
			if err != nil {
				t.Errorf("session %d: %v", i, err)
				return
			}
			sum := sha256.Sum256(content)
			if got := completed.GetLogicalDigest().GetDigest().GetSha256Hex(); got != hex.EncodeToString(sum[:]) {
				t.Errorf("session %d: worker read a source with digest %s, want %x", i, got, sum)
			}
			if records == 0 || records != completed.GetRecordCount() {
				t.Errorf("session %d: host accepted %d records, worker sent %d", i, records, completed.GetRecordCount())
			}
			if refused := run.endpoint.Refused(); refused != 0 {
				t.Errorf("session %d: endpoint refused %d connections", i, refused)
			}
			requireJavaExit(t, run, 0)
		})
	}
	running.Wait()
}

// TPT-020. Java's own libraries can open a TCP connection to the same machine.
func TestJavaWorkerOpensNoTCPSocket(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = listener.Close() }()
	if own, err := tcpSockets(os.Getpid()); err != nil || own == 0 {
		t.Fatalf("found %d TCP sockets of this process, %v; it has at least one", own, err)
	}
	owner := supervisor{maxWorkers: 1}
	run := startJavaWorker(t, &owner, fixtureTransport)
	ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
	defer cancel()
	looked := false
	_, err = runTransfer(ctx, run, "fixture-flow", transfer{source: io.LimitReader(endlessSource{}, 1<<20), window: flowWindow,
		accept: func(_ context.Context, event *v1.WorkerEvent) error {
			if looked || event.GetRecord() == nil {
				return nil
			}
			looked = true
			found, err := awaitFile(ctx, run.scratch, "pid-*")
			if err != nil {
				return err
			}
			pid, err := strconv.Atoi(strings.Split(filepath.Base(found), "-")[1])
			if err != nil {
				return err
			}
			sockets, err := tcpSockets(pid)
			if sockets != 0 {
				t.Errorf("the worker has %d TCP sockets", sockets)
			}
			return err
		}})
	if err != nil || !looked {
		t.Fatalf("transfer: %v; looked at the worker: %t", err, looked)
	}
}
