//go:build linux || darwin

package core

import (
	"os/exec"
	"syscall"
)

type preparationProcess struct{ group int }

func startPreparationProcess(cmd *exec.Cmd) (preparationProcess, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return preparationProcess{}, err
	}
	return preparationProcess{group: cmd.Process.Pid}, nil
}

func (p preparationProcess) kill()  { _ = syscall.Kill(-p.group, syscall.SIGKILL) }
func (p preparationProcess) close() { p.kill() }
