// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo) || windows

package supervisor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// JavaArguments returns the arguments for a worker whose Program is a Java
// launcher in the same bundle. The class path holds only the named jars, each
// of which must be one of Files, by its full path, because the worker starts
// in its scratch directory.
//
// maxHeap is in bytes. It must leave room below the worker's memory limit for
// the memory that Java uses besides its heap.
func (b Bundle) JavaArguments(maxHeap int64, mainClass string, jars ...string) ([]string, error) {
	if maxHeap <= 0 {
		return nil, errors.New("java worker has no heap limit")
	}
	if len(jars) == 0 {
		return nil, errors.New("java worker has no class path")
	}
	classPath := make([]string, len(jars))
	for i, jar := range jars {
		if _, listed := b.Files[jar]; !listed {
			return nil, fmt.Errorf("java worker has no listed file %q", jar)
		}
		classPath[i] = filepath.Join(b.Dir, filepath.FromSlash(jar))
		// Java has no way to escape the separator.
		if strings.ContainsRune(classPath[i], os.PathListSeparator) {
			return nil, fmt.Errorf("java cannot use the path %q", classPath[i])
		}
	}
	return []string{
		"-Xmx" + strconv.FormatInt(maxHeap, 10),
		// Exit code 3 tells the host that the heap was too small.
		"-XX:+ExitOnOutOfMemoryError",
		// A core file can hold project data and the launch credential, and the
		// system keeps it. The crash report goes to the scratch directory.
		"-XX:-CreateCoredumpOnCrash",
		"-XX:+DisableAttachMechanism",
		// Java puts both of these in the system's temporary directory.
		"-XX:-UsePerfData",
		"-Djava.io.tmpdir=.",
		"-cp", strings.Join(classPath, string(os.PathListSeparator)),
		mainClass,
	}, nil
}
