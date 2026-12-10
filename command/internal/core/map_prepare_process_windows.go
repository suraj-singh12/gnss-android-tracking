package core

import (
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type preparationProcess struct{ job windows.Handle }

func startPreparationProcess(cmd *exec.Cmd) (preparationProcess, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return preparationProcess{}, err
	}
	process := preparationProcess{job: job}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{JobMemoryLimit: prepNativeMemory}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE | windows.JOB_OBJECT_LIMIT_JOB_MEMORY
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		process.close()
		return preparationProcess{}, err
	}
	// Attach the suspended process before it can spawn a child outside the job.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED}
	if err := cmd.Start(); err != nil {
		process.close()
		return preparationProcess{}, err
	}
	if err := assignAndResumePreparation(job, uint32(cmd.Process.Pid)); err != nil {
		process.close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return preparationProcess{}, err
	}
	return process, nil
}

func assignAndResumePreparation(job windows.Handle, pid uint32) error {
	worker, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(worker)
	if err := windows.AssignProcessToJobObject(job, worker); err != nil {
		return err
	}
	threads, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(threads)
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(threads, &entry); err == nil; err = windows.Thread32Next(threads, &entry) {
		if entry.OwnerProcessID != pid {
			continue
		}
		thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if err != nil {
			return err
		}
		defer windows.CloseHandle(thread)
		_, err = windows.ResumeThread(thread)
		return err
	}
	return err
}

func (p preparationProcess) kill()            { _ = windows.TerminateJobObject(p.job, 1) }
func (p preparationProcess) close()           { _ = windows.CloseHandle(p.job) }
func (p preparationProcess) overMemory() bool { return false } // bounded by the Job Object
