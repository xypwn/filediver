package main

import (
	"bytes"
	"context"
	_ "embed"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"os/signal"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"runtime/pprof"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	//"github.com/davecgh/go-spew/spew"

	"github.com/adrg/xdg"
	"github.com/hellflame/argparse"
	"github.com/jwalton/go-supportscolor"
	"github.com/mattn/go-shellwords"
	"github.com/qmuntal/gltf"

	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/app/extensions"
	"github.com/xypwn/filediver/app/selfupdate"
	"github.com/xypwn/filediver/exec"
	"github.com/xypwn/filediver/extractor/blend_helper"
	"github.com/xypwn/filediver/extractor/single_glb_helper"
	"github.com/xypwn/filediver/github"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/animation"
	"github.com/xypwn/filediver/stingray/entity"
	"github.com/xypwn/filediver/stingray/level"
	"github.com/xypwn/filediver/stingray/shading_environment"
	"github.com/xypwn/filediver/stingray/state_machine"
	stingray_strings "github.com/xypwn/filediver/stingray/strings"
	"github.com/xypwn/filediver/stingray/unit"
	"github.com/xypwn/filediver/util"
)

// Aliases available in -T option.
var typeAliases = map[string][]string{
	"audio_stream":  {"wwise_stream"},
	"audio_bank":    {"wwise_bank"},
	"video":         {"bik"},
	"model":         {"unit", "geometry_group"},
	"text":          {"strings", "package", "bones"},
	"image":         {"texture"},
	"animation_set": {"state_machine"},
}

