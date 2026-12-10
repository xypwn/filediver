package exec

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
)

type CommandNotRegisteredError struct {
	CommandName string
}

func (e *CommandNotRegisteredError) Error() string {
	return fmt.Sprintf("exec: command %q not registered", e.CommandName)
}

type CommandStderrError struct {
	CommandName string
	Stderr      []byte
	Err         *exec.ExitError
}

func (e *CommandStderrError) Error() string {
	return fmt.Sprintf("exec: command %q; stderr: %q", e.CommandName, e.Stderr)
}

func (e *CommandStderrError) Unwrap() error {
	return e.Err
}

// Returns a [io.MultiWriter] version of all supplied
// writers, excluding any nil writers.
//
// If only one supplied writer is non-nil, it will be
// returned directly.
//
// If all supplied writers are nil, nil is returned.
func addWriters(w io.Writer, ws ...io.Writer) io.Writer {
	ws = append([]io.Writer{w}, ws...)
	ws = slices.DeleteFunc(ws, func(w io.Writer) bool {
		return w == nil
	})
	if len(ws) == 0 {
		return nil
	}
	if len(ws) == 1 {
		return ws[0]
	}
	return io.MultiWriter(ws...)
}

type AddOpts struct {
	// Custom registry name; empty string to use Args[0]
	Name string
	// Additional default env vars
	DefaultExtraEnv []string
}

type CmdOpts struct {
	// Set stdin
	Stdin io.Reader
	// Set stdout
	Stdout io.Writer
	// Set stderr
	Stderr io.Writer
	// Additional env vars
	ExtraEnv []string
	// Don't hide cmd window on Windows
	WindowsShowWindow bool
}

type CmdOutput struct {
	Stdout   []byte
	Stderr   []byte
	Combined []byte
}

type CmdRunFlags int

const (
	// Fill [CmdOutput.Stdout] with stdout output.
	CaptureStdout CmdRunFlags = 1 << iota
	// Fill [CmdOutput.Stderr] with stderr output.
	CaptureStderr
	// Fill [CmdOutput.Combined] with stdout and stderr combined output.
	CaptureCombinedOutput
	// If an [*exec.ExitError] occurs, a [*CommandStderrError] wrapping
	// it is returned. Implies CaptureStderr.
	WrapStderrOnExitErr
)

type entry struct {
	Args []string
	Opts AddOpts
}

func LookPath(name string) (path string, found bool) {
	path, err := exec.LookPath("./" + name)
	if err != nil {
		if path, err = exec.LookPath(name); err != nil {
			return "", false
		}
	}
	return path, true
}

type Runner struct {
	progs map[string]entry
}

func NewRunner() *Runner {
	return &Runner{
		progs: make(map[string]entry),
	}
}

func (r *Runner) Add(args []string, opts AddOpts) (found bool) {
	if len(args) == 0 {
		return false
	}

	path, ok := LookPath(args[0])
	if !ok {
		return false
	}

	regName := args[0]
	if opts.Name != "" {
		regName = opts.Name
	}

	args = slices.Clone(args)
	args[0] = path

	r.progs[regName] = entry{
		Args: args,
		Opts: opts,
	}
	return true
}

func (r *Runner) Has(name string) bool {
	_, ok := r.progs[name]
	return ok
}

func (r *Runner) prepareCommand(optCtx *context.Context, name string, args []string, opts CmdOpts) *exec.Cmd {
	entry, ok := r.progs[name]
	if !ok {
		// Error if program not registered. This is kind of an abuse of the go exec API...
		return &exec.Cmd{
			Path: name,
			Args: append([]string{name}, args...),
			Err:  &CommandNotRegisteredError{CommandName: name},
		}
	}

	fullArgs := append(slices.Clone(entry.Args), args...)

	var cmd *exec.Cmd
	if optCtx == nil {
		cmd = exec.Command(fullArgs[0], fullArgs[1:]...)
	} else {
		cmd = exec.CommandContext(*optCtx, fullArgs[0], fullArgs[1:]...)
	}
	applyOSSpecificCmdOpts(cmd, opts)

	addEnv := func(cmd *exec.Cmd, env []string) {
		if cmd.Env == nil {
			cmd.Env = os.Environ()
		}
		cmd.Env = append(cmd.Env, env...)
	}

	if len(entry.Opts.DefaultExtraEnv) != 0 {
		addEnv(cmd, entry.Opts.DefaultExtraEnv)
	}
	if len(opts.ExtraEnv) != 0 {
		addEnv(cmd, opts.ExtraEnv)
	}

	cmd.Stdin = opts.Stdin
	cmd.Stdout = opts.Stdout
	cmd.Stderr = opts.Stderr

	return cmd
}

func (r *Runner) Command(name string, args []string, opts CmdOpts) *exec.Cmd {
	return r.prepareCommand(nil, name, args, opts)
}

func (r *Runner) CommandContext(ctx context.Context, name string, args []string, opts CmdOpts) *exec.Cmd {
	return r.prepareCommand(&ctx, name, args, opts)
}

// Run runs the given command, returning its output according to the given [flags].
//
// output is nil unless any output capture is specified in flags and either of the following:
//   - err is nil
//   - err is of type [*exec.ExitError] (may be wrapped)
func (r *Runner) Run(name string, args []string, opts CmdOpts, flags CmdRunFlags) (output *CmdOutput, err error) {
	cmd := r.prepareCommand(nil, name, args, opts)
	if cmd.Err != nil {
		return nil, cmd.Err
	}
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	var combined bytes.Buffer
	var stdoutWriters []io.Writer
	var stderrWriters []io.Writer
	if flags&CaptureStdout != 0 {
		stdoutWriters = append(stdoutWriters, &stdout)
	}
	if flags&(CaptureStderr|WrapStderrOnExitErr) != 0 {
		stdoutWriters = append(stdoutWriters, &stderr)
	}
	if flags&CaptureCombinedOutput != 0 {
		stdoutWriters = append(stdoutWriters, &combined)
		stderrWriters = append(stderrWriters, &combined)
	}

	cmd.Stdout = addWriters(cmd.Stdout, stdoutWriters...)
	cmd.Stderr = addWriters(cmd.Stderr, stderrWriters...)

	err = cmd.Run()
	if flags&(CaptureStdout|CaptureStderr|CaptureCombinedOutput|WrapStderrOnExitErr) != 0 {
		output = &CmdOutput{}
	}
	if flags&CaptureStdout != 0 {
		output.Stdout = stdout.Bytes()
	}
	if flags&(CaptureStderr|WrapStderrOnExitErr) != 0 {
		output.Stderr = stderr.Bytes()
	}
	if flags&CaptureCombinedOutput != 0 {
		output.Combined = combined.Bytes()
	}
	if err != nil {
		if exiterr, ok := err.(*exec.ExitError); ok {
			if flags&WrapStderrOnExitErr != 0 {
				return output, &CommandStderrError{
					CommandName: name,
					Stderr:      stderr.Bytes(),
					Err:         exiterr,
				}
			}
		} else {
			return nil, err
		}
	}
	return output, err
}
