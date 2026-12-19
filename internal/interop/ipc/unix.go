// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package ipc

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"net"
	"os"
	"path/filepath"
	"sync"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	unixTransportID = "uds"
	socketName      = "worker.sock"
	maxSocketPath   = 100
)

// UnixTransport creates a filesystem-backed Unix domain socket.
type UnixTransport struct{}

func (UnixTransport) ID() string { return unixTransportID }

func (UnixTransport) Listen() (result Endpoint, err error) {
	// Both supported kernels limit the socket address length. The usual
	// Darwin temporary directory is long and TMPDIR is environment controlled.
	dir, err := os.MkdirTemp("/tmp", "gopmgr-ipc-")
	if err != nil {
		return nil, fmt.Errorf("create worker endpoint directory: %w", err)
	}

	path := filepath.Join(dir, socketName)
	endpoint := &unixEndpoint{dir: dir, path: path}
	defer func() {
		if err != nil {
			err = errors.Join(err, endpoint.Close())
		}
	}()

	entry, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("stat worker endpoint directory: %w", err)
	}
	if err := checkOwnedDirectory(entry); err != nil {
		return nil, err
	}
	endpoint.dirInfo = entry
	if entry.Mode().Perm() != 0o700 {
		return nil, errors.New("worker endpoint directory must have mode 0700")
	}

	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("open worker endpoint directory: %w", err)
	}
	endpoint.root = root
	opened, err := root.Stat(".")
	if err != nil {
		return nil, fmt.Errorf("stat opened worker endpoint directory: %w", err)
	}
	if !os.SameFile(entry, opened) {
		return nil, errors.New("worker endpoint directory changed before opening")
	}
	if opened.Mode().Perm() != 0o700 {
		return nil, errors.New("opened worker endpoint directory must have mode 0700")
	}
	if len(path) > maxSocketPath {
		return nil, fmt.Errorf("worker socket address is %d bytes, limit is %d", len(path), maxSocketPath)
	}
	if err := endpoint.checkDirectoryPath(true); err != nil {
		return nil, err
	}
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return nil, fmt.Errorf("listen on worker socket: %w", err)
	}
	listener.SetUnlinkOnClose(false)
	endpoint.listener = listener

	socket, err := root.Lstat(socketName)
	if err != nil {
		return nil, fmt.Errorf("stat created worker socket: %w", err)
	}
	if socket.Mode()&os.ModeType != os.ModeSocket {
		return nil, errors.New("worker socket path changed during creation")
	}
	endpoint.socketInfo = socket
	if err := root.Chmod(socketName, 0o600); err != nil {
		return nil, fmt.Errorf("set worker socket mode: %w", err)
	}
	restricted, err := root.Lstat(socketName)
	if err != nil {
		return nil, fmt.Errorf("verify worker socket mode: %w", err)
	}
	if !os.SameFile(socket, restricted) || restricted.Mode().Perm() != 0o600 {
		return nil, errors.New("worker socket changed before publication")
	}
	if err := endpoint.checkDirectoryPath(true); err != nil {
		return nil, err
	}
	return endpoint, nil
}

type unixEndpoint struct {
	dir        string
	path       string
	dirInfo    fs.FileInfo
	socketInfo fs.FileInfo
	root       *os.Root
	listener   *net.UnixListener

	mu          sync.Mutex
	expectedPID int
	admitted    bool
	closed      bool
	refused     uint64
	closeErr    error
}

func (e *unixEndpoint) Descriptor() Descriptor {
	return Descriptor{TransportID: unixTransportID, Address: e.path}
}

func (e *unixEndpoint) Listener() net.Listener { return e }

func (e *unixEndpoint) Addr() net.Addr { return e.listener.Addr() }

func (e *unixEndpoint) Expect(pid int) error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed || e.admitted {
		return net.ErrClosed
	}
	if pid <= 0 {
		return errors.New("expected worker PID must be positive")
	}
	if e.expectedPID != 0 {
		return errors.New("expected worker PID is already registered")
	}
	e.expectedPID = pid
	return nil
}

