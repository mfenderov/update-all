package updater

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	maxLineBytes   = 64 * 1024
	maxOutputBytes = 256 * 1024
	esc            = 0x1b
)

// Step describes one command in a section.
type Step struct {
	Name       string   // executable name/path, or display name for shell steps
	Args       []string // ignored when Shell is non-empty
	Shell      string   // when non-empty, runs via /bin/sh -c
	Env        []string // extra KEY=VALUE entries appended to os.Environ()
	OKCodes    []int    // extra success codes; 0 is always success
	OKPatterns []string // non-zero exit whose combined output contains one => StatusCurrent
	BestEffort bool     // failure emits "warning: ..." line, does not fail section
}

// RunSteps runs every step in order. Required failures fail the section with
// the first failure note; a section whose steps all report StatusCurrent is
// StatusCurrent; otherwise it is StatusOK. Cancellation stops immediately.
func RunSteps(ctx context.Context, emit Emit, steps ...Step) Result {
	if emit == nil {
		emit = func(string) {}
	}
	acc := newStepAccumulator(len(steps))
	for i, step := range steps {
		if ctx.Err() != nil {
			return cancelled()
		}
		res, code := runStep(ctx, emit, step)
		if ctx.Err() != nil {
			return cancelled()
		}
		acc.record(i, step, res, code, emit)
	}
	return acc.result()
}

// RunOne runs a single section. A section without Run is interactive and
// cannot run without a terminal.
func RunOne(ctx context.Context, sec Section, emit Emit) Result {
	if sec.Run == nil {
		return Result{Status: StatusFailed, Note: "interactive section requires terminal"}
	}
	if emit == nil {
		emit = func(string) {}
	}
	return sec.Run(ctx, emit)
}

// Run runs sections sequentially, emitting line and completion events.
func Run(ctx context.Context, sections []Section, emit func(RunEvent)) []Result {
	if emit == nil {
		emit = func(RunEvent) {}
	}
	results := make([]Result, len(sections))
	for i, sec := range sections {
		result := Result{Status: StatusSkipped, Note: "cancelled"}
		if ctx.Err() == nil {
			result = RunOne(ctx, sec, func(line string) {
				emit(RunEvent{Index: i, Line: line})
			})
		}
		results[i] = result
		emit(RunEvent{Index: i, Result: &result})
	}
	return results
}

// ClassifyExit maps a process exit code and its combined output to a status.
func ClassifyExit(code int, output string, okCodes []int, okPatterns []string) Status {
	return classify(code, output, okCodes, okPatterns)
}

func classify(code int, output string, okCodes []int, okPatterns []string) Status {
	if code == 0 || containsInt(okCodes, code) {
		return StatusOK
	}
	if matchesAny(output, okPatterns) {
		return StatusCurrent
	}
	return StatusFailed
}

func containsInt(values []int, target int) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func matchesAny(output string, patterns []string) bool {
	for _, pattern := range patterns {
		if strings.Contains(output, pattern) {
			return true
		}
	}
	return false
}

func cancelled() Result {
	return Result{Status: StatusFailed, Note: "cancelled"}
}

type stepAccumulator struct {
	firstFailure string
	failure      *Failure
	failed       bool
	allCurrent   bool
}

func newStepAccumulator(count int) *stepAccumulator {
	return &stepAccumulator{allCurrent: count > 0}
}

func (a *stepAccumulator) record(index int, step Step, res Result, exitCode *int, emit Emit) {
	switch res.Status {
	case StatusFailed:
		a.recordFailure(index, step, res.Note, exitCode, emit)
	case StatusCurrent:
	default:
		a.allCurrent = false
	}
}

func (a *stepAccumulator) recordFailure(index int, step Step, note string, exitCode *int, emit Emit) {
	a.allCurrent = false
	if step.BestEffort {
		emit("warning: " + step.Name + ": " + note)
		return
	}
	if !a.failed {
		a.failed = true
		a.firstFailure = note
		a.failure = &Failure{
			StepIndex: index,
			Command:   stepCommand(step),
			ExitCode:  exitCode,
		}
	}
}

func (a *stepAccumulator) result() Result {
	if a.failed {
		return Result{Status: StatusFailed, Note: a.firstFailure, Failure: a.failure}
	}
	if a.allCurrent {
		return Result{Status: StatusCurrent}
	}
	return Result{Status: StatusOK}
}

func stepCommand(step Step) string {
	if step.Shell != "" {
		return step.Shell
	}
	if len(step.Args) == 0 {
		return step.Name
	}
	return step.Name + " " + strings.Join(step.Args, " ")
}

