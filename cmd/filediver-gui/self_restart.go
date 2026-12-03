package main

import (
	"fmt"
	"os/exec"
)

func execDetached(path string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("spawning detached process: %w", err)
		}
	}()

	cmd := exec.Command(path)
	detachCmd(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