func main() {
	prt := app.NewConsolePrinter(
		supportscolor.Stderr().SupportsColor,
		os.Stderr,
		os.Stderr,
	)

	// CLI options
	var optUpdate *string
	var optList *bool
	var optListArchives *bool
	var optListFormat *string
	var optThinToFind *string
	var optOutDir *string
	var optInclGlob *string
	var optExclGlob *string
	var optInclOnlyTypes *string
	var optInclArchives *string
	var optInclTriads *string
	var optStringsLanguage *string
	var optMetadataFilter *string
	var optKnownHashesPath *string
	var optThinHashListMode *string
	var optHelpMetadata *bool
	// Config common to CLI and GUI
	cfg := appconfig.Config{}

	if _, dontExit, err := cliHandleArgs(&cfg, func(argp *argparse.Parser) {
		optUpdate = argp.String("u", "update", &argparse.Option{
			Help:    `extensions: download/install all extensions, self: auto-update Filediver CLI, ffmpeg/scripts: install only selected extension`,
			Choices: []any{"extensions", "self", "ffmpeg", "scripts"},
		})
		optList = argp.Flag("l", "list", &argparse.Option{
			Help: "list files without extracting anything; format: known_name.known_type, name_hash.type_hash <- archives...",
		})
		optListArchives = argp.Flag("la", "list-archives", &argparse.Option{
			Help: "list archives without extracting anything",
		})
		optListFormat = argp.String("lf", "list-format", &argparse.Option{
			Help: "list files without extracting anything, with custom format string: %N = known name, %T = known type, %n = name hash, %t = type hash",
		})
		optThinToFind = argp.String("f", "find-thin", &argparse.Option{
			Help: "search for given thinhash (bone or material) name and print the file(s) containing it, then exit",
		})
		optOutDir = argp.String("o", "out", &argparse.Option{
			Default: "extracted",
			Help:    "output directory",
		})
		optInclGlob = argp.String("i", "include", &argparse.Option{
			Help: "select only matching files (glob syntax)",
		})
		optExclGlob = argp.String("x", "exclude", &argparse.Option{
			Help: "exclude matching files from selection (glob syntax, can be mixed with --include)",
		})
		var typeAliasStrs []string
		for _, t := range slices.Sorted(maps.Keys(typeAliases)) {
			typeAliasStrs = append(typeAliasStrs,
				t+"->"+strings.Join(typeAliases[t], ","),
			)
		}
		optInclOnlyTypes = argp.String("T", "types", &argparse.Option{
			Default: "all",
			Help:    "only include comma-separated type name(s) (aliases: " + strings.Join(typeAliasStrs, "; ") + ")",
		})
		optInclArchives = argp.String("a", "archives", &argparse.Option{
			Help: "include comma-separated archive name(s) as found in game data directory, e.g. 0x9ba626afa44a3aa3",
		})
		optInclTriads = argp.String("t", "triads", &argparse.Option{ // value is automatically copied to optInclArchives after some checks
			Help: "deprecated alias for --archives",
		})
		langs := make([]any, len(stingray_strings.LanguageFriendlyNames))
		for i := range langs {
			langs[i] = stingray_strings.LanguageFriendlyNames[i]
		}
		optStringsLanguage = argp.String("s", "strings-language", &argparse.Option{
			Default: "English (US)",
			Choices: langs,
			Help:    "Language to use when exporting names and descriptions",
		})
		optMetadataFilter = argp.String("m", "filter-metadata", &argparse.Option{
			Help: `metadata search filter (see --help-metadata)`,
		})
		optKnownHashesPath = argp.String("", "hashes-file", &argparse.Option{
			Help: "path to a text file containing known file and type names, will use built-in hash list if none is given",
		})
		optThinHashListMode = argp.String("b", "list-thins", &argparse.Option{
			Default: "none",
			Choices: []any{"none", "unknown", "known", "bone", "light", "material", "beat", "event", "animation_variable", "entity", "shading_environment", "level", "all"},
			Help:    "if not none, list [option] thin hashes referenced in included file types, then exit"},
		)
		optHelpMetadata = argp.Flag("", "help-metadata", &argparse.Option{
			Help: `show metadata filter syntax help`,
		})
	}); err != nil {
		log.Fatal(err)
	} else if !dontExit {
		os.Exit(0)
	} else if *optHelpMetadata {
		fmt.Println(`Example:
  filediver -T texture --filter-metadata "width == 512 && height == 1024 && format == 'BC1UNorm'"
  (extracts all textures with width 512, height 1024 and BC1UNorm image format [mostly cape textures])

Syntax:
  - expr-lang (see https://expr-lang.org)
  - hashes must be passed as strings
  - value name casing is ignored
  - casing is ignored when checking if strings are equal

Options:`)
		typ := reflect.TypeFor[app.FileMetadata]()
		tabw := tabwriter.NewWriter(os.Stdout, 0, 0, 2, ' ', 0)
		fmt.Fprintf(tabw, "  =Name=\t=Type=\t=Description=\n")
		for i := range typ.NumField() {
			field := typ.Field(i)
			if field.Tag.Get("meta") == "true" {
				continue
			}
			var exampleStr string
			if example, ok := field.Tag.Lookup("example"); ok {
				exampleStr = fmt.Sprintf(" (e.g. %s)", example)
			}
			fmt.Fprintf(tabw, "  %s\t%s\t%s%s\n", field.Name, app.FileMetadataTypeName(field.Name), field.Tag.Get("help"), exampleStr)
		}
		tabw.Flush()
		os.Exit(0)
	} else if *optInclGlob == "" && *optInclArchives == "" && *optInclTriads == "" && *optMetadataFilter == "" && *optUpdate == "" {
		fmt.Println("\nExpected some specifier of which files to extract/list/search (--include, --archives or --filter-metadata).\nIf you wish to select all files, just pass -i \"*\".\nSee --help for help page")
		os.Exit(1)
	}

	if *optInclTriads != "" {
		if *optInclArchives != "" {
			prt.Fatalf("Cannot use --triads/-t and --archives/-a at the same time")
		}
		prt.Warnf("--triads/-t is deprecated; use --archives/-a instead")
		*optInclArchives = *optInclTriads
	}

	if value, ok := os.LookupEnv("FILEDIVER_CPU_PROFILE"); ok && value != "" && value != "0" {
		f, err := os.Create(value)
		if err != nil {
			prt.Fatalf("%v", err)
		}
		if err := pprof.StartCPUProfile(f); err != nil {
			prt.Fatalf("%v", err)
		}
		defer pprof.StopCPUProfile()
	}

	// TODO: Deduplicate this section with filediver-gui.
	if version == "" || version == "v0.0.0" {
		fmt.Println("== Development Version Detected ==")
		if os.Getenv("FILEDIVER_BLENDER_IMPORTER_COMMAND") == "" {
			fmt.Println(`To use blender importer:
 - set FILEDIVER_BLENDER_IMPORTER_COMMAND to a custom command (e.g. uv run scripts/hd2_accurate_blender_importer.py)`)
		}
	}

	prt.Infof("Filediver %s", PrettyVersion())

	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigs
		cancel()
	}()

	dataHome := filepath.Join(xdg.DataHome, "filediver")
	prt.Infof("Data home: %q", dataHome)

	extensionManager, err := extensions.NewManager(filepath.Join(dataHome, "extensions"), version)
	if err != nil {
		prt.Fatalf("initializing extension manager: %v", err)
	}

	if err := selfupdate.RemoveOldExecutable(ctx, filepath.Join(dataHome, "old_executable")); err != nil {
		prt.Errorf("Deleting old executable: %w", err)
	}

	if *optUpdate == "self" {
		prt.Statusf("Fetching latest version")
		var info github.ReleaseAssetInfo
		{
			var err error
			asset := github.ReleaseAsset{
				Repository: github.Repository{
					User: "xypwn",
					Repo: "filediver",
				},
			}
			if runtime.GOOS == "windows" {
				asset.Filename = "filediver-cli-windows.exe"
			} else {
				asset.Filename = "filediver-cli-linux"
			}
			info, err = asset.GetLatestInfo()
			if err != nil {
				prt.Fatalf("Getting latest version: %v", err)
			}
		}
		prt.NoStatus()

		if info.ResolvedVersion == version {
			prt.Infof("Filediver CLI up to date (%s)", version)
			os.Exit(0)
		}

		prt.Infof("Updating Filediver CLI to %s", info.ResolvedVersion)
		task := util.GoTask(ctx, func(ctx util.ProgressContext) (string, error) {
			return selfupdate.DownloadAndReplaceExecutable(ctx, info.DownloadUrl, filepath.Join(dataHome, "old_executable"))
		})
		if _, err := waitForTaskWithStatus(ctx, prt, task); err != nil && !errors.Is(err, context.Canceled) {
			prt.Fatalf("Updating Filediver CLI: %v", err)
		}
		prt.Infof("Successfully updated Filediver CLI")
		os.Exit(0)
	} else if *optUpdate != "" {
		var selExtensions []string
		switch *optUpdate {
		case "self":
		case "extensions":
			selExtensions = []string{"ffmpeg", "filediver-scripts"}
		case "ffmpeg":
			selExtensions = []string{"ffmpeg"}
		case "scripts":
			selExtensions = []string{"filediver-scripts"}
		default:
			panic("invalid update option")
		}

		prt.Infof("Updating extensions...")

		var toUpdate []string
		for _, name := range selExtensions {
			ext := extensionManager.MustExtensionByName(name)
			present, want := extensionManager.PresentVersions[name], ext.WantVersion
			if present != want {
				if present == "" {
					prt.Infof("%s: Not installed (want %s)", ext.PrettyName, want)
				} else {
					prt.Infof("%s: Needs update (%s -> %s)", ext.PrettyName, present, want)
				}
				toUpdate = append(toUpdate, name)
			} else {
				prt.Infof("%s: Already up to date", ext.PrettyName)
			}
		}
		if len(toUpdate) == 0 {
			os.Exit(0)
		}

		prt.Infof("Going to update the following extension(s): %s", strings.Join(toUpdate, ", "))

		task, err := extensionManager.GoInstallTask(ctx, true, toUpdate...)
		if err != nil {
			prt.Fatalf("Initializing extension update: %v", err)
		}
		if _, err := waitForTaskWithStatus(ctx, prt, task); err != nil && !errors.Is(err, context.Canceled) {
			prt.Fatalf("Installing extensions: %v", err)
		}
		prt.Infof("Successfully updated %d extension(s)", len(toUpdate))
		os.Exit(0)
	}

	runner := exec.NewRunner()
	if err := extensionManager.AddInstalledExtensionsToRunner(runner); err != nil {
		prt.Fatalf("Add extensions to runner: %v", err)
	}
	if value := os.Getenv("FILEDIVER_BLENDER_IMPORTER_COMMAND"); value != "" {
		// Custom blender importer path (intended for dev only)
		if args, err := shellwords.Parse(value); err == nil && len(args) >= 1 {
			prt.Infof("Using custom blender importer command: %v", args)
			runner.Add(args, exec.AddOpts{Name: "hd2_accurate_blender_importer"})
		}
	}

	if extensionManager.PresentVersions["ffmpeg"] == "" {
		if cfg.Video.Format != "bik" && cfg.Video.Format != "raw" {
			cfg.Video.Format = "bik"
		}
		if cfg.Audio.Format != "wav" && cfg.Audio.Format != "raw" {
			cfg.Video.Format = "wav"
		}
		prt.Warnf("FFmpeg not installed. Install with `--update ffmpeg` to convert videos to MP4 and audio to a variety of formats. Without FFmpeg, videos will be saved as bk2 (Bink2) and audio will be saved was WAV.")
	}
	if extensionManager.PresentVersions["filediver-scripts"] == "" {
		if cfg.Model.Format == "blend" {
			cfg.Model.Format = "glb"
		}
		if cfg.Material.Format == "blend" {
			cfg.Material.Format = "glb"
		}
		prt.Warnf("Blender importer (Filediver Scripts) not installed. Exporting directly to .blend is not available. Install with `--update scripts`. Without blender importer, models will be saved as GLB.")
	}

	var inclOnlyTypes []string
	if *optInclOnlyTypes != "all" {
		for typeName := range strings.SplitSeq(*optInclOnlyTypes, ",") {
			if replace, ok := typeAliases[typeName]; ok {
				inclOnlyTypes = append(inclOnlyTypes, replace...)
			} else {
				inclOnlyTypes = append(inclOnlyTypes, typeName)
			}
		}
	}
	var inclArchiveIDs []stingray.Hash
	if *optInclArchives != "" {
		split := strings.Split(*optInclArchives, ",")
		for _, archive := range split {
			hash, err := stingray.ParseOrSum(archive)
			if err != nil {
				prt.Fatalf("parsing archive name: %v", err)
			}
			inclArchiveIDs = append(inclArchiveIDs, hash)
		}
	}

	var gamedir string
	if cfg.Gamedir == "<auto-detect>" {
		var err error
		gamedir, err = app.DetectGameDir()
		if err == nil {
			prt.Infof("Using game found at: %q", gamedir)
		} else {
			prt.Errorf("Helldivers 2 Steam installation path not found: %v", err)
			prt.Fatalf("Unable to detect game install directory. Please specify the game directory manually using the '-g' option.")
		}
	} else {
		gamedir = cfg.Gamedir
		prt.Infof("Game directory: %q", gamedir)
	}

	var knownHashes []string
	knownHashes = append(knownHashes, hashes.ParseHashes(hashes.Hashes)...)
	if *optKnownHashesPath != "" {
		b, err := os.ReadFile(*optKnownHashesPath)
		if err != nil {
			prt.Fatalf("%v", err)
		}
		knownHashes = append(knownHashes, hashes.ParseHashes(string(b))...)
	}

	var knownThinHashes []string
	knownThinHashes = append(knownThinHashes, hashes.ParseHashes(hashes.ThinHashes)...)

	if !(*optList || *optListArchives || *optListFormat != "" || *optThinHashListMode != "none" || *optThinToFind != "") {
		prt.Infof("Output directory: \"%v\"", *optOutDir)
	}

	a, err := app.OpenGameDir(ctx, gamedir, knownHashes, knownThinHashes, stingray_strings.LanguageFriendlyNameToHash[*optStringsLanguage], func(task string, curr, total int) {
		suffix := "..."
		if total != 0 {
			suffix = fmt.Sprintf(" %.0f%%", float64(curr)/float64(total)*100)
		}
		prt.Statusf("Initializing: %s%s", util.PrettyTitleCase(task), suffix)
	}, true, filepath.Join(dataHome, "cache"))
	if err != nil {
		if errors.Is(err, context.Canceled) {
			prt.NoStatus()
			prt.Warnf("Metadata read canceled, exiting")
			return
		} else {
			prt.Fatalf("%v", err)
		}
	}
	prt.NoStatus()

	files, err := a.MatchingFiles(*optInclGlob, *optExclGlob, inclOnlyTypes, inclArchiveIDs, *optMetadataFilter, prt.Infof)
	if err != nil {
		prt.Fatalf("%v", err)
	}

	getFileName := func(id stingray.FileID) string {
		return a.LookupHash(id.Name) + "." + a.LookupHash(id.Type)
	}

	var sortedFileIDs []stingray.FileID
	for id := range files {
		sortedFileIDs = append(sortedFileIDs, id)
	}
	sort.Slice(sortedFileIDs, func(i, j int) bool {
		return getFileName(sortedFileIDs[i]) < getFileName(sortedFileIDs[j])
	})

	{
		names := make(map[stingray.Hash]struct{})
		types := make(map[stingray.Hash]struct{})
		for id := range a.DataDir.Files {
			names[id.Name] = struct{}{}
			types[id.Type] = struct{}{}
		}
		numKnownNames := 0
		numKnownTypes := 0
		for k := range names {
			if _, ok := a.Hashes[k]; ok {
				numKnownNames++
			}
		}
		for k := range types {
			if _, ok := a.Hashes[k]; ok {
				numKnownTypes++
			}
		}
		prt.Infof(
			"Known hashes: names %.2f%%, types %.2f%%",
			float64(numKnownNames)/float64(len(names))*100,
			float64(numKnownTypes)/float64(len(types))*100,
		)
	}

	if *optList {
		for _, id := range sortedFileIDs {
			var archiveIDStrings []string
			for _, file := range a.DataDir.Files[id] {
				// Archive filenames are not 0x prefixed
				archiveIDStrings = append(archiveIDStrings,
					fmt.Sprintf("%016x", file.ArchiveID.Value))
			}
			fmt.Printf("%v.%v, %v.%v <- %v\n",
				a.Hashes[id.Name], a.Hashes[id.Type],
				id.Name.String(), id.Type.String(),
				strings.Join(archiveIDStrings, ", "),
			)
		}
	} else if *optListFormat != "" {
		seenLines := make(map[string]struct{})
		seenLines[""] = struct{}{} // don't output empty line
		for _, id := range sortedFileIDs {
			line := strings.NewReplacer(
				"%%", "%",
				"%N", a.Hashes[id.Name],
				"%T", a.Hashes[id.Type],
				"%n", fmt.Sprintf("%016x", id.Name.Value),
				"%t", fmt.Sprintf("%016x", id.Type.Value),
			).Replace(*optListFormat)
			if _, seen := seenLines[line]; !seen {
				fmt.Println(line)
				seenLines[line] = struct{}{}
			}
		}
	} else if *optListArchives {
		archiveIDStrings := make(map[string]bool)
		for _, id := range sortedFileIDs {
			for _, file := range a.DataDir.Files[id] {
				// Archive filenames are not 0x prefixed
				archiveIDStrings[fmt.Sprintf("%016x", file.ArchiveID.Value)] = true
			}
		}
		sortedArchiveIDStrings := make([]string, 0)
		for id := range archiveIDStrings {
			sortedArchiveIDStrings = append(sortedArchiveIDStrings, id)
		}
		slices.Sort(sortedArchiveIDStrings)
		for _, id := range sortedArchiveIDStrings {
			fmt.Printf("%v\n", id)
		}
	} else if *optThinHashListMode != "none" || *optThinToFind != "" {
		knownBone := make(map[string]bool)
		knownLight := make(map[string]bool)
		knownMat := make(map[string]bool)
		knownMatVariant := make(map[string]bool)
		knownBeat := make(map[string]bool)
		knownEvent := make(map[string]bool)
		knownAnimationVariable := make(map[string]bool)
		knownEntityVariable := make(map[string]bool)
		knownShadingEnvironmentVariable := make(map[string]bool)
		knownLevelThinhashes := make(map[string]bool)
		unknownBone := make(map[string]bool)
		unknownLight := make(map[string]bool)
		unknownMat := make(map[string]bool)
		unknownMatVariant := make(map[string]bool)
		unknownBeat := make(map[string]bool)
		unknownEvent := make(map[string]bool)
		unknownAnimationVariable := make(map[string]bool)
		unknownEntityVariable := make(map[string]bool)
		unknownShadingEnvironmentVariable := make(map[string]bool)
		unknownLevelThinhashes := make(map[string]bool)
		fileCount := 0
		for _, id := range sortedFileIDs {
			if id.Type == stingray.Sum("unit") {
				fileCount += handleUnitThinHashes(prt, a, id, optThinToFind, knownBone, unknownBone, knownLight, unknownLight, knownMat, unknownMat)
			} else if id.Type == stingray.Sum("animation") {
				fileCount += handleAnimationBeats(prt, a, id, optThinToFind, knownBeat, unknownBeat)
			} else if id.Type == stingray.Sum("state_machine") {
				fileCount += handleStateMachineThinHashes(prt, a, id, optThinToFind, knownEvent, unknownEvent, knownAnimationVariable, unknownAnimationVariable)
			} else if id.Type == stingray.Sum("entity") {
				fileCount += handleEntityThinHashes(prt, a, id, optThinToFind, knownEntityVariable, unknownEntityVariable)
			} else if id.Type == stingray.Sum("shading_environment") {
				fileCount += handleShadingEnvironmentThinHashes(prt, a, id, optThinToFind, knownShadingEnvironmentVariable, unknownShadingEnvironmentVariable)
			} else if id.Type == stingray.Sum("level") {
				fileCount += handleLevelThinHashes(prt, a, id, optThinToFind, knownLevelThinhashes, unknownLevelThinhashes)
			}
		}

		for _, skinOverrideGroup := range a.SkinOverrideGroups {
			for _, skinOverride := range skinOverrideGroup.Skins {
				if name, exists := a.ThinHashes[skinOverride.ID]; exists {
					knownMatVariant[name] = true
				} else {
					unknownMatVariant[skinOverride.ID.String()] = true
				}
			}
		}

		for _, paintScheme := range a.WeaponPaintSchemes {
			if name, exists := a.ThinHashes[paintScheme.ID]; exists {
				knownMatVariant[name] = true
			} else {
				unknownMatVariant[paintScheme.ID.String()] = true
			}
		}

		knownSorted := make([]string, len(knownBone)+len(knownMat)+len(knownLight)+len(knownMatVariant)+len(knownBeat)+len(knownEvent)+len(knownAnimationVariable)+len(knownEntityVariable)+len(knownShadingEnvironmentVariable)+len(knownLevelThinhashes))
		i := 0
		for name := range knownBone {
			knownSorted[i] = name
			i++
		}
		for name := range knownLight {
			knownSorted[i] = name
			i++
		}
		for name := range knownMat {
			knownSorted[i] = name
			i++
		}
		for name := range knownMatVariant {
			knownSorted[i] = name
			i++
		}
		for name := range knownBeat {
			knownSorted[i] = name
			i++
		}
		for name := range knownEvent {
			knownSorted[i] = name
			i++
		}
		for name := range knownAnimationVariable {
			knownSorted[i] = name
			i++
		}
		for name := range knownEntityVariable {
			knownSorted[i] = name
			i++
		}
		for name := range knownShadingEnvironmentVariable {
			knownSorted[i] = name
			i++
		}
		for name := range knownLevelThinhashes {
			knownSorted[i] = name
			i++
		}

		unknownSorted := make([]string, len(unknownBone)+len(unknownMat)+len(unknownLight)+len(unknownMatVariant)+len(unknownBeat)+len(unknownEvent)+len(unknownAnimationVariable)+len(unknownEntityVariable)+len(unknownShadingEnvironmentVariable)+len(unknownLevelThinhashes))
		i = 0
		for name := range unknownBone {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownLight {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownMat {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownMatVariant {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownBeat {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownEvent {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownAnimationVariable {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownEntityVariable {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownShadingEnvironmentVariable {
			unknownSorted[i] = name
			i++
		}
		for name := range unknownLevelThinhashes {
			unknownSorted[i] = name
			i++
		}

		stdoutStat, _ := os.Stdout.Stat()
		showRedirectHint := (stdoutStat.Mode() & os.ModeCharDevice) != 0
		var printed int
		switch *optThinHashListMode {
		case "known":
			slices.Sort(knownSorted)
			for _, bone := range knownSorted {
				fmt.Println(bone)
			}
			printed = len(knownSorted)
		case "unknown":
			slices.Sort(unknownSorted)
			for _, bone := range unknownSorted {
				fmt.Println(bone)
			}
			printed = len(unknownSorted)
		case "bone":
			slices.Sort(knownSorted[:len(knownBone)])
			slices.Sort(unknownSorted[:len(unknownBone)])
			for _, bone := range knownSorted[:len(knownBone)] {
				fmt.Println(bone)
			}
			for _, bone := range unknownSorted[:len(unknownBone)] {
				fmt.Println(bone)
			}
			printed = len(unknownBone) + len(knownBone)
		case "light":
			knownOffset := len(knownBone)
			unknownOffset := len(unknownBone)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownLight)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownLight)])
			for _, light := range knownSorted[knownOffset : knownOffset+len(knownLight)] {
				fmt.Println(light)
			}
			for _, light := range unknownSorted[unknownOffset : unknownOffset+len(unknownLight)] {
				fmt.Println(light)
			}
			printed = len(knownLight) + len(unknownLight)
		case "material":
			knownOffset := len(knownBone) + len(knownLight)
			unknownOffset := len(unknownBone) + len(unknownLight)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownMat)+len(knownMatVariant)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownMat)+len(unknownMatVariant)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownMat)+len(knownMatVariant)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownMat)+len(unknownMatVariant)] {
				fmt.Println(mat)
			}
			printed = len(unknownMat) + len(knownMat) + len(knownMatVariant) + len(unknownMatVariant)
		case "beat":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownBeat)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownBeat)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownBeat)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownBeat)] {
				fmt.Println(mat)
			}
			printed = len(unknownBeat) + len(knownBeat)
		case "event":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant) + len(knownBeat)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant) + len(unknownBeat)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownEvent)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownEvent)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownEvent)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownEvent)] {
				fmt.Println(mat)
			}
			printed = len(unknownEvent) + len(knownEvent)
		case "animation_variable":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant) + len(knownBeat) + len(knownEvent)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant) + len(unknownBeat) + len(unknownEvent)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownAnimationVariable)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownAnimationVariable)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownAnimationVariable)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownAnimationVariable)] {
				fmt.Println(mat)
			}
			printed = len(unknownAnimationVariable) + len(knownAnimationVariable)
		case "entity":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant) + len(knownBeat) + len(knownEvent) + len(knownAnimationVariable)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant) + len(unknownBeat) + len(unknownEvent) + len(unknownAnimationVariable)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownEntityVariable)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownEntityVariable)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownEntityVariable)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownEntityVariable)] {
				fmt.Println(mat)
			}
			printed = len(unknownEntityVariable) + len(knownEntityVariable)
		case "shading_environment":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant) + len(knownBeat) + len(knownEvent) + len(knownAnimationVariable) + len(knownEntityVariable)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant) + len(unknownBeat) + len(unknownEvent) + len(unknownAnimationVariable) + len(unknownEntityVariable)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownShadingEnvironmentVariable)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownShadingEnvironmentVariable)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownShadingEnvironmentVariable)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownShadingEnvironmentVariable)] {
				fmt.Println(mat)
			}
			printed = len(unknownShadingEnvironmentVariable) + len(knownShadingEnvironmentVariable)
		case "level":
			knownOffset := len(knownBone) + len(knownLight) + len(knownMat) + len(knownMatVariant) + len(knownBeat) + len(knownEvent) + len(knownAnimationVariable) + len(knownEntityVariable) + len(knownShadingEnvironmentVariable)
			unknownOffset := len(unknownBone) + len(unknownLight) + len(unknownMat) + len(unknownMatVariant) + len(unknownBeat) + len(unknownEvent) + len(unknownAnimationVariable) + len(unknownEntityVariable) + len(unknownShadingEnvironmentVariable)
			slices.Sort(knownSorted[knownOffset : knownOffset+len(knownLevelThinhashes)])
			slices.Sort(unknownSorted[unknownOffset : unknownOffset+len(unknownLevelThinhashes)])
			for _, mat := range knownSorted[knownOffset : knownOffset+len(knownLevelThinhashes)] {
				fmt.Println(mat)
			}
			for _, mat := range unknownSorted[unknownOffset : unknownOffset+len(unknownLevelThinhashes)] {
				fmt.Println(mat)
			}
			printed = len(unknownLevelThinhashes) + len(knownLevelThinhashes)
		case "all":
			slices.Sort(knownSorted)
			slices.Sort(unknownSorted)
			for _, bone := range knownSorted {
				fmt.Println(bone)
			}
			for _, bone := range unknownSorted {
				fmt.Println(bone)
			}
			printed = len(unknownSorted) + len(knownSorted)
		}

		if showRedirectHint && printed > 127 {
			prt.Infof("Listed %v thin hashes (you should probably redirect this to a file)", printed)
		}
		if *optThinToFind != "" {
			prt.Infof("Listed %v files with thin hash '%v' == 0x%08x", fileCount, *optThinToFind, stingray.Sum(*optThinToFind).Thin().Value)
		}
	} else {
		prt.Infof("Extracting files...")

		handleErr := func(err error) (canceled, failed bool) {
			if errors.Is(err, context.Canceled) {
				canceled = true
			} else if scriptErr := (&blend_helper.ScriptExitError{}); errors.As(err, &scriptErr) {
				prt.Errorf("%v", scriptErr.FullError())
				failed = true
			} else {
				prt.Errorf("%v", err)
				failed = true
			}
			return
		}

		var documents map[string]*gltf.Document = make(map[string]*gltf.Document)
		var documentsToClose []func() error
		if cfg.Unit.SingleFile {
			for _, key := range []string{"unit", "geometry_group", "material", "speedtree", "level"} {
				name := "combined_" + key
				if optInclArchives != nil && len(*optInclArchives) > 0 {
					archives := strings.Split(*optInclArchives, ",")
					for i := range archives {
						archives[i] = path.Base(archives[i])
					}
					name = fmt.Sprintf("%s_%s", strings.Join(archives, "_"), key)
				}
				var format string
				switch key {
				case "unit", "geometry_group", "speedtree", "level":
					format = cfg.Model.Format
				case "material":
					format = cfg.Material.Format
				default:
					panic("unknown format: " + key)
				}
				statusf := func(format string, args ...any) {
					prt.Statusf("Closing combined %v - %v", key, fmt.Sprintf(format, args...))
				}
				doc, close := single_glb_helper.CreateCloseableGltfDocument(ctx, statusf, *optOutDir, name, format, runner, a.GameBuildInfo)
				documents[key] = doc
				documentsToClose = append(documentsToClose, func() error { return close(doc) })
			}
		}

		numExtrFiles := 0
		for i, id := range sortedFileIDs {
			truncName := getFileName(id)
			if len(truncName) > 40 {
				truncName = "..." + truncName[len(truncName)-37:]
			}
			typ, ok := a.Hashes[id.Type]
			if !ok {
				typ = id.Type.String()
			}
			statusf := func(format string, args ...any) {
				prt.Statusf("File %v/%v: %v - %v", i+1, len(files), truncName, fmt.Sprintf(format, args...))
			}
			prt.Statusf("File %v/%v: %v", i+1, len(files), truncName)
			document := documents[typ]
			if _, err := a.ExtractFile(ctx, id, *optOutDir, cfg, runner, document, inclArchiveIDs, prt, statusf); err == nil {
				numExtrFiles++
			} else {
				if canceled, _ := handleErr(err); canceled {
					prt.NoStatus()
					prt.Warnf("Extraction canceled, exiting cleanly")
					return
				}
			}
		}

		for _, close := range documentsToClose {
			if err := close(); err != nil {
				if canceled, failed := handleErr(err); canceled {
					prt.NoStatus()
					prt.Warnf("Extraction canceled, exiting cleanly")
					return
				} else if failed {
					prt.Fatalf("Extraction failed due to error when closing combined document")
				}
			}
		}

		prt.NoStatus()
		prt.Infof("Extracted %v/%v matching files", numExtrFiles, len(files))
	}
}

