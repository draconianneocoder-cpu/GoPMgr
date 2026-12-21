// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package ipc owns the local worker transport and verifies process identity
// before handing a connection to the RPC server.
package ipc

import "net"

// Descriptor identifies the local endpoint. The launcher owns serialization.
type Descriptor struct {
	TransportID string
	Address     string
}

// Transport creates one private endpoint for a worker invocation.
type Transport interface {
	ID() string
	Listen() (Endpoint, error)
}

// Endpoint admits a single expected peer. An admitted connection belongs to
// the caller of Accept. Close disables further admissions even if endpoint
// cleanup fails. Existing connections and pending kernel cleanup may outlive it.
type Endpoint interface {
	Descriptor() Descriptor
	Listener() net.Listener
	// Expect registers the launched child's PID once, before the launcher
	// publishes the descriptor. The launcher must keep the child unreaped
	// until the endpoint is closed.
	Expect(pid int) error
	Refused() uint64
	Close() error
}
