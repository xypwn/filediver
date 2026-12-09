package main

import (
	"bytes"
	"context"
	crand "crypto/rand"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"io/fs"
	"maps"
	"math"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/AllenDang/cimgui-go/imgui"
	"github.com/adrg/xdg"
	"github.com/ebitengine/oto/v3"
	"github.com/mattn/go-shellwords"
	"github.com/ncruces/zenity"
	"github.com/skratchdot/open-golang/open"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/appicons"
	fnt "github.com/xypwn/filediver/cmd/filediver-gui/fonts"
	"github.com/xypwn/filediver/cmd/filediver-gui/github"
	"github.com/xypwn/filediver/cmd/filediver-gui/imgui_wrapper"
	"github.com/xypwn/filediver/cmd/filediver-gui/imutils"
	"github.com/xypwn/filediver/cmd/filediver-gui/tasks"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets"
	"github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews"
	preview_common "github.com/xypwn/filediver/cmd/filediver-gui/widgets/previews/common"
	"github.com/xypwn/filediver/config"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/util"
	"golang.design/x/clipboard"
)

//go:embed LICENSE
var license string

var (
	gameFileTypeDescriptions = map[stingray.Hash]string{
		stingray.Sum("bik"):            "video",
		stingray.Sum("bk2"):            "video",
		stingray.Sum("wwise_bank"):     "audio bank",
		stingray.Sum("wwise_stream"):   "loose audio",
		stingray.Sum("texture"):        "image/texture",
		stingray.Sum("unit"):           "3D model",
		stingray.Sum("prefab"):         "pre-arranged group of 3D models",
		stingray.Sum("level"):          "objectives/POIs",
		stingray.Sum("speedtree"):      "3D model for vegetation",
		stingray.Sum("strings"):        "text table",
		stingray.Sum("package"):        "file bundle",
		stingray.Sum("bones"):          "unit bones",
		stingray.Sum("physics"):        "unit physics",
		stingray.Sum("geometry_group"): "group of 3D models",
		stingray.Sum("material"):       "shader settings",
		stingray.Sum("xaml"):           "Noesis GUI [UI / vector graphics]",
	}
	gameFileTypeTooltipsExtra = map[stingray.Hash]string{
		stingray.Sum("wwise_stream"): "All wwise_streams are also contained in a wwise_bank.\nYou probably want to use wwise_bank instead.",
		stingray.Sum("package"):      "A package contains references to a bunch of other files.",
	}
)

const ffmpegFeatures = `- Preview video
- Convert audio to OGG/AAC/MP3
- Convert video to MP4`

const scriptsDistFeatures = `- Export models (units/geometry_groups/prefabs/levels) and materials to .blend (Blender)`

var selfUpdateTask tasks.TaskFunc = tasks.Pipeline(
	"Preparing##prep##0.1", func(ctx context.Context, params map[string]any, onProgress func(prog float64), onStatus func(string)) (result map[string]any, err error) {
		executable, err := os.Executable()
		if err != nil {
			return nil, err
		}
		executable, err = filepath.EvalSymlinks(executable)
		if err != nil {
			return nil, err
		}
		tempPath := executable + "." + randomHexString(8)
		return map[string]any{
			"temp": tempPath,
			"exe":  executable,
			"old":  filepath.Join(filepath.Dir(tempPath), "."+filepath.Base(tempPath)+".old"),
		}, nil
	},
	"prep.temp->dl.dest", "url->dl.url", true, "->dl.progressStatus", 0777, "->dl.perms",
	"##dl##100", tasks.Tasks.Download,
	"prep.temp->inst.temp", "prep.exe->inst.exe", "prep.old->inst.old", "oldExeInfoPath->inst.oldExeInfoPath",
	"Installing##inst##1", func(ctx context.Context, params map[string]any, onProgress func(prog float64), onStatus func(string)) (result map[string]any, err error) {
		tempPath := params["temp"].(string)
		exePath := params["exe"].(string)
		oldPath := params["old"].(string)
		oldExeInfoPath := params["oldExeInfoPath"].(string)
		if err := os.Rename(exePath, oldPath); err != nil {
			return nil, err
		}
		if err := os.Rename(tempPath, exePath); err != nil {
			return nil, err
		}
		if err := os.WriteFile(oldExeInfoPath, []byte(oldPath), 0666); err != nil {
			return nil, err
		}
		if err := hideFile(oldPath); err != nil {
			return nil, err
		}
		return map[string]any{
			"exe": exePath,
		}, nil
	},
)

type guiApp struct {
	showErrorPopup func(error)

	ctx context.Context

	preferencesPath    string
	preferences        Preferences
	defaultPreferences Preferences
	cacheDir           string

	otoCtx          *oto.Context
	audioSampleRate int

	gameDataLoad   GameDataLoad
	gameDataExport *GameDataExport
	gameData       *GameData

	preview *previews.AutoPreview

	gameFileSearchQuery     string
	filesSelectedForExport  map[stingray.FileID]struct{}
	allSelectedForExport    bool
	hashBulkImporter        HashBulkImporter
	gameFileTypeSearchQuery string
	gameFileTypes           []widgets.FilterListSection[stingray.Hash]
	selectedGameFileTypes   map[stingray.Hash]struct{}
	archiveIDSearchQuery    string
	archiveIDs              []widgets.FilterListSection[stingray.Hash]
	selectedArchives        map[stingray.Hash]struct{}
	scrollToSelectedFile    bool
	historyStack            []stingray.FileID
	historyStackIndex       int

	shouldSetupWindowFocus bool

	checkUpdatesOnStartupBGDone bool
	checkUpdatesOnStartupFGDone bool
	checkingForUpdates          bool
	checkUpdatesNewVersion      string // empty if unknown
	checkUpdatesDownloadURL     string
	checkUpdatesErr             error
	checkUpdatesLock            sync.Mutex

	autoUpdateEx *tasks.TaskExecution

	extractorConfig             appconfig.Config
	extractorConfigShowAdvanced bool
	extractorConfigPath         string
	extractorConfigSearchQuery  string

	logger *Logger

	downloadsDir               string
	ffmpegExtensionWidget      *widgets.Extension
	scriptsDistExtensionWidget *widgets.Extension
	prevFfmpegDownloaded       bool
	prevScriptsDistDownloaded  bool

	runner *exec.Runner

	popupManager *imutils.PopupManager

	isTypeFilterOpen    bool
	isArchiveFilterOpen bool
	isLogsOpen          bool

	toolsHashConverterState  *widgets.HashConverterState
	isToolsHashConverterOpen bool

	runUnitPreviewLoadingTest bool
	allUnits                  []stingray.Hash
	unitTestIdx               int
	unitTestErrors            map[stingray.Hash]error
	unitTestCooldown          int
	unitTestErrorsCopied      bool

	lastBrowserItemCopiedIndex int32
	lastBrowserItemCopiedText  string
	lastBrowserItemCopiedTime  float64

	iconImage image.Image
	icon      *imutils.Image

	resetDockLayout bool
}

// Call Delete() when done.
// showErrorPopup should show an error popup without
// changing control flow, i.e. without exiting.
func newGUIApp(showErrorPopup func(error)) *guiApp {
	var extractorConfig appconfig.Config
	config.InitDefault(&extractorConfig)

	return &guiApp{
		showErrorPopup:             showErrorPopup,
		ctx:                        context.Background(),
		preferencesPath:            filepath.Join(xdg.DataHome, "filediver", "preferences.json"),
		cacheDir:                   filepath.Join(xdg.DataHome, "filediver", "cache"),
		audioSampleRate:            48000,
		filesSelectedForExport:     map[stingray.FileID]struct{}{},
		selectedGameFileTypes:      map[stingray.Hash]struct{}{},
		selectedArchives:           map[stingray.Hash]struct{}{},
		shouldSetupWindowFocus:     true,
		extractorConfig:            extractorConfig,
		extractorConfigPath:        filepath.Join(xdg.DataHome, "filediver", "extractor_config.json"),
		logger:                     NewLogger(),
		downloadsDir:               filepath.Join(xdg.DataHome, "filediver"),
		runner:                     exec.NewRunner(),
		popupManager:               imutils.NewPopupManager(),
		toolsHashConverterState:    widgets.NewHashConverter(),
		lastBrowserItemCopiedIndex: -1,
		lastBrowserItemCopiedTime:  -math.MaxFloat64,
		iconImage:                  appicons.Icon128Img(),
		runUnitPreviewLoadingTest:  false,
		allUnits:                   nil,
		unitTestIdx:                0,
		unitTestErrors:             make(map[stingray.Hash]error),
	}
}

func (a *guiApp) Delete() {
	if a.icon != nil {
		a.icon.Delete()
	}
	if a.preview != nil {
		a.preview.Delete()
	}
}

