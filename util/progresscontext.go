package util

import (
	"context"
	"slices"
	"strings"
	"sync"
)

// ProgressContext is a simple progress-tracking context.
type ProgressContext interface {
	context.Context
	// Progress returns the current task name stack and progress in that task.
	// progress is a float in interval [0, 1] or -1 for indefinite.
	Progress() (taskName []string, progress float64, status string)
	// SetProgress sets the task progress.
	// progress must be a float in interval [0, 1] or -1 for indefinite.
	// status may be the empty string indicating no particular status.
	SetProgress(progress float64, status string)
	// PushTask pushes a new named task onto the stack.
	// User must defer PopTask().
	PushTask(name string)
	// PopTask must be deferred to undo PushTask after
	// all progress has been written.
	//
	// Resets current progress.
	PopTask()
}

func NewProgressContext(ctx context.Context) ProgressContext {
	return &progressContext{
		Context:  ctx,
		progress: -1,
	}
}

func ProgressTaskStatusString(taskName []string, status string) string {
	var b strings.Builder
	for _, name := range taskName {
		if b.Len() != 0 {
			b.WriteString(": ")
		}
		b.WriteString(name)
	}
	if status != "" {
		if b.Len() != 0 {
			b.WriteString(": ")
		}
		b.WriteString(status)
	}
	return b.String()
}

type progressContext struct {
	context.Context
	mu       sync.Mutex
	taskName []string
	progress float64
	status   string
}

func (pc *progressContext) Progress() (taskName []string, progress float64, status string) {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	return slices.Clone(pc.taskName), pc.progress, pc.status
}

func (pc *progressContext) SetProgress(progress float64, status string) {
	if progress != -1 {
		progress = max(0, min(progress, 1))
	}
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.progress = progress
	pc.status = status
}

func (pc *progressContext) PushTask(name string) {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	if len(pc.taskName)+1 >= 128 {
		panic("PushTask called to grow task stack to too large of a size")
	}
	pc.taskName = append(pc.taskName, name)
}

func (pc *progressContext) PopTask() {
	pc.mu.Lock()
	defer pc.mu.Unlock()
	pc.progress = -1
	pc.status = ""
	if len(pc.taskName) == 0 {
		panic("PopTask called without prior PushTask")
	}
	pc.taskName = pc.taskName[:len(pc.taskName)-1]
}

type nopProgressContext struct{ context.Context }

func NewNopProgressContext(ctx context.Context) ProgressContext {
	return &nopProgressContext{ctx}
}

func (pc *nopProgressContext) Progress() (taskName []string, progress float64, status string) {
	panic("progress queried on nopProgressContext (Progress() called)")
}
func (pc *nopProgressContext) SetProgress(progress float64, status string) {}
func (pc *nopProgressContext) PushTask(name string)                        {}
func (pc *nopProgressContext) PopTask()                                    {}
