// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"context"
	"encoding/hex"
	"net"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

type readinessFixtureHost struct {
	v1.UnimplementedWorkerSessionServer
	key       [32]byte
	operation string
	outcomes  chan error
}

func (h *readinessFixtureHost) Connect(stream v1.WorkerSession_ConnectServer) error {
	err := ExchangeHostReady(stream, &h.key, h.operation, func(*v1.WorkerHello) (*v1.HostCommand, error) {
		return &v1.HostCommand{Sequence: 7, Command: &v1.HostCommand_Hello{Hello: &v1.HostHello{
			OperationId:         "unused placeholder",
			Protocol:            &v1.ProtocolVersion{Major: 1, Minor: 2},
			RecordSchemaVersion: 1,
		}}}, nil
	})
	h.outcomes <- err // A nil result authorizes sending the fixture command.
	if err != nil {
		return err
	}
	return stream.Send(&v1.HostCommand{Command: &v1.HostCommand_Execute{Execute: &v1.ExecuteCommand{
		CapabilityId: "fixture-command",
	}}})
}

func TestExchangeHostReadyOnGRPCStream(t *testing.T) {
	fixtures := wireFixtures(t)
	operation := string(fixtures["host_proof_operation"])
	host := &readinessFixtureHost{
		key: [32]byte(fixtures["host_proof_key"]), operation: operation,
		outcomes: make(chan error, 8),
	}
	listener := bufconn.Listen(64 << 10)
	server := grpc.NewServer()
	v1.RegisterWorkerSessionServer(server, host)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = server.Serve(listener)
	}()
	t.Cleanup(func() {
		server.Stop()
		_ = listener.Close()
		<-done
	})
	conn, err := grpc.NewClient("passthrough:///readiness-fixture",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := v1.NewWorkerSessionClient(conn)
	open := func(t *testing.T) (v1.WorkerSession_ConnectClient, context.CancelFunc) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		t.Cleanup(cancel)
		stream, err := client.Connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return stream, cancel
	}
	hello := &v1.WorkerEvent{Event: &v1.WorkerEvent_Hello{Hello: &v1.WorkerHello{
		NonceHex: hex.EncodeToString(fixtures["host_proof_nonce"]),
	}}}
	ready := &v1.WorkerEvent{Event: &v1.WorkerEvent_Health{Health: &v1.WorkerHealth{
		State: v1.WorkerState_WORKER_STATE_READY,
	}}}
	send := func(t *testing.T, stream v1.WorkerSession_ConnectClient, event *v1.WorkerEvent) {
		t.Helper()
		if err := stream.Send(event); err != nil {
			t.Fatal(err)
		}
	}
	begin := func(t *testing.T, stream v1.WorkerSession_ConnectClient) {
		t.Helper()
		send(t, stream, hello)
		command, err := stream.Recv()
		if err != nil || command.GetHello() == nil {
			t.Fatalf("first response was not HostHello: %v", err)
		}
		got := command.GetHello()
		if command.GetSequence() != 7 || got.GetOperationId() != operation ||
			got.GetProofHex() != hex.EncodeToString(fixtures["host_proof_tag"]) ||
			got.GetProtocol().GetMinor() != 2 || got.GetRecordSchemaVersion() != 1 {
			t.Fatal("host hello failed to preserve settings or match the approved proof")
		}
	}
	blocked := func(t *testing.T, stream v1.WorkerSession_ConnectClient, code codes.Code) {
		t.Helper()
		command, err := stream.Recv()
		if command != nil || status.Code(err) != code {
			t.Fatalf("expected %s with no command, got payload=%t, error=%v", code, command != nil, err)
		}
	}

	checkOutcome := func(t *testing.T, code codes.Code) {
		t.Helper()
		select {
		case err := <-host.outcomes:
			if status.Code(err) != code {
				t.Fatalf("server gate outcome = %v, want %s", err, code)
			}
		case <-time.After(5 * time.Second):
			t.Fatal("server gate did not complete")
		}
	}
	expectCommand := func(t *testing.T, stream v1.WorkerSession_ConnectClient) {
		t.Helper()
		command, err := stream.Recv()
		if err != nil || command.GetExecute().GetCapabilityId() != "fixture-command" {
			t.Fatalf("command was not released after READY: %v", err)
		}
		checkOutcome(t, codes.OK)
	}

	t.Run("ready releases command", func(t *testing.T) {
		stream, _ := open(t)
		begin(t, stream)
		send(t, stream, ready)
		expectCommand(t, stream)
	})
	t.Run("non-ready health is rejected", func(t *testing.T) {
		stream, _ := open(t)
		begin(t, stream)
		send(t, stream, &v1.WorkerEvent{Event: &v1.WorkerEvent_Health{Health: &v1.WorkerHealth{
			State: v1.WorkerState_WORKER_STATE_DRAINING,
		}}})
		blocked(t, stream, codes.FailedPrecondition)
		checkOutcome(t, codes.FailedPrecondition)
	})
	t.Run("ready cannot be first", func(t *testing.T) {
		stream, _ := open(t)
		send(t, stream, ready)
		blocked(t, stream, codes.FailedPrecondition)
		checkOutcome(t, codes.FailedPrecondition)
	})
	t.Run("other stream cannot release command", func(t *testing.T) {
		stream, _ := open(t)
		begin(t, stream)
		other, _ := open(t)
		begin(t, other)
		send(t, other, ready)
		expectCommand(t, other)
		if err := stream.CloseSend(); err != nil {
			t.Fatal(err)
		}
		blocked(t, stream, codes.FailedPrecondition)
		checkOutcome(t, codes.FailedPrecondition)
	})
	t.Run("cancel before ready", func(t *testing.T) {
		stream, cancel := open(t)
		begin(t, stream)
		cancel()
		checkOutcome(t, codes.Canceled)
		blocked(t, stream, codes.Canceled)
	})
}
