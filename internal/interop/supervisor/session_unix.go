// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

var errWorkerSessionExited = errors.New("worker exited before completing session")

type sessionOffer struct {
	recordSchemas *v1.RecordSchemaRange
	jobID         string
	limits        *v1.SessionLimits
}

// serveNegotiatedSession selects versions within the range sent at launch
// and adds the host's session limits and hello sequence before the exchange.
func (w *worker) serveNegotiatedSession(ctx context.Context, deadline time.Time, offer sessionOffer,
	continueSession func(contract.SessionStream) error) error {
	return w.serveSession(ctx, deadline, offer.jobID, func(workerHello *v1.WorkerHello) (*v1.HostCommand, error) {
		hello, err := contract.NegotiateHostVersions(workerHello, w.identity.minimumMinor,
			w.identity.maximumMinor, offer.recordSchemas)
		if err != nil {
			return nil, err
		}
		hello.Limits = offer.limits
		return &v1.HostCommand{Sequence: 1, Command: &v1.HostCommand_Hello{Hello: hello}}, nil
	}, continueSession)
}

// serveSession owns the server for one launch. The caller supplies the
// handshake deadline and host-assigned job ID. The hello
// selector must return promptly. The continuation must stop on stream
// cancellation and join its send and receive goroutines before returning.
// The return value describes the host-observed outcome.
func (w *worker) serveSession(ctx context.Context, deadline time.Time, jobID string,
	selectHello func(*v1.WorkerHello) (*v1.HostCommand, error),
	continueSession func(contract.SessionStream) error) (err error) {
	key := w.claimBootstrapCredential()
	if key == nil {
		return errors.New("worker session credential unavailable")
	}
	defer func() {
		clear(key[:])
		err = errors.Join(err, w.shutdown())
	}()
	if jobID == "" {
		return status.Error(codes.Internal, "worker session requires a host-assigned job ID")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if remaining := time.Until(deadline); remaining <= 0 {
		return context.DeadlineExceeded
	}

	identity := w.identity
	admit, err := contract.NewWorkerAdmission(key, identity.operationID, identity.workerID)
	if err != nil {
		return err
	}
	const messageLimit = 4 << 20
	server := grpc.NewServer(grpc.StreamInterceptor(admit), grpc.WaitForHandlers(true),
		grpc.ConnectionTimeout(time.Until(deadline)), grpc.MaxRecvMsgSize(messageLimit), grpc.MaxSendMsgSize(messageLimit))
	expired := make(chan struct{})
	timer := time.AfterFunc(time.Until(deadline), func() { close(expired) })
	defer timer.Stop()
	outcome := make(chan error, 1)
	rejected := make(chan error, 1)
	v1.RegisterWorkerSessionServer(server, &unixWorkerSession{connect: func(raw v1.WorkerSession_ConnectServer) error {
		stream := &jobStream{stream: raw, jobID: jobID, rejected: rejected}
		err := contract.ExchangeHostReady(stream, key, identity.operationID, func(hello *v1.WorkerHello) (*v1.HostCommand, error) {
			if hello.GetWorkerId() != identity.workerID {
				return nil, status.Error(codes.PermissionDenied, "worker hello identity differs from launch")
			}
			return selectHello(hello)
		})
		if err == nil {
			switch {
			case ctx.Err() != nil:
				err = ctx.Err()
			case !timer.Stop():
				err = context.DeadlineExceeded
			case !w.confirmBootstrapReady(ctx, deadline):
				switch {
				case ctx.Err() != nil:
					err = ctx.Err()
				case !time.Now().Before(deadline):
					err = context.DeadlineExceeded
				default:
					err = errors.New("worker startup no longer pending")
				}
			default:
				clear(key[:])
				err = ctx.Err()
				if err == nil {
					err = stream.Context().Err()
				}
				if err == nil {
					err = continueSession(stream)
					if err == nil {
						err = stream.finishJob()
					}
				}
			}
		}
		if failure := stream.failure(); failure != nil {
			err = failure
		}
		outcome <- err
		return err
	}})

	listener := &workerSessionListener{Listener: w.endpoint.Listener()}
	serveDone := make(chan struct{})
	serveErr := make(chan error, 1)
	go func() {
		defer close(serveDone)
		serveErr <- server.Serve(listener)
	}()
	defer func() {
		listener.closeConnection()
		server.Stop()
		<-serveDone
	}()
	for {
		select {
		case err := <-outcome:
			return err
		case err := <-rejected:
			return err
		case err := <-serveErr:
			// The one-shot listener closes after transferring its connection.
			// Serve can return while the accepted stream is still running.
			if !errors.Is(err, net.ErrClosed) {
				return fmt.Errorf("serve worker session: %w", err)
			}
			serveErr = nil
		case <-expired:
			return context.DeadlineExceeded
		case <-ctx.Done():
			return ctx.Err()
		case <-w.stop:
			return errors.New("worker shut down during session")
		case <-w.done:
			select {
			case err := <-outcome:
				return err
			default:
				return errWorkerSessionExited
			}
		}
	}
}

type unixWorkerSession struct {
	v1.UnimplementedWorkerSessionServer
	connect func(v1.WorkerSession_ConnectServer) error
}

func (s *unixWorkerSession) Connect(stream v1.WorkerSession_ConnectServer) error {
	return s.connect(stream)
}

// gRPC can wait for an admitted socket's HTTP/2 preface during Stop.
// Own that socket separately from the listener, which gRPC may close early.
type workerSessionListener struct {
	net.Listener

	mu      sync.Mutex
	conn    net.Conn
	stopped bool
}

func (l *workerSessionListener) Accept() (net.Conn, error) {
	conn, err := l.Listener.Accept()
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.stopped {
		return nil, errors.Join(net.ErrClosed, conn.Close())
	}
	l.conn = conn
	return conn, nil
}

func (l *workerSessionListener) closeConnection() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.stopped = true
	if l.conn != nil {
		_ = l.conn.Close()
	}
}
