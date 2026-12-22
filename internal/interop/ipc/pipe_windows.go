// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package ipc

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"runtime"
	"sync"
	"time"
	"unsafe"

	"github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
)

const pipeTransportID = "npipe-async"

// PipeTransport creates a single, local Windows named-pipe instance.
type PipeTransport struct{}

func (PipeTransport) ID() string { return pipeTransportID }

func (PipeTransport) Listen() (Endpoint, error) {
	name, handle, err := CreatePrivatePipe(windows.PIPE_ACCESS_DUPLEX)
	if err != nil {
		return nil, err
	}
	return &pipeEndpoint{name: pipeAddress(name), handle: handle}, nil
}

// CreatePrivatePipe creates the overlapped server end of a pipe with a random
// name, a single instance, no remote clients, and access for the current user
// only. The access argument is one of the windows.PIPE_ACCESS constants. The
// caller owns the returned handle.
func CreatePrivatePipe(access uint32) (string, windows.Handle, error) {
	var nonce [16]byte
	if _, err := io.ReadFull(rand.Reader, nonce[:]); err != nil {
		return "", 0, fmt.Errorf("generate worker pipe name: %w", err)
	}
	name := `\\.\pipe\gopmgr-worker-` + hex.EncodeToString(nonce[:])
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		return "", 0, fmt.Errorf("read worker pipe owner SID: %w", err)
	}
	descriptor, err := windows.SecurityDescriptorFromString("D:P(A;;GA;;;" + user.User.Sid.String() + ")")
	if err != nil {
		return "", 0, fmt.Errorf("build worker pipe DACL: %w", err)
	}
	attributes := windows.SecurityAttributes{
		Length:             uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		SecurityDescriptor: descriptor,
	}
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return "", 0, fmt.Errorf("encode worker pipe name: %w", err)
	}
	handle, err := windows.CreateNamedPipe(path,
		access|windows.FILE_FLAG_FIRST_PIPE_INSTANCE|windows.FILE_FLAG_OVERLAPPED,
		windows.PIPE_TYPE_BYTE|windows.PIPE_READMODE_BYTE|windows.PIPE_WAIT|windows.PIPE_REJECT_REMOTE_CLIENTS,
		1, 64<<10, 64<<10, 0, &attributes)
	if err != nil {
		return "", 0, fmt.Errorf("create worker pipe instance: %w", err)
	}
	return name, handle, nil
}

type pipeEndpoint struct {
	name pipeAddress

	// One Accept owns the event and any pending connect operation.
	acceptMu  sync.Mutex
	closeOnce sync.Once
	mu        sync.Mutex
	handle    windows.Handle
	pending   chan struct{}
	expected  int
	refused   uint64
	closed    bool
	closeErr  error
}

func (e *pipeEndpoint) Descriptor() Descriptor {
	return Descriptor{TransportID: pipeTransportID, Address: string(e.name)}
}

func (e *pipeEndpoint) Listener() net.Listener { return e }
func (e *pipeEndpoint) Addr() net.Addr         { return e.name }

func (e *pipeEndpoint) Expect(pid int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == 0 {
		return net.ErrClosed
	}
	if pid <= 0 || int64(pid) > math.MaxUint32 {
		return errors.New("expected worker PID must be a positive Windows PID")
	}
	if e.expected != 0 {
		return errors.New("expected worker PID is already registered")
	}
	e.expected = pid
	return nil
}

func (e *pipeEndpoint) Refused() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.refused
}

func (e *pipeEndpoint) Accept() (net.Conn, error) {
	e.acceptMu.Lock()
	defer e.acceptMu.Unlock()

	for {
		connected, err := e.connect()
		if err != nil {
			return nil, err
		}
		conn, err := e.admit(connected)
		if err != nil || conn != nil {
			return conn, err
		}
	}
}