func (a *guiApp) onInitWindow(state *imgui_wrapper.State) error {
	state.DarkWindowDecorations = true

	// Init audio
	{
		var readyChan chan struct{}
		var err error
		a.otoCtx, readyChan, err = oto.NewContext(&oto.NewContextOptions{
			SampleRate:   a.audioSampleRate,
			ChannelCount: 2,
			Format:       oto.FormatFloat32LE,
		})
		if err != nil {
			return fmt.Errorf("creating audio context: %w", err)
		}
		<-readyChan
	}
	if err := a.otoCtx.Err(); err != nil {
		return fmt.Errorf("audio context: %w", err)
	}

	// Init extension info
	{
		ffmpegAsset := github.ReleaseAsset{}
		var ffmpegVersion string
		if runtime.GOARCH != "amd64" {
			a.showErrorPopup(fmt.Errorf("unsupported CPU architecture: %v", runtime.GOARCH))
		}
		if runtime.GOOS != "windows" && runtime.GOOS != "linux" {
			a.showErrorPopup(fmt.Errorf("unsupported operating system: %v", runtime.GOOS))
		}
		if runtime.GOOS == "windows" {
			ffmpegAsset.User = "xypwn"
			ffmpegAsset.Repo = "ffmpeg-bink2-builds"
			ffmpegVersion = "v0.0.3"
			ffmpegAsset.Filename = "ffmpeg-bink2-windows.zip"
		} else {
			ffmpegAsset.User = "BtbN"
			ffmpegAsset.Repo = "FFmpeg-Builds"
			ffmpegVersion = "latest"
			ffmpegAsset.Filename = "ffmpeg-master-latest-linux64-gpl.tar.xz"
		}
		ffmpegInfo, err := ffmpegAsset.FetchInfo(ffmpegVersion)
		if err != nil {
			a.showErrorPopup(err)
		}

		scriptsDistAsset := github.ReleaseAsset{}
		scriptsDistAsset.User = "xypwn"
		scriptsDistAsset.Repo = "filediver"
		if runtime.GOOS == "windows" {
			scriptsDistAsset.Filename = "scripts-dist-windows.zip"
		} else {
			scriptsDistAsset.Filename = "scripts-dist-linux.tar.xz"
		}
		var scriptsDistInfo github.ReleaseAssetInfo
		if version != "" {
			var err error
			scriptsDistInfo, err = scriptsDistAsset.FetchInfo(version)
			if err != nil {
				a.showErrorPopup(err)
			}
		}

		a.ffmpegExtensionWidget = widgets.NewExtension(a.ctx, a.downloadsDir, "ffmpeg", ffmpegInfo, true)
		a.scriptsDistExtensionWidget = widgets.NewExtension(a.ctx, a.downloadsDir, "filediver-scripts", scriptsDistInfo, true)
	}

	// Delete legacy extensions
	if err := detectAndMaybeDeleteLegacyExtensions(a.downloadsDir); err != nil {
		a.showErrorPopup(err)
	}

	// Delete old executable
	if err := func() error {
		oldExePtrPath := filepath.Join(a.downloadsDir, "old_executable")
		if oldExe, err := os.ReadFile(oldExePtrPath); err == nil {
			var err error
			for range 5 {
				err = os.Remove(string(oldExe))
				if err == nil || errors.Is(err, os.ErrNotExist) {
					err = nil
					break
				}
				time.Sleep(500 * time.Millisecond)
			}
			if err != nil {
				return err
			}
			if err := os.Remove(oldExePtrPath); err != nil {
				return err
			}
		} else if !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return nil
	}(); err != nil {
		a.showErrorPopup(err)
	}

	// Detect extensions
	a.prevFfmpegDownloaded = a.ffmpegExtensionWidget.HaveRequestedVersion()
	a.prevScriptsDistDownloaded = a.scriptsDistExtensionWidget.HaveRequestedVersion()
	a.redetectRunnerProgs()
	if version != "" {
		a.popupManager.Open["Missing or out of date extensions"] =
			!a.ffmpegExtensionWidget.HaveRequestedVersion() || !a.scriptsDistExtensionWidget.HaveRequestedVersion()
		a.popupManager.Open["Welcome to Filediver GUI"] = true
	}

	// Init preferences
	{
		a.defaultPreferences = Preferences{
			AutoCheckForUpdates:            true,
			PreviewVideoVerticalResolution: 720,
			ExportOutputDir:                filepath.Join(xdg.UserDirs.Download, "filediver_exports"),
			ExportNotifyWhenDone:           true,
		}

		a.defaultPreferences.GUIScale = state.GUIScale
		a.defaultPreferences.TargetFPS = state.FrameRate

		a.preferences = a.defaultPreferences
		if err := a.preferences.Load(a.preferencesPath); err != nil {
			return fmt.Errorf("loading preferences: %w", err)
		}
		state.GUIScale = a.preferences.GUIScale
		state.FrameRate = a.preferences.TargetFPS
	}

	// Load extractor config
	{
		if err := a.extractorConfig.Load(a.extractorConfigPath); err != nil {
			return fmt.Errorf("loading extractor config: %w", err)
		}
	}

	// Check for app updates
	if a.preferences.AutoCheckForUpdates && version != "" {
		a.goCheckForUpdates(true)
	}

	// Load game files
	a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.cacheDir)
	//a.gameData = &GameData{App: &app.App{DataDir: &stingray.DataDir{}}}

	return nil
}

func (a *guiApp) onPreDraw(state *imgui_wrapper.State) error {
	imutils.GlobalScale = state.GUIScale
	if a.gameData != nil && a.preview == nil {
		getOverride := func(fileId stingray.FileID) stingray.FileID {
			if a.gameData != nil && a.gameData.AssetOverrides != nil && *a.gameData.AssetOverrides != nil {
				if val, contains := (*a.gameData.AssetOverrides)[fileId]; contains {
					return val
				}
			}
			return fileId
		}
		var err error
		a.preview, err = previews.NewAutoPreview(
			a.otoCtx, &a.extractorConfig, a.audioSampleRate,
			a.gameData.Hashes,
			a.gameData.ThinHashes,
			func(allowOverride bool) func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error) {
				return func(id stingray.FileID, typ stingray.DataType) (data []byte, exists bool, err error) {
					override := getOverride(id)
					if allowOverride {
						id = override
					}
					data, err = a.gameData.DataDir.Read(id, typ)
					if err == stingray.ErrFileNotExist || err == stingray.ErrFileDataTypeNotExist {
						return nil, false, nil
					}
					if err != nil {
						return nil, false, err
					}
					return data, true, nil
				}
			},
			getOverride,
			a.runner,
			previews.ExtractorPlanetParameters{
				Name:                 &a.extractorConfig.Planet.Name,
				UseCity:              &a.extractorConfig.Planet.City,
				UpdateAssetOverrides: a.gameData.UpdateAssetOverrides,
			},
			preview_common.ExtractorArmorParameters{
				ArmorSets:        a.gameData.ArmorSets,
				SelectedArchives: func() []stingray.Hash { return slices.SortedFunc(maps.Keys(a.selectedArchives), stingray.Hash.Cmp) },
			},
		)
		if err != nil {
			return fmt.Errorf("creating preview: %w", err)
		}
	}
	return nil
}

func (a *guiApp) onDraw(state *imgui_wrapper.State) {
	// Set up dock space and arrange window nodes
	viewport := imgui.MainViewport()
	dockSpacePos := viewport.Pos()
	dockSpaceSize := viewport.Size()
	imgui.SetNextWindowPos(dockSpacePos)
	imgui.SetNextWindowSize(dockSpaceSize)
	const dockSpaceWindowFlags = imgui.WindowFlagsNoTitleBar | imgui.WindowFlagsNoCollapse |
		imgui.WindowFlagsNoResize | imgui.WindowFlagsNoMove | imgui.WindowFlagsNoDocking |
		imgui.WindowFlagsNoBringToFrontOnFocus | imgui.WindowFlagsNoNavFocus | imgui.WindowFlagsMenuBar //| imgui.WindowFlagsNoBackground
	imgui.PushStyleVarVec2(imgui.StyleVarWindowPadding, imgui.NewVec2(0, 0))
	if imgui.BeginV("##MainWindow", nil, dockSpaceWindowFlags) {
		imgui.PopStyleVar()
		a.drawMenuBar()
		id := imgui.IDStr("MainWindow")
		if imgui.InternalDockBuilderGetNode(id).CData == nil || a.resetDockLayout {
			imgui.InternalDockBuilderAddNodeV(id, imgui.DockNodeFlags(imgui.DockNodeFlagsDockSpace))
			imgui.InternalDockBuilderSetNodeSize(id, dockSpaceSize)
			var leftID, topLeftID, bottomLeftID, rightID, topRightID, centerID, bottomRightID, sideBarID imgui.ID
			imgui.InternalDockBuilderSplitNode(id, imgui.DirLeft, 0.25, &leftID, &rightID)
			imgui.InternalDockBuilderSplitNode(leftID, imgui.DirDown, 0.4, &bottomLeftID, &topLeftID)
			imgui.InternalDockBuilderSplitNode(rightID, imgui.DirRight, 0.25, &sideBarID, &centerID)
			imgui.InternalDockBuilderSplitNode(centerID, imgui.DirDown, 0.4, &bottomRightID, &topRightID)
			imgui.InternalDockBuilderDockWindow(fnt.I.ViewList+" Browser", topLeftID)
			imgui.InternalDockBuilderDockWindow(fnt.I.FileExport+" Export", bottomLeftID)
			imgui.InternalDockBuilderDockWindow(fnt.I.SettingsApplications+" Extractor config", bottomLeftID)
			imgui.InternalDockBuilderDockWindow(fnt.I.Preview+" Preview", topRightID)
			imgui.InternalDockBuilderDockWindow(fnt.I.Tag+" Metadata", topRightID)
			imgui.InternalDockBuilderDockWindow(fnt.I.DisplaySettings+" Material Settings", bottomRightID)
			imgui.InternalDockBuilderDockWindow(fnt.I.FolderEye+" Visibility Mask Selection", sideBarID)
			imgui.InternalDockBuilderDockWindow(fnt.I.Settings+" Tree View", sideBarID)
			imgui.InternalDockBuilderDockWindow(fnt.I.DirectionsRun+" Select Animation", sideBarID)
			imgui.InternalDockBuilderFinish(id)
			a.resetDockLayout = false
		}
		winClass := imgui.NewWindowClass() // passing nil as window class causes a nil pointer dereference (probably an error in the binding generation)
		imgui.DockSpaceV(id, imgui.NewVec2(0, 0), 0, winClass)
	} else {
		imgui.PopStyleVar()
	}
	imgui.End()

	if a.isToolsHashConverterOpen {
		if imgui.BeginV("Hash Converter", &a.isToolsHashConverterOpen, imgui.WindowFlagsAlwaysAutoResize) {
			widgets.DrawHashConverter(a.toolsHashConverterState)
		}
		imgui.End()
	}

	a.drawBrowserWindow()
	a.drawTypeFilterWindow()
	a.drawArchiveFilterWindow()
	a.drawExportWindow()
	a.drawExtractorConfigWindow()
	a.drawLogWindow()
	a.drawPreviewWindow(state)
	a.drawMetadataWindow()
	a.drawSettingsWindow()

	if a.shouldSetupWindowFocus {
		imgui.SetWindowFocusStr(fnt.I.Preview + " Preview")
		a.shouldSetupWindowFocus = false
	}

	// drawXXXPopup functions use an
	// imutils.PopupManager, meaning
	// the popups will appear in the
	// order they're drawn.
	a.drawCheckForUpdatesPopup(state)
	a.drawWelcomePopup()
	a.drawExtensionsWarningPopup()
	a.drawExtensionsPopup()
	a.drawPreferencesPopup(state)
	a.drawAboutPopup()
	a.drawUnitPreviewTestPopup()
}

