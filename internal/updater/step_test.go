package updater

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

func writeStepTestStub(t *testing.T, name, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
	return path
}

func TestClassifyExit(t *testing.T) {
	tests := []struct {
		name       string
		code       int
		output     string
		okCodes    []int
		okPatterns []string
		want       Status
	}{
		{
			name: "zero is ok",
			code: 0,
			want: StatusOK,
		},
		{
			name:    "extra ok code is ok",
			code:    11,
			okCodes: []int{0, 11},
			want:    StatusOK,
		},
		{
			name:       "matching pattern is current",
			code:       1,
			output:     "checking...\nNo new release found\n",
			okPatterns: []string{"No new release found", "no development version"},
			want:       StatusCurrent,
		},
		{
			name:       "unmatched nonzero is failed",
			code:       1,
			output:     "something broke",
			okPatterns: []string{"No new release found"},
			want:       StatusFailed,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := ClassifyExit(tt.code, tt.output, tt.okCodes, tt.okPatterns)
			if got != tt.want {
				t.Fatalf("ClassifyExit(%d, %q, %v, %v) = %v, want %v",
					tt.code, tt.output, tt.okCodes, tt.okPatterns, got, tt.want)
			}
		})
	}
}

func TestRunStepsStreamsLinesAndClosesStdin(t *testing.T) {
	stub := writeStepTestStub(t, "stream", `if read line; then exit 7; fi
echo out-line
echo err-line >&2
`)
	var lines []string
	res := RunSteps(context.Background(), func(line string) { lines = append(lines, line) }, Step{Name: stub})

	if res.Status != StatusOK || res.Note != "" {
		t.Fatalf("result = %+v, want OK with empty note", res)
	}
	if len(lines) != 2 {
		t.Fatalf("emitted lines = %q, want 2 lines", lines)
	}
	joined := strings.Join(lines, "\n")
	if !strings.Contains(joined, "out-line") || !strings.Contains(joined, "err-line") {
		t.Fatalf("emitted lines = %q, want out-line and err-line", lines)
	}
}

func TestRunStepsSanitizesOutput(t *testing.T) {
	stub := writeStepTestStub(t, "color", `printf '\033[31mred\033[0m\007\010\033]0;title\007clean\tok\n'
`)
	var lines []string
	res := RunSteps(context.Background(), func(line string) { lines = append(lines, line) }, Step{Name: stub})

	if res.Status != StatusOK {
		t.Fatalf("result = %+v, want OK", res)
	}
	if len(lines) != 1 {
		t.Fatalf("emitted lines = %q, want 1 line", lines)
	}
	if lines[0] != "redclean\tok" {
		t.Fatalf("sanitized line = %q, want %q", lines[0], "redclean\tok")
	}
	for i := 0; i < len(lines[0]); i++ {
		b := lines[0][i]
		if b == '\t' {
			continue
		}
		if b < 0x20 || b == 0x7f {
			t.Fatalf("sanitized line %q contains control byte %#x", lines[0], b)
		}
	}
}

func TestRunStepsContinuesAfterFailure(t *testing.T) {
	fail := writeStepTestStub(t, "fail", "exit 1\n")
	marker := filepath.Join(t.TempDir(), "marker")
	writeMarker := writeStepTestStub(t, "marker", "echo ran > \"$1\"\n")

	res := RunSteps(context.Background(), func(string) {},
		Step{Name: fail},
		Step{Name: writeMarker, Args: []string{marker}},
	)

	if res.Status != StatusFailed {
		t.Fatalf("result = %+v, want Failed", res)
	}
	if res.Note != "exit status 1" {
		t.Fatalf("note = %q, want %q", res.Note, "exit status 1")
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("marker file missing: %v", err)
	}
}

func TestShellStepRunsWithStubOnlyPath(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "brew", "")
	res := RunSteps(context.Background(), func(string) {}, Step{Name: "brew", Shell: "brew update"})
	if res.Status != StatusOK {
		t.Fatalf("status = %v", res.Status)
	}
	assertLog(t, env.logPath, "brew update")
}

