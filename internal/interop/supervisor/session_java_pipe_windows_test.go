// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"context"
	"errors"
	"net"
	"sync"
	"testing"
	"time"

	v1 "gopmgr/internal/interop/contract/interopv1"
)

// heldConn is the connection of a host that can stop reading. gRPC itself
// always reads on, so a worker's write would never wait in the pipe.
type heldConn struct {
	net.Conn
	held   <-chan struct{}
	closed chan struct{}
	once   sync.Once
}

func (c *heldConn) Read(p []byte) (int, error) {
	select {
	case <-c.held:
		<-c.closed
		return 0, net.ErrClosed
	default:
		return c.Conn.Read(p)
	}
}

// Close lets a held read go only after the pipe has closed. It must not read
// what the worker's write waits for.
func (c *heldConn) Close() error {
	defer c.once.Do(func() { close(c.closed) })
	return c.Conn.Close()
}

// serveStuckJavaJob gives act the stream while a write of the worker is stuck
// in the pipe itself.
func serveStuckJavaJob(ctx context.Context, run *worker, hold func(), act func(*jobStream) error) error {
	return serveJavaJob(ctx, run, "fixture-stuck-pipe", func(stream *jobStream) error {
		hold()
		if err := sendLastSource(stream); err != nil {
			return err
		}
		if _, err := awaitFile(stream.Context(), run.scratch, "stuck"); err != nil {
			return err
		}
		return act(stream)
	})
}

// cancel-backpressure, with the pipe itself full. The host ends the write when
// it closes its end. After a cancel command the host's end stays open, so the
// worker has to end its own write.
func TestJavaWorkerLeavesWithAStuckWrite(t *testing.T) {
	var hold func()
	start := func(t *testing.T, owner *supervisor) *worker {
		held := make(chan struct{})
		hold = func() { close(held) }
		return startJavaWorkerIn(t, "watched", owner, wrappingTransport{fixtureTransport, func(conn net.Conn) net.Conn {
			return &heldConn{Conn: conn, held: held, closed: make(chan struct{})}
		}})
	}
	t.Run("caller cancels", func(t *testing.T) {
		cancelJavaJobs(t, 10, start, func(ctx context.Context, run *worker, canceled func()) error {
			ctx, cancel := context.WithCancel(ctx)
			defer cancel()
			return serveStuckJavaJob(ctx, run, hold, func(stream *jobStream) error {
				canceled()
				cancel()
				<-stream.Context().Done()
				return stream.Context().Err()
			})
		})
	})
	t.Run("cancel command", func(t *testing.T) {
		cancelJavaJobs(t, 10, start, func(ctx context.Context, run *worker, canceled func()) error {
			return serveStuckJavaJob(ctx, run, hold, func(stream *jobStream) error {
				canceled()
				sent := time.Now()
				if err := stream.sendNext(&v1.HostCommand{Command: &v1.HostCommand_Cancel{
					Cancel: &v1.CancelCommand{Reason: v1.CancelReason_CANCEL_REASON_REQUESTED}}}); err != nil {
					return err
				}
				// The command starts no grace period, so nothing else bounds this.
				<-stream.Context().Done()
				if took := time.Since(sent); took > shutdownGrace {
					t.Errorf("the worker needed %v to leave", took)
				}
				return stream.Context().Err()
			})
		})
	})
	// The worker's sign has to depend on the host: this one reads on.
	t.Run("no stuck write", func(t *testing.T) {
		owner := supervisor{maxWorkers: 1}
		run := start(t, &owner)
		ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
		defer cancel()
		err := serveStuckJavaJob(ctx, run, func() {}, func(*jobStream) error {
			return errors.New("a write is stuck although the host reads")
		})
		requireFailure(t, err, Failure{Kind: FailureExit, ExitCode: 43})
		requireJavaExit(t, run, 43)
	})
}