func (a *guiApp) goCheckForUpdates(isOnStartup bool) {
	a.checkUpdatesLock.Lock()
	defer a.checkUpdatesLock.Unlock()
	if a.checkingForUpdates {
		return
	}
	a.checkingForUpdates = true
	a.checkUpdatesNewVersion = ""
	a.checkUpdatesDownloadURL = ""
	a.checkUpdatesErr = nil
	go func() {
		ver, url, err := getNewestVersion()
		if err == nil { // check for 404 response -> specific binary not yet available -> build not done yet
			resp, rErr := http.Get(url)
			if rErr != nil {
				err = rErr
			} else {
				resp.Body.Close()
				if resp.StatusCode == 404 {
					ver, url = version, ""
				}
			}
		}

		a.checkUpdatesLock.Lock()
		if isOnStartup {
			a.checkUpdatesOnStartupBGDone = true
		}
		a.checkingForUpdates = false
		a.checkUpdatesNewVersion, a.checkUpdatesDownloadURL, a.checkUpdatesErr = ver, url, err
		a.checkUpdatesLock.Unlock()
	}()
}

func (a *guiApp) redetectRunnerProgs() {
	var ffmpegBasePath string
	switch runtime.GOOS {
	case "windows":
		ffmpegBasePath = a.ffmpegExtensionWidget.Dir()
	case "linux":
		ffmpegBasePath = filepath.Join(a.ffmpegExtensionWidget.Dir(), "bin")
	}
	ffmpegPath := filepath.Join(ffmpegBasePath, "ffmpeg")
	ffmpegArgs := []string{"-y", "-hide_banner", "-loglevel", "error"}
	if !a.runner.Add(ffmpegPath, ffmpegArgs...) {
		// Try to use a local FFmpeg instance if the extension isn't installed
		a.runner.Add("ffmpeg", ffmpegArgs...)
	}
	ffprobePath := filepath.Join(ffmpegBasePath, "ffprobe")
	ffprobeArgs := []string{"-hide_banner", "-loglevel", "error"}
	if !a.runner.Add(ffprobePath, ffprobeArgs...) {
		// Try to use a local FFprobe instance if the extension isn't installed
		a.runner.Add("ffprobe", ffprobeArgs...)
	}
	blenderImporterArgs := []string{filepath.Join(a.scriptsDistExtensionWidget.Dir(), "hd2_accurate_blender_importer", "hd2_accurate_blender_importer")}
	if value := os.Getenv("FILEDIVER_BLENDER_IMPORTER_COMMAND"); value != "" {
		// Custom blender importer path (intended for dev only)
		if args, err := shellwords.Parse(value); err == nil && len(args) >= 1 {
			a.logger.Infof("Using custom blender importer command: %v", args)
			blenderImporterArgs = args
		}
	}
	a.runner.AddWithName("hd2_accurate_blender_importer", blenderImporterArgs[0], blenderImporterArgs[1:]...)
}

// We use state tracking for allSelectedForExport
// since recalculating each frame would eat up
// ~5ms (on a good PC!) for nothing.
// This function should be used whenever
// the status of all items being selected may have
// changed.
func (a *guiApp) calcAllSelectedForExport() bool {
	if a.gameData == nil || len(a.gameData.SortedSearchResultFileIDs) == 0 {
		return false
	}
	for _, id := range a.gameData.SortedSearchResultFileIDs {
		_, sel := a.filesSelectedForExport[id]
		if !sel {
			return false
		}
	}
	return true
}

func (a *guiApp) historyPush(prevItem, newItem stingray.FileID) {
	a.historyStack = a.historyStack[:a.historyStackIndex]
	if (prevItem != stingray.FileID{}) {
		a.historyStack = append(a.historyStack, prevItem)
	}
	a.historyStack = append(a.historyStack, newItem)
	a.historyStackIndex = len(a.historyStack) - 1

	const limit = 128
	if len(a.historyStack) > limit {
		cut := len(a.historyStack) - limit
		a.historyStack = a.historyStack[cut:]
		a.historyStackIndex -= cut
	}
}

// newItem is only valid if changed is true.
func (a *guiApp) drawHistoryButtons() (newItem stingray.FileID, changed bool) {
	imgui.BeginDisabledV(len(a.historyStack) == 0)
	imgui.BeginDisabledV(a.historyStackIndex == 0)
	imgui.SetNextItemShortcut(imgui.KeyChord(imgui.ModAlt | imgui.KeyLeftArrow))
	if imgui.Button(fnt.I.ArrowBack) {
		a.historyStackIndex--
		newItem = a.historyStack[a.historyStackIndex]
		changed = true
	}
	imgui.SetItemTooltip("Jump to previous item in history (Alt+Left-arrow)")
	imgui.EndDisabled()
	imgui.SameLineV(0, imutils.S(4))
	imgui.BeginDisabledV(a.historyStackIndex == len(a.historyStack)-1)
	imgui.SetNextItemShortcut(imgui.KeyChord(imgui.ModAlt | imgui.KeyRightArrow))
	if imgui.Button(fnt.I.ArrowForward) {
		a.historyStackIndex++
		newItem = a.historyStack[a.historyStackIndex]
		changed = true
	}
	imgui.SetItemTooltip("Jump to next item in history (Alt+Right-arrow)")
	imgui.EndDisabled()
	imgui.EndDisabled()
	return
}

func (a *guiApp) drawMenuBar() {
	if imgui.BeginMenuBar() {
		if imgui.BeginMenu("Help") {
			if imgui.MenuItemBool(fnt.I.Info + " Info") {
				a.popupManager.Open["Info"] = true
			}
			imgui.EndMenu()
		}
		if imgui.BeginMenu("Tools") {
			imgui.MenuItemBoolPtrV(fnt.I.TableConvert+" Hash Converter", "", &a.isToolsHashConverterOpen, true)
			if imgui.MenuItemBool(fnt.I.LabResearch + " Run Unit Preview Test") {
				a.allUnits = slices.Collect(func(yield func(stingray.Hash) bool) {
					for file := range a.gameData.DataDir.Files {
						if file.Type == stingray.Sum("unit") && !yield(file.Name) {
							return
						}
					}
				})
				a.unitTestIdx = 0
				a.unitTestErrors = make(map[stingray.Hash]error)
				a.runUnitPreviewLoadingTest = true
				a.popupManager.Open["Running Unit Preview Load Test"] = true
			}
			imgui.EndMenu()
		}
		if imgui.BeginMenu("Settings") {
			if imgui.MenuItemBool(fnt.I.Extension + " Extensions") {
				a.popupManager.Open["Extensions"] = true
			}
			if imgui.MenuItemBool(fnt.I.Sync + " Check for updates") {
				a.goCheckForUpdates(false)
				a.popupManager.Open["Check for updates"] = true
			}
			if imgui.MenuItemBool(fnt.I.Settings + " Preferences") {
				a.popupManager.Open["Preferences"] = true
			}
			var debug bool
			if a.preview != nil {
				debug = a.preview.Debug()
			}
			if imgui.MenuItemBoolPtr(fnt.I.BugReport+" Preview Debugging", "", &debug) && a.preview != nil {
				a.preview.SetDebug(debug)
			}
			imgui.EndMenu()
		}
		imgui.EndMenuBar()
	}
}

