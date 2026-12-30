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
// A limit that is there but cannot be read is an error, never no limit, but
// readable bounds still apply. Only version 2 of control groups is read.
// A container may hide limits above its visible root.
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
	var readErr error
	limit, free := uint64(noLimit), uint64(noLimit)
	for dir := path.Clean(group); ; dir = path.Dir(dir) {
		l, f, err := readGroup(fsys, path.Join("sys/fs/cgroup", dir))
		if err != nil {
			readErr = errors.Join(readErr, fmt.Errorf("sysmem: control group %q: %w", dir, err))
		}
		limit, free = min(limit, l), min(free, f)
		if dir == "." {
			break
		}
	}
	if limit < i.Total {
		// 0 would say that the memory is not known.
		i.Total, i.Limited = max(limit, 1), true
	}
	if !i.AvailableKnown && free != noLimit {
		i.Available, i.AvailableKnown = free, true
	}
	i.Available = min(i.Available, free, i.Total)
	return i, readErr
}

// readGroup returns the limit of the group in dir and what is free below it.
func readGroup(fsys fs.FS, dir string) (limit, free uint64, err error) {
	limit = noLimit
	// Above memory.high the kernel slows the programs down, above memory.max
	// it ends them. A group without one of the files has no such limit.
	for _, name := range []string{"memory.high", "memory.max"} {
		n, readErr := readBytes(fsys, path.Join(dir, name))
		if readErr == nil {
			limit = min(limit, n)
		} else if !errors.Is(readErr, fs.ErrNotExist) {
			err = errors.Join(err, readErr)
		}
	}
	if limit == noLimit {
		return noLimit, noLimit, err
	}
	used, usageErr := readBytes(fsys, path.Join(dir, "memory.current"))
	if usageErr != nil {
		return limit, noLimit, errors.Join(err, usageErr)
	}
	// What is used includes the contents of files, which the kernel drops
	// when memory is needed. MemAvailable counts most of them as available.
	freeWithoutCache := limit - min(limit, used)
	stat, statErr := fs.ReadFile(fsys, path.Join(dir, "memory.stat"))
	if statErr != nil && !errors.Is(statErr, fs.ErrNotExist) {
		return limit, freeWithoutCache, errors.Join(err, statErr)
	}
	for line := range strings.Lines(string(stat)) {
		name, value, _ := strings.Cut(strings.TrimSpace(line), " ")
		if name == "active_file" || name == "inactive_file" {
			n, parseErr := strconv.ParseUint(value, 10, 64)
			if parseErr != nil {
				return limit, freeWithoutCache, errors.Join(err, parseErr)
			}
			used -= min(used, n)
		}
	}
	return limit, limit - min(limit, used), err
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
