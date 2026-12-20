//go:build !windows

package selfupdate

import (
	"os/exec"
	"syscall"
)

func hideFile(path string) error {
	// no-op
	return nil
}

func cmdHideWindow(cmd *exec.Cmd) {
	// no-op
}

func cmdDetach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = new(syscall.SysProcAttr)
	}
	cmd.SysProcAttr.Setsid = true
}