func (a *guiApp) drawBrowserWindow() {
	if imgui.Begin(fnt.I.ViewList + " Browser") {
		if a.gameData == nil {
			a.gameDataLoad.Lock()
			if a.gameDataLoad.Done {
				if a.gameDataLoad.Err == nil {
					if a.gameData == nil {
						a.gameData = a.gameDataLoad.Result
						types := make(map[stingray.Hash]struct{})
						for id := range a.gameData.DataDir.Files {
							types[id.Type] = struct{}{}
						}
						a.gameFileTypes = []widgets.FilterListSection[stingray.Hash]{
							{Title: "Previewable and exportable"},
							{Title: "Just exportable"},
							{Title: "Not exportable"},
						}
						for _, typ := range slices.SortedFunc(maps.Keys(types), stingray.Hash.Cmp) {
							var sectionIdx int
							switch typ {
							case // previewable and exportable
								stingray.Sum("bik"),
								stingray.Sum("bk2"),
								stingray.Sum("texture"),
								stingray.Sum("material"),
								stingray.Sum("package"),
								stingray.Sum("state_machine"),
								stingray.Sum("animation"),
								stingray.Sum("wwise_bank"),
								stingray.Sum("wwise_stream"),
								stingray.Sum("unit"),
								stingray.Sum("prefab"),
								stingray.Sum("level"),
								stingray.Sum("speedtree"),
								stingray.Sum("strings"),
								stingray.Sum("xaml"),
								stingray.Sum("ttf"),
								stingray.Sum("otf"):
								sectionIdx = 0
							default:
								typName := a.gameData.LookupHash(typ)
								if appconfig.Extractable[typName] {
									// just exportable
									sectionIdx = 1
								} else {
									// not exportable
									sectionIdx = 2
								}
							}
							a.gameFileTypes[sectionIdx].Items = append(a.gameFileTypes[sectionIdx].Items, typ)
						}
						a.archiveIDs = []widgets.FilterListSection[stingray.Hash]{
							{
								Items: slices.SortedFunc(maps.Keys(a.gameData.DataDir.Archives), func(h1, h2 stingray.Hash) int {
									return strings.Compare(a.gameData.LookupHash(h1), a.gameData.LookupHash(h2))
								}),
							},
						}
						a.gameData.UpdateAssetOverrides(a.extractorConfig.Planet.Name, a.extractorConfig.Planet.City)
					}
				} else {
					imutils.TextError(a.gameDataLoad.Err)
				}
			} else {
				progress := a.gameDataLoad.Progress
				task := util.PrettyTitleCase(a.gameDataLoad.ProgressTask)
				imutils.Textf(fnt.I.HourglassTop+" Initializing: %s...", task)
				if progress == -1 {
					progress = -float32(imgui.Time())
				}
				imgui.ProgressBar(progress)
			}
			a.gameDataLoad.Unlock()
		} else {
			searchBarWidth := imgui.ContentRegionAvail().X
			{
				style := imgui.CurrentStyle()
				imgui.CalcItemWidth()
				searchBarWidth -= imgui.CalcTextSize(fnt.I.Help).X + imgui.CalcTextSize(fnt.I.ConvertToText).X +
					2*style.ItemSpacing().X +
					2*2*style.FramePadding().X
			}
			imgui.SetNextItemWidth(searchBarWidth)
			if imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl | imgui.KeyF)) {
				imgui.SetKeyboardFocusHere()
			}
			if imgui.InputTextWithHint("##SearchName", fnt.I.Search+" Filter by file name...", &a.gameFileSearchQuery, 0, nil) {
				a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
				a.allSelectedForExport = a.calcAllSelectedForExport()
				a.scrollToSelectedFile = true
			}
			searchInputTextData := imgui.CurrentContext().LastItemData()
			imgui.SetItemTooltip("Filter by file name (Ctrl+F)\nFilters for anything matching all words in your query\n-word to exclude\nIgnores upper-/lowercase and diacritics")
			imgui.SameLine()
			var hashBulkImporterOpened bool
			imgui.SetNextItemShortcut(imgui.KeyChord(imgui.ModCtrl | imgui.KeyI))
			if imgui.Button(fnt.I.ConvertToText) {
				hashBulkImporterOpened = true
				imgui.OpenPopupStr("##BulkImportHashes")
			}
			imgui.SetItemTooltip("Bulk import hashes (Ctrl+I) [auto-fills with clipboard]")
			if imgui.BeginPopup("##BulkImportHashes") {
				if a.hashBulkImporter.Draw(hashBulkImporterOpened) {
					var expr strings.Builder
					expr.WriteString("? name in [")
					for _, h := range a.hashBulkImporter.Hashes {
						expr.WriteString("\"")
						expr.WriteString(h.String())
						expr.WriteString("\",")
					}
					expr.WriteString("]")
					a.gameFileSearchQuery = expr.String()

					clear(a.selectedGameFileTypes)
					clear(a.selectedArchives)
					a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
					a.allSelectedForExport = a.calcAllSelectedForExport()
					a.scrollToSelectedFile = true

					imgui.CloseCurrentPopup()
				}
				imgui.EndPopup()
			}
			imgui.SameLine()
			if imgui.Button(fnt.I.Help) {
				imgui.OpenPopupStr("##MetadataSearchHelp")
			}
			imgui.SetItemTooltip("Metadata search help")
			if imgui.BeginPopup("##MetadataSearchHelp") {
				DrawMetadataSearchHelp()
				imgui.EndPopup()
			}

			if a.gameData.FilterExprErr != nil {
				itm := searchInputTextData
				bottomLeft := imgui.NewVec2(itm.Rect().Min.X, itm.Rect().Max.Y)
				width := itm.Rect().Max.X - itm.Rect().Min.X
				flags := imgui.ChildFlagsFrameStyle | imgui.ChildFlagsAutoResizeY | imgui.ChildFlagsAlwaysAutoResize
				imgui.SetNextWindowPos(bottomLeft)
				if imgui.BeginChildStrV("FilterExprErr", imgui.NewVec2(width, 0), flags, 0) {
					imgui.PushFont(imgui_wrapper.FontMono(), 0)
					imutils.TextError(a.gameData.FilterExprErr)
					imgui.PopFont()
				}
				imgui.EndChild()
			}

			var newActiveFileID stingray.FileID
			if a.preview != nil {
				newActiveFileID = a.preview.ActiveID()
			}
			if jumpToFile, ok := widgets.PopGamefileLinkFile(); ok {
				newActiveFileID = jumpToFile
				a.scrollToSelectedFile = true
			}
			if jumpToArchive, ok := widgets.PopGamefileLinkArchive(); ok {
				a.selectedArchives[jumpToArchive.Name] = struct{}{}
				a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
			}

			noPushToHistory := false // item selected through a history button
			if newID, ok := a.drawHistoryButtons(); ok {
				newActiveFileID = newID
				a.scrollToSelectedFile = true
				noPushToHistory = true
			}
			imgui.SameLine()
			widgets.FilterListButton("Types", &a.isTypeFilterOpen, a.selectedGameFileTypes)
			imgui.SameLine()
			widgets.FilterListButton("Archives", &a.isArchiveFilterOpen, a.selectedArchives)

			imgui.BeginDisabledV(len(a.gameData.SortedSearchResultFileIDs) == 0)
			imgui.PushItemFlag(imgui.ItemFlags(imgui.ItemFlagsMixedValue),
				!a.allSelectedForExport && len(a.filesSelectedForExport) > 0)
			if imgui.Checkbox("Select all for export", &a.allSelectedForExport) {
				if a.allSelectedForExport {
					for _, id := range a.gameData.SortedSearchResultFileIDs {
						a.filesSelectedForExport[id] = struct{}{}
					}
				} else {
					for _, id := range a.gameData.SortedSearchResultFileIDs {
						delete(a.filesSelectedForExport, id)
					}
				}
			}
			imgui.PopItemFlag()
			imgui.EndDisabled()
			if len(a.gameData.SortedSearchResultFileIDs) != 0 {
				if a.allSelectedForExport {
					imgui.SetItemTooltip("Deselect all currently visible files for export")
				} else {
					imgui.SetItemTooltip("Select all currently visible files for export")
				}
			}
			{
				size := imgui.ContentRegionAvail()
				size.Y -= imgui.TextLineHeightWithSpacing()
				imgui.SetNextWindowSize(size)
			}
			const tableFlags = imgui.TableFlagsResizable | imgui.TableFlagsBorders | imgui.TableFlagsScrollY | imgui.TableFlagsRowBg
			if imgui.BeginTableV("##Game Files", 3, tableFlags, imgui.NewVec2(0, 0), 0) {
				imgui.TableSetupColumnV(fnt.I.FileExport, imgui.TableColumnFlagsWidthFixed|imgui.TableColumnFlagsNoResize, imgui.FrameHeight(), 0)
				imgui.TableSetupColumnV("Name", imgui.TableColumnFlagsWidthStretch, 3, 0)
				imgui.TableSetupColumnV("Type", imgui.TableColumnFlagsWidthStretch, 1, 0)
				imgui.TableSetupScrollFreeze(0, 1)
				imgui.TableHeadersRow()

				clipper := imgui.NewListClipper()
				clipper.Begin(int32(len(a.gameData.SortedSearchResultFileIDs)))
				if a.scrollToSelectedFile {
					if i := slices.Index(a.gameData.SortedSearchResultFileIDs, newActiveFileID); i != -1 {
						clipper.IncludeItemByIndex(int32(i))
					}
				}
				for clipper.Step() {
					for row := clipper.DisplayStart(); row < clipper.DisplayEnd(); row++ {
						id := a.gameData.SortedSearchResultFileIDs[row]
						imgui.PushIDStr(id.Name.String() + id.Type.String())

						// Kind of hacky way to not add to checkbox's tooltip
						ttExport := false

						toggleExport := func(id stingray.FileID) {
							_, export := a.filesSelectedForExport[id]
							if export {
								delete(a.filesSelectedForExport, id)
							} else {
								a.filesSelectedForExport[id] = struct{}{}
							}
							a.allSelectedForExport = a.calcAllSelectedForExport()
						}

						imgui.TableNextColumn()
						imgui.PushItemFlag(imgui.ItemFlagsNoNav, true)
						_, export := a.filesSelectedForExport[id]
						if imgui.Checkbox("", &export) {
							toggleExport(id)
						}
						imgui.PopItemFlag()
						if imgui.IsItemHovered() {
							ttExport = true
							if export {
								imgui.SetTooltip("Deselect for export")
							} else {
								imgui.SetTooltip("Select for export")
							}
						}

						imgui.TableNextColumn()
						selected := imgui.SelectableBoolV(
							a.gameData.LookupHash(id.Name),
							id == newActiveFileID,
							imgui.SelectableFlagsSpanAllColumns|imgui.SelectableFlags(imgui.SelectableFlagsSelectOnNav),
							imgui.NewVec2(0, 0),
						) || (a.scrollToSelectedFile && id == newActiveFileID)
						copiedHash := false
						copiedPath := false
						if id == newActiveFileID {
							if imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl | imgui.KeyC)) {
								copiedHash = true
							}
							if imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl | imgui.ModShift | imgui.KeyC)) {
								copiedPath = true
							}
							if imgui.Shortcut(imgui.KeyChord(imgui.KeySpace)) {
								toggleExport(id)
							}
						}
						if imgui.IsItemClickedV(imgui.MouseButtonRight) {
							io := imgui.CurrentIO()
							if io.KeyShift() {
								copiedPath = true
							} else {
								copiedHash = true
							}
						}
						if copiedHash || copiedPath {
							var text string
							if copiedPath {
								text = a.gameData.LookupHash(id.Name)
							} else {
								text = id.Name.String()
							}
							a.lastBrowserItemCopiedIndex = row
							a.lastBrowserItemCopiedText = text
							a.lastBrowserItemCopiedTime = imgui.Time()
							imgui.SetClipboardText(text)
						}
						if !ttExport && imgui.IsItemHovered() {
							var text strings.Builder
							if a.lastBrowserItemCopiedIndex == row &&
								imgui.Time()-a.lastBrowserItemCopiedTime < 1 {
								fmt.Fprintf(&text, "%v Copied '%v'\n", fnt.I.Check, a.lastBrowserItemCopiedText)
							} else {
								copyShiftStr := ""
								if name, ok := a.gameData.Hashes[id.Name]; ok {
									fmt.Fprintf(&text, "Name: %v, hash=%v\n", name, id.Name)
									copyShiftStr = " (+Shift to copy path instead of hash)"
								} else {
									fmt.Fprintf(&text, "Name: hash=%v\n", id.Name)
								}
								fmt.Fprintf(&text, "Type: %v, hash=%v\n", a.gameData.LookupHash(id.Type), id.Type)
								fmt.Fprintf(&text, "%v Select to preview\n", fnt.I.Preview)
								fmt.Fprintf(&text, "%v Right-click or Ctrl+C to copy name hash to clipboard%s\n", fnt.I.ContentCopy, copyShiftStr)
								fmt.Fprintf(&text, "%v Down/up arrow keys to select next/previous\n", fnt.I.UnfoldMore)
								fmt.Fprintf(&text, "%v Use the checkbox or space key to select/deselect for export\n", fnt.I.FileExport)
							}
							imgui.SetTooltip(text.String())
						}
						imgui.TableNextColumn()

						imgui.TextUnformatted(a.gameData.LookupHash(id.Type))
						imgui.PopID()

						if selected {
							newActiveFileID = id
							if a.scrollToSelectedFile {
								imgui.SetScrollHereY()
								// BUG: When using nav (tab/arrow keys) to navigate after
								// a scrollToNewActiveFileID frame, the nav thinks it's at
								// the last item that was manually selected, not the one
								// that was automatically scrolled to.
							}
						}
					}
				}

				imgui.EndTable()
			}

			if a.preview != nil && newActiveFileID != a.preview.ActiveID() {
				if !noPushToHistory {
					a.historyPush(a.preview.ActiveID(), newActiveFileID)
				}
				a.preview.LoadFile(a.ctx, newActiveFileID, a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
			}
			if a.preview != nil && a.gameData.AssetOverridesDirty {
				var entityInfo *entity.Entity
				entityData, err := a.gameData.DataDir.Read(a.gameData.ColorGrading, stingray.DataMain)
				if err == nil {
					entityInfo, err = entity.LoadEntity(bytes.NewReader(entityData), a.gameData.EntityVarMapping)
				}
				a.preview.UpdateAssetOverrides(entityInfo)
				a.gameData.AssetOverridesDirty = false
			}

			imutils.Textf("Showing %v/%v files (%v selected for export)", len(a.gameData.SortedSearchResultFileIDs), len(a.gameData.DataDir.Files), len(a.filesSelectedForExport))
		}
	}
	imgui.End()

	a.scrollToSelectedFile = false
}

