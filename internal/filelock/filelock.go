// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

// Package filelock lets one process at a time hold a lock that is tied to a
// file. The operating system gives the lock back when its process ends in
// any way, so a crash leaves nothing locked.
package filelock

import (
	"errors"
	"fmt"
	"os"
	"sync"
)

// ErrHeld is the error of Try when another holder has the lock.
var ErrHeld = errors.New("the lock is held")

// Try takes the lock on path, or returns ErrHeld at once if it is held, by
// another process or by an earlier call in this one. Any other error means
// that the file cannot be locked here. The file is made if it is missing and
// must never be deleted: two holders could then lock two files of one name.
// unlock gives the lock back and may be called again.
func Try(path string) (unlock func(), err error) {
	// Go does not pass f on to programs that this process starts.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, fmt.Errorf("filelock: %w", err)
	}
	if err := lock(f); err != nil {
		_ = f.Close()
		if errors.Is(err, ErrHeld) {
			return nil, ErrHeld
		}
		return nil, fmt.Errorf("filelock: lock %s: %w", path, err)
	}
	return sync.OnceFunc(func() {
		release(f)
		_ = f.Close()
	}), nil
}
