// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build cgo

package supervisor

import (
	"errors"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

// For a moment while the leader exits, Darwin refuses every signal to its
// group although the leader cannot be waited for yet. That is not a worker
// that the host has lost.
func TestTerminateGroupWhileLeaderExits(t *testing.T) {
	caught := 0
	for deadline := time.Now().Add(10 * time.Second); caught < 5; {
		if time.Now().After(deadline) {
			t.Fatalf("met the exiting state %d times, want 5", caught)
		}
		process, _, exited := startTestProcess(t, "worker-test-exit")
		for running := true; running; {
			select {
			case <-exited.done:
				running = false
			default:
				if errors.Is(unix.Kill(-process.pid(), 0), unix.EPERM) {
					caught++
					running = false
				}
			}
		}
		if err := process.terminate(); err != nil {
			t.Fatalf("terminate an exiting worker (caught %d): %v", caught, err)
		}
		expectWorkerExit(t, exited)
		if _, err := process.reap(); err != nil {
			t.Fatal(err)
		}
	}
}
