// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"errors"
	"fmt"
	"os"

	"golang.org/x/sys/windows"

	"gopmgr/internal/interop/ipc"
)

// os.Pipe has no deadlines on Windows, and both the bootstrap write and the
// diagnostic drain depend on them. These pipes give the host an overlapped
// end, which the runtime poller serves, and the worker an ordinary blocking
// end, which any language runtime can use as a standard stream.

func openWorkerInput() (reader, writer *os.File, err error) {
	// A handle to an outbound pipe cannot read the pipe's attributes. os.NewFile
	// then cannot see that it is overlapped, and gives it no deadlines. The
	// worker's end is read-only either way.
	host, worker, err := openWorkerPipe(windows.PIPE_ACCESS_DUPLEX, windows.GENERIC_READ)
	return worker, host, err
}

func openWorkerOutput() (reader, writer *os.File, err error) {
	return openWorkerPipe(windows.PIPE_ACCESS_INBOUND, windows.GENERIC_WRITE)
}

func openWorkerPipe(hostAccess, workerAccess uint32) (host, worker *os.File, err error) {
	name, server, err := ipc.CreatePrivatePipe(hostAccess)
	if err != nil {
		return nil, nil, err
	}
	path, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("encode worker stream name: %w", err), windows.CloseHandle(server))
	}
	// The pipe has one instance. If another process connected first, this
	// open fails and so does the launch.
	client, err := windows.CreateFile(path, workerAccess, 0, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return nil, nil, errors.Join(fmt.Errorf("open worker end of stream: %w", err), windows.CloseHandle(server))
	}
	return os.NewFile(uintptr(server), "host worker stream"), os.NewFile(uintptr(client), "worker stream"), nil
}