func (a *guiApp) drawTypeFilterWindow() {
	gameFileTypeLabel := func(x stingray.Hash) string {
		items := make([]string, 0, 3)
		if name, ok := a.gameData.Hashes[x]; ok {
			items = append(items, name)
		}
		if desc, ok := gameFileTypeDescriptions[x]; ok {
			items = append(items, "("+desc+")")
		}
		if _, ok := gameFileTypeTooltipsExtra[x]; ok {
			items = append(items, fnt.I.Info)
		}
		return strings.Join(items, " ")
	}
	imgui.SetNextWindowSizeV(imutils.SVec2(250, 500), imgui.CondOnce)
	if widgets.FilterListWindow("Type Filter",
		&a.isTypeFilterOpen,
		"Search Types",
		&a.gameFileTypeSearchQuery,
		a.gameFileTypes,
		&a.selectedGameFileTypes,
		gameFileTypeLabel,
		func(x stingray.Hash, checked *bool) {
			label := gameFileTypeLabel(x)
			imgui.Checkbox(label, checked)
			tt := fmt.Sprintf("hash=%v", x)
			if ttExtra, ok := gameFileTypeTooltipsExtra[x]; ok {
				tt += "\n" + ttExtra
			}
			imgui.SetItemTooltip(tt)
		},
	) {
		a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
		a.allSelectedForExport = a.calcAllSelectedForExport()
		a.scrollToSelectedFile = true
	}
}

func (a *guiApp) drawArchiveFilterWindow() {
	imgui.SetNextWindowSizeV(imutils.SVec2(250, 500), imgui.CondOnce)
	if widgets.FilterListWindow("Archive Filter",
		&a.isArchiveFilterOpen,
		"Search Archives",
		&a.archiveIDSearchQuery,
		a.archiveIDs,
		&a.selectedArchives,
		func(x stingray.Hash) string {
			items := make([]string, 0, 4)
			if as, ok := a.gameData.ArmorSets[x]; ok {
				items = append(items, as.Name)
				items = append(items, as.Type.String())
			}
			if name, ok := a.gameData.Hashes[x]; ok {
				items = append(items, name)
			}
			items = append(items, x.String())
			return strings.Join(items, " ")
		},
		func(x stingray.Hash, checked *bool) {
			var label string
			if armorSet, ok := a.gameData.ArmorSets[x]; ok {
				hashName, ok := a.gameData.Hashes[x]
				if !ok {
					hashName = x.String()
				}
				label = hashName + " (" + armorSet.Name + " - " + armorSet.Type.String() + ")"
			} else {
				label, ok = a.gameData.Hashes[x]
				if !ok {
					label = x.String()
				}
			}
			imgui.Checkbox(label, checked)
			copied := imgui.IsItemClickedV(imgui.MouseButtonRight)
			if imgui.IsItemFocused() && imgui.Shortcut(imgui.KeyChord(imgui.ModCtrl|imgui.KeyC)) {
				copied = true
			}
			if imutils.StickyActivate(copied, 1) {
				imgui.SetItemTooltip(fmt.Sprintf("%v Copied '%v'", fnt.I.Check, x))
			} else {
				var tt strings.Builder
				if name, ok := a.gameData.Hashes[x]; ok {
					fmt.Fprintf(&tt, "Archive: %v, hash=%v\n", name, x)
				} else {
					fmt.Fprintf(&tt, "Archive: hash=%v\n", x)
				}
				if armorSet, ok := a.gameData.ArmorSets[x]; ok {
					fmt.Fprintf(&tt, "Armor set: %v\n", armorSet.Name)
				}
				fmt.Fprintf(&tt, "Contains %v files\n", len(a.gameData.DataDir.Archives[x]))
				fmt.Fprintf(&tt, "%v Left-click or Space to select/deselect\n", fnt.I.LeftClick)
				fmt.Fprintf(&tt, "%v Right-click or Ctrl+C to copy name hash to clipboard\n", fnt.I.ContentCopy)
				imgui.SetItemTooltip(tt.String())
			}
			if copied {
				imgui.SetClipboardText(x.String())
			}
		},
	) {
		a.gameData.UpdateSearchQuery(a.gameFileSearchQuery, a.selectedGameFileTypes, a.selectedArchives)
		a.allSelectedForExport = a.calcAllSelectedForExport()
		a.scrollToSelectedFile = true
	}
}

