package widgets

import (
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/xypwn/filediver/app/extensions"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/util"
)

type Extension struct {
	ctx context.Context
	ext *extensions.Extension

	dir string

	diskUsage int // size of decompressed download on disk, 0
	ex        *util.Task[struct{}]

	err            error
	checked        bool
	presentVersion string // "" if not downloaded
}

func NewExtension(ctx context.Context, extensionsDir string, ext *extensions.Extension) *Extension {
	return &Extension{
		ctx: ctx,
		ext: ext,
		dir: filepath.Join(extensionsDir, ext.Subdir),
	}
}

func (ex *Extension) goDownload() {
	if !ex.checked {
		ex.check()
	}
	ex.ex = util.GoTask(ex.ctx, func(ctx util.ProgressContext) (struct{}, error) {
		return struct{}{}, ex.ext.Install(ctx, ex.dir)
	})
}

// Checks if the archive is downloaded.
// If it is, check also sets the diskUsage.
func (ex *Extension) check() {
	defer func() {
		ex.checked = true
	}()

	presentVersion, err := ex.ext.GetInstalledVersion(ex.dir)
	if err != nil {
		ex.err = fmt.Errorf("checking current version: %w", err)
		return
	}
	ex.presentVersion = presentVersion

	if ex.presentVersion != "" {
		du, err := ex.ext.GetDiskUsage(ex.dir)
		if err != nil {
			ex.err = fmt.Errorf("checking disk usage: %w", err)
			return
		}
		ex.diskUsage = int(du)
	}
}

// Returns true if requested version is already downloaded.
func (ex *Extension) HaveRequestedVersion() bool {
	if !ex.checked {
		ex.check()
	}
	return ex.presentVersion == ex.ext.WantVersion
}

func (ex *Extension) DrawAndUpdate(description string) {
	imgui.PushIDStr(ex.ext.Name)
	defer imgui.PopID()

	drawErrs := func() bool {
		ts := ex.ex.SoftPoll()
		if ex.err != nil || (ts.Err != nil && !errors.Is(ts.Err, context.Canceled)) {
			if ex.err != nil {
				imutils.TextError(ex.err)
			}
			if ts.Err != nil {
				imutils.TextError(ts.Err)
			}
			return true
		}
		return false
	}

	imgui.TextUnformatted(ex.ext.PrettyName)
	imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "%v", description)

	const mebi = 1 << 20

	if !ex.checked {
		ex.check()
	}
	ts := ex.ex.Poll()
	if ts.Done {
		if ts.JustFinished {
			ex.checked = false
			ex.ex.Cancel()
		}
		if ex.presentVersion == "" {
			imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "Not downloaded")
		} else {
			var prefix string
			if ex.HaveRequestedVersion() {
				prefix = "Downloaded"
			} else {
				prefix = "Out of date"
			}
			imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0.8, 1), "%v (version: %v, size: %3.1f MiB)", prefix, ex.presentVersion, float32(ex.diskUsage)/mebi)
		}
		if !ex.HaveRequestedVersion() {
			label := fnt.I.Download + " Download"
			if ex.presentVersion != "" {
				label = fnt.I.Download + " Update to version " + ex.ext.WantVersion
			}
			if drawErrs() {
				label = fnt.I.Download + " Retry"
			}
			if imgui.ButtonV(label, imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
				ex.err = nil
				ex.goDownload()
			}
		} else {
			drawErrs()
		}
		if ex.presentVersion != "" {
			if imgui.ButtonV(fnt.I.Delete+" Delete", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
				imgui.OpenPopupStr("Confirm delete")
			}
		}
		imutils.SetNextWindowPosCenter()
		if imgui.BeginPopupModalV("Confirm delete", nil, imgui.WindowFlagsAlwaysAutoResize) {
			imutils.Textf("Delete %v?\nYou can always re-download it.", ex.ext.Name)
			if imgui.ButtonV("Delete", imutils.SVec2(80, 0)) {
				_ = os.RemoveAll(ex.dir)
				ex.checked = false
				imgui.CloseCurrentPopup()
			}
			imgui.SameLine()
			if imgui.ButtonV("Cancel", imutils.SVec2(80, 0)) {
				imgui.CloseCurrentPopup()
			}
			imgui.EndPopup()
		}
	} else {
		DrawTaskState("##DownloadStatus", ts)
		if imgui.ButtonV(fnt.I.Cancel+" Cancel", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
			ex.ex.Cancel()
		}
	}
}