func runStep(ctx context.Context, emit Emit, step Step) (Result, *int) {
	cmd := newCommand(ctx, step)
	writer := &lineWriter{emit: emit}
	cmd.Stdout = writer
	cmd.Stderr = writer

	err := cmd.Run()
	writer.Flush()
	if ctx.Err() != nil {
		return cancelled(), nil
	}
	code, exit := stepExit(err, cmd.ProcessState)
	status := classify(code, writer.outputString(), step.OKCodes, step.OKPatterns)
	if status == StatusFailed {
		return Result{Status: StatusFailed, Note: errorNote(err)}, exit
	}
	return Result{Status: status}, nil
}

// stepExit resolves the process exit code. When WaitDelay expires after the
// process exited but a child still holds the output pipes, cmd.Run returns
// exec.ErrWaitDelay; the process state still carries the real exit code.
func stepExit(err error, state *os.ProcessState) (int, *int) {
	if errors.Is(err, exec.ErrWaitDelay) && state != nil {
		code := state.ExitCode()
		return code, &code
	}
	return exitCode(err), exitCodePointer(err)
}

func newCommand(ctx context.Context, step Step) *exec.Cmd {
	var cmd *exec.Cmd
	if step.Shell != "" {
		cmd = exec.CommandContext(ctx, "/bin/sh", "-c", step.Shell)
	} else {
		cmd = exec.CommandContext(ctx, step.Name, step.Args...)
	}
	if len(step.Env) > 0 {
		cmd.Env = append(os.Environ(), step.Env...)
	}
	cmd.Stdin = nil
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
	}
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func exitCode(err error) int {
	if err == nil {
		return 0
	}
	if code := exitCodePointer(err); code != nil {
		return *code
	}
	return -1
}

func exitCodePointer(err error) *int {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return nil
	}
	code := exitErr.ExitCode()
	return &code
}

func errorNote(err error) string {
	if err != nil {
		return err.Error()
	}
	return "command failed"
}

type lineWriter struct {
	// mu guards line and output: on the WaitDelay expiry path a copy
	// goroutine may still be inside Write after cmd.Run returns and
	// Flush runs.
	mu     sync.Mutex
	emit   Emit
	line   []byte
	output []byte
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	n := len(p)
	w.captureOutput(p)
	for len(p) > 0 {
		i := bytes.IndexByte(p, '\n')
		if i < 0 {
			w.appendLine(p)
			break
		}
		w.appendLine(p[:i])
		w.emit(sanitizeLine(string(w.line)))
		w.line = w.line[:0]
		p = p[i+1:]
	}
	return n, nil
}

func (w *lineWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.line) == 0 {
		return
	}
	w.emit(sanitizeLine(string(w.line)))
	w.line = w.line[:0]
}

// outputString snapshots the captured output under the same lock.
func (w *lineWriter) outputString() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return string(w.output)
}

func (w *lineWriter) appendLine(p []byte) {
	room := maxLineBytes - len(w.line)
	if room <= 0 {
		return
	}
	if len(p) > room {
		p = p[:room]
	}
	w.line = append(w.line, p...)
}

func (w *lineWriter) captureOutput(p []byte) {
	room := maxOutputBytes - len(w.output)
	if room <= 0 {
		return
	}
	if len(p) > room {
		p = p[:room]
	}
	w.output = append(w.output, p...)
}

func sanitizeLine(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] == esc {
			i = skipEscape(line, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if r == '\t' || !unicode.IsControl(r) {
			out.WriteString(line[i : i+size])
		}
		i += size
	}
	return out.String()
}

func skipEscape(s string, i int) int {
	i++ // skip ESC
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[':
		return skipCSI(s, i+1)
	case ']':
		return skipOSC(s, i+1)
	default:
		return skipShortEscape(s, i)
	}
}

func skipCSI(s string, i int) int {
	for i < len(s) && inRange(s[i], 0x20, 0x3f) {
		i++
	}
	if i < len(s) && inRange(s[i], 0x40, 0x7e) {
		return i + 1
	}
	return i
}

func skipOSC(s string, i int) int {
	for i < len(s) {
		if s[i] == 0x07 {
			return i + 1
		}
		if strings.HasPrefix(s[i:], "\x1b\\") {
			return i + 2
		}
		i++
	}
	return i
}

func skipShortEscape(s string, i int) int {
	for i < len(s) && inRange(s[i], 0x20, 0x2f) {
		i++
	}
	if i < len(s) && inRange(s[i], 0x30, 0x7e) {
		return i + 1
	}
	return i
}

func inRange(b, lo, hi byte) bool {
	return b >= lo && b <= hi
}
