package extensions

import (
	"fmt"
	"path/filepath"
	"regexp"
	"runtime"

	"github.com/xypwn/filediver/cmd/filediver-gui/github" // TODO: Move outside of filediver-gui
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/util"
)

var reScriptsCombinedVersion = regexp.MustCompile(`(.+) \(uv (.+)\)`)

func FFmpeg() *Extension {
	ex := &Extension{
		Name:       "ffmpeg",
		PrettyName: "FFmpeg",
		Subdir:     "ffmpeg",
	}

	ghAsset := github.ReleaseAsset{}
	var ffmpegVersion string
	if runtime.GOARCH != "amd64" {
		ex.Err = fmt.Errorf("unsupported CPU architecture: %v", runtime.GOARCH)
		return ex
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		ex.Err = fmt.Errorf("unsupported operating system: %v", runtime.GOOS)
		return ex
	}
	if runtime.GOOS == "windows" {
		ghAsset.User = "xypwn"
		ghAsset.Repo = "ffmpeg-bink2-builds"
		ffmpegVersion = "v0.0.3"
		ghAsset.Filename = "ffmpeg-bink2-windows.zip"
	} else {
		ghAsset.User = "BtbN"
		ghAsset.Repo = "FFmpeg-Builds"
		ffmpegVersion = "latest"
		ghAsset.Filename = "ffmpeg-master-latest-linux64-gpl.tar.xz"
	}
	ghInfo, err := ghAsset.FetchInfo(ffmpegVersion)
	if err != nil {
		ex.Err = err
		return ex
	}

	ex.WantVersion = ghInfo.ResolvedVersion

	ex.BaseInstallFunc = func(ctx util.ProgressContext, dir string) (*InstallResult, error) {
		if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, ghInfo.Filename), ghInfo.DownloadUrl, true); err != nil {
			return nil, err
		}
		return &InstallResult{}, nil
	}
	ex.BaseAddAddToRunner = func(runner *exec.Runner, dir string) error {
		exeDir := dir
		if runtime.GOOS == "linux" {
			exeDir = filepath.Join(exeDir, "bin")
		}
		if !runner.Add(
			[]string{filepath.Join(exeDir, "ffmpeg"), "-y", "-hide_banner", "-loglevel", "error"},
			exec.AddOpts{Name: "ffmpeg"},
		) {
			return fmt.Errorf("ffmpeg not found after install in %q", exeDir)
		}
		if !runner.Add(
			[]string{filepath.Join(exeDir, "ffprobe"), "-hide_banner", "-loglevel", "error"},
			exec.AddOpts{Name: "ffprobe"},
		) {
			return fmt.Errorf("ffprobe not found after install in %q", exeDir)
		}
		return nil
	}
	return ex
}

