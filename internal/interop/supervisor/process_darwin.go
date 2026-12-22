// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

/*
#include <errno.h>
#include <libproc.h>
#include <signal.h>
#include <stdint.h>
#include <stdlib.h>
#include <sys/resource.h>
#include <sys/wait.h>
#include <unistd.h>

static int check_worker_exit(pid_t pid, int options) {
	siginfo_t info = {0};
	if (waitid(P_PID, (id_t)pid, &info, WEXITED | WNOWAIT | options) == -1) {
		return errno;
	}
	if (info.si_pid != pid || (info.si_code != CLD_EXITED &&
	    info.si_code != CLD_KILLED && info.si_code != CLD_DUMPED)) {
		return EIO;
	}
	return 0;
}

// POSIX kill on Darwin can return EPERM for a group containing only the
// unreaped leader. Check both terminal status and group membership before
// accepting that result. Two slots suffice to detect any additional member.
static int only_exited_leader(pid_t pid) {
	pid_t members[2];
	return check_worker_exit(pid, WNOHANG) == 0 &&
	    proc_listpgrppids(pid, members, sizeof(members)) == 1 && members[0] == pid;
}

// The same EPERM comes shortly before that, while the leader exits but cannot
// be waited for yet. That lasts microseconds, so ask again for up to 100 ms
// before reporting a group that the host cannot end.
static int signal_worker_group(pid_t pid) {
	for (int attempt = 0; attempt < 100; attempt++) {
		if (kill(-pid, SIGKILL) == 0) {
			return 0;
		}
		if (errno != EPERM) {
			return errno;
		}
		if (only_exited_leader(pid)) {
			return 0;
		}
		usleep(1000);
	}
	return EPERM;
}

// The footprint is what Activity Monitor shows. It includes compressed and
// swapped memory. Members can leave at any time, but not all of them.
static int add_group_memory(const pid_t *members, int count, int64_t *used) {
	int measured = 0;
	*used = 0;
	for (int i = 0; i < count; i++) {
		struct rusage_info_v0 usage;
		if (proc_pid_rusage(members[i], RUSAGE_INFO_V0, (rusage_info_t *)&usage) == 0) {
			*used += (int64_t)usage.ri_phys_footprint;
			measured++;
		} else if (errno != ESRCH) {
			return errno;
		}
	}
	return measured > 0 ? 0 : ESRCH;
}

static int worker_group_memory(pid_t leader, int64_t *used) {
	for (int capacity = 64;; capacity *= 2) {
		pid_t *members = calloc((size_t)capacity, sizeof(*members));
		if (members == NULL) {
			return ENOMEM;
		}
		int count = proc_listpgrppids(leader, members, capacity * (int)sizeof(*members));
		int result = count < 0 ? errno : 0;
		// A full list may be missing members.
		int complete = count < capacity;
		if (result == 0 && complete) {
			result = add_group_memory(members, count, used);
		}
		free(members);
		if (result != 0 || complete) {
			return result;
		}
	}
}
*/
import "C"

import (
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"
)

// workerEnvironment is all that a worker gets. If it were nil, the worker would
// get the host's environment.
var workerEnvironment = []string{}

func waitForWorkerExit(pid int) (observationErr error) {
	// Darwin waitid can wake for a stop despite WEXITED. Use NOTE_EXIT to
	// wait for exit to start, then waitid to confirm the child is reapable.
	// An exiting child may already be unavailable for kqueue registration
	// even though it has not yet reached the waitable state.
	queue, err := unix.Kqueue()
	if err != nil {
		return err
	}
	defer func() {
		if err := unix.Close(queue); err != nil && observationErr == nil {
			observationErr = fmt.Errorf("close worker exit kqueue: %w", err)
		}
	}()

	var change [1]unix.Kevent_t
	unix.SetKevent(&change[0], pid, unix.EVFILT_PROC, unix.EV_ADD|unix.EV_ONESHOT)
	change[0].Fflags = unix.NOTE_EXIT
	_, err = unix.Kevent(queue, change[:], nil, nil)
	if err == nil {
		if err := waitForDarwinExitEvent(queue, pid); err != nil {
			return err
		}
	} else if !errors.Is(err, unix.ESRCH) {
		return err
	}
	if code := C.check_worker_exit(C.pid_t(pid), 0); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func waitForDarwinExitEvent(queue, pid int) error {
	var events [1]unix.Kevent_t
	var n int
	// A signal can interrupt the wait. The registration stays in place, so
	// wait again on the same queue.
	err := error(unix.EINTR)
	for errors.Is(err, unix.EINTR) {
		n, err = unix.Kevent(queue, nil, events[:], nil)
	}
	if err != nil {
		return err
	}
	event := events[0]
	if n != 1 || event.Ident != uint64(pid) || event.Filter != unix.EVFILT_PROC {
		return unix.EIO
	}
	if event.Flags&unix.EV_ERROR != 0 {
		return syscall.Errno(event.Data)
	}
	if event.Fflags&unix.NOTE_EXIT == 0 {
		return unix.EIO
	}
	return nil
}

func signalWorkerGroup(pid int) error {
	if code := C.signal_worker_group(C.pid_t(pid)); code != 0 {
		return syscall.Errno(code)
	}
	return nil
}

func groupMemory(leader int) (int64, error) {
	var used C.int64_t
	if code := C.worker_group_memory(C.pid_t(leader), &used); code != 0 {
		return 0, syscall.Errno(code)
	}
	return int64(used), nil
}
