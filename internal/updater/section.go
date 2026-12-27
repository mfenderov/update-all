package updater

import (
	"context"
	"os/exec"
)

// Status is the outcome of a section or step.
type Status int

const (
	StatusOK Status = iota
	StatusCurrent
	StatusSkipped
	StatusFailed
)

// String returns the status label used in the UI.
func (s Status) String() string {
	switch s {
	case StatusOK:
		return "ok"
	case StatusCurrent:
		return "current"
	case StatusSkipped:
		return "skipped"
	case StatusFailed:
		return "failed"
	default:
		return "unknown"
	}
}

// Result is the final outcome of a section.
type Result struct {
	Status Status
	Note   string
}

// Emit receives one sanitized output line from a running section.
type Emit func(line string)

// Section is one selectable updater.
type Section struct {
	ID          string
	Label       string
	Available   func() (bool, string)
	Run         func(ctx context.Context, emit Emit) Result
	Interactive func() *exec.Cmd
}

// RunEvent is emitted while Run executes sections. Result is set only on
// section completion.
type RunEvent struct {
	Index  int
	Line   string
	Result *Result
}

// DefaultSelected reports whether sec is selected by default. Interactive
// sections must be opted into.
func DefaultSelected(sec Section) bool {
	return sec.Interactive == nil
}
