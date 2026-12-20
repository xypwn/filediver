package extensions

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/fileutil"
	"github.com/xypwn/filediver/github"
	"github.com/xypwn/filediver/util"
)

func FFmpeg() (*Extension, error) {
	ex := &Extension{
		Name:       "ffmpeg",
		PrettyName: "FFmpeg",
		Subdir:     "ffmpeg",
	}

	ghAsset := github.ReleaseAsset{
		Repository: github.Repository{
			User: "xypwn",
			Repo: "ffmpeg-bink2-builds",
		},
	}
	ffmpegVersion := "v0.0.4"
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("unsupported CPU architecture: %v", runtime.GOARCH)
	}
	switch runtime.GOOS {
	case "windows":
		ghAsset.Filename = "ffmpeg-bink2-windows.zip"
	case "linux":
		ghAsset.Filename = "ffmpeg-bink2-linux.tar.gz"
	default:
		return nil, fmt.Errorf("unsupported operating system: %v", runtime.GOOS)
	}
	ghInfo := ghAsset.GetInfo(ffmpegVersion)

	ex.WantVersion = ghInfo.ResolvedVersion

	ex.BaseInstallFunc = func(ctx util.ProgressContext, dir string) (*InstallResult, error) {
		if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, ghInfo.Filename), ghInfo.DownloadUrl, true); err != nil {
			return nil, err
		}
		return &InstallResult{}, nil
	}
	ex.BaseAddToRunnerFunc = func(runner *exec.Runner, dir string) error {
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
	return ex, nil
}

func FilediverScripts(filediverVersion string) (*Extension, error) {
	ex := &Extension{
		Name:       "filediver-scripts",
		PrettyName: "Filediver Scripts",
		Subdir:     "filediver-scripts",
	}

	var scriptsInfo github.ReleaseAssetInfo
	var scriptResourcesInfo github.ReleaseAssetInfo
	var releaseManifestInfo github.ReleaseAssetInfo
	if filediverVersion != "" {
		repo := github.Repository{
			User: "xypwn",
			Repo: "filediver",
		}
		scriptsInfo = (github.ReleaseAsset{
			Repository: repo,
			Filename:   "filediver-scripts.tar.xz",
		}).GetInfo(filediverVersion)
		scriptResourcesInfo = (github.ReleaseAsset{
			Repository: repo,
			Filename:   "filediver-scripts-resources.tar.xz",
		}).GetInfo(filediverVersion)
		releaseManifestInfo = (github.ReleaseAsset{
			Repository: repo,
			Filename:   "release-manifest.json",
		}).GetInfo(filediverVersion)
	}

	uvAsset := github.ReleaseAsset{}
	if runtime.GOARCH != "amd64" {
		return nil, fmt.Errorf("unsupported CPU architecture: %v", runtime.GOARCH)
	}
	if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
		return nil, fmt.Errorf("unsupported operating system: %v", runtime.GOOS)
	}
	uvAsset.User = "astral-sh"
	uvAsset.Repo = "uv"
	if runtime.GOOS == "windows" {
		uvAsset.Filename = "uv-x86_64-pc-windows-msvc.zip"
	} else {
		uvAsset.Filename = "uv-x86_64-unknown-linux-musl.tar.gz"
	}

	ex.WantVersion = scriptsInfo.ResolvedVersion

	addUvCmdToRunner := func(runner *exec.Runner, dir string, name string, args []string) error {
		uvDir := filepath.Join(dir, "uv_data")
		if !runner.Add(
			append([]string{filepath.Join(dir, "uv")}, args...),
			exec.AddOpts{
				Name: name,
				DefaultExtraEnv: []string{
					"LANG=C",
					"UV_CACHE_DIR=" + filepath.Join(uvDir, "cache"),
					"UV_CREDENTIALS_DIR=" + filepath.Join(uvDir, "credentials"),
					"UV_INSTALL_DIR=" + filepath.Join(uvDir, "install"),
					"UV_PYTHON_BIN=" + filepath.Join(uvDir, "python_bin"),
					"UV_PYTHON_CACHE_DIR=" + filepath.Join(uvDir, "python_cache"),
					"UV_PYTHON_INSTALL_DIR=" + filepath.Join(uvDir, "python_install"),
					"UV_TOOL_BIN_DIR=" + filepath.Join(uvDir, "tools_bin"),
					"UV_TOOL_DIR=" + filepath.Join(uvDir, "tools"),
					"UV_NO_PROGRESS=1",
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
		type releaseManifest struct {
			ScriptsHash          string
			ScriptResourcesHash  string
			ScriptsPythonVersion string
			ScriptsUvVersion     string
		}

		readManifest := func(path string) (m releaseManifest, err error) {
			b, err := os.ReadFile(path)
			if err != nil {
				return releaseManifest{}, err
			}
			if err := json.Unmarshal(b, &m); err != nil {
				return releaseManifest{}, err
			}
			return m, nil
		}

		if err := os.MkdirAll(dir, os.ModePerm); err != nil {
			return nil, err
		}

		ctx.PushTask("updating release manifest")
		manifestPath := filepath.Join(dir, releaseManifestInfo.Filename)
		if err := fileutil.Download(ctx, manifestPath+".new", releaseManifestInfo.DownloadUrl, 0666, true); err != nil {
			return nil, err
		}
		ctx.PopTask()

		oldManifest, err := readManifest(manifestPath)
		if err != nil && !errors.Is(err, os.ErrNotExist) { // if not exist, just take the zero value
			return nil, err
		}
		newManifest, err := readManifest(manifestPath + ".new")
		if err != nil {
			return nil, err
		}

		reinstallUv := newManifest.ScriptsUvVersion != oldManifest.ScriptsUvVersion
		setupVenv := reinstallUv || newManifest.ScriptsPythonVersion != oldManifest.ScriptsPythonVersion
		reinstallResources := newManifest.ScriptResourcesHash != oldManifest.ScriptResourcesHash
		reinstallScripts := newManifest.ScriptsHash != oldManifest.ScriptsHash
		reinstallRequirements := setupVenv || reinstallScripts

		if reinstallUv {
			uvInfo := uvAsset.GetInfo(newManifest.ScriptsUvVersion)
			ctx.PushTask("installing uv")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, uvInfo.Filename), uvInfo.DownloadUrl, true); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}
		runner := exec.NewRunner()
		if err := addUvCmdToRunner(runner, dir, "uv", nil); err != nil {
			return nil, err
		}
		if setupVenv {
			ctx.SetProgress(-1, "setting up virtual environment")
			if _, err := runner.Run("uv",
				[]string{
					"venv", "--clear", "--python", newManifest.ScriptsPythonVersion,
				},
				exec.CmdOpts{}, exec.WrapCombinedOnExitErr); err != nil {
				return nil, err
			}
		}
		if reinstallResources {
			ctx.PushTask("installing filediver scripts resources")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, scriptResourcesInfo.Filename), scriptResourcesInfo.DownloadUrl, false); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}
		if reinstallScripts {
			ctx.PushTask("installing filediver scripts")
			if err := downloadAndInstallArchive(ctx, dir, filepath.Join(dir, scriptsInfo.Filename), scriptsInfo.DownloadUrl, false); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}
		if reinstallRequirements {
			tracker := newUvProgressTracker(ctx)
			ctx.PushTask("installing requirements")
			if _, err := runner.Run("uv",
				[]string{
					"pip", "install",
					"-r", "scripts/requirements.txt",
				},
				exec.CmdOpts{Stderr: tracker}, exec.WrapCombinedOnExitErr); err != nil {
				return nil, err
			}
			ctx.PopTask()
		}

		// Commit new manifest once changes are made
		if err := os.Rename(manifestPath+".new", manifestPath); err != nil {
			return nil, err
		}

		return &InstallResult{}, nil
	}
	ex.BaseAddToRunnerFunc = func(runner *exec.Runner, dir string) error {
		return addUvCmdToRunner(runner, dir, "hd2_accurate_blender_importer", []string{"run", "scripts/hd2_accurate_blender_importer.py"})
	}
	return ex, nil
}

