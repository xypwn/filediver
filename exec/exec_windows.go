//go:build windows

package exec

import (
	"os/exec"
	"syscall"
)

func applyOSSpecificCmdOpts(cmd *exec.Cmd, opts CmdOpts) {
	cmd.SysProcAttr = &syscall.SysProcAttr{}
	if !opts.WindowsShowWindow {
		cmd.SysProcAttr.HideWindow = true
	}
}
