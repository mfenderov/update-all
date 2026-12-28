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

// Source identifies where a section was declared.
type Source string

const (
	SourceBuiltin Source = "builtin"
	SourceCustom  Source = "custom"
)

// Failure describes the first required step failure in a section.
type Failure struct {
	StepIndex int    // 0-based step index within the section
	Command   string // command display string
	ExitCode  *int   // process exit code; nil for start errors or cancellation
}

// Result is the final outcome of a section.
type Result struct {
	Status  Status
	Note    string
	Failure *Failure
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

	Sudo      bool
	Source    Source
	Platform  []string
	Require   string
	Steps     []string
	Editable  bool
	EditBlock string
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
