//go:build windows

package pack

import "os/exec"

func prepareCmdProcessGroup(_ *exec.Cmd) {}

func terminateProcess(cmd *exec.Cmd) error {
	if cmd == nil || cmd.Process == nil {
		return nil
	}
	return cmd.Process.Kill()
}
