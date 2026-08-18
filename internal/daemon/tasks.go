package daemon

import (
	"time"
)

// Task represents a periodic background task.
type Task struct {
	name     string
	interval time.Duration
	fn       func() error
}

func NewTask(name string, interval time.Duration, fn func() error) *Task {
	return &Task{
		name:     name,
		interval: interval,
		fn:       fn,
	}
}

// Name returns the task name.
func (t *Task) Name() string { return t.name }

// Interval returns the task interval.
func (t *Task) Interval() time.Duration { return t.interval }
