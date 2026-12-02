package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/jwalton/go-supportscolor"
	"github.com/xypwn/filediver/app"
	"github.com/xypwn/filediver/app/appconfig"
	"github.com/xypwn/filediver/config"
	"github.com/xypwn/filediver/hashes"
	"github.com/xypwn/filediver/stingray"
	"github.com/xypwn/filediver/stingray/state_machine"
	"github.com/xypwn/filediver/util"
)

func dumpAnimationVariableHashes(a *app.App, fileID stingray.FileID) error {
	bs, err := a.DataDir.Read(fileID, stingray.DataMain)
	if err != nil {
		return err
	}
	stateMachine, err := state_machine.LoadStateMachine(bytes.NewReader(bs))
	if err != nil {
		return err
	}

	for _, eventHash := range stateMachine.AnimationVariableNames {
		knownName, ok := a.ThinHashes[eventHash]
		if ok {
			fmt.Println(knownName)
		} else {
			fmt.Println(eventHash.String())
		}
	}
	return nil
}

func main() {
	prt := app.NewConsolePrinter(
		supportscolor.Stderr().SupportsColor,
		os.Stderr,
		os.Stderr,
	)

	ctx, cancel := context.WithCancel(context.Background())
	sigs := make(chan os.Signal, 1)
	signal.Notify(sigs, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-sigs
		cancel()
	}()

	gameDir, err := app.DetectGameDir()
	if err != nil {
		prt.Fatalf("Unable to detect game install directory.")
	}

	knownHashes := hashes.ParseHashes(hashes.Hashes)
	knownThinHashes := hashes.ParseHashes(hashes.ThinHashes)

	a, err := app.OpenGameDir(ctx, gameDir, knownHashes, knownThinHashes, stingray.ThinHash{}, func(task string, curr int, total int) {
		suffix := "..."
		if total != 0 {
			suffix = fmt.Sprintf(" %.0f%%", float64(curr)/float64(total)*100)
		}
		prt.Statusf("Initializing: %s%s", util.PrettyTitleCase(task), suffix)
	}, false, "", "")
	if err != nil {
		if errors.Is(err, context.Canceled) {
			prt.NoStatus()
			prt.Warnf("Animation event hash dump canceled")
			return
		} else {
			prt.Fatalf("%v", err)
		}
	}
	prt.NoStatus()

	files, err := a.MatchingFiles("", "", []string{"state_machine"}, nil, "", prt.Infof)
	if err != nil {
		prt.Fatalf("%v", err)
	}

	for fileID := range files {
		var cfg appconfig.Config
		config.InitDefault(&cfg)
		if err := dumpAnimationVariableHashes(a, fileID); err != nil {
			if errors.Is(err, context.Canceled) {
				prt.NoStatus()
				prt.Warnf("Animation event hash canceled, exiting cleanly")
				return
			} else {
				prt.Errorf("%v", err)
			}
		}
	}
}
