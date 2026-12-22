// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"time"
)

const diagnosticWindow = 64 << 10

// Only counts, an EOF flag and pipe errors leave the drainer. Untrusted text
// may contain project data or credentials, so it never becomes a log message
// or a worker result.
type diagnosticCounts struct {
	withinWindow uint64
	excess       uint64
	complete     bool
}

type workerDiagnostics struct {
	stdout diagnosticStream
	stderr diagnosticStream
}

// diagnosticStream is used in one order: closeUnused if no process starts,
// otherwise start, setDeadline and finish, once each, then waitClosed if the
// counts are incomplete.
type diagnosticStream struct {
	name   string
	reader *os.File
	writer *os.File
	result chan diagnosticResult
}

type diagnosticResult struct {
	counts diagnosticCounts
	err    error
}

func openWorkerDiagnostics() (*workerDiagnostics, error) {
	stdout, err := openDiagnosticStream("stdout")
	if err != nil {
		return nil, err
	}
	stderr, err := openDiagnosticStream("stderr")
	if err != nil {
		return nil, errors.Join(err, stdout.closeUnused())
	}
	return &workerDiagnostics{stdout: stdout, stderr: stderr}, nil
}

func openDiagnosticStream(name string) (diagnosticStream, error) {
	reader, writer, err := openWorkerOutput()
	if err != nil {
		return diagnosticStream{}, fmt.Errorf("open worker %s pipe: %w", name, err)
	}
	// Without poller support a held writer would block the drain for good, so
	// refuse such a pipe before a worker exists.
	if err := reader.SetReadDeadline(time.Time{}); err != nil {
		return diagnosticStream{}, errors.Join(fmt.Errorf("bound worker %s pipe: %w", name, err), writer.Close(), reader.Close())
	}
	return diagnosticStream{name: name, reader: reader, writer: writer, result: make(chan diagnosticResult, 1)}, nil
}

func (d *workerDiagnostics) start() error {
	return errors.Join(d.stdout.start(), d.stderr.start())
}

func (s *diagnosticStream) start() error {
	s.drain()
	if err := s.writer.Close(); err != nil {
		return fmt.Errorf("close host copy of worker %s writer: %w", s.name, err)
	}
	return nil
}

func (s *diagnosticStream) drain() {
	go func() { s.result <- drainDiagnostics(s.reader) }()
}

func drainDiagnostics(reader io.Reader) (result diagnosticResult) {
	var scratch [8192]byte
	defer clear(scratch[:])
	for {
		n, err := reader.Read(scratch[:])
		within := min(uint64(n), diagnosticWindow-result.counts.withinWindow)
		result.counts.withinWindow += within
		excess := uint64(n) - within
		result.counts.excess += min(excess, math.MaxUint64-result.counts.excess)
		if errors.Is(err, io.EOF) {
			result.counts.complete = true
			return result
		}
		if err != nil {
			result.err = err
			return result
		}
	}
}

func (d *workerDiagnostics) closeUnused() error {
	return errors.Join(d.stdout.closeUnused(), d.stderr.closeUnused())
}

func (s *diagnosticStream) closeUnused() error {
	return errors.Join(s.writer.Close(), s.reader.Close())
}

func (d *workerDiagnostics) finish(deadline time.Time) (diagnosticCounts, diagnosticCounts, error) {
	// Both readers receive the same absolute deadline before either join.
	stdoutDeadlineErr := d.stdout.setDeadline(deadline)
	stderrDeadlineErr := d.stderr.setDeadline(deadline)
	stdout, stdoutErr := d.stdout.finish()
	stderr, stderrErr := d.stderr.finish()
	return stdout, stderr, errors.Join(stdoutDeadlineErr, stderrDeadlineErr, stdoutErr, stderrErr)
}

func (s *diagnosticStream) setDeadline(deadline time.Time) error {
	if err := s.reader.SetReadDeadline(deadline); err != nil {
		// The pipe was pollable when opened, so Close interrupts a pending read.
		return errors.Join(fmt.Errorf("bound worker %s drain: %w", s.name, err), s.reader.Close())
	}
	return nil
}

func (s *diagnosticStream) finish() (diagnosticCounts, error) {
	result := <-s.result
	err := result.err
	if result.counts.complete {
		err = s.reader.Close()
	}
	if err != nil {
		return result.counts, fmt.Errorf("drain worker %s: %w", s.name, err)
	}
	return result.counts, nil
}

// waitClosed takes the counts from finish and discards further output until
// every writer of an incomplete stream is gone. It reports false if a read
// fails first, because the writers may then remain.
func (d *workerDiagnostics) waitClosed(stdout, stderr diagnosticCounts) bool {
	// Resume both before waiting for either: a writer blocked on one stream
	// would otherwise never close the other.
	if !stdout.complete {
		d.stdout.resume()
	}
	if !stderr.complete {
		d.stderr.resume()
	}
	stdoutClosed := stdout.complete || d.stdout.waitClosed()
	stderrClosed := stderr.complete || d.stderr.waitClosed()
	return stdoutClosed && stderrClosed
}

func (s *diagnosticStream) resume() {
	// If this fails, the expired deadline remains and the drain fails too.
	_ = s.reader.SetReadDeadline(time.Time{})
	s.drain()
}

func (s *diagnosticStream) waitClosed() bool {
	result := <-s.result
	_ = s.reader.Close() // The worker's result is final, so nothing can report this.
	return result.counts.complete
}
