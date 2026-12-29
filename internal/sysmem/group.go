// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package sysmem

import (
	"errors"
	"fmt"
	"io/fs"
	"math"
	"path"
	"strconv"
	"strings"
)

// noLimit is the limit of a control group that has none.
const noLimit = math.MaxUint64

// within lowers i to what the control groups that this program is in leave
// it. A container and a systemd unit are such groups, and Linux ends or
// slows down the programs of a group that passes its limit however much
// memory the computer has. fsys is the root of the file system.
//
// The limit of every group above counts too, with what all its programs use.
// A limit that is there but cannot be read is an error, never no limit, and i
// is then returned as it was. Only
// version 2 of control groups is read. A limit set outside a container whose
// own group is the topmost that it sees cannot be found.
func (i Info) within(fsys fs.FS) (Info, error) {
	groups, err := fs.ReadFile(fsys, "proc/self/cgroup")
	if errors.Is(err, fs.ErrNotExist) {
		return i, nil
	}
	if err != nil {
		return i, fmt.Errorf("sysmem: control groups: %w", err)
	}
	group := ""
	for line := range strings.Lines(string(groups)) {
		if name, ok := strings.CutPrefix(line, "0::/"); ok {
			group = strings.TrimSuffix(name, "\n")
		}
	}
	if group != "" && !fs.ValidPath(group) { // "../other": outside the container
		return i, fmt.Errorf("sysmem: control group %q cannot be read", group)
	}
	limit, free := uint64(noLimit), uint64(noLimit)
	for dir := path.Clean(group); ; dir = path.Dir(dir) {
		l, f, err := readGroup(fsys, path.Join("sys/fs/cgroup", dir))
		if err != nil {
			return i, fmt.Errorf("sysmem: control group %q: %w", dir, err)
		}
		limit, free = min(limit, l), min(free, f)
		if dir == "." {
			break
		}
	}
	if limit < i.Total {
		// 0 would say that the memory is not known.
		i.Total, i.Limited = max(limit, 1), true
		if !i.AvailableKnown {
			i.Available, i.AvailableKnown = i.Total, true
		}
	}
	i.Available = min(i.Available, free)
	return i, nil
}

// readGroup returns the limit of the group in dir and what is free below it.
func readGroup(fsys fs.FS, dir string) (limit, free uint64, err error) {
	limit = noLimit
	// Above memory.high the kernel slows the programs down, above memory.max
	// it ends them. A group without one of the files has no such limit.
	for _, name := range []string{"memory.high", "memory.max"} {
		n, err := readBytes(fsys, path.Join(dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return 0, 0, err
		}
		if err == nil {
			limit = min(limit, n)
		}
	}
	if limit == noLimit {
		return noLimit, noLimit, nil
	}
	used, err := readBytes(fsys, path.Join(dir, "memory.current"))
	if err != nil {
		return 0, 0, err
	}
	// What is used includes the contents of files, which the kernel drops
	// when memory is needed. MemAvailable counts most of them as available.
	stat, err := fs.ReadFile(fsys, path.Join(dir, "memory.stat"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return 0, 0, err
	}
	for line := range strings.Lines(string(stat)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "active_file" || name == "inactive_file" {
			n, err := strconv.ParseUint(value, 10, 64)
			if err != nil {
				return 0, 0, err
			}
			used -= min(used, n)
		}
	}
	return limit, limit - min(limit, used), nil
}

func readBytes(fsys fs.FS, name string) (uint64, error) {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return 0, err
	}
	text := strings.TrimSpace(string(data))
	if text == "max" {
		return noLimit, nil
	}
	return strconv.ParseUint(text, 10, 64)
}
