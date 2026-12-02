//go:build !windows

package main

import (
	"os/exec"
	"syscall"
)

func hideFile(path string) error {
	return nil
}

func detachCmd(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