func (e *pipeEndpoint) connect() (connected bool, err error) {
	event, err := windows.CreateEvent(nil, 1, 0, nil)
	if err != nil {
		return false, fmt.Errorf("create worker pipe connect event: %w", err)
	}
	operation := windows.Overlapped{HEvent: event}
	var pin runtime.Pinner
	pin.Pin(&operation)
	var done chan struct{}
	defer func() {
		pin.Unpin()
		eventErr := windows.CloseHandle(event)
		if eventErr != nil {
			eventErr = fmt.Errorf("close worker pipe connect event: %w", eventErr)
			err = errors.Join(err, eventErr)
		}
		if done != nil {
			e.mu.Lock()
			defer e.mu.Unlock()
			e.pending = nil
			if e.closed {
				e.closeErr = errors.Join(e.closeErr, eventErr)
				e.retireHandle()
				err = errors.Join(net.ErrClosed, err)
			}
			close(done)
		}
	}()

	e.mu.Lock()
	if e.closed || e.handle == 0 {
		e.mu.Unlock()
		return false, net.ErrClosed
	}
	handle := e.handle
	err = windows.ConnectNamedPipe(handle, &operation)
	if errors.Is(err, windows.ERROR_IO_PENDING) {
		done = make(chan struct{})
		e.pending = done
	}
	e.mu.Unlock()

	if done != nil {
		// Retire the pinned operation only once Windows has completed it.
		var transferred uint32
		err = windows.GetOverlappedResult(handle, &operation, &transferred, true)
	}
	switch {
	case err == nil, errors.Is(err, windows.ERROR_PIPE_CONNECTED):
		return true, nil
	case errors.Is(err, windows.ERROR_NO_DATA):
		return false, nil
	default:
		return false, fmt.Errorf("connect worker pipe: %w", err)
	}
}

func (e *pipeEndpoint) admit(connected bool) (net.Conn, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.handle == 0 {
		return nil, net.ErrClosed
	}
	var pid uint32
	if connected {
		connected = windows.GetNamedPipeClientProcessId(e.handle, &pid) == nil
	}
	if !connected || pid == 0 || int64(pid) != int64(e.expected) {
		if e.refused < math.MaxUint64 {
			e.refused++
		}
		if err := windows.DisconnectNamedPipe(e.handle); err != nil && !errors.Is(err, windows.ERROR_PIPE_NOT_CONNECTED) {
			return nil, fmt.Errorf("disconnect refused worker pipe client: %w", err)
		}
		return nil, nil
	}
	file, err := winio.NewOpenFile(e.handle)
	if err != nil {
		e.retireHandle()
		return nil, errors.Join(fmt.Errorf("wrap admitted worker pipe: %w", err), e.closeErr)
	}
	e.handle = 0 // The admitted connection owns the instance from now on.
	stream, ok := file.(pipeStream)
	if !ok {
		return nil, errors.Join(errors.New("worker pipe stream does not support deadlines"), file.Close())
	}
	return &pipeConn{pipeStream: stream, address: e.name}, nil
}

func (e *pipeEndpoint) Close() error {
	e.closeOnce.Do(func() {
		e.mu.Lock()
		e.closed = true
		done := e.pending
		if done == nil {
			e.retireHandle()
			e.mu.Unlock()
			return
		}
		err := windows.CancelIoEx(e.handle, nil)
		if err != nil && !errors.Is(err, windows.ERROR_NOT_FOUND) {
			e.closeErr = fmt.Errorf("cancel worker pipe connect: %w", err)
			// The accepting goroutine still owns the outstanding operation.
			// It closes the handle when Windows completes the operation.
			e.mu.Unlock()
			return
		}
		e.mu.Unlock()
		<-done
	})
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.closeErr
}

// retireHandle is called under mu after the connect operation has completed.
func (e *pipeEndpoint) retireHandle() {
	if e.handle != 0 {
		if err := windows.CloseHandle(e.handle); err != nil {
			e.closeErr = errors.Join(e.closeErr, fmt.Errorf("close worker pipe: %w", err))
		}
		e.handle = 0
	}
}

type pipeStream interface {
	io.ReadWriteCloser
	SetReadDeadline(time.Time) error
	SetWriteDeadline(time.Time) error
}

type pipeConn struct {
	pipeStream
	address pipeAddress
}

func (c *pipeConn) LocalAddr() net.Addr  { return c.address }
func (c *pipeConn) RemoteAddr() net.Addr { return c.address }
func (c *pipeConn) SetDeadline(t time.Time) error {
	return errors.Join(c.SetReadDeadline(t), c.SetWriteDeadline(t))
}

type pipeAddress string

func (a pipeAddress) Network() string { return "pipe" }
func (a pipeAddress) String() string  { return string(a) }

var _ Transport = PipeTransport{}