func (a *guiApp) drawExportWindow() {
	if imgui.Begin(fnt.I.FileExport + " Export") {
		prefsChanged := false
		imgui.BeginDisabledV(a.gameDataExport != nil)
		imgui.BeginDisabledV(a.preferences.ExportOutputDir == a.defaultPreferences.ExportOutputDir)
		if imgui.Button(fnt.I.Undo) {
			a.preferences.ExportOutputDir = a.defaultPreferences.ExportOutputDir
			prefsChanged = true
		}
		imgui.SetItemTooltip("Reset")
		imgui.EndDisabled()
		imgui.SameLine()
		if imutils.FilePicker("Output directory", &a.preferences.ExportOutputDir, true) {
			prefsChanged = true
		}
		imgui.EndDisabled()

		if imgui.Checkbox(fnt.I.Notifications+" Notify when done", &a.preferences.ExportNotifyWhenDone) {
			prefsChanged = true
		}

		if prefsChanged {
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.showErrorPopup(err)
			}
		}

		imgui.Separator()

		{
			imgui.PushIDStr("Open/close extractor logs")
			var numErrsWarnsStr string
			if a.logger.NumErrs() > 0 || a.logger.NumWarns() > 0 {
				var items []string
				if a.logger.NumErrs() > 0 {
					items = append(items, fmt.Sprintf("%v %v", a.logger.NumErrs(), fnt.I.Error))
				}
				if a.logger.NumWarns() > 0 {
					items = append(items, fmt.Sprintf("%v %v", a.logger.NumWarns(), fnt.I.Warning))
				}
				numErrsWarnsStr = fmt.Sprintf(" (%v)", strings.Join(items, ","))
			}
			var label string
			if a.isLogsOpen {
				label = fmt.Sprintf("%v Close extractor logs%v %v", fnt.I.List, numErrsWarnsStr, fnt.I.Close)
			} else {
				label = fmt.Sprintf("%v Open extractor logs%v %v", fnt.I.List, numErrsWarnsStr, fnt.I.OpenInNew)
			}
			if imgui.ButtonV(label, imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
				a.isLogsOpen = !a.isLogsOpen
			}
			imgui.PopID()
		}

		if imgui.ButtonV(fnt.I.FolderOpen+" Open output folder", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
			_ = os.MkdirAll(a.preferences.ExportOutputDir, os.ModePerm)
			open.Start(a.preferences.ExportOutputDir)
		}

		imgui.Separator()

		if a.gameDataExport == nil {
			imgui.PushIDStr("Begin export button")
			imgui.BeginDisabledV(len(a.filesSelectedForExport) == 0 || a.gameData == nil)
			label := fmt.Sprintf("%v Begin export (%v)", fnt.I.FileExport, len(a.filesSelectedForExport))
			if imgui.ButtonV(label, imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) && a.gameData != nil {
				a.logger.Reset()
				a.gameDataExport = a.gameData.GoExport(
					a.ctx,
					slices.SortedFunc(maps.Keys(a.filesSelectedForExport), (stingray.FileID).Cmp),
					a.preferences.ExportOutputDir,
					a.extractorConfig,
					a.runner,
					slices.SortedFunc(maps.Keys(a.selectedArchives), (stingray.Hash).Cmp),
					a.logger,
					a.preferences.AllowVideoMP4Export,
				)
			}
			if a.gameData == nil {
				imgui.SetItemTooltip("Game data not loaded")
			} else if len(a.filesSelectedForExport) == 0 {
				imgui.SetItemTooltip("Nothing selected for export")
			}
			imgui.EndDisabled()
			imgui.PopID()
		} else {
			if a.gameDataExport.Done {
				if !a.gameDataExport.Canceled && a.preferences.ExportNotifyWhenDone {
					pluralS := ""
					if a.gameDataExport.NumFiles != 1 {
						pluralS = "s"
					}
					var text string
					if !a.logger.HaveFatalErr() {
						text = fmt.Sprintf("Filediver has finished exporting %v file%v", a.gameDataExport.NumFiles, pluralS)
					} else {
						text = "An internal error occurred during exporting. Please create an issue on GitHub."
					}
					if a.logger.NumErrs() > 0 || a.logger.NumWarns() > 0 {
						text += "\n"
						text += fmt.Sprintf("Errors: %v, Warnings: %v", a.logger.NumErrs(), a.logger.NumWarns())
						text += "\nSee logs."
					}
					if a.logger.NumErrs() > 0 {
						a.isLogsOpen = true
					}
					zenity.Notify(text,
						zenity.Title("Finished exporting"),
						zenity.InfoIcon,
					)
				}
				a.gameDataExport = nil
			} else {
				imgui.ProgressBarV(
					float32(a.gameDataExport.CurrentFileIndex)/float32(a.gameDataExport.NumFiles),
					imgui.NewVec2(-math.SmallestNonzeroFloat32, 0),
					fmt.Sprintf("%v/%v", a.gameDataExport.CurrentFileIndex+1, a.gameDataExport.NumFiles),
				)
				imutils.Textf("%v", a.gameDataExport.CurrentFileName)
				if imgui.ButtonV(fnt.I.Cancel+" Cancel export", imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
					a.gameDataExport.Cancel()
				}
			}
		}
	}
	imgui.End()
}

func (a *guiApp) drawExtractorConfigWindow() {
	if imgui.Begin(fnt.I.SettingsApplications + " Extractor config") {
		prevExtrCfg := a.extractorConfig
		if widgets.ConfigEditor(&a.extractorConfig, &a.extractorConfigShowAdvanced, &a.extractorConfigSearchQuery) {
			if a.extractorConfig.Gamedir != prevExtrCfg.Gamedir {
				a.gameData = nil
				a.gameDataLoad.GoLoadGameData(a.ctx, a.extractorConfig.Gamedir, a.cacheDir)
			}
			if a.extractorConfig.Planet.Name != prevExtrCfg.Planet.Name || a.extractorConfig.Planet.City != prevExtrCfg.Planet.City {
				a.gameData.UpdateAssetOverrides(a.extractorConfig.Planet.Name, a.extractorConfig.Planet.City)
			}
			if a.extractorConfig != prevExtrCfg {
				if err := a.extractorConfig.Save(a.extractorConfigPath); err != nil {
					a.showErrorPopup(err)
				}
			}
		}
	}
	imgui.End()
}

func (a *guiApp) drawLogWindow() {
	if !a.isLogsOpen {
		return
	}

	imutils.SetNextWindowPosCenter()
	imgui.SetNextWindowSizeV(imutils.SVec2(350, 350), imgui.CondOnce)
	if imgui.BeginV("Extractor logs", &a.isLogsOpen, 0) {
		avail := imgui.ContentRegionAvail()
		avail.Y -= imgui.FrameHeightWithSpacing()
		imgui.SetNextWindowSize(avail)
		if imgui.BeginChildStr("Log view") {
			LogView(a.logger)
		}
		imgui.EndChild()

		ctx := imgui.CurrentContext()
		btnLabel := fnt.I.ContentCopy + " Copy all to clipboard"
		btnID := imgui.IDStr(btnLabel)
		if imgui.ButtonV(btnLabel, imgui.NewVec2(-math.SmallestNonzeroFloat32, 0)) {
			imgui.SetClipboardText(a.logger.String())
		}
		if ctx.LastActiveId() == btnID && ctx.LastActiveIdTimer() < 1 {
			imgui.SetItemTooltip(fnt.I.Check + " Copied")
		}
	}
	imgui.End()
}

func (a *guiApp) drawPreviewWindow(state *imgui_wrapper.State) {
	if imgui.Begin(fnt.I.Preview + " Preview") {
		if a.preview != nil {
			defer func() {
				if a.runUnitPreviewLoadingTest {
					if a.preview.Err() != nil && a.unitTestCooldown%5 == 0 && a.unitTestIdx < len(a.allUnits) {
						a.unitTestErrors[a.allUnits[a.unitTestIdx]] = a.preview.Err()
						fmt.Printf("[error] %v\n", a.preview.Err())
						a.unitTestErrorsCopied = false
					}
					if err := recover(); err != nil {
						a.unitTestErrors[a.allUnits[a.unitTestIdx]] = fmt.Errorf("%v", err)
						fmt.Printf("[error] %v\nstack trace: %s\n", err, debug.Stack())
						a.preview.LoadFile(a.ctx, stingray.FileID{}, 0, stingray.FileID{}, nil)
						a.runUnitPreviewLoadingTest = false
					} else if a.unitTestIdx < len(a.allUnits) && a.unitTestCooldown%5 == 0 {
						a.unitTestIdx = a.unitTestIdx + 1
					} else if a.unitTestCooldown%5 == 0 {
						a.runUnitPreviewLoadingTest = false
						a.preview.LoadFile(a.ctx, stingray.FileID{}, 0, stingray.FileID{}, nil)
					}
				}
			}()
			if a.runUnitPreviewLoadingTest && a.unitTestIdx >= len(a.allUnits) {
				a.runUnitPreviewLoadingTest = false
			}
			if a.runUnitPreviewLoadingTest && a.unitTestCooldown%5 == 0 && a.unitTestIdx < len(a.allUnits) {
				fmt.Printf("Loading %v.unit\n", a.gameData.LookupHash(a.allUnits[a.unitTestIdx]))
				a.preview.LoadFile(a.ctx, stingray.NewFileID(a.allUnits[a.unitTestIdx], stingray.Sum("unit")), a.preferences.PreviewVideoVerticalResolution, a.gameData.ColorGrading, a.gameData.EntityVarMapping)
			}
			if a.runUnitPreviewLoadingTest {
				a.unitTestCooldown = a.unitTestCooldown + 1
			}
			if !a.preview.Draw("Preview") {
				active := a.preview.ActiveID()
				imgui.PushTextWrapPos()
				if active.Name.Value == 0 {
					imgui.TextUnformatted("Nothing selected to preview. Select an item from the Browser.")
				} else if a.gameData != nil {
					imutils.Textf("Cannot preview type %v.", a.gameData.LookupHash(active.Type))
				}
			}
			if a.preview.NeedCJKFont() && !state.LoadCJKFonts {
				state.LoadCJKFonts = true
			}
		} else {
			imgui.PushTextWrapPos()
			imgui.TextUnformatted("Loading game data...")
		}
	}
	imgui.End()
}

func (a *guiApp) drawMetadataWindow() {
	if imgui.Begin(fnt.I.Tag + " Metadata") {
		if a.gameData != nil && a.preview != nil && a.preview.ActiveID() != (stingray.FileID{}) {
			widgets.FileMetadata(a.gameData.Metadata[a.preview.ActiveID()], a.gameData.LookupHash, a.gameData.LookupThinHash)
		} else {
			imgui.PushTextWrapPos()
			imgui.TextUnformatted("No file selected")
			imgui.PopTextWrapPos()
		}
	}
	imgui.End()
}

