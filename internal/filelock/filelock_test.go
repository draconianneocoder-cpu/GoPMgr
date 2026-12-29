// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package filelock

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// Another process excludes this one, also after this one has tried, and a
// process that is killed leaves nothing locked. A lock that is only a file's
// existence or a process number would stay behind.
func TestAKilledProcessGivesItsLockBack(t *testing.T) {
	path := filepath.Join(t.TempDir(), "a.lock")
	holder := exec.Command(os.Args[0], "-test.run=^TestLockHolder$")
	holder.Env = append(os.Environ(), "GOPMGR_TEST_LOCK="+path)
	input, err := holder.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	defer input.Close()
	output, err := holder.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := holder.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = holder.Process.Kill(); _ = holder.Wait() }()
	if line, err := bufio.NewReader(output).ReadString('\n'); err != nil || line != "locked\n" {
		t.Fatalf("the other process said %q, %v", line, err)
	}

	for range 2 {
		if unlock, err := Try(path); !errors.Is(err, ErrHeld) {
			if err == nil {
				unlock()
			}
			t.Fatalf("while another process holds the lock: %v, want ErrHeld", err)
		}
	}
	if err := holder.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	// Windows may take a moment to give back what a process held.
	deadline := time.Now().Add(30 * time.Second)
	for {
		unlock, err := Try(path)
		if err == nil {
			unlock()
			break
		}
		if !errors.Is(err, ErrHeld) || time.Now().After(deadline) {
			t.Fatalf("after the other process was killed: %v", err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// TestLockHolder is the other process: it holds the lock until it is killed
// or its input ends.
func TestLockHolder(t *testing.T) {
	path := os.Getenv("GOPMGR_TEST_LOCK")
	if path == "" {
		t.Skip("runs only as the other process of TestAKilledProcessGivesItsLockBack")
	}
	unlock, err := Try(path)
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	fmt.Println("locked")
	_, _ = io.Copy(io.Discard, os.Stdin)
}

// A caller must be able to tell a lock that is held from one that cannot
// work here, because waiting for the second never ends.
func TestAFileThatCannotBeLockedIsNotHeld(t *testing.T) {
	if _, err := Try(filepath.Join(t.TempDir(), "missing", "a.lock")); err == nil || errors.Is(err, ErrHeld) {
		t.Fatalf("a lock in a folder that does not exist: %v", err)
	}
}