func (e *unixEndpoint) Refused() uint64 {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.refused
}

func (e *unixEndpoint) Accept() (net.Conn, error) {
	for {
		conn, err := e.listener.AcceptUnix()
		if err != nil {
			return nil, err
		}
		admitted, err := e.admit(conn)
		if admitted {
			return conn, nil
		}
		if closeErr := conn.Close(); closeErr != nil {
			return nil, errors.Join(err, fmt.Errorf("close refused worker connection: %w", closeErr))
		}
		if err != nil {
			return nil, err
		}
	}
}

func (e *unixEndpoint) admit(conn *net.UnixConn) (bool, error) {
	pid, err := peerPID(conn)
	e.mu.Lock()
	defer e.mu.Unlock()

	if e.closed || e.admitted {
		return false, net.ErrClosed
	}
	if err != nil || pid <= 0 || pid != e.expectedPID {
		if e.refused < math.MaxUint64 {
			e.refused++
		}
		return false, nil
	}
	// Serialize the successful handoff with Close and other Accept calls.
	// Closing the kernel listener leaves the admitted connection open.
	if err := e.listener.Close(); err != nil {
		return false, fmt.Errorf("close worker listener after admission: %w", err)
	}
	e.admitted = true
	return true, nil
}

func peerPID(conn *net.UnixConn) (int, error) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, err
	}
	var pid int
	var peerErr error
	if err := raw.Control(func(fd uintptr) {
		pid, peerErr = getPeerPID(int(fd))
	}); err != nil {
		return 0, err
	}
	return pid, peerErr
}

func (e *unixEndpoint) Close() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.closed {
		return e.closeErr
	}
	e.closed = true
	if e.listener != nil && !e.admitted {
		if err := e.listener.Close(); err != nil {
			e.closeErr = fmt.Errorf("close worker listener: %w", err)
		}
	}
	e.closeErr = errors.Join(e.closeErr, e.removeSocket())
	if e.root != nil {
		e.closeErr = errors.Join(e.closeErr, e.root.Close())
	}
	e.closeErr = errors.Join(e.closeErr, e.removeDirectory())
	return e.closeErr
}

func (e *unixEndpoint) removeSocket() error {
	if e.socketInfo == nil {
		return nil
	}
	current, err := e.root.Lstat(socketName)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("stat worker socket for cleanup: %w", err)
	}
	if !os.SameFile(e.socketInfo, current) {
		return errors.New("worker socket changed before cleanup")
	}
	if err := e.root.Remove(socketName); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove worker socket: %w", err)
	}
	return nil
}

func (e *unixEndpoint) removeDirectory() error {
	if e.dirInfo == nil {
		return nil
	}
	if err := e.checkDirectoryPath(false); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return err
	}
	// Rmdir only removes an empty directory. Extra entries stay in place.
	if err := unix.Rmdir(e.dir); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("remove worker endpoint directory: %w", err)
	}
	return nil
}

func (e *unixEndpoint) checkDirectoryPath(forPublication bool) error {
	current, err := os.Lstat(e.dir)
	if err != nil {
		return fmt.Errorf("stat worker endpoint directory: %w", err)
	}
	if !os.SameFile(e.dirInfo, current) {
		return errors.New("worker endpoint directory identity changed")
	}
	if forPublication && current.Mode().Perm() != 0o700 {
		return errors.New("worker endpoint directory must have mode 0700")
	}
	return checkOwnedDirectory(current)
}

func checkOwnedDirectory(entry fs.FileInfo) error {
	if !entry.IsDir() {
		return errors.New("worker endpoint requires a plain directory")
	}
	info, ok := entry.Sys().(*syscall.Stat_t)
	if !ok || int64(info.Uid) != int64(os.Geteuid()) {
		return errors.New("worker endpoint directory is not owned by the effective user")
	}
	return nil
}

var _ Transport = UnixTransport{}
