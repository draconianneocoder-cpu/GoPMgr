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
	// Releases holds the policy for each worker release that GoPMgr knows.
	// One release's policy says nothing about another. A release that is not
	// here is off.
	Releases map[Release]Policy
}

// Policy is what this build of GoPMgr allows one worker release. A manifest
// has no part in it.
type Policy struct {
	Stage  Stage
	Limits Limits
	Tested []Capability // What the release has passed.
}

// Stage is how far a worker release is turned on. Each stage includes the one
// before it.
type Stage uint8

const (
	StageOff Stage = iota
	StageInspect
	StageImport
)

// Limits holds for one running worker. Without both, none starts.
type Limits struct {
	Memory  int64 // Bytes used by the worker and everything it started.
	Scratch int64 // Bytes in the worker's private directory.
}

// Worker is a bundled worker and what it may be used for.
type Worker struct {
	Release
	Stage        Stage // StageOff if this version of GoPMgr does not offer the release, or could not read its manifest.
	Limits       Limits
	Capabilities []Capability
	// Incompatible says why the worker must not be started, or is nil. The
	// release may be incomplete, because the manifest may not be readable.
	Incompatible error
}

// Load reads the workers' manifests, which must come from the signed release.
// A manifest grants nothing: a worker offers only what it claims, the host has
// tested and the release's stage turns on. A worker that this host cannot use
// is returned as incompatible. If its manifest is readable and its release is
// off, it is only off, because another version would not help. A malformed manifest is an error, because GoPMgr's
// own release is broken.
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
	incompatible, isIncompatible := errors.AsType[*contract.IncompatibleWorkerError](err)
	if err != nil && !isIncompatible {
		return Worker{}, err
	}
	policy := host.Releases[worker.Release]
	worker.Stage = policy.Stage
	worker.Limits = policy.Limits
	if policy.Stage == StageOff {
		return worker, nil
	}
	if isIncompatible {
		worker.Incompatible = incompatible
		return worker, nil
	}
	if transport, ok := m.Transports[host.Platform]; !ok || transport != host.Transport {
		worker.Incompatible = fmt.Errorf("no support for %s over %s", host.Platform, host.Transport)
		return worker, nil
	}

	claimed := m.claims()
	for _, tested := range policy.Tested {
		if claimed[tested] && policy.Stage.turnsOn(tested) && !neverOffered(tested) {
			worker.Capabilities = append(worker.Capabilities, tested)
		}
	}
	slices.SortFunc(worker.Capabilities, compareCapabilities)
	return worker, nil
}

// turnsOn knows every operation that a stage may offer. Any other, such as an
// export, needs a stage of its own first.
func (s Stage) turnsOn(c Capability) bool {
	if c.Direction != Read {
		return false
	}
	switch c.ID {
	case "schedule.inspect":
		return s == StageInspect || s == StageImport
	case "schedule.import":
		return s == StageImport
	}
	return false
}

// GoPMgr never writes native Microsoft Project files, whatever a worker claims
// (TPT-016). No stage offers any writing yet, and a later one must keep this.
func neverOffered(c Capability) bool { return c.Direction == Write && c.Format == "mpp" }

func compareCapabilities(a, b Capability) int {
	return cmp.Or(cmp.Compare(a.ID, b.ID), cmp.Compare(a.Direction, b.Direction),
		cmp.Compare(a.Format, b.Format), cmp.Compare(a.Family, b.Family))
}