func (a *guiApp) drawSettingsWindow() {
	if a.gameData == nil || a.preview == nil {
		return
	}
	a.preview.DrawSettings()
}

func (a *guiApp) drawCheckForUpdatesPopup(state *imgui_wrapper.State) {
	a.checkUpdatesLock.Lock()
	if a.checkUpdatesOnStartupBGDone && !a.checkUpdatesOnStartupFGDone {
		if a.checkUpdatesErr == nil && a.checkUpdatesNewVersion != version {
			a.popupManager.Open["Check for updates"] = true
		}
		a.checkUpdatesOnStartupFGDone = true
	}
	a.checkUpdatesLock.Unlock()

	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Restart for update to take effect", func(close func()) {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("Update completed.")
		imgui.TextUnformatted("Restart Filediver for the changes to take effect.")
		if imgui.ButtonV("Self-Restart Now", imutils.SVec2(150, 0)) {
			autoUpdateSt := a.autoUpdateEx.Poll()
			if autoUpdateSt.Done {
				newExePath := autoUpdateSt.Res["exe"].(string)
				if err := execDetached(newExePath); err == nil {
					state.WindowShouldClose = true
				} else {
					a.showErrorPopup(err)
				}
			}
		}
		imgui.SameLine()
		if imgui.ButtonV("Restart Later", imutils.SVec2(150, 0)) {
			close()
		}
		imgui.PopTextWrapPos()
	}, imgui.WindowFlagsAlwaysAutoResize, true)

	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Check for updates", func(close func()) {
		a.checkUpdatesLock.Lock()
		if a.checkUpdatesErr == nil {
			if a.checkingForUpdates {
				imgui.ProgressBarV(-1*float32(imgui.Time()), imutils.SVec2(250, 0), "Checking for updates")
			} else if a.checkUpdatesNewVersion == version {
				imutils.Textcf(imgui.NewVec4(0, 0.7, 0, 1), fnt.I.Check+"Up-to-date (%v)", PrettyVersion())
			} else {
				imutils.Textcf(imgui.NewVec4(0.8, 0.8, 0, 1), fnt.I.Exclamation+"New version available: %v", a.checkUpdatesNewVersion)
				imgui.TextLinkOpenURLV(fnt.I.OpenInBrowser+" Download from Browser", a.checkUpdatesDownloadURL)
				autoUpdateSt := a.autoUpdateEx.Poll()
				if autoUpdateSt.Done {
					if autoUpdateSt.Err != nil && !errors.Is(autoUpdateSt.Err, context.Canceled) {
						imutils.TextError(autoUpdateSt.Err)
					}
					if autoUpdateSt.JustFinished {
						if autoUpdateSt.Err == nil {
							a.popupManager.Open["Restart for update to take effect"] = true
							a.popupManager.Open["Check for updates"] = false
						}
					}
					if imgui.ButtonV(fnt.I.Download+" Self-Update", imutils.SVec2(250, 0)) {
						a.autoUpdateEx = selfUpdateTask.Go(a.ctx, map[string]any{
							"url":            a.checkUpdatesDownloadURL,
							"oldExeInfoPath": filepath.Join(a.downloadsDir, "old_executable"),
						})
					}
				} else {
					widgets.DrawTask(fnt.I.Update+" Updating", autoUpdateSt)
					if imgui.ButtonV(fnt.I.Cancel+" Cancel", imutils.SVec2(250, 0)) {
						a.autoUpdateEx.Cancel()
					}
				}
			}
		} else {
			imutils.TextError(a.checkUpdatesErr)
		}
		a.checkUpdatesLock.Unlock()
		imgui.Separator()
		if imgui.ButtonV("Close", imutils.SVec2(250, 0)) {
			close()
		}
	}, imgui.WindowFlagsAlwaysAutoResize, true)
}

func (a *guiApp) drawWelcomePopup() {
	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Welcome to Filediver GUI", func(close func()) {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("Filediver GUI is still work-in-progress.")
		imgui.TextUnformatted("If you encounter any bugs, please create an issue on the project's GitHub page.")
		imgui.Separator()
		imgui.TextLinkOpenURLV("Filediver Issues", "https://github.com/xypwn/filediver/issues")
		imgui.Separator()
		if imgui.ButtonV("OK", imutils.SVec2(300, 0)) {
			close()
		}
	}, imgui.WindowFlagsAlwaysAutoResize, true)
}

func (a *guiApp) drawUnitPreviewTestPopup() {
	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Running Unit Preview Load Test", func(close func()) {
		buttonLabel := "Cancel"
		imgui.PushTextWrapPos()
		if a.unitTestIdx < len(a.allUnits) {
			imutils.Textf("[%v/%v] Previewing %v.unit", a.unitTestIdx+1, len(a.allUnits), filepath.Base(a.gameData.LookupHash(a.allUnits[a.unitTestIdx])))
		} else {
			imutils.Textf("[%v/%v] Done", a.unitTestIdx, len(a.allUnits))
		}
		imgui.ProgressBar(float32(a.unitTestIdx+1) / float32(len(a.allUnits)))
		errorFiles := slices.SortedFunc(maps.Keys(a.unitTestErrors), stingray.Hash.Cmp)
		if len(a.unitTestErrors) > 0 {
			imgui.Separator()
			if imgui.Button("Copy Errors") {
				builder := strings.Builder{}
				for _, file := range errorFiles {
					builder.WriteString(fmt.Sprintf("%v.unit: %v\n", a.gameData.LookupHash(file), a.unitTestErrors[file]))
				}
				imgui.SetClipboardText(builder.String())
				a.unitTestErrorsCopied = true
			}
			if a.unitTestErrorsCopied {
				imgui.SetItemTooltip("Copied!")
			}
		}
		for _, file := range errorFiles {
			imutils.TextError(fmt.Errorf("%v.unit: %v", filepath.Base(a.gameData.LookupHash(file)), a.unitTestErrors[file]))
		}
		imgui.Separator()
		if !a.runUnitPreviewLoadingTest {
			buttonLabel = "Close"
		}
		if imgui.ButtonV(buttonLabel, imutils.SVec2(300, 0)) {
			a.runUnitPreviewLoadingTest = false
			close()
		}
	}, imgui.WindowFlagsAlwaysAutoResize, false)
}

func (a *guiApp) drawExtensionsWarningPopup() {
	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Missing or out of date extensions", func(close func()) {
		imgui.PushTextWrapPos()
		imgui.TextUnformatted("The following recommended extensions are missing or out of date:")
		if !a.ffmpegExtensionWidget.HaveRequestedVersion() {
			imgui.TextWrapped("FFmpeg")
			imgui.Indent()
			imgui.TextWrapped(ffmpegFeatures)
			imgui.Unindent()
		}
		if !a.scriptsDistExtensionWidget.HaveRequestedVersion() {
			imgui.TextWrapped("ScriptsDist")
			imgui.Indent()
			imgui.TextWrapped(scriptsDistFeatures)
			imgui.Unindent()
		}
		imgui.TextUnformatted("You can download these extensions by clicking \"Manage extensions\", or by going to Settings->Extensions.")
		imgui.Separator()
		if imgui.ButtonV("Close", imutils.SVec2(100, 0)) {
			close()
		}
		imgui.SameLine()
		if imgui.ButtonV("Manage extensions", imutils.SVec2(120, 0)) {
			close()
			a.popupManager.Open["Extensions"] = true
		}
	}, imgui.WindowFlagsAlwaysAutoResize, true)
}

func (a *guiApp) drawExtensionsPopup() {
	imutils.SetNextWindowPosCenter()
	if a.popupManager.Popup("Extensions", func(close func()) {
		a.ffmpegExtensionWidget.DrawAndUpdate("FFmpeg", ffmpegFeatures)
		imgui.Separator()
		a.scriptsDistExtensionWidget.DrawAndUpdate("ScriptsDist", scriptsDistFeatures)
		imgui.Separator()
		if imgui.ButtonV(fnt.I.FolderOpen+" Open extensions folder", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			_ = os.MkdirAll(a.downloadsDir, os.ModePerm)
			if err := open.Start(a.downloadsDir); err != nil {
				a.showErrorPopup(err)
			}
		}
		imgui.Separator()
		if imgui.ButtonV("Close", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			close()
		}
	}, imgui.WindowFlagsAlwaysAutoResize, true).Closed {
		a.redetectRunnerProgs()
	}
}

