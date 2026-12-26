// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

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

var (
	errWorkerSessionExited = errors.New("worker exited before completing session")
	errWorkerServer        = errors.New("serve worker session")
)

// Only the handshake deadline returns this. The caller's own deadline and a
// timeout after READY stay plain context errors.
var errWorkerHandshakeExpired = fmt.Errorf("%w: %w", workerHandshakeExpired, context.DeadlineExceeded)

type sessionOffer struct {
	recordSchemas *v1.RecordSchemaRange
	jobID         string
	limits        *v1.SessionLimits
}

// serveNegotiatedSession selects versions within the range sent at launch
// and adds the host's session limits before the exchange.
func (w *worker) serveNegotiatedSession(ctx context.Context, deadline time.Time, offer sessionOffer,
	continueSession func(*jobStream) error) error {
	return w.serveSession(ctx, deadline, offer.jobID, func(workerHello *v1.WorkerHello) (*v1.HostHello, error) {
		hello, err := contract.NegotiateHostVersions(workerHello, w.identity.minimumMinor,
			w.identity.maximumMinor, offer.recordSchemas)
		if err != nil {
			return nil, err
		}
		if offer.limits.GetMaxMessageBytes() > transportMessageLimit {
			return nil, status.Error(codes.Internal, "stated message limit is over the transport's")
		}
		hello.Limits = offer.limits
		return hello, nil
	}, continueSession)
}

// serveSession owns the server for one launch. The caller supplies the
// handshake deadline and host-assigned job ID. The hello selector must return
// promptly. The continuation must stop on stream cancellation until it has
// read the job's final result, and on the caller's context after that. It
// joins its send and receive goroutines before returning. The return value
// describes the host-observed outcome.
func (w *worker) serveSession(ctx context.Context, deadline time.Time, jobID string,
	selectHello func(*v1.WorkerHello) (*v1.HostHello, error),
	continueSession func(*jobStream) error) (err error) {
	key := w.claimBootstrapCredential()
	if key == nil {
		return w.sessionUnavailable(ctx)
	}
	// Decided before teardown: closing the connection can itself make the
	// worker exit, and that exit is not the worker's failure.
	startFailed := false
	// Set by the handler. Stopping the server waits for the handler, so the
	// session's end may read it.
	var admitted *jobStream
	defer func() {
		clear(key[:])
		err = w.endSession(ctx, err, startFailed, admitted)
	}()
	if jobID == "" {
		return status.Error(codes.Internal, "worker session requires a host-assigned job ID")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if remaining := time.Until(deadline); remaining <= 0 {
		return errWorkerHandshakeExpired
	}

	identity := w.identity
	admit, err := contract.NewWorkerAdmission(key, identity.operationID, identity.workerID)
	if err != nil {
		return err
	}
	server := grpc.NewServer(grpc.StreamInterceptor(admit), grpc.WaitForHandlers(true),
		grpc.ConnectionTimeout(time.Until(deadline)), grpc.MaxRecvMsgSize(transportMessageLimit), grpc.MaxSendMsgSize(transportMessageLimit))
	expired := make(chan struct{})
	timer := time.AfterFunc(time.Until(deadline), func() { close(expired) })
	defer timer.Stop()
	type result struct {
		err      error
		hostSide bool // The host's own hello selection ended the handshake.
	}
	outcome := make(chan result, 1)
	rejected := make(chan error, 1)
	listener := &workerSessionListener{Listener: w.endpoint.Listener()}
	v1.RegisterWorkerSessionServer(server, &workerSessionServer{connect: func(raw v1.WorkerSession_ConnectServer) error {
		stream := &jobStream{stream: raw, jobID: jobID, startGrace: w.startGrace, settle: w.settle, disconnect: listener.closeConnection}
		admitted = stream
		hostSide := false
		err := contract.ExchangeHostReady(stream, key, identity.operationID, func(hello *v1.WorkerHello) (*v1.HostCommand, error) {
			if hello.GetWorkerId() != identity.workerID {
				return nil, status.Error(codes.PermissionDenied, "worker hello identity differs from launch")
			}
			selected, err := selectHello(hello)
			stream.maxMessage = int(selected.GetLimits().GetMaxMessageBytes())
			hostSide = err != nil || selected == nil
			return &v1.HostCommand{Sequence: 1, Command: &v1.HostCommand_Hello{Hello: selected}}, err
		})
		if err == nil {
			switch {
			case ctx.Err() != nil:
				err = ctx.Err()
			case !timer.Stop():
				err = errWorkerHandshakeExpired
			case !w.confirmBootstrapReady(ctx, deadline):
				switch {
				case ctx.Err() != nil:
					err = ctx.Err()
				case !time.Now().Before(deadline):
					err = errWorkerHandshakeExpired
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
					// Until here a rejection ended the handshake, and the
					// outcome alone reports it as a startup failure.
					stream.rejected = rejected
					err = continueSession(stream)
					if err == nil {
						err = stream.finishJob()
					}
				}
				if raw.Context().Err() != nil {
					stream.noteDeparture()
				}
			}
		}
		// The outcome can win the race with rejected below, so it must not
		// hide a rejection that the continuation ignored.
		if failure := stream.failure(); failure != nil {
			err = failure
		}
		outcome <- result{err, hostSide}
		return err
	}})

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
		case ended := <-outcome:
			err, startFailed = w.startupResult(ctx, ended.err, ended.hostSide)
			return err
		case err := <-rejected:
			return err
		case err := <-serveErr:
			// The one-shot listener closes after transferring its connection.
			// Serve can return while the accepted stream is still running.
			if !errors.Is(err, net.ErrClosed) {
				return fmt.Errorf("%w: %w", errWorkerServer, err)
			}
			serveErr = nil
		case <-expired:
			return errWorkerHandshakeExpired
		case <-ctx.Done():
			return ctx.Err()
		case <-w.stop:
			return errors.New("worker shut down during session")
		case <-w.done:
			// The handler may still be about to say how the job ended. Stop
			// waits for it.
			listener.closeConnection()
			server.Stop()
			select {
			case ended := <-outcome:
				err, startFailed = w.startupResult(ctx, ended.err, ended.hostSide)
				return err
			default:
				err, startFailed = w.startupResult(ctx, errWorkerSessionExited, false)
				return err
			}
		}
	}
}

