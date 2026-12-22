// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux || (darwin && cgo)

package supervisor

import (
	"errors"
	"fmt"
	"os"
	"syscall"

	"golang.org/x/sys/unix"
)

// ownedProcess keeps the group leader unreaped until IPC admission and group
// cleanup are complete. One lifecycle owner calls pid, terminate and reap.
// It may run observeExit concurrently, but must join it before reaping.
type ownedProcess struct {
	process              *os.Process
	terminationAttempted bool
	terminationErr       error
}

func startProcess(path string, argv []string, dir string, _ int64, stdio [3]*os.File) (*ownedProcess, error) {
	process, err := os.StartProcess(path, argv, &os.ProcAttr{
		Dir:   dir,
		Env:   workerEnvironment,
		Files: stdio[:],
		Sys:   &syscall.SysProcAttr{Setpgid: true},
	})
	if err != nil {
		return nil, fmt.Errorf("start worker in private process group: %w", err)
	}
	return &ownedProcess{process: process}, nil
}

func (p *ownedProcess) pid() int { return p.process.Pid }

// memoryUse adds up the worker's process group. Only the lifecycle owner calls
// it, before reap, so the group's ID is still the worker's.
func (p *ownedProcess) memoryUse() (int64, error) {
	if p.process == nil {
		return 0, os.ErrProcessDone
	}
	used, err := groupMemory(p.pid())
	if err != nil {
		return 0, fmt.Errorf("measure worker memory: %w", err)
	}
	return used, nil
}

func (p *ownedProcess) observeExit() error {
	err := error(unix.EINTR)
	for errors.Is(err, unix.EINTR) {
		err = waitForWorkerExit(p.pid())
	}
	if err != nil {
		return fmt.Errorf("observe worker exit: %w", err)
	}
	return nil
}

// terminate signals the worker's group at most once, while the unreaped leader
// keeps its ID reserved.
func (p *ownedProcess) terminate() error {
	if p.process == nil {
		return os.ErrProcessDone
	}
	if !p.terminationAttempted {
		p.terminationAttempted = true
		if err := signalWorkerGroup(p.pid()); err != nil && !errors.Is(err, unix.ESRCH) {
			p.terminationErr = fmt.Errorf("terminate worker group: %w", err)
		}
	}
	return p.terminationErr
}

// reap is called once after the observer returns, IPC closes, and the owner
// attempts group termination. If exit observation fails while ownership is
// retained, Wait can block and must remain off the caller's shutdown path.
// ECHILD means ownership was lost and prohibits using the numeric PID.
func (p *ownedProcess) reap() (*os.ProcessState, error) {
	if p.process == nil {
		return nil, os.ErrProcessDone
	}
	process := p.process
	p.process = nil
	state, err := process.Wait()
	if err != nil {
		return nil, fmt.Errorf("reap worker: %w", err)
	}
	return state, nil
}