func (a *guiApp) drawPreferencesPopup(state *imgui_wrapper.State) {
	// Bink2 info popup
	bink2PopupBody := func() {
		imutils.Textf("The patched FFmpeg version's bink2 video support has\nbugs and produces video artifacts.")
		imutils.Textf("To get a clean video, export as bk2 and convert the resulting\nfile using RAD Video Tools.")
		imgui.Bullet()
		imgui.TextLinkOpenURLV("RAD Video Tools Download", "https://www.radgametools.com/bnkdown.htm")
	}

	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("MP4 video export info", func(close func()) {
		bink2PopupBody()
		imgui.Separator()
		if imgui.ButtonV("OK", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			close()
		}
	}, 0, false)

	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Allow video export as MP4", func(close func()) {
		bink2PopupBody()
		imgui.Separator()
		imutils.CenterAlignButtons("Allow anyway", "Cancel")
		if imgui.ButtonV("Allow anyway", imgui.NewVec2(0, 0)) {
			a.preferences.AllowVideoMP4Export = true
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.showErrorPopup(err)
			}
			close()
		}
		imgui.SameLine()
		if imgui.ButtonV("Cancel", imgui.NewVec2(0, 0)) {
			close()
		}
	}, 0, false)

	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Preferences", func(close func()) {
		prevPrefs := a.preferences
		imutils.ComboChoice(
			"GUI Scale",
			&a.preferences.GUIScale,
			[]float32{0.5, 0.75, 1.0, 1.25, 1.5, 1.75, 2, 2.25, 2.5, 2.75, 3},
		)
		imutils.ComboChoice(
			"Target FPS",
			&a.preferences.TargetFPS,
			[]float64{15, 30, 60, 75, 90, 120, 144, 165, 244, 300},
		)
		imutils.ComboChoiceAny(
			"Video Preview Resolution",
			&a.preferences.PreviewVideoVerticalResolution,
			[]int{160, 240, 360, 480, 720, 1080, 1440, 2160},
			func(a, b int) bool { return a == b },
			func(x int) string { return fmt.Sprintf("%vp", x) },
		)
		imgui.SetItemTooltip(fnt.I.Info + ` The preview player isn't very well optimized, so higher
resolutions may cause low frame rates and poor responsiveness.`)
		imgui.Checkbox("Check for updates on start", &a.preferences.AutoCheckForUpdates)
		if runtime.GOOS == "windows" {
			// TODO(darwin): Add ffmpeg Linux builds so this can also be enabled on Linux
			imgui.SetItemTooltip(fnt.I.Info + " The patched FFmpeg version's bink2 video support has bugs and produces video artifacts.")
			mp4ExportCheckboxEnabled := a.preferences.AllowVideoMP4Export
			if imgui.Checkbox("Allow video export as MP4 "+fnt.I.Warning, &mp4ExportCheckboxEnabled) {
				if mp4ExportCheckboxEnabled {
					a.popupManager.Open["Allow video export as MP4"] = true
				} else {
					a.preferences.AllowVideoMP4Export = false
				}
			}
			if imgui.IsItemClickedV(imgui.MouseButtonRight) {
				a.popupManager.Open["MP4 video export info"] = true
			}
			imgui.SetItemTooltip(fnt.I.Warning + " FFmpeg produces video artifacts (right-click for more info)")
		}

		imgui.BeginDisabledV(a.preferences == a.defaultPreferences)
		if imgui.ButtonV(fnt.I.Undo+" Reset all preferences", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			a.preferences = a.defaultPreferences
		}
		imgui.SetItemTooltip("Reset all preferences\nThis includes export output settings (but not extractor settings)")
		imgui.EndDisabled()

		if a.preferences != prevPrefs {
			state.GUIScale = a.preferences.GUIScale
			state.FrameRate = a.preferences.TargetFPS
			if err := a.preferences.Save(a.preferencesPath); err != nil {
				a.showErrorPopup(err)
			}
		}

		imgui.Separator()
		if imgui.ButtonV(fnt.I.FolderOpen+" Open preferences folder", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			dir := filepath.Dir(a.preferencesPath)
			_ = os.MkdirAll(dir, os.ModePerm)
			if err := open.Start(dir); err != nil {
				a.showErrorPopup(err)
			}
		}
		if imgui.ButtonV(fnt.I.ReopenWindow+" Reset dock layout", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			a.resetDockLayout = true
		}
		imgui.Separator()
		if imgui.ButtonV("Close", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			close()
		}
	}, imgui.WindowFlagsAlwaysAutoResize, true)
}

func (a *guiApp) drawAboutPopup() {
	viewport := imgui.MainViewport()

	imgui.SetNextWindowSizeV(imutils.SVec2(400, 350), imgui.CondOnce)
	imgui.SetNextWindowSizeConstraints(imutils.SVec2(250, 170), viewport.Size())
	imutils.SetNextWindowPosCenter()
	a.popupManager.Popup("Info", func(close func()) {
		imutils.PushFontScale(1.3)
		imgui.TextUnformatted("Filediver GUI")
		imgui.SameLine()
		imgui.TextLinkOpenURLV("(GitHub)", "https://github.com/xypwn/filediver")
		if a.iconImage != nil {
			if a.icon == nil {
				var err error
				a.icon, err = imutils.NewImage(a.iconImage)
				if err != nil {
					a.iconImage = nil // got invalid image => don't try to create again
				}
			}
			imgui.Image(a.icon.TextureRef, imutils.SVec2(64, 64))
		}
		imutils.PopFontScale()
		imgui.TextUnformatted(util.PrettyTitleCase(PrettyVersion()))
		drawLicense := func(heading, body string) {
			if imgui.CollapsingHeaderBoolPtr(heading, nil) {
				imgui.PushTextWrapPos()
				imgui.PushFont(imgui_wrapper.FontMono(), 0)
				imgui.TextUnformatted(body)
				imgui.PopFont()
				imgui.PopTextWrapPos()
			}
		}
		imgui.Separator()
		imutils.PushFontScale(1.3)
		imgui.TextUnformatted("Resources")
		imutils.PopFontScale()
		imgui.TextLinkOpenURLV(fnt.I.Article+" Filediver Wiki", "https://github.com/xypwn/filediver/wiki")
		imgui.TextLinkOpenURLV(fnt.I.CollectionsBookmark+" HD2 Archive Labeling", "https://docs.google.com/spreadsheets/d/1oQys_OI5DWou4GeRE3mW56j7BIi4M7KftBIPAl1ULFw")
		imgui.TextLinkOpenURLV(fnt.I.Forum+" HD2 Archive Discord", "https://discord.gg/y7P38h2B9Q")
		imgui.Separator()
		imutils.PushFontScale(1.3)
		imgui.TextUnformatted("Licenses")
		imutils.PopFontScale()
		drawLicense("Filediver", license)
		imgui.Separator()
		if imgui.CollapsingHeaderBoolPtr("Fonts", nil) {
			imgui.Indent()
			drawLicense("Noto", fnt.TextFontLicense)
			drawLicense("Material Symbols", fnt.IconFontLicense)
			imgui.Unindent()
		}
		imgui.Separator()
		if imgui.ButtonV("Close", imgui.NewVec2(imgui.ContentRegionAvail().X, 0)) {
			close()
		}
	}, imgui.WindowFlagsNoMove, true)
}

func detectAndMaybeDeleteLegacyExtensions(downloadsDir string) error {
	dlDir, err := os.ReadDir(downloadsDir)
	if err != nil {
		return err
	}

	var toDelete []string
	for _, ent := range dlDir {
		ext := filepath.Ext(ent.Name())
		if ext != "" && ext != ".complete" && ext != ".tmp" {
			continue
		}
		name := strings.TrimSuffix(ent.Name(), ext)
		_, err := strconv.Atoi(name)
		if err == nil {
			toDelete = append(toDelete, filepath.Join(downloadsDir, ent.Name()))
		}
	}
	if len(toDelete) == 0 {
		return nil
	}

	if zenity.Question(
		fmt.Sprintf(
			"Delete unneeded legacy extensions?\nThe following files will be deleted:\n%v",
			strings.Join(toDelete, "\n"),
		),
		zenity.Title("Legacy extensions detected"),
	) == nil {
		for _, path := range toDelete {
			if err := os.RemoveAll(path); err != nil {
				return err
			}
		}
	}

	return nil
}

func getNewestVersion() (newVersion, downloadURL string, err error) {
	asset := github.ReleaseAsset{
		Repository: github.Repository{
			User: "xypwn",
			Repo: "filediver",
		},
	}
	if runtime.GOOS == "windows" {
		asset.Filename = "filediver-gui-windows.exe"
	} else {
		asset.Filename = "filediver-gui-linux"
	}
	info, err := asset.FetchInfo("")
	if err != nil {
		return "", "", err
	}
	return info.ResolvedVersion, info.DownloadUrl, nil
}

func randomHexString(nBytes int) string {
	b := make([]byte, nBytes)
	crand.Read(b)
	return hex.EncodeToString(b)
}

func main() {
	// TODO: Deduplicate this section with filediver-cli.
	if version == "" || version == "v0.0.0" {
		fmt.Println("== Development Version Detected ==")
		if os.Getenv("FILEDIVER_BLENDER_IMPORTER_COMMAND") == "" {
			fmt.Println(`To use blender importer, EITHER:
 - use 'go run -ldflags "-X main.version=v0.0.0" ./cmd/filediver-gui' (replace v0.0.0 with a real version)
 - set FILEDIVER_BLENDER_IMPORTER_COMMAND to a custom command (e.g. uv run scripts/hd2_accurate_blender_importer.py)`)
		}
	}

	clipboardOk := clipboard.Init() == nil

	onError := func(err error) {
		fmt.Println("Error:", err)

		text := "Error: " + err.Error()
		if clipboardOk {
			clipboard.Write(clipboard.FmtText, []byte(text))
			text += "\n\n(error copied to clipboard)"
		}
		zenity.Info(text,
			zenity.Title("Internal Filediver error"),
			zenity.ErrorIcon,
		)
	}

	defer func() {
		if err := recover(); err != nil {
			onError(fmt.Errorf("panic: %v\nstack trace: %s", err, debug.Stack()))
		}
	}()

	app := newGUIApp(onError)
	defer app.Delete()
	if err := imgui_wrapper.Main("Filediver GUI", imgui_wrapper.Options{
		WindowSize:     imgui.NewVec2(800, 700),
		WindowMinSize:  imgui.NewVec2(250, 150),
		OnInitWindow:   app.onInitWindow,
		OnPreDraw:      app.onPreDraw,
		OnDraw:         app.onDraw,
		GLDebugContext: true,
		Icons: []image.Image{
			appicons.Icon128Img(),
			appicons.Icon64Img(),
			appicons.Icon48Img(),
			appicons.Icon32Img(),
			appicons.Icon24Img(),
			appicons.Icon16Img(),
		},
		IniFilename: filepath.Join(xdg.DataHome, "filediver", "dearimgui.ini"),
	}); err != nil {
		onError(err)
		return
	}
}
