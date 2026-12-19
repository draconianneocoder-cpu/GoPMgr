// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import "golang.org/x/sys/unix"

func waitForWorkerExit(pid int) error {
	var info unix.Siginfo
	return unix.Waitid(unix.P_PID, pid, &info, unix.WEXITED|unix.WNOWAIT, nil)
}

func signalWorkerGroup(pid int) error {
	return unix.Kill(-pid, unix.SIGKILL)
}