func FilediverScripts(filediverVersion string) *Extension {
	ex := &Extension{
		Name:       "filediver-scripts",
		PrettyName: "Filediver Scripts",
		Subdir:     "filediver-scripts",
	}

	var scriptsInfo github.ReleaseAssetInfo
	var scriptsResourcesInfo github.ReleaseAssetInfo
	if filediverVersion != "" {
		var err error
		scriptsInfo, err = (github.ReleaseAsset{
			Repository: github.Repository{
				User: "xypwn",
				Repo: "filediver",
			},
			Filename: "filediver-scripts.tar.xz",
		}).FetchInfo(filediverVersion)
		if err != nil {
			ex.Err = err
			return ex
		}
		scriptsResourcesInfo, err = (github.ReleaseAsset{
			Repository: github.Repository{
				User: "xypwn",
				Repo: "filediver",
			},
			Filename: "filediver-scripts-resources.tar.xz",
		}).FetchInfo(filediverVersion)
		if err != nil {
			ex.Err = err
			return ex
		}
	}

	uvAsset := github.ReleaseAsset{}
	if runtime.GOARCH != "amd64" {
		ex.Err = fmt.Errorf("unsupported CPU architecture: %v", runtime.GOARCH)
		return ex
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		ex.Err = fmt.Errorf("unsupported operating system: %v", runtime.GOOS)
		return ex
	}
	uvAsset.User = "astral-sh"
	uvAsset.Repo = "uv"
	if runtime.GOOS == "windows" {
		uvAsset.Filename = "uv-x86_64-pc-windows-msvc.zip"
	} else {
		uvAsset.Filename = "uv-x86_64-unknown-linux-musl.tar.gz"
	}
	uvInfo, err := uvAsset.FetchInfo("0.13.13")
	if err != nil {
		ex.Err = err
		return ex
	}

	ex.WantVersion = fmt.Sprintf("%s (uv %s)", scriptsInfo.ResolvedVersion, uvInfo.ResolvedVersion)

	addUvCmdToRunner := func(runner *exec.Runner, dir string, name string, args []string) error {
		uvDir := filepath.Join(dir, "uv_data")
		if !runner.Add(
			append([]string{filepath.Join(dir, "uv")}, args...),
			exec.AddOpts{
				Name: name,
				DefaultExtraEnv: []string{
					"UV_CACHE_DIR=" + filepath.Join(uvDir, "cache"),
					"UV_CREDENTIALS_DIR=" + filepath.Join(uvDir, "credentials"),
					"UV_INSTALL_DIR=" + filepath.Join(uvDir, "install"),
					"UV_PYTHON_BIN=" + filepath.Join(uvDir, "python_bin"),
					"UV_PYTHON_CACHE_DIR=" + filepath.Join(uvDir, "python_cache"),
					"UV_PYTHON_INSTALL_DIR=" + filepath.Join(uvDir, "python_install"),
					"UV_TOOL_BIN_DIR=" + filepath.Join(uvDir, "tools_bin"),
					"UV_TOOL_DIR=" + filepath.Join(uvDir, "tools"),
					"NO_COLOR=1",
					"VIRTUAL_ENV=" + filepath.Join(dir, ".venv"),
				},
				DefaultWorkDir: dir,
			},
		) {
			return fmt.Errorf("uv not found after install in %q", dir)
		}
		return nil
	}

	ex.BaseInstallFunc = func(ctx util.ProgressContext, dir string) (*InstallResult, error) {
		presentVer, err := ex.GetInstalledVersion(dir)
		if err != nil {
			return nil, err
		}

		var presentUvVer, presentScriptsVer string
		if presentVer != "" {
			m := reScriptsCombinedVersion.FindStringSubmatch(presentVer)
			if m == nil {
				return nil, fmt.Errorf("invalid scripts version: expected \"vX.X.X (uv X.X.X)\", but got %q", presentVer)
			}
			presentUvVer = m[1]
			presentScriptsVer = m[2]
		}

		if uvInfo.ResolvedVersion != presentUvVer {
			ctx.PushTask("installing uv")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, uvInfo.Filename), uvInfo.DownloadUrl, true); err != nil {
				return nil, err
			}
			ctx.PopTask()
			ctx.SetProgress(-1, "")
			ctx.PushTask("setting up uv environment")
			runner := exec.NewRunner()
			if err := addUvCmdToRunner(runner, dir, "uv", nil); err != nil {
				return nil, err
			}
			ctx.SetProgress(-1, "setting up virtual environment")
			if _, err := runner.Run("uv", []string{"venv", "--clear"}, exec.CmdOpts{}, exec.WrapCombinedOnExitErr); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}
		if uvInfo.ResolvedVersion != presentScriptsVer {
			ctx.PushTask("installing filediver scripts")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, scriptsInfo.Filename), scriptsInfo.DownloadUrl, false); err != nil {
				return nil, err
			}
			ctx.PopTask()

			ctx.PushTask("installing filediver scripts resources")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, scriptsResourcesInfo.Filename), scriptsResourcesInfo.DownloadUrl, false); err != nil {
				return nil, err
			}
			ctx.PopTask()

			ctx.PushTask("setting up uv environment")
			runner := exec.NewRunner()
			if err := addUvCmdToRunner(runner, dir, "uv", nil); err != nil {
				return nil, err
			}
			ctx.SetProgress(-1, "setting up version")
			if _, err := runner.Run("uv", []string{"python", "pin", "3.11.16"}, exec.CmdOpts{}, exec.WrapCombinedOnExitErr); err != nil {
				return nil, err
			}
			ctx.SetProgress(-1, "installing requirements")
			if _, err := runner.Run("uv", []string{"pip", "install", "-r", "scripts/requirements.txt"}, exec.CmdOpts{}, exec.WrapCombinedOnExitErr); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}
		return &InstallResult{}, nil
	}
	ex.BaseAddAddToRunner = func(runner *exec.Runner, dir string) error {
		return addUvCmdToRunner(runner, dir, "hd2_accurate_blender_importer", []string{"run", "scripts/hd2_accurate_blender_importer.py"})
	}
	return ex
}