// startupResult reports whether a session ending now with err is a startup
// failure. It is not one once READY was confirmed, the host refused the
// worker or shutdown began. If the caller gave up before READY, the result
// says so even when the worker's end was noticed first.
func (w *worker) startupResult(ctx context.Context, err error, hostSide bool) (error, bool) {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.bootstrapReady {
		return err, false
	}
	if ctx.Err() != nil {
		return errors.Join(ctx.Err(), err), false
	}
	return err, !hostSide && w.deadline.IsZero()
}

// sessionUnavailable explains a missing launch key. A worker that exits at
// once, or runs out of time, loses its key before the session can claim it.
func (w *worker) sessionUnavailable(ctx context.Context) error {
	err := errors.New("worker session credential unavailable")
	w.supervisor.mu.Lock()
	claimed := w.bootstrapTimer != nil || w.bootstrapReady
	w.supervisor.mu.Unlock()
	if claimed {
		// Another session holds the key and owns the worker's shutdown.
		return err
	}
	err, startFailed := w.startupResult(ctx, err, false)
	return w.endSession(ctx, err, startFailed, nil)
}

// endSession shuts the worker down and adds its result. A failed start gets
// the general reason only if nothing more specific is known. Any error it
// returns is a *Failure.
func (w *worker) endSession(ctx context.Context, err error, startFailed bool, stream *jobStream) error {
	stopKind, stopped := w.hostStop(ctx, stream)
	err = errors.Join(err, w.shutdown())
	var known workerStartupFailure
	if startFailed && !errors.As(err, &known) {
		err = fmt.Errorf("%w: %w", workerNeverReady, err)
	}
	err = w.reportQuarantine(err)
	if err == nil {
		return nil
	}
	w.supervisor.mu.Lock()
	if w.unhealthy {
		err = errors.Join(err, w.scratchErr)
	}
	w.supervisor.mu.Unlock()
	if cause := context.Cause(ctx); stopped && cause != nil && !errors.Is(err, cause) {
		err = errors.Join(cause, err)
	}
	failure := w.sessionFailure(err, stream)
	if stopped && failure.Kind != FailureUnhealthy {
		return &Failure{Kind: stopKind, ExitCode: -1, cause: err}
	}
	return failure
}

type workerSessionServer struct {
	v1.UnimplementedWorkerSessionServer
	connect func(v1.WorkerSession_ConnectServer) error
}

func (s *workerSessionServer) Connect(stream v1.WorkerSession_ConnectServer) error {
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