var reUvDownloading = regexp.MustCompile(`^Downloading ([\w-]+) \((.+)\)$`)
var reUvDownloaded = regexp.MustCompile(`^ Downloaded ([\w-]+)$`)

type uvProgressTracker struct {
	ctx   util.ProgressContext
	buf   bytes.Buffer
	lines []string
}

func newUvProgressTracker(ctx util.ProgressContext) *uvProgressTracker {
	return &uvProgressTracker{
		ctx: ctx,
	}
}

func (t *uvProgressTracker) update() {
	type pkg struct {
		name string
		size string
	}
	var downloading []pkg
	for _, line := range t.lines {
		if m := reUvDownloading.FindStringSubmatch(line); m != nil {
			downloading = append(downloading, pkg{m[1], m[2]})
		}
		if m := reUvDownloaded.FindStringSubmatch(line); m != nil {
			downloading = slices.DeleteFunc(downloading, func(p pkg) bool {
				return p.name == m[1]
			})
		}
	}
	if len(downloading) != 0 {
		var b strings.Builder
		b.WriteString("uv: downloading ")
		for i, p := range downloading {
			if i != 0 {
				b.WriteString(", ")
			}
			fmt.Fprintf(&b, "%s (%s)", p.name, p.size)
		}
		t.ctx.SetProgress(-1, b.String())
	} else {
		t.ctx.SetProgress(-1, "uv: installing packages")
	}
}

func (t *uvProgressTracker) Write(p []byte) (int, error) {
	for _, b := range p {
		if b == '\n' {
			if t.buf.Len() > 0 {
				line := strings.TrimSuffix(t.buf.String(), "\r")
				t.lines = append(t.lines, line)
				t.update()
			}
			t.buf.Reset()
		} else {
			t.buf.WriteByte(b)
		}
	}
	return len(p), nil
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
