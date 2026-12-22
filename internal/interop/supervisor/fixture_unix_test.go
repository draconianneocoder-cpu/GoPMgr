// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"context"
	"errors"
	"net"
	"os"
	"testing"

	"golang.org/x/sys/unix"

	"gopmgr/internal/interop/ipc"
)

var fixtureTransport ipc.Transport = ipc.UnixTransport{}

func dialFixture(ctx context.Context, address string) (net.Conn, error) {
	return (&net.Dialer{}).DialContext(ctx, "unix", address)
}

func requireEndpointGone(t *testing.T, address string) {
	t.Helper()
	if _, err := os.Lstat(address); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("worker endpoint after cleanup: %v, want not exist", err)
	}
}

func requireProcessGone(t *testing.T, pid int) {
	t.Helper()
	// Signal zero checks for the child without consuming a wait status.
	if err := unix.Kill(pid, 0); !errors.Is(err, unix.ESRCH) {
		t.Fatalf("child PID %d after cleanup: %v, want no such process", pid, err)
	}
}

func duplicateWriter(writer *os.File) (*os.File, error) {
	fd, err := unix.Dup(int(writer.Fd()))
	if err != nil {
		return nil, err
	}
	return os.NewFile(uintptr(fd), "held diagnostic fixture"), nil
}