func handleUnitThinHashes(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownBone, unknownBone, knownLight, unknownLight, knownMat, unknownMat map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.unit's main file: %v", err)
		return 0
	}

	unitInfo, err := unit.LoadInfo(bytes.NewReader(b))
	if err != nil {
		prt.Errorf("loading info from %v.unit: %v", id.Name.String(), err)
		return 0
	}

	unitCount := 0
	for _, bone := range unitInfo.Bones {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == bone.NameHash {
			unitName, exists := a.Hashes[id.Name]
			if !exists {
				unitName = id.Name.String()
			}
			fmt.Printf("%v.unit\n", unitName)
			unitCount++
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[bone.NameHash]; exists {
			knownBone[name] = true
		} else {
			unknownBone[bone.NameHash.String()] = true
		}
	}
	for _, light := range unitInfo.Lights {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == light.NameHash {
			unitName, exists := a.Hashes[id.Name]
			if !exists {
				unitName = id.Name.String()
			}
			fmt.Printf("%v.unit\n", unitName)
			unitCount++
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[light.NameHash]; exists {
			knownLight[name] = true
		} else {
			unknownLight[light.NameHash.String()] = true
		}
	}
	for mat := range unitInfo.Materials {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == mat {
			unitName, exists := a.Hashes[id.Name]
			if !exists {
				unitName = id.Name.String()
			}
			fmt.Printf("%v.unit\n", unitName)
			unitCount++
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[mat]; exists {
			knownMat[name] = true
		} else {
			unknownMat[mat.String()] = true
		}
	}

	return unitCount
}

func handleAnimationBeats(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownBeat, unknownBeat map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.animation's main file: %v", err)
		return 0
	}
	clip, err := animation.LoadAnimation(bytes.NewReader(b))

	fileCount := 0
	for _, beat := range clip.Header.Beats {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == beat.Name {
			animName, exists := a.Hashes[id.Name]
			if !exists {
				animName = id.Name.String()
			}
			fmt.Printf("%v.animation\n", animName)
			fileCount++
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(beat.Name.Value) {
			animName, exists := a.Hashes[id.Name]
			if !exists {
				animName = id.Name.String()
			}
			fmt.Printf("%v.animation\n", animName)
			fileCount++
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[beat.Name]; exists {
			knownBeat[name] = true
		} else {
			unknownBeat[beat.Name.String()] = true
		}
	}
	return fileCount
}

func handleStateMachineThinHashes(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownEvent, unknownEvent, knownAnimationVariable, unknownAnimationVariable map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.state_machine's main file: %v", err)
		return 0
	}
	stateMachine, err := state_machine.LoadStateMachine(bytes.NewReader(b))

	fileCount := 0
	for _, event := range stateMachine.AnimationEventHashes {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == event {
			stateMachineName, exists := a.Hashes[id.Name]
			if !exists {
				stateMachineName = id.Name.String()
			}
			fmt.Printf("%v.state_machine\n", stateMachineName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(event.Value) {
			stateMachineName, exists := a.Hashes[id.Name]
			if !exists {
				stateMachineName = id.Name.String()
			}
			fmt.Printf("%v.state_machine\n", stateMachineName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[event]; exists {
			knownEvent[name] = true
		} else {
			unknownEvent[event.String()] = true
		}
	}
	for _, variable := range stateMachine.AnimationVariableNames {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == variable {
			stateMachineName, exists := a.Hashes[id.Name]
			if !exists {
				stateMachineName = id.Name.String()
			}
			fmt.Printf("%v.state_machine\n", stateMachineName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(variable.Value) {
			stateMachineName, exists := a.Hashes[id.Name]
			if !exists {
				stateMachineName = id.Name.String()
			}
			fmt.Printf("%v.state_machine\n", stateMachineName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[variable]; exists {
			knownAnimationVariable[name] = true
		} else {
			unknownAnimationVariable[variable.String()] = true
		}
	}
	return fileCount
}

func handleEntityThinHashes(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownHash, unknownHash map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.entity's main file: %v", err)
		return 0
	}
	ent, err := entity.LoadEntity(bytes.NewReader(b), nil)

	fileCount := 0
	for _, info := range ent.Infos {
		for _, event := range info.ComponentThinHashes {
			if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == event {
				entityName, exists := a.Hashes[id.Name]
				if !exists {
					entityName = id.Name.String()
				}
				fmt.Printf("%v.entity\n", entityName)
				fileCount = 1
				break
			} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(event.Value) {
				entityName, exists := a.Hashes[id.Name]
				if !exists {
					entityName = id.Name.String()
				}
				fmt.Printf("%v.entity\n", entityName)
				fileCount = 1
				break
			} else if *optThinToFind != "" {
				continue
			}

			if name, exists := a.ThinHashes[event]; exists {
				knownHash[name] = true
			} else {
				unknownHash[event.String()] = true
			}
		}
		for _, component := range info.Components {
			if component.ComponentHeader != nil {
				for _, category := range component.CategoryNames {
					if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == category {
						entityName, exists := a.Hashes[id.Name]
						if !exists {
							entityName = id.Name.String()
						}
						fmt.Printf("%v.entity\n", entityName)
						fileCount = 1
						break
					} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(category.Value) {
						entityName, exists := a.Hashes[id.Name]
						if !exists {
							entityName = id.Name.String()
						}
						fmt.Printf("%v.entity\n", entityName)
						fileCount = 1
						break
					} else if *optThinToFind != "" {
						continue
					}

					if name, exists := a.ThinHashes[category]; exists {
						knownHash[name] = true
					} else {
						unknownHash[category.String()] = true
					}
				}
			}
			if component.ComponentData != nil {
				for _, setting := range component.SettingNames {
					if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == setting {
						entityName, exists := a.Hashes[id.Name]
						if !exists {
							entityName = id.Name.String()
						}
						fmt.Printf("%v.entity\n", entityName)
						fileCount = 1
						break
					} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(setting.Value) {
						entityName, exists := a.Hashes[id.Name]
						if !exists {
							entityName = id.Name.String()
						}
						fmt.Printf("%v.entity\n", entityName)
						fileCount = 1
						break
					} else if *optThinToFind != "" {
						continue
					}

					if name, exists := a.ThinHashes[setting]; exists {
						knownHash[name] = true
					} else {
						unknownHash[setting.String()] = true
					}
				}
			}
		}
	}
	return fileCount
}

func handleShadingEnvironmentThinHashes(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownHash, unknownHash map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.shading_environment's main file: %v", err)
		return 0
	}
	info, err := shading_environment.LoadShadingEnvironment(bytes.NewReader(b))

	fileCount := 0
	for _, variable := range info.Variables {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == variable.Name {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(variable.Name.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if name, exists := a.ThinHashes[variable.Name]; exists {
			knownHash[name] = true
		} else {
			unknownHash[variable.Name.String()] = true
		}
	}
	return fileCount
}

func handleLevelThinHashes(prt app.Printer, a *app.App, id stingray.FileID, optThinToFind *string, knownHash, unknownHash map[string]bool) int {
	b, err := a.DataDir.Read(id, stingray.DataMain)
	if err != nil {
		prt.Errorf("opening %v.shading_environment's main file: %v", err)
		return 0
	}
	info, err := level.LoadLevel(bytes.NewReader(b), nil)

	fileCount := 0
	for _, metadata := range info.Metadata {
		for _, entry := range metadata {
			for _, name := range entry.VariableNames {
				if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == name {
					shadingEnvironmentName, exists := a.Hashes[id.Name]
					if !exists {
						shadingEnvironmentName = id.Name.String()
					}
					fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
					fileCount = 1
					break
				} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(name.Value) {
					shadingEnvironmentName, exists := a.Hashes[id.Name]
					if !exists {
						shadingEnvironmentName = id.Name.String()
					}
					fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
					fileCount = 1
					break
				} else if *optThinToFind != "" {
					continue
				}

				if nameStr, exists := a.ThinHashes[name]; exists {
					knownHash[nameStr] = true
				} else {
					unknownHash[name.String()] = true
				}
			}
		}
	}

	for _, hashIndexRange := range info.PrefabHashIndexRange {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.UnitHashIndexRange {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.ParticleHashIndexRange {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.UnkHashIndexRange2 {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.UnkHashIndexRange3 {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.EmbeddedPrefabHashIndexRange {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	for _, hashIndexRange := range info.UnkHashIndexRange5 {
		if *optThinToFind != "" && stingray.Sum(*optThinToFind).Thin() == hashIndexRange.Hash {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if val, err := strconv.ParseInt(*optThinToFind, 0, 32); err == nil && val == int64(hashIndexRange.Hash.Value) {
			shadingEnvironmentName, exists := a.Hashes[id.Name]
			if !exists {
				shadingEnvironmentName = id.Name.String()
			}
			fmt.Printf("%v.shading_environment\n", shadingEnvironmentName)
			fileCount = 1
			break
		} else if *optThinToFind != "" {
			continue
		}

		if nameStr, exists := a.ThinHashes[hashIndexRange.Hash]; exists {
			knownHash[nameStr] = true
		} else {
			unknownHash[hashIndexRange.Hash.String()] = true
		}
	}
	return fileCount
}

func waitForTaskWithStatus[R any](ctx context.Context, prt app.Printer, task *util.Task[R]) (res R, err error) {
	spinner := `|/-\`
	tickIdx := 0
	for {
		select {
		case <-time.After(100 * time.Millisecond):
		case <-ctx.Done():
			return res, ctx.Err()
		}

		st := task.Poll()
		if st.Done {
			prt.NoStatus()
			return st.Res, st.Err
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%c %s",
			spinner[tickIdx%len(spinner)],
			util.ProgressTaskStatusString(st.TaskName, st.Status))
		if st.Progress != -1 {
			fmt.Fprintf(&b, " (%.2f%%)", st.Progress*100)
		}
		prt.Statusf("%s", b.String())
		tickIdx++
	}
}
