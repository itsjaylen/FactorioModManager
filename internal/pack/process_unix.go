//go:build !windows

package pack

import (
	"os/exec"
	"syscall"
	"time"
)

// prepareCmdProcessGroup puts launched Factorio processes (and wrappers like steam-run)
// into their own process group so KillPack can cleanly terminate the entire process tree.
func prepareCmdProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// terminateProcess gracefully sends SIGTERM to the process group and escalates to SIGKILL
// if the process does not exit within a short grace period.
func terminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	pid := cmd.Process.Pid
	// Send SIGTERM to the entire process group (-pid).
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	_ = cmd.Process.Signal(syscall.SIGTERM)

	// Escalate to SIGKILL in the background if still alive after 2 seconds.
	go func() {
		time.Sleep(2 * time.Second)
		if syscall.Kill(-pid, 0) == nil {
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}
		if syscall.Kill(pid, 0) == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}()
	return nil
}
