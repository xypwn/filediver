package util

import (
	"context"
	"sync"
)

type TaskState[Result any] struct {
	Done         bool
	JustFinished bool
	Res          Result
	Err          error

	// Result of ProgressContext.Progress()
	TaskName []string
	Progress float64
	Status   string
}

// Task is a simple polling wrapper for a
// goroutine task execution.
type Task[Result any] struct {
	ctx ProgressContext

	mu           sync.Mutex
	cancel       func(error)
	res          Result
	err          error
	done         bool
	justFinished bool
}

func GoTask[Result any](parentCtx context.Context, fn func(ctx ProgressContext) (Result, error)) *Task[Result] {
	ctx, cancel := context.WithCancelCause(parentCtx)
	t := &Task[Result]{
		ctx:    NewProgressContext(ctx),
		cancel: cancel,
	}
	go func() {
		res, err := fn(t.ctx)
		t.mu.Lock()
		t.res = res
		t.err = err
		t.done = true
		t.justFinished = true
		t.cancel(nil)
		t.mu.Unlock()
	}()
	return t
}

func (t *Task[Result]) nolockPoll() TaskState[Result] {
	taskName, progress, status := t.ctx.Progress()
	return TaskState[Result]{
		Res:          t.res,
		Err:          t.err,
		Done:         t.done,
		JustFinished: t.justFinished,
		TaskName:     taskName, // ContextProgress.Progress() returns a copy, so this is safe
		Progress:     progress,
		Status:       status,
	}
}

// Like [Task.Cancel], but with an explicit cause.
func (t *Task[Result]) CancelCause(cause error) {
	if t != nil && t.cancel != nil {
		t.cancel(cause)
	}
}

// Cancels the underlying cancellable context.
//
// Does not need to be called manually after the task has finished.
//
// Does nothing if t is nil. May be called multiple times and from any goroutine.
func (t *Task[Result]) Cancel() {
	t.CancelCause(nil)
}

// Poll polls the current state of the task execution.
//
// [TaskState.JustFinished] will only be set to true
// once after the task has finished. Use [Task.SoftPoll]
// to bypass this.
//
// The returned [TaskState] is a deep copy and is completely
// safe to use/modify/do whatever.
//
// If t is nil, returns a [TaskState] with Done set to true and all other fields zeroed.
func (t *Task[Result]) Poll() TaskState[Result] {
	if t == nil {
		return TaskState[Result]{Done: true}
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	res := t.nolockPoll()
	t.justFinished = false
	return res
}

// SoftPoll is like [Task.Poll], but doesn't
// touch JustFinished.
func (t *Task[Result]) SoftPoll() TaskState[Result] {
	if t == nil {
		return TaskState[Result]{Done: true}
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	return t.nolockPoll()
}
