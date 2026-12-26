// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"gopmgr/internal/interop/registry"
	"gopmgr/internal/privatefs"
)

const (
	// A worker is measured this long after the previous measurement ended, so
	// it can pass its limit by what it uses in between.
	limitInterval = 100 * time.Millisecond
	// A file can vanish or be locked while it is measured. Only a limit that
	// stays unmeasurable for this many attempts ends the worker.
	limitAttempts = 10
	// Charged for every entry, so that empty files count too and the limit
	// also bounds the time and memory that a measurement needs.
	scratchEntryCost   = 4096
	scratchBatch       = 256
	scratchDeleteRetry = 250 * time.Millisecond
)

var (
	errNoWorkerLimits   = errors.New("worker has no resource limits")
	errWorkerOverLimit  = errors.New("worker exceeded a resource limit")
	errWorkerUnmeasured = errors.New("worker resource use cannot be measured")
	errScratchHeld      = errors.New("worker scratch directory could not be deleted")
)

// checkLimits refuses a release whose policy leaves a limit out. All workers
// together can use maxWorkers times the largest limits.
func checkLimits(limits registry.Limits) error {
	if limits.Memory <= 0 || limits.Scratch <= 0 {
		return errNoWorkerLimits
	}
	return nil
}

// Resource names the limit that a worker exceeded.
type Resource uint8

const (
	ResourceNone Resource = iota
	ResourceScratch
	ResourceMemory
)

// openScratch creates the only directory that the host gives a worker to write
// to. It is the working directory, and the worker's owner deletes it.
func (w *worker) openScratch() error {
	dir, err := privatefs.MkdirTemp("", "gopmgr-worker-")
	if err != nil {
		return fmt.Errorf("%w: %w", workerScratchFailed, err)
	}
	w.scratch = dir
	return nil
}

// releaseUnstarted ends a launch that never had a process.
func (w *worker) releaseUnstarted() error {
	err := os.RemoveAll(w.scratch)
	w.finish(false)
	return err
}

// deleteScratch closes the returned channel once the directory is gone. It
// keeps trying, because another program can hold a file open for a while.
func (w *worker) deleteScratch() <-chan struct{} {
	deleted := make(chan struct{})
	go func() {
		defer close(deleted)
		for {
			err := os.RemoveAll(w.scratch)
			if err == nil {
				return
			}
			w.noteDeleteFailure(err)
			time.Sleep(scratchDeleteRetry)
		}
	}()
	return deleted
}

// noteDeleteFailure keeps the system's latest reason. It leaves out the name
// of the file, which the worker chose and which can hold project text.
func (w *worker) noteDeleteFailure(err error) {
	var located *fs.PathError
	if errors.As(err, &located) {
		err = fmt.Errorf("%s: %w", located.Op, located.Err)
	}
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.deleteErr = err
}

// noteScratchHeld records why the plugin is quarantined. The first attempt to
// delete can still be under way, and then the system has given no reason.
func (w *worker) noteScratchHeld() {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.scratchErr = errors.Join(errScratchHeld, w.deleteErr)
}

// limitWatch counts the measurements that failed in a row, for each resource
// on its own, so that one that works cannot hide one that does not.
type limitWatch struct{ memory, scratch int }

// overLimit measures the worker and reports whether it must end now. Memory
// comes first, because a large directory takes longer to measure.
func (w *worker) overLimit(process workerProcess, watch *limitWatch) bool {
	used, err := process.memoryUse()
	if w.breaks(ResourceMemory, used, w.limits.Memory, err, &watch.memory) {
		return true
	}
	used, err = scratchUse(w.scratch, w.limits.Scratch, w.stop)
	return w.breaks(ResourceScratch, used, w.limits.Scratch, err, &watch.scratch)
}

func (w *worker) breaks(resource Resource, used, limit int64, err error, failures *int) bool {
	if err != nil {
		*failures++
		return *failures >= limitAttempts && w.enforce(ResourceNone, fmt.Errorf("%w: %w", errWorkerUnmeasured, err))
	}
	*failures = 0
	return used > limit && w.enforce(resource, fmt.Errorf("%w: used %d of %d bytes", errWorkerOverLimit, used, limit))
}

// enforce begins the shutdown of a worker that broke its limits, unless the
// host is already ending it or has its final result.
func (w *worker) enforce(exceeded Resource, reason error) bool {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	if w.settled || !w.deadline.IsZero() {
		return false
	}
	w.exceeded, w.enforced = exceeded, reason
	w.beginShutdownLocked(time.Now().Add(shutdownBound))
	return true
}

// settle lifts the limits once the host has the final result, which they can
// no longer undo. The session ends the worker next. A cancel command that came
// too late to stop the job is lifted too: the worker now waits for the host.
func (w *worker) settle(completed bool) {
	w.supervisor.mu.Lock()
	defer w.supervisor.mu.Unlock()
	w.settled = true
	if completed {
		w.cancelDeadline = time.Time{}
	}
}

// scratchUse adds up the logical sizes below dir, following no links. It ends
// early once the sum is over limit or stop is closed. A file that was deleted
// while still open is not seen. A missing dir is an error, not an empty one.
func scratchUse(dir string, limit int64, stop <-chan struct{}) (int64, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	defer func() { _ = root.Close() }()
	var used int64
	for pending := []string{"."}; len(pending) > 0; {
		last := len(pending) - 1
		name := pending[last]
		pending = pending[:last]
		found, err := addDirectory(root, name, limit, stop, &used)
		if err != nil {
			return used, err
		}
		pending = append(pending, found...)
	}
	return used, nil
}

// addDirectory adds one directory's entries and returns its subdirectories.
func addDirectory(root *os.Root, name string, limit int64, stop <-chan struct{}, used *int64) (found []string, err error) {
	dir, err := root.Open(name)
	if err != nil {
		return nil, ignoreMissing(err)
	}
	defer func() { _ = dir.Close() }()
	for {
		select {
		case <-stop:
			return nil, nil
		default:
		}
		entries, err := dir.ReadDir(scratchBatch)
		for _, entry := range entries {
			// entry.Info can report an old size on Windows while the file is open.
			info, err := os.Lstat(filepath.Join(root.Name(), name, entry.Name()))
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			if err != nil {
				return nil, err
			}
			*used += scratchEntryCost
			if entry.IsDir() {
				found = append(found, filepath.Join(name, entry.Name()))
			} else if info.Mode().IsRegular() {
				*used += info.Size()
			}
			if *used > limit {
				return nil, nil
			}
		}
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return nil, ignoreMissing(err)
		}
	}
}

func ignoreMissing(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}
