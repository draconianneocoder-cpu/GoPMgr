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
	"net"
	"sync"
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
	auth := hmac.New(sha256.New, bootstrap.Credential)
	_, _ = io.WriteString(auth, "gopmgr-g0spike/connect/v1\x00"+bootstrap.OperationId+"\x00"+bootstrap.WorkerId)
	if role != "worker-test-grpc-no-proof" {
		ctx = metadata.AppendToOutgoingContext(ctx, "x-g0-proof", hex.EncodeToString(auth.Sum(nil)))
	}
	stream, err := v1.NewWorkerSessionClient(conn).Connect(ctx)
	if err != nil {
		return 82
	}
	nonce := [32]byte{3, 7}
	if err := stream.Send(&v1.WorkerEvent{Event: &v1.WorkerEvent_Hello{Hello: &v1.WorkerHello{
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
	if err := stream.Send(fixtureHealth(v1.WorkerState_WORKER_STATE_READY)); err != nil {
		return 87
	}
	reply, err = stream.Recv()
	if err != nil || reply.GetExecute().GetCapabilityId() != "fixture-capability" {
		return 88
	}
	if err := stream.Send(fixtureHealth(v1.WorkerState_WORKER_STATE_DRAINING)); err != nil {
		return 89
	}
	_, _ = stream.Recv()
	return 21
}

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
			run, err := owner.start(fixtureTransport, makeWorkerLaunch(t, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			selected, continued := false, false
			ctx, cancel := context.WithTimeout(t.Context(), tc.caller)
			defer cancel()
			err = run.serveSession(ctx, time.Now().Add(tc.handshake),
				func(*v1.WorkerHello) (*v1.HostCommand, error) {
					selected = true
					return &v1.HostCommand{Command: &v1.HostCommand_Hello{Hello: &v1.HostHello{}}}, nil
				}, func(stream v1.WorkerSession_ConnectServer) error {
					continued = true
					if err := stream.Send(&v1.HostCommand{Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{
						CapabilityId: "fixture-capability",
					}}}); err != nil {
						return err
					}
					event, err := stream.Recv()
					if event.GetHealth().GetState() != v1.WorkerState_WORKER_STATE_DRAINING {
						return errors.New("worker did not acknowledge the fixture command")
					}
					return err
				})
			if !errors.Is(err, tc.wantErr) {
				t.Fatalf("session result = %v, want %v", err, tc.wantErr)
			}
			var failure workerStartupFailure
			if errors.As(err, &failure); failure != tc.failure {
				t.Fatalf("startup failure = %q, want %q: %v", failure, tc.failure, err)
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

func TestWorkerSessionRejectsDisjointSchemaBeforeHello(t *testing.T) {
	owner := supervisor{maxWorkers: 1}
	run, err := owner.start(fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-disjoint"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	continued := false
	err = run.serveNegotiatedSession(ctx, time.Now().Add(4*time.Second), sessionOffer{
		recordSchemas: &v1.RecordSchemaRange{Minimum: 2, Maximum: 2},
		sequence:      1,
	}, func(v1.WorkerSession_ConnectServer) error {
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
	run, err := owner.start(fixtureTransport, makeWorkerLaunch(t, "worker-test-grpc-raw"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err = run.serveSession(ctx, time.Now().Add(10*time.Second),
		func(*v1.WorkerHello) (*v1.HostCommand, error) { return nil, errors.New("unexpected hello") },
		func(v1.WorkerSession_ConnectServer) error { return errors.New("unexpected continuation") })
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
	hello := func(*v1.WorkerHello) (*v1.HostCommand, error) {
		return &v1.HostCommand{Command: &v1.HostCommand_Hello{Hello: &v1.HostHello{}}}, nil
	}
	refused, failed := errors.New("fixture version refusal"), errors.New("fixture job failure")
	for _, tc := range []struct {
		name, role  string
		selectHello func(*v1.WorkerHello) (*v1.HostCommand, error)
		before      func(*testing.T, *worker)
		canceled    bool
		// The refusal and the cancel are ready together, so either may be
		// noticed first.
		cancelInHello bool
		cause         error
		want          workerStartupFailure // Empty when it is not a startup failure.
		exit          int
	}{
		{name: "exits without connecting", role: "worker-test-exit-after-bootstrap", want: workerNeverReady, exit: 37},
		{name: "already exited", role: "worker-test-exit-after-bootstrap", before: waitForExit, want: workerNeverReady, exit: 37},
		{name: "already exited when the caller gives up", role: "worker-test-exit-after-bootstrap", before: waitForExit,
			canceled: true, cause: context.Canceled, exit: 37},
		{name: "already refused the bootstrap", role: "worker-test-bootstrap-refused", before: waitForExit, want: workerBootstrapRefused, exit: 20},
		{name: "leaves the handshake", role: "worker-test-grpc-half-close", want: workerNeverReady, exit: 21},
		{name: "host refuses the hello", role: "worker-test-grpc-half-close",
			selectHello: func(*v1.WorkerHello) (*v1.HostCommand, error) { return nil, refused }, cause: refused, exit: 84},
		{name: "caller gives up as the handshake fails", role: "worker-test-grpc-half-close", cancelInHello: true, cause: context.Canceled, exit: 84},
		{name: "job fails after READY", role: "worker-test-grpc-ready", cause: failed, exit: 88},
		{name: "host already shut it down", role: "worker-test-grpc-raw",
			before: func(t *testing.T, run *worker) {
				if err := run.shutdown(); err != nil {
					t.Fatal(err)
				}
			}, exit: -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			owner := supervisor{maxWorkers: 1}
			run, err := owner.start(fixtureTransport, makeWorkerLaunch(t, tc.role))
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
				tc.selectHello = func(*v1.WorkerHello) (*v1.HostCommand, error) {
					cancel()
					return nil, refused
				}
			}
			err = run.serveSession(ctx, time.Now().Add(7*time.Second), tc.selectHello,
				func(v1.WorkerSession_ConnectServer) error { return failed })
			if err == nil {
				t.Fatal("failed session reported success")
			}
			var failure workerStartupFailure
			if errors.As(err, &failure); failure != tc.want {
				t.Fatalf("startup failure = %q, want %q: %v", failure, tc.want, err)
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
	run, err := owner.start(notifyingTransport{Transport: fixtureTransport, reading: reading}, makeWorkerLaunch(t, "worker-test-grpc-raw"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = run.shutdown() })
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- run.serveSession(ctx, time.Now().Add(12*time.Second),
			func(*v1.WorkerHello) (*v1.HostCommand, error) { return nil, errors.New("unexpected hello") },
			func(v1.WorkerSession_ConnectServer) error { return errors.New("unexpected continuation") })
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

type notifyingTransport struct {
	ipc.Transport
	reading chan struct{}
}

func (t notifyingTransport) Listen() (ipc.Endpoint, error) {
	endpoint, err := t.Transport.Listen()
	if err != nil {
		return nil, err
	}
	return &notifyingEndpoint{Endpoint: endpoint, reading: t.reading}, nil
}

type notifyingEndpoint struct {
	ipc.Endpoint
	reading chan struct{}
}

func (e *notifyingEndpoint) Listener() net.Listener {
	return &notifyingListener{Listener: e.Endpoint.Listener(), reading: e.reading}
}

type notifyingListener struct {
	net.Listener
	reading chan struct{}
}

func (l *notifyingListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	return &notifyingConn{Conn: conn, reading: l.reading}, nil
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