func TestRunStepsRecordsFirstFailureMetadata(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "flaky", "exit 7")
	env.installStub(t, "later", "")
	res := RunSteps(context.Background(), func(string) {},
		Step{Name: "flaky", Shell: "flaky update"},
		Step{Name: "later", Shell: "later run"},
	)
	if res.Status != StatusFailed || res.Failure == nil {
		t.Fatalf("res = %+v", res)
	}
	if res.Failure.StepIndex != 0 || res.Failure.Command != "flaky update" {
		t.Fatalf("failure = %+v", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 7 {
		t.Fatalf("exit = %v", res.Failure.ExitCode)
	}
	assertLog(t, env.logPath, "flaky update", "later run")
}

func TestRunStepsKeepsFirstRequiredFailure(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "first", "exit 3")
	env.installStub(t, "second", "exit 4")
	res := RunSteps(context.Background(), func(string) {},
		Step{Name: "first", Shell: "first run"},
		Step{Name: "second", Shell: "second run"},
	)
	if res.Failure == nil || res.Failure.StepIndex != 0 || res.Failure.Command != "first run" {
		t.Fatalf("failure = %+v, want first step", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 3 {
		t.Fatalf("exit = %v, want 3", res.Failure.ExitCode)
	}
	assertLog(t, env.logPath, "first run", "second run")
}

func TestShellStepBestEffortWarningUsesStepName(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "bun", `if [ "$1" = upgrade ]; then exit 1; fi`)
	var lines []string
	res := RunSteps(context.Background(), func(line string) { lines = append(lines, line) },
		Step{Name: "bun", Shell: "bun upgrade", BestEffort: true},
		Step{Name: "bun", Shell: "bun update -g"},
	)
	if res.Status != StatusOK || res.Failure != nil {
		t.Fatalf("res = %+v, want OK without failure metadata", res)
	}
	if !slices.Contains(lines, "warning: bun: exit status 1") {
		t.Fatalf("lines = %q, want bun warning", lines)
	}
	assertLog(t, env.logPath, "bun upgrade", "bun update -g")
}

func TestStepAfterBestEffortFailureKeepsItsIndex(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "warn", "exit 1")
	env.installStub(t, "bad", "exit 3")
	res := RunSteps(context.Background(), func(string) {},
		Step{Name: "warn", Shell: "warn x", BestEffort: true},
		Step{Name: "bad", Shell: "bad y"},
	)
	if res.Failure == nil || res.Failure.StepIndex != 1 || res.Failure.Command != "bad y" {
		t.Fatalf("failure = %+v, want step 1 bad y", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 3 {
		t.Fatalf("exit = %v, want 3", res.Failure.ExitCode)
	}
}

func TestRunStepsStartErrorHasNoExitCode(t *testing.T) {
	newStubEnv(t)
	res := RunSteps(context.Background(), func(string) {}, Step{Name: "does-not-exist"})
	if res.Status != StatusFailed || res.Failure == nil {
		t.Fatalf("res = %+v, want failed with failure metadata", res)
	}
	if res.Failure.StepIndex != 0 || res.Failure.Command != "does-not-exist" {
		t.Fatalf("failure = %+v", res.Failure)
	}
	if res.Failure.ExitCode != nil {
		t.Fatalf("ExitCode = %d, want nil for start error", *res.Failure.ExitCode)
	}
}

func TestRunStepsBestEffort(t *testing.T) {
	fail := writeStepTestStub(t, "fail", "echo boom >&2\nexit 1\n")
	ok := writeStepTestStub(t, "ok", "echo after\n")

	var lines []string
	res := RunSteps(context.Background(), func(line string) { lines = append(lines, line) },
		Step{Name: fail, BestEffort: true},
		Step{Name: ok},
	)

	if res.Status != StatusOK || res.Note != "" {
		t.Fatalf("result = %+v, want OK with empty note", res)
	}
	var warned, after bool
	for _, line := range lines {
		if strings.HasPrefix(line, "warning:") {
			warned = true
		}
		if line == "after" {
			after = true
		}
	}
	if !warned {
		t.Fatalf("emitted lines = %q, want a warning: line", lines)
	}
	if !after {
		t.Fatalf("emitted lines = %q, want output from second step", lines)
	}
}

func TestRunStepsAllCurrent(t *testing.T) {
	stub := writeStepTestStub(t, "current", "echo 'No new release found'\nexit 1\n")
	step := Step{
		Name:       stub,
		OKPatterns: []string{"No new release found"},
	}

	res := RunSteps(context.Background(), func(string) {}, step, step)
	if res.Status != StatusCurrent {
		t.Fatalf("result = %+v, want Current", res)
	}
}

func TestRunStepsCancelKillsProcessGroup(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "grandchild.pid")
	stub := writeStepTestStub(t, "spawn", "sleep 30 &\necho $! > \"$1\"\nwait\n")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	done := make(chan Result, 1)
	go func() {
		done <- RunSteps(ctx, func(string) {}, Step{Name: stub, Args: []string{pidFile}})
	}()

	pid := waitForStepTestPID(t, pidFile)
	cancel()

	var res Result
	select {
	case res = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("RunSteps did not return within 2s after cancel")
	}
	if res.Status != StatusFailed || res.Note != "cancelled" {
		t.Fatalf("result = %+v, want Failed with note cancelled", res)
	}

	deadline := time.Now().Add(2 * time.Second)
	for {
		err := syscall.Kill(pid, 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("grandchild pid %d still alive: kill err = %v", pid, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestRunStreamsEventsAndResults(t *testing.T) {
	sections := []Section{
		{
			ID: "first",
			Run: func(ctx context.Context, emit Emit) Result {
				emit("line from first")
				return Result{Status: StatusOK}
			},
		},
		{
			ID: "second",
			Run: func(ctx context.Context, emit Emit) Result {
				return Result{Status: StatusCurrent}
			},
		},
	}

	var events []RunEvent
	results := Run(context.Background(), sections, func(ev RunEvent) { events = append(events, ev) })

	if len(results) != 2 {
		t.Fatalf("results len = %d, want 2", len(results))
	}
	if results[0].Status != StatusOK || results[1].Status != StatusCurrent {
		t.Fatalf("results = %+v, want OK then Current", results)
	}
	if len(events) != 3 {
		t.Fatalf("events = %+v, want 3 events", events)
	}
	if events[0].Index != 0 || events[0].Line != "line from first" || events[0].Result != nil {
		t.Fatalf("events[0] = %+v, want line event for index 0", events[0])
	}
	if events[1].Index != 0 || events[1].Result == nil || events[1].Result.Status != StatusOK {
		t.Fatalf("events[1] = %+v, want OK completion for index 0", events[1])
	}
	if events[2].Index != 1 || events[2].Result == nil || events[2].Result.Status != StatusCurrent {
		t.Fatalf("events[2] = %+v, want Current completion for index 1", events[2])
	}
}

func TestRunCancelFillsRemainingSkipped(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	started := make(chan struct{})
	secondRan := false
	sections := []Section{
		{
			ID: "first",
			Run: func(ctx context.Context, emit Emit) Result {
				close(started)
				<-ctx.Done()
				return Result{Status: StatusFailed, Note: "cancelled"}
			},
		},
		{
			ID: "second",
			Run: func(ctx context.Context, emit Emit) Result {
				secondRan = true
				return Result{Status: StatusOK}
			},
		},
	}

	var events []RunEvent
	done := make(chan []Result, 1)
	go func() {
		done <- Run(ctx, sections, func(ev RunEvent) { events = append(events, ev) })
	}()

	<-started
	cancel()

	var results []Result
	select {
	case results = <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Run did not return within 2s after cancel")
	}

	if len(results) != 2 {
		t.Fatalf("results len = %d, want 2", len(results))
	}
	if results[0] != (Result{Status: StatusFailed, Note: "cancelled"}) {
		t.Fatalf("results[0] = %+v, want Failed cancelled", results[0])
	}
	if results[1] != (Result{Status: StatusSkipped, Note: "cancelled"}) {
		t.Fatalf("results[1] = %+v, want Skipped cancelled", results[1])
	}
	if secondRan {
		t.Fatal("second section ran after cancellation")
	}

	completions := make(map[int]Result)
	for _, ev := range events {
		if ev.Result != nil {
			completions[ev.Index] = *ev.Result
		}
	}
	if len(completions) != 2 {
		t.Fatalf("completion events = %+v, want one per section", completions)
	}
	if completions[0] != (Result{Status: StatusFailed, Note: "cancelled"}) {
		t.Fatalf("completion[0] = %+v, want Failed cancelled", completions[0])
	}
	if completions[1] != (Result{Status: StatusSkipped, Note: "cancelled"}) {
		t.Fatalf("completion[1] = %+v, want Skipped cancelled", completions[1])
	}
}

func TestDefaultSelected(t *testing.T) {
	normal := Section{ID: "normal", Run: func(ctx context.Context, emit Emit) Result { return Result{Status: StatusOK} }}
	if !DefaultSelected(normal) {
		t.Fatal("DefaultSelected(normal) = false, want true")
	}

	interactive := Section{
		ID:          "interactive",
		Interactive: func() *exec.Cmd { return exec.Command("true") },
	}
	if DefaultSelected(interactive) {
		t.Fatal("DefaultSelected(interactive) = true, want false")
	}
}

func TestRunOneInteractiveRequiresTerminal(t *testing.T) {
	sec := Section{
		ID:          "interactive",
		Interactive: func() *exec.Cmd { return exec.Command("true") },
	}
	got := RunOne(context.Background(), sec, func(string) {})
	want := Result{Status: StatusFailed, Note: "interactive section requires terminal"}
	if got != want {
		t.Fatalf("RunOne() = %+v, want %+v", got, want)
	}
}

func TestStatusString(t *testing.T) {
	tests := []struct {
		status Status
		want   string
	}{
		{StatusOK, "ok"},
		{StatusCurrent, "current"},
		{StatusSkipped, "skipped"},
		{StatusFailed, "failed"},
	}
	for _, tt := range tests {
		if got := tt.status.String(); got != tt.want {
			t.Errorf("Status(%d).String() = %q, want %q", tt.status, got, tt.want)
		}
	}
}

func TestLineWriterConcurrentWriteAndFlush(t *testing.T) {
	var emitted atomic.Int64
	w := &lineWriter{emit: func(string) { emitted.Add(1) }}

	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 250; i++ {
				_, _ = w.Write([]byte("partial"))
				w.Flush()
				_, _ = w.Write([]byte("line\n"))
			}
		}()
	}
	wg.Wait()
	if emitted.Load() == 0 {
		t.Fatal("emitted = 0, want completed lines to be emitted")
	}
}

func TestRunStepsWaitDelayExitZeroIsSuccess(t *testing.T) {
	t.Parallel()
	res := RunSteps(context.Background(), func(string) {}, Step{Shell: "sleep 3 & exit 0"})
	if res.Status != StatusOK {
		t.Fatalf("status = %v, want OK; result = %+v", res.Status, res)
	}
	if res.Note != "" || res.Failure != nil {
		t.Fatalf("result = %+v, want OK with no note or failure metadata", res)
	}
}

func TestRunStepsWaitDelayNonZeroIsFailedWithExitCode(t *testing.T) {
	t.Parallel()
	res := RunSteps(context.Background(), func(string) {}, Step{Shell: "sleep 3 & exit 4"})
	if res.Status != StatusFailed || res.Failure == nil {
		t.Fatalf("result = %+v, want Failed with failure metadata", res)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 4 {
		t.Fatalf("failure exit code = %v, want 4", res.Failure.ExitCode)
	}
}

func waitForStepTestPID(t *testing.T, path string) int {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(path)
		if err == nil {
			pid, parseErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if parseErr == nil && pid > 0 {
				return pid
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("grandchild pid file %s was not written", path)
	return 0
}
