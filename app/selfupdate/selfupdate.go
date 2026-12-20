package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/xypwn/filediver/fileutil"
	"github.com/xypwn/filediver/util"
)

func executablePath() (path string, err error) {
	exePath, err := os.Executable()
	if err != nil {
		return "", err
	}
	exePath, err = filepath.EvalSymlinks(exePath)
	if err != nil {
		return "", err
	}
	return exePath, nil
}

func replaceExecutable(exePath, newExePath, oldExeInfoPath, randomStr string) (err error) {
	oldExePath := fileutil.PrefixSuffixBase(exePath, ".", "."+randomStr+".old")
	if err := os.Rename(exePath, oldExePath); err != nil {
		return err
	}
	if err := os.Rename(newExePath, exePath); err != nil {
		return err
	}

	if err := os.WriteFile(oldExeInfoPath, []byte(oldExePath), 0666); err != nil {
		return err
	}
	if err := hideFile(oldExePath); err != nil {
		return err
	}
	return nil
}

// DownloadAndReplaceExecutable downloads a new executable to replace the current one.
//
// Basically [ReplaceExecutable] with downloading. See [ReplaceExecutable] for more info.
func DownloadAndReplaceExecutable(ctx util.ProgressContext, url, oldExeInfoPath string) (resExe string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("downloading and replacing executable: %w", err)
		}
	}()

	ctx.SetProgress(-1, "preparing")
	exePath, err := executablePath()
	if err != nil {
		return "", err
	}
	rndStr := util.RandomHexString(4)
	newExePath := fileutil.PrefixSuffixBase(exePath, ".", "."+rndStr+".new")

	if err := fileutil.Download(ctx, newExePath, url, 0777, true); err != nil {
		return "", err
	}

	ctx.SetProgress(-1, "repacing old executable")
	if err := replaceExecutable(exePath, newExePath, oldExeInfoPath, rndStr); err != nil {
		return "", err
	}
	return exePath, nil
}

// ReplaceExecutable renames the current executable and moves the executable at
// newExePath to the previous executable path; effectively replacing the current
// executable.
//
// Finally, it writes the name of the old executable into a file at oldExeInfoPath
// (due to platform limitations, the current executable file cannot be removed while
// the program is still running). See [RemoveOldExecutable].
func ReplaceExecutable(newExePath, oldExeInfoPath string) (resExe string, err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("replacing executable: %w", err)
		}
	}()
	exePath, err := executablePath()
	if err != nil {
		return "", err
	}
	if err := replaceExecutable(exePath, newExePath, oldExeInfoPath, util.RandomHexString(4)); err != nil {
		return "", err
	}
	return exePath, nil
}

// RemoveOldExecutable reads the old executable path from the given oldExeInfoPath
// and then repeatedly attempts to remove the old executable a few times.
//
// ctx is for fast early cancellation.
//
// Returns nil if the operation succeeded or if oldExeInfoPath doesn't exist.
func RemoveOldExecutable(ctx context.Context, oldExeInfoPath string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("removing old executable: %w", err)
		}
	}()

	var path string
	{
		b, err := os.ReadFile(oldExeInfoPath)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		path = string(bytes.Trim(b, "\r\n"))
	}

	tryRemoveN := func(path string, n int) (err error) {
		for range n {
			err = os.Remove(path)
			if err == nil || errors.Is(err, os.ErrNotExist) {
				err = nil
				break
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(500 * time.Millisecond):
			}
		}
		return
	}

	if err := tryRemoveN(path, 5); err != nil {
		return nil
	}
	return nil
}

// ExecDetached runs the command at path with args detached and
// on Windows with the CMD window hidden.
func ExecDetached(path string, args ...string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("spawning detached process: %w", err)
		}
	}()

	cmd := exec.Command(path, args...)
	cmdDetach(cmd)
	cmdHideWindow(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
