// SPDX-FileCopyrightText: 2026 James L. Burns and The GoPMgr Contributors
// SPDX-License-Identifier: GPL-3.0-or-later

package supervisor

import (
	"errors"
	"fmt"
	"os"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// ownedProcess holds a worker and the kill-on-close job that contains it and
// everything it starts. One lifecycle owner calls pid, terminate and reap.
// It may run observeExit concurrently, but must join it before reaping.
type ownedProcess struct {
	process *os.Process
	job     windows.Handle
}

// startProcess creates the worker suspended, assigns it to its job and only
// then lets it run, so no worker code executes outside containment.
func startProcess(path string, argv []string, dir string, memory int64, stdio [3]*os.File) (*ownedProcess, error) {
	for _, stream := range stdio {
		// os.StartProcess turns a nil file into the pseudo-handle for this
		// process, and the worker would inherit access to the host.
		if stream == nil {
			return nil, errors.New("worker standard stream is missing")
		}
	}
	systemRoot, err := windows.GetSystemWindowsDirectory()
	if err != nil {
		return nil, fmt.Errorf("identify Windows system root: %w", err)
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, fmt.Errorf("create worker job: %w", err)
	}
	// The host ends a worker over its limit when it next looks. The cap holds
	// until then. It is higher, so that a breach shows before it is refused.
	if err := limitWorkerJob(job, memory+memory/4); err != nil {
		return nil, errors.Join(fmt.Errorf("limit worker job: %w", err), windows.CloseHandle(job))
	}
	process, err := os.StartProcess(path, argv, &os.ProcAttr{
		Dir: dir,
		// Winsock needs SystemRoot, and the JVM needs a temporary directory.
		Env:   []string{"SystemRoot=" + systemRoot, "TEMP=" + dir, "TMP=" + dir},
		Files: stdio[:],
		Sys:   &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED | windows.CREATE_NO_WINDOW},
	})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("start suspended worker: %w", err), windows.CloseHandle(job))
	}
	owned := &ownedProcess{process: process, job: job}
	if err := owned.containAndResume(); err != nil {
		return nil, errors.Join(err, owned.abandon())
	}
	return owned, nil
}

func (p *ownedProcess) containAndResume() error {
	var assignErr error
	if err := p.process.WithHandle(func(handle uintptr) {
		assignErr = windows.AssignProcessToJobObject(p.job, windows.Handle(handle))
	}); err != nil {
		return fmt.Errorf("access suspended worker: %w", err)
	}
	if assignErr != nil {
		return fmt.Errorf("assign worker to its job: %w", assignErr)
	}
	if err := resumeWorker(uint32(p.process.Pid)); err != nil {
		return fmt.Errorf("resume contained worker: %w", err)
	}
	return nil
}

// abandon ends a worker whose launch failed. It may not be in the job yet.
func (p *ownedProcess) abandon() error {
	err := p.process.Kill()
	if err == nil {
		_, err = p.process.Wait()
	}
	return errors.Join(err, p.closeJob())
}

// resumeWorker finds the worker's threads by process ID, because
// os.StartProcess does not return the primary thread. The open process
// handle keeps that ID from being reused.
func resumeWorker(pid uint32) (err error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return fmt.Errorf("list threads: %w", err)
	}
	defer func() { err = errors.Join(err, windows.CloseHandle(snapshot)) }()
	resumed := false
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		suspended, err := resumeThread(entry.ThreadID)
		if err != nil {
			return err
		}
		resumed = resumed || suspended
	}
	if !errors.Is(err, windows.ERROR_NO_MORE_FILES) {
		return fmt.Errorf("read thread list: %w", err)
	}
	if !resumed {
		return errors.New("worker has no suspended thread")
	}
	return nil
}

func resumeThread(id uint32) (suspended bool, err error) {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return false, fmt.Errorf("open worker thread: %w", err)
	}
	previous, err := windows.ResumeThread(thread)
	if err != nil {
		err = fmt.Errorf("resume worker thread: %w", err)
	}
	return err == nil && previous > 0, errors.Join(err, windows.CloseHandle(thread))
}

func (p *ownedProcess) pid() int { return p.process.Pid }

// memoryUse returns the most memory that the job's processes ever had
// committed together. That can include a request that Windows refused.
func (p *ownedProcess) memoryUse() (int64, error) {
	if p.job == 0 {
		return 0, os.ErrProcessDone
	}
	used, err := peakJobMemory(p.job)
	if err != nil {
		return 0, fmt.Errorf("measure worker memory: %w", err)
	}
	return used, nil
}

func (p *ownedProcess) observeExit() error {
	var event uint32
	var waitErr error
	if err := p.process.WithHandle(func(handle uintptr) {
		event, waitErr = windows.WaitForSingleObject(windows.Handle(handle), windows.INFINITE)
	}); err != nil {
		return fmt.Errorf("observe worker exit: %w", err)
	}
	if waitErr != nil {
		return fmt.Errorf("observe worker exit: %w", waitErr)
	}
	if event != windows.WAIT_OBJECT_0 {
		return fmt.Errorf("observe worker exit: unexpected wait result %#x", event)
	}
	return nil
}

// terminate ends every process in the job, including descendants of a worker
// that has already exited.
func (p *ownedProcess) terminate() error {
	if p.process == nil {
		return os.ErrProcessDone
	}
	if err := windows.TerminateJobObject(p.job, 1); err != nil {
		return fmt.Errorf("terminate worker job: %w", err)
	}
	return nil
}

// reap is called once after the observer returns, IPC closes, and the owner
// attempts termination. If the wait fails, the job stays open with the
// unhealthy worker, and closes with the host at the latest.
func (p *ownedProcess) reap() (*os.ProcessState, error) {
	if p.process == nil {
		return nil, os.ErrProcessDone
	}
	state, err := p.process.Wait()
	if err != nil {
		return nil, fmt.Errorf("reap worker: %w", err)
	}
	p.process = nil
	return state, p.closeJob()
}

func (p *ownedProcess) closeJob() error {
	if p.job == 0 {
		return nil
	}
	if err := windows.CloseHandle(p.job); err != nil {
		return fmt.Errorf("close worker job: %w", err)
	}
	p.job = 0
	return nil
}
