package extensions

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/fileutil"
	"github.com/xypwn/filediver/util"
)

type InstallResult struct {
}

type Extension struct {
	Name        string
	PrettyName  string
	Subdir      string
	WantVersion string
	Err         error

	// ===================================================== //
	// Base functions. DO NOT CALL THESE AS AN API CONSUMER. //
	// ===================================================== //
	BaseInstallFunc    func(ctx util.ProgressContext, dir string) (*InstallResult, error)
	BaseAddAddToRunner func(runner *exec.Runner, dir string) error
}

func (ex *Extension) GetInstalledVersion(dir string) (string, error) {
	b, err := os.ReadFile(filepath.Join(dir, "fd_ext_version.txt"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", err
	}
	return string(bytes.TrimSpace(b)), nil
}

func (ex *Extension) Install(ctx util.ProgressContext, dir string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("installing extension %q: %w", ex.Name, err)
		}
	}()

	ctx.SetProgress(-1, "preparing")

	_, err = ex.BaseInstallFunc(ctx, dir)
	if err != nil {
		return err
	}

	ver_path := filepath.Join(dir, "fd_ext_version.txt")
	ver_path_tmp := ver_path + ".tmp"
	if err := os.WriteFile(ver_path_tmp, []byte(ex.WantVersion), 0666); err != nil {
		return err
	}
	// Make committing the version somewhat atomic (even if that's not a guarantee on
	// Windows, it's better than nothing).
	if err := os.Rename(ver_path_tmp, ver_path); err != nil {
		return err
	}
	return nil
}

func (ex *Extension) GetDiskUsage(dir string) (int64, error) {
	return diskUsage(dir)
}

func (ex *Extension) AddToRunner(runner *exec.Runner, dir string) error {
	return ex.BaseAddAddToRunner(runner, dir)
}

func downloadAndInstallArchive(ctx util.ProgressContext, outDir, tempArPath, url string, stripFirstDir bool) error {
	ctx.SetProgress(-1, "preparing")
	if err := os.MkdirAll(outDir, os.ModePerm); err != nil {
		return err
	}

	if err := fileutil.Download(ctx, tempArPath, url, 0666, true); err != nil {
		return err
	}

	if _, err := fileutil.Unarchive(ctx, tempArPath, outDir, stripFirstDir); err != nil {
		return err
	}

	ctx.SetProgress(-1, "installing")
	if err := os.Remove(tempArPath); err != nil {
		return err
	}
	return nil
}

func diskUsage(path string) (int64, error) {
	var res int64
	err := filepath.WalkDir(path, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode().IsRegular() {
			res += info.Size()
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return res, nil
}
