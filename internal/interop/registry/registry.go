// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package registry decides what each bundled worker may be used for.
package registry

import (
	"cmp"
	"errors"
	"fmt"
	"slices"

	"gopmgr/internal/interop/contract"
	v1 "gopmgr/internal/interop/contract/interopv1"
)

type Direction string

const (
	Read  Direction = "read"
	Write Direction = "write"
)

// Release names one version of one worker.
type Release struct{ ID, Version string }

// Capability is one operation on one version family of a file format.
type Capability struct {
	ID        string
	Direction Direction
	Format    string
	Family    string
}

// Host is what this build of GoPMgr supports. All of it comes from host code.
type Host struct {
	Platform  string // A GOOS value.
	Transport string // The ID of the ipc transport in use.
	// Protocol minors and record schemas, as offered to a worker at launch.
	MinimumMinor, MaximumMinor uint32
	RecordSchemas              *v1.RecordSchemaRange
	// Tested holds what each worker release has passed. Evidence for one
	// release says nothing about another.
	Tested map[Release][]Capability
}

// Worker is a bundled worker and what it may be used for.
type Worker struct {
	Release
	Capabilities []Capability
	// Incompatible says why the worker must not be started, or is nil. The
	// release may be incomplete, because the manifest may not be readable.
	Incompatible error
}

// Load reads the workers' manifests, which must come from the signed release.
// A manifest grants nothing: a worker offers only what it claims and the host
// has tested. A worker that this host cannot use is returned as incompatible.
// A malformed manifest is an error, because the release itself is broken.
func Load(host Host, manifests ...[]byte) ([]Worker, error) {
	workers := make([]Worker, 0, len(manifests))
	for i, data := range manifests {
		worker, err := loadWorker(host, data)
		if err != nil {
			return nil, fmt.Errorf("worker manifest %d: %w", i, err)
		}
		if slices.ContainsFunc(workers, func(other Worker) bool { return other.ID == worker.ID }) {
			return nil, fmt.Errorf("worker manifest %d: ID %q is already taken", i, worker.ID)
		}
		workers = append(workers, worker)
	}
	slices.SortFunc(workers, func(a, b Worker) int { return cmp.Compare(a.ID, b.ID) })
	return workers, nil
}

func loadWorker(host Host, data []byte) (Worker, error) {
	id, supported, err := readHeader(data)
	if err != nil {
		return Worker{}, err
	}
	worker := Worker{Release: Release{ID: id}}
	if !supported {
		worker.Incompatible = errors.New("unsupported manifest schema")
		return worker, nil
	}
	m, err := readManifest(data)
	if err != nil {
		return Worker{}, err
	}
	worker.Version = m.Version

	_, err = contract.NegotiateHostVersions(m.offer(), host.MinimumMinor, host.MaximumMinor, host.RecordSchemas)
	if incompatible, ok := errors.AsType[*contract.IncompatibleWorkerError](err); ok {
		worker.Incompatible = incompatible
		return worker, nil
	}
	if err != nil {
		return Worker{}, err
	}
	if transport, ok := m.Transports[host.Platform]; !ok || transport != host.Transport {
		worker.Incompatible = fmt.Errorf("no support for %s over %s", host.Platform, host.Transport)
		return worker, nil
	}

	claimed := m.claims()
	for _, tested := range host.Tested[worker.Release] {
		if claimed[tested] && !neverOffered(tested) {
			worker.Capabilities = append(worker.Capabilities, tested)
		}
	}
	slices.SortFunc(worker.Capabilities, compareCapabilities)
	return worker, nil
}

// GoPMgr never writes native Microsoft Project files, whatever a worker claims
// (TPT-016).
func neverOffered(c Capability) bool { return c.Direction == Write && c.Format == "mpp" }

func compareCapabilities(a, b Capability) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Direction, b.Direction),
		cmp.Compare(a.Format, b.Format), cmp.Compare(a.Family, b.Family))
}
