// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build darwin || linux

package ipc

import (
	"errors"
	"io"
	"net"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

const testTimeout = 5 * time.Second

type acceptResult struct {
	connection net.Conn
	err        error
}

func acceptAsync(t *testing.T, endpoint Endpoint) <-chan acceptResult {
	t.Helper()
	result := make(chan acceptResult, 1)
	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := endpoint.Listener().Accept()
		result <- acceptResult{conn, err}
	}()
	t.Cleanup(func() {
		_ = endpoint.Close()
		select {
		case <-done:
			select {
			case entry := <-result:
				if entry.connection != nil {
					_ = entry.connection.Close()
				}
			default:
			}
		case <-time.After(testTimeout):
			t.Error("listener did not stop")
		}
	})
	return result
}

func awaitAccept(t *testing.T, result <-chan acceptResult) acceptResult {
	t.Helper()
	select {
	case entry := <-result:
		if entry.connection != nil {
			t.Cleanup(func() { _ = entry.connection.Close() })
		}
		return entry
	case <-time.After(testTimeout):
		t.Fatal("accept did not return")
		return acceptResult{}
	}
}

func newTestEndpoint(t *testing.T) Endpoint {
	t.Helper()
	endpoint, err := (UnixTransport{}).Listen()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = endpoint.Close() })
	return endpoint
}

func dialTestEndpoint(t *testing.T, endpoint Endpoint) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("unix", endpoint.Descriptor().Address, testTimeout)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	if err := conn.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	return conn
}

func waitForRefusal(t *testing.T, endpoint Endpoint) {
	t.Helper()
	conn := dialTestEndpoint(t, endpoint)
	var payload [1]byte
	n, err := conn.Read(payload[:])
	if n != 0 || !errors.Is(err, io.EOF) && !errors.Is(err, syscall.ECONNRESET) {
		t.Fatalf("refused connection must close before delivering bytes: read %d, error %v", n, err)
	}
	if got := endpoint.Refused(); got != 1 {
		t.Fatalf("refused admissions = %d, want 1", got)
	}
}

func TestUnixEndpointAdmitsOnceAndKeepsAdmittedConnectionOpen(t *testing.T) {
	endpoint := newTestEndpoint(t)
	descriptor := endpoint.Descriptor()
	if descriptor.TransportID != "uds" || endpoint.Listener().Addr().String() != descriptor.Address {
		t.Fatalf("descriptor does not identify the listener: %+v", descriptor)
	}
	socket, err := os.Lstat(descriptor.Address)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(descriptor.Address)
	parent, err := os.Lstat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !parent.IsDir() || parent.Mode().Perm() != 0o700 ||
		socket.Mode() != os.ModeSocket|0o600 ||
		parent.Sys().(*syscall.Stat_t).Uid != uint32(os.Geteuid()) {
		t.Fatalf("worker endpoint metadata: directory %v, socket %v", parent.Mode(), socket.Mode())
	}

	accepted := acceptAsync(t, endpoint)
	waitForRefusal(t, endpoint)
	if err := endpoint.Expect(0); err == nil {
		t.Fatal("zero process ID accepted")
	}
	if err := endpoint.Expect(os.Getpid()); err != nil {
		t.Fatal(err)
	}
	if err := endpoint.Expect(os.Getpid()); err == nil {
		t.Fatal("second expectation accepted")
	}

	client := dialTestEndpoint(t, endpoint)
	result := awaitAccept(t, accepted)
	if result.err != nil {
		t.Fatal(result.err)
	}
	if conn, err := endpoint.Listener().Accept(); !errors.Is(err, net.ErrClosed) {
		if conn != nil {
			_ = conn.Close()
		}
		t.Fatalf("second admission attempt = %v, want closed listener", err)
	}
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	if err := endpoint.Close(); err != nil {
		t.Fatalf("repeat close: %v", err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("endpoint directory still exists: %v", err)
	}
	if err := result.connection.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, err := client.Write([]byte("worker")); err != nil {
		t.Fatal(err)
	}
	var payload [6]byte
	if _, err := io.ReadFull(result.connection, payload[:]); err != nil || string(payload[:]) != "worker" {
		t.Fatalf("admitted connection after endpoint close: %q, %v", payload, err)
	}
}

func TestUnixEndpointRefusesDifferentPIDAndCloseUnblocksAccept(t *testing.T) {
	endpoint := newTestEndpoint(t)
	if err := endpoint.Expect(os.Getpid() + 1); err != nil {
		t.Fatal(err)
	}
	accepted := acceptAsync(t, endpoint)
	waitForRefusal(t, endpoint)
	if err := endpoint.Close(); err != nil {
		t.Fatal(err)
	}
	if got := awaitAccept(t, accepted); got.connection != nil || !errors.Is(got.err, net.ErrClosed) {
		t.Fatalf("accept after endpoint close = %v, %v", got.connection, got.err)
	}
}

func TestUnixEndpointCleanupPreservesOtherEntries(t *testing.T) {
	endpoint := newTestEndpoint(t)
	address := endpoint.Descriptor().Address
	dir := filepath.Dir(address)
	entry := filepath.Join(dir, "fixture.txt")
	t.Cleanup(func() {
		_ = os.Remove(entry)
		_ = os.Remove(dir)
	})
	if err := os.WriteFile(entry, []byte("keep"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := endpoint.Close(); !errors.Is(err, syscall.ENOTEMPTY) {
		t.Fatalf("cleanup failure must report the nonempty directory: %v", err)
	}
	if data, err := os.ReadFile(entry); err != nil || string(data) != "keep" {
		t.Fatalf("unexpected entry changed: %q, %v", data, err)
	}
	if _, err := os.Lstat(address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("own socket still exists after cleanup: %v", err)
	}
}

func TestUnixEndpointClosesAfterOwnedDirectoryModeTightens(t *testing.T) {
	endpoint := newTestEndpoint(t)
	dir := filepath.Dir(endpoint.Descriptor().Address)
	t.Cleanup(func() {
		_ = os.Chmod(dir, 0o700)
		_ = os.Remove(endpoint.Descriptor().Address)
		_ = os.Remove(dir)
	})
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatal(err)
	}
	if err := endpoint.Close(); err != nil {
		t.Fatalf("close owned directory with changed mode: %v", err)
	}
	if _, err := os.Lstat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("owned directory still exists: %v", err)
	}
}
