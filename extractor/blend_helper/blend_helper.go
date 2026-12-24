package blend_helper

import (
	"bytes"
	"context"
	"fmt"
	os_exec "os/exec"

	"github.com/qmuntal/gltf"
	"github.com/xypwn/filediver/exec"
)

type ScriptExitError struct {
	*os_exec.ExitError
	Stdout []byte
	Stderr []byte
}

// FullError returns a human-readable version with additional
// context. Contains line breaks (which regular Go error messages shouldn't).
func (e *ScriptExitError) FullError() string {
	return fmt.Sprintf("Blender exporter failed to execute: %v\n== Stdout Log==\n%s== Stderr Log ==\n%s", e.ExitError, e.Stdout, e.Stderr)
}

// ExportBlend runs the blender exporter script.
//
// May return a [ScriptExitError], which indicates that the script itself
// failed to execute, along with stdout and stderr for tracing.
func ExportBlend(ctx context.Context, doc *gltf.Document, outPath string, runner *exec.Runner) (err error) {
	var blendExporter string = "hd2_accurate_blender_importer"
	if !runner.Has(blendExporter) {
		return fmt.Errorf("cannot export as .blend: \"%v\" missing", blendExporter)
	}
	var stdout, stderr bytes.Buffer
	cmd := runner.CommandContext(ctx, blendExporter, []string{"-", outPath}, exec.CmdOpts{
		Stdout: &stdout,
		Stderr: &stderr,
	})
	write, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	defer func() {
		cmdErr := cmd.Wait()
		if exiterr, ok := cmdErr.(*os_exec.ExitError); ok { // ExitError takes precedent over gltf encoder error
			if exiterr.ExitCode() == 0xC0000005 {
				err = nil
			} else {
				err = &ScriptExitError{
					ExitError: exiterr,
					Stdout:    stdout.Bytes(),
					Stderr:    stderr.Bytes(),
				}
			}
		}
	}()

	if err := gltf.NewEncoder(write).Encode(doc); err != nil {
		return err
	}
	return
}
