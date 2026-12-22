// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// workerEnvironment is all that a worker gets. Without a UTF-8 locale, Java on
// Linux cannot open a file whose path is not ASCII, such as its own jars.
var workerEnvironment = []string{"LC_ALL=C.UTF-8"}

func waitForWorkerExit(pid int) error {
	var info unix.Siginfo
	return unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
}

func signalWorkerGroup(pid int) error {
	return unix.Kill(-pid, unix.SIGKILL)
}

// groupMemory adds up what the group's processes hold in memory and in swap.
// Memory that they share is counted for each of them.
func groupMemory(leader int) (int64, error) {
	proc, err := os.Open("/proc")
	if err != nil {
		return 0, err
	}
	names, err := proc.Readdirnames(-1)
	if err := errors.Join(err, proc.Close()); err != nil {
		return 0, err
	}
	var used int64
	found := false
	for _, name := range names {
		pid, err := strconv.Atoi(name)
		if err != nil {
			continue
		}
		// This fails for a process that has left and for some that belong to
		// others. The worker's own processes are always visible.
		if group, err := unix.Getpgid(pid); err != nil || group != leader {
			continue
		}
		held, err := processMemory(pid)
		if errors.Is(err, fs.ErrNotExist) || errors.Is(err, unix.ESRCH) {
			continue
		}
		if err != nil {
			return 0, err
		}
		found = true
		used += held
	}
	if !found {
		return 0, unix.ESRCH
	}
	return used, nil
}

func processMemory(pid int) (int64, error) {
	status, err := os.ReadFile(fmt.Sprintf("/proc/%d/status", pid))
	if err != nil {
		return 0, err
	}
	return parseProcessMemory(string(status))
}

func parseProcessMemory(status string) (int64, error) {
	var kilobytes int64
	resident, exited := false, false
	for line := range strings.Lines(status) {
		name, value, _ := strings.Cut(line, ":")
		switch name {
		case "State":
			value = strings.TrimSpace(value)
			exited = strings.HasPrefix(value, "Z") || strings.HasPrefix(value, "X")
		case "VmRSS", "VmSwap":
			amount, err := strconv.ParseInt(strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(value), "kB")), 10, 64)
			if err != nil {
				return 0, fmt.Errorf("read process memory: %w", err)
			}
			kilobytes += amount
			resident = resident || name == "VmRSS"
		}
	}
	if !resident && !exited {
		return 0, errors.New("process reports no memory use")
	}
	return kilobytes << 10, nil
}
