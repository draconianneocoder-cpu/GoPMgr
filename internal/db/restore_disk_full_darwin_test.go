// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package db

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func TestRestoreArchivalBundleCanRetryAfterDestinationFills(t *testing.T) {
	mount := os.Getenv("GOPMGR_TEST_RESTORE_VOLUME")
	if mount == "" {
		t.Skip("set GOPMGR_TEST_RESTORE_VOLUME to a disposable mounted disk image")
	}
	mount, err := filepath.EvalSymlinks(mount)
	if err != nil {
		t.Fatal(err)
	}
	parent, err := os.Stat(filepath.Dir(mount))
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.Stat(mount)
	if err != nil {
		t.Fatal(err)
	}
	if !root.IsDir() || root.Sys().(*syscall.Stat_t).Dev == parent.Sys().(*syscall.Stat_t).Dev {
		t.Fatal("test target must be a separate mounted volume")
	}
	const fillLimit = 128 << 20
	var volume syscall.Statfs_t
	if err := syscall.Statfs(mount, &volume); err != nil {
		t.Fatal(err)
	}
	if volume.Bsize == 0 || volume.Blocks > fillLimit/uint64(volume.Bsize) {
		t.Fatal("test volume must have at most 128 MiB total capacity")
	}
	available, err := restoreAvailableBytes(mount)
	if err != nil || available < 8<<20 || available >= fillLimit {
		t.Fatalf("disposable volume must have 8–127 MiB available, got %d, error %v", available, err)
	}
	dir, err := os.MkdirTemp(mount, "gopmgr-restore-test-*")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})

	dest := filepath.Join(dir, "restored.gopmgr")
	filler := filepath.Join(dir, "other-writer")
	var filled int64
	reads := 0
	archive, body := restoreFixture(t, bytes.Repeat([]byte("known project bytes\n"), 100_000), func() {
		reads++
		if reads != 2 {
			return
		}
		staging, err := filepath.Glob(filepath.Join(dir, ".gopmgr-restore-*"))
		if err != nil || len(staging) != 1 {
			t.Fatalf("expected one staging file at extraction, got %v, error %v", staging, err)
		}
		f, err := os.OpenFile(filler, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		block := make([]byte, 1<<20)
		for filled < fillLimit {
			n, err := f.Write(block)
			filled += int64(n)
			if errors.Is(err, syscall.ENOSPC) {
				return
			}
			if err != nil {
				t.Fatal(err)
			}
		}
		t.Fatal("disposable volume did not fill within the test bound")
	})

	_, fullErr := RestoreArchivalBundle(archive, dest)
	if !errors.Is(fullErr, syscall.ENOSPC) {
		t.Fatalf("restore error = %v, want actual ENOSPC", fullErr)
	}
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) != 1 || entries[0].Name() != filepath.Base(filler) {
		t.Fatalf("failed restore left unexpected files: %v, error %v", entries, err)
	}
	info, err := os.Stat(filler)
	if err != nil || info.Size() != filled {
		t.Fatalf("restore changed other writer's file, info %v, error %v", info, err)
	}
	if err := os.Remove(filler); err != nil {
		t.Fatal(err)
	}
	if _, err := RestoreArchivalBundle(archive, dest); err != nil {
		t.Fatalf("retry with the same archive: %v", err)
	}
	got, err := os.ReadFile(dest)
	if err != nil || !bytes.Equal(got, body) {
		t.Fatalf("retried restore did not reproduce the original project bytes: %v", err)
	}
	if !strings.Contains(fullErr.Error(), "Free disk space and try restoring again") {
		t.Fatalf("disk-full failure lacked recovery guidance: %v", fullErr)
	}
}
