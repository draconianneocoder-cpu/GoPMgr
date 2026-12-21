// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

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
			return (&net.Dialer{}).DialContext(ctx, "unix", bootstrap.Address)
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

func TestUnixWorkerSessionWaitsForReady(t *testing.T) {
	for _, tc := range []struct {
		name, role string
		selected   bool
		continued  bool
		wantErr    error
	}{
		{"ready continues on admitted stream", "worker-test-grpc-ready", true, true, nil},
		{"stall before ready", "worker-test-grpc-stall", true, false, context.DeadlineExceeded},
		{"missing proof", "worker-test-grpc-no-proof", false, false, errWorkerSessionExited},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var owner supervisor
			run, err := owner.start(ipc.UnixTransport{}, makeWorkerLaunch(t, tc.role))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = run.shutdown() })
			selected, continued := false, false
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			err = run.serveSession(ctx, time.Now().Add(2*time.Second),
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
			if selected != tc.selected || continued != tc.continued {
				t.Fatalf("callback entry: selected=%t continued=%t", selected, continued)
			}
			if run.state == nil || run.state.ExitCode() != 21 || run.escalated {
				t.Fatalf("worker exit = %v, escalated=%t", run.state, run.escalated)
			}
		})
	}
}

func TestUnixWorkerSessionRejectsDisjointSchemaBeforeHello(t *testing.T) {
	var owner supervisor
	run, err := owner.start(ipc.UnixTransport{}, makeWorkerLaunch(t, "worker-test-grpc-disjoint"))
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

func TestUnixWorkerSessionReapsChildWhenCallerAlreadyCanceled(t *testing.T) {
	var owner supervisor
	run, err := owner.start(ipc.UnixTransport{}, makeWorkerLaunch(t, "worker-test-grpc-raw"))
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

func rawFixtureWorker() int {
	bootstrap := readFixtureBootstrap()
	if bootstrap == nil {
		return 80
	}
	clear(bootstrap.Credential)
	conn, err := net.DialTimeout("unix", bootstrap.Address, 3*time.Second)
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

func TestUnixWorkerSessionCancellationClosesAdmittedSocket(t *testing.T) {
	reading := make(chan struct{})
	var owner supervisor
	run, err := owner.start(notifyingTransport{reading: reading}, makeWorkerLaunch(t, "worker-test-grpc-raw"))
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
		t.Fatal("server did not begin reading the admitted worker socket")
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
	ipc.UnixTransport
	reading chan struct{}
}

func (t notifyingTransport) Listen() (ipc.Endpoint, error) {
	endpoint, err := t.UnixTransport.Listen()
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
