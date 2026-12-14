//go:build !windows

package protocol

import (
	"os/exec"
	"syscall"
)

type processGuard struct {
	cmd *exec.Cmd
}

func prepareCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func attachProcessGuard(cmd *exec.Cmd) *processGuard {
	return &processGuard{cmd: cmd}
}

func (g *processGuard) TerminateTree() {
	if g == nil || g.cmd == nil || g.cmd.Process == nil {
		return
	}
	_ = syscall.Kill(-g.cmd.Process.Pid, syscall.SIGKILL)
	_ = g.cmd.Process.Kill()
}

func (g *processGuard) Close() {}
