// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package contract

import (
	"context"
	"net"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

type admissionFixtureHost struct {
	v1.UnimplementedWorkerSessionServer
	entered atomic.Int32
}

func (h *admissionFixtureHost) Connect(stream v1.WorkerSession_ConnectServer) error {
	h.entered.Add(1)
	if err := stream.Send(&v1.HostCommand{Sequence: 42}); err != nil {
		return err
	}
	return status.Error(codes.FailedPrecondition, "fixture handshake failed")
}

func TestWorkerAdmissionOnGRPCStream(t *testing.T) {
	key := [32]byte{}
	for i := range key {
		key[i] = byte(i)
	}
	// Independent Python stdlib vector over the literal G0 transcript
	// "gopmgr-g0spike/connect/v1\x00op-€\x00worker-β" encoded as UTF-8.
	const proof = "bbab6580dba802a49da03ad533c29529d035877b99316b9c645e3505a5853513"
	if _, err := NewWorkerAdmission(nil, "op-€", "worker-β"); err == nil {
		t.Fatal("missing launch credential was accepted")
	}
	admit, err := NewWorkerAdmission(&key, "op-€", "worker-β")
	if err != nil {
		t.Fatal(err)
	}
	clear(key[:])
	host := &admissionFixtureHost{}
	listener := bufconn.Listen(64 << 10)
	server := grpc.NewServer(grpc.StreamInterceptor(admit))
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

	conn, err := grpc.NewClient("passthrough:///admission-fixture",
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	client := v1.NewWorkerSessionClient(conn)
	receive := func(values ...string) (*v1.HostCommand, error) {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		ctx = metadata.NewOutgoingContext(ctx, metadata.MD{"x-g0-proof": values})
		stream, err := client.Connect(ctx)
		if err != nil {
			return nil, err
		}
		command, err := stream.Recv()
		if err != nil {
			return nil, err
		}
		_, err = stream.Recv()
		return command, err
	}
	refused := func(t *testing.T, values ...string) {
		t.Helper()
		command, err := receive(values...)
		if command != nil || status.Code(err) != codes.Unauthenticated {
			t.Fatalf("expected Unauthenticated with no response, got response=%t, status=%s",
				command != nil, status.Code(err))
		}
	}
	for _, tc := range []struct {
		name   string
		values []string
	}{
		{"missing", nil},
		{"short", []string{proof[:63]}},
		{"uppercase", []string{strings.ToUpper(proof)}},
		{"incorrect", []string{"0" + proof[1:]}},
		{"duplicate", []string{proof, proof}},
	} {
		t.Run(tc.name, func(t *testing.T) { refused(t, tc.values...) })
	}
	if got := host.entered.Load(); got != 0 {
		t.Fatalf("invalid calls entered handler %d times", got)
	}

	type result struct {
		command *v1.HostCommand
		err     error
	}
	const attempts = 8
	start := make(chan struct{})
	results := make(chan result, attempts)
	for range attempts {
		go func() {
			<-start
			command, err := receive(proof)
			results <- result{command, err}
		}()
	}
	close(start)
	accepted := 0
	for range attempts {
		got := <-results
		switch {
		case status.Code(got.err) == codes.FailedPrecondition && got.command.GetSequence() == 42:
			accepted++
		case got.command == nil && status.Code(got.err) == codes.Unauthenticated:
		default:
			t.Errorf("unexpected response=%t, status=%s", got.command != nil, status.Code(got.err))
		}
	}
	if entered := host.entered.Load(); accepted != 1 || entered != 1 {
		t.Fatalf("valid calls accepted %d, handler entered %d, want one each", accepted, entered)
	}
	refused(t, proof)
}
