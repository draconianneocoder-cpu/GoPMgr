// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"os"
	"path/filepath"
	"testing"
)

// Each of these would otherwise start a Java runtime that loads its classes
// from somewhere the host did not check, or that has no limit of its own.
func TestJavaArgumentsAreRefused(t *testing.T) {
	const heap = 32 << 20
	split := "lib/a" + string(os.PathListSeparator) + "b.jar"
	files := map[string]File{"runtime/bin/java": {}, "lib/worker.jar": {}, split: {}}
	dir := filepath.Join(t.TempDir(), "worker")
	for _, tc := range []struct {
		name string
		dir  string
		heap int64
		jars []string
	}{
		{"no heap limit", dir, 0, []string{"lib/worker.jar"}},
		// Java then uses the working directory, which the worker can write to.
		{"no class path", dir, heap, nil},
		{"unlisted jar", dir, heap, []string{"lib/worker.jar", "lib/other.jar"}},
		// Java would split the path there and also load from the second half.
		{"list separator in the directory", dir + string(os.PathListSeparator) + "x", heap, []string{"lib/worker.jar"}},
		{"list separator in a jar's name", dir, heap, []string{split}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bundle := Bundle{Release: fixtureRelease, Dir: tc.dir, Program: "runtime/bin/java", Files: files}
			if arguments, err := bundle.JavaArguments(tc.heap, "org.example.Main", tc.jars...); err == nil {
				t.Fatalf("arguments = %q, want an error", arguments)
			}
		})
	}
	bundle := Bundle{Release: fixtureRelease, Dir: dir, Program: "runtime/bin/java", Files: files}
	if _, err := bundle.JavaArguments(heap, "org.example.Main", "lib/worker.jar"); err != nil {
		t.Fatalf("a listed jar and a heap limit were refused: %v", err)
	}
}
