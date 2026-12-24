// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package exportfs

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestWriteNewPrivateCreatesPrivateFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.pdf")
	if err := WriteNewPrivate(path, []byte("complete report")); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "complete report" {
		t.Fatalf("contents = %q", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatalf("mode = %#o, want 0600", info.Mode().Perm())
	}
}

func TestWriteNewPrivateRefusesExistingArtifactWithoutMutation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "report.pdf")
	if err := os.WriteFile(path, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteNewPrivate(path, []byte("replace")); !errors.Is(err, ErrDestinationExists) ||
		// RecoveryCodeList.svelte recognises this refusal by its text.
		!strings.Contains(err.Error(), "export destination already exists") {
		t.Fatalf("error = %v, want destination exists", err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "keep" {
		t.Fatalf("existing contents = %q, want keep", got)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0o644 {
		t.Fatalf("existing mode = %#o, want unchanged 0644", info.Mode().Perm())
	}
}

// copyToNewFile is how an export is published on a drive without hard
// links, such as ExFAT or FAT. It must never replace or follow an existing
// entry, and must give the export the same private mode.
func TestCopyToNewFileNeverReplacesAnEntry(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, ".gopmgr-export-1")
	if err := os.WriteFile(source, []byte("complete report"), 0o600); err != nil {
		t.Fatal(err)
	}

	fresh := filepath.Join(dir, "report.pdf")
	if err := copyToNewFile(source, fresh); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(fresh)
	if err != nil || string(got) != "complete report" {
		t.Fatalf("published %q, %v", got, err)
	}
	if info, err := os.Stat(fresh); err != nil || (runtime.GOOS != "windows" && info.Mode().Perm() != 0o600) {
		t.Fatalf("published mode = %v, %v; want 0600", info, err)
	}

	existing := filepath.Join(dir, "existing.pdf")
	if err := os.WriteFile(existing, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyToNewFile(source, existing); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("copy over a file = %v, want it to exist", err)
	}
	if got, err := os.ReadFile(existing); err != nil || string(got) != "keep" {
		t.Fatalf("existing file now %q, %v", got, err)
	}

	link := filepath.Join(dir, "link.pdf")
	target := filepath.Join(dir, "target.pdf")
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	if err := copyToNewFile(source, link); !errors.Is(err, fs.ErrExist) {
		t.Fatalf("copy over a dangling symlink = %v, want it to exist", err)
	}
	if _, err := os.Lstat(target); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("copy followed the symlink: %v", err)
	}
}

func TestWriteNewPrivateUsesResolvedDestinationParent(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows resolves .. in a path before it follows a link")
	}
	dir := t.TempDir()
	child := filepath.Join(dir, "real", "child")
	exports := filepath.Join(dir, "real", "exports")
	for _, path := range []string{child, exports} {
		if err := os.MkdirAll(path, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(child, filepath.Join(dir, "link")); err != nil {
		t.Fatal(err)
	}
	// Join would collapse link/.. before the filesystem follows link.
	path := dir + "/link/../exports/report.csv"
	const report = "complete report"
	if err := WriteNewPrivate(path, []byte(report)); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(exports, "report.csv"))
	if err != nil || string(got) != report {
		t.Fatalf("resolved destination = %q, %v; want %q", got, err, report)
	}
}
