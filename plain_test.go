package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

func fakeSection(id string, available bool, res updater.Result, lines ...string) updater.Section {
	return updater.Section{
		ID:    id,
		Label: id,
		Available: func() (bool, string) {
			return available, ""
		},
		Run: func(ctx context.Context, emit updater.Emit) updater.Result {
			for _, line := range lines {
				emit(line)
			}
			return res
		},
	}
}

func interactiveFakeSection(id string) updater.Section {
	return updater.Section{
		ID:    id,
		Label: id,
		Available: func() (bool, string) {
			return true, ""
		},
		Interactive: func() *exec.Cmd {
			return exec.Command("true")
		},
	}
}

// stubSudoCheck replaces the plain-mode sudo preflight and returns a counter
// of its invocations.
func stubSudoCheck(t *testing.T, err error) *int {
	t.Helper()
	calls := new(int)
	orig := sudoCheckNonInteractive
	sudoCheckNonInteractive = func(context.Context) error {
		*calls++
		return err
	}
	t.Cleanup(func() { sudoCheckNonInteractive = orig })
	return calls
}

// stubSudoInvalidate replaces the sudo cleanup and returns a counter.
func stubSudoInvalidate(t *testing.T, err error) *int {
	t.Helper()
	calls := new(int)
	orig := sudoInvalidate
	sudoInvalidate = func(context.Context) error {
		*calls++
		return err
	}
	t.Cleanup(func() { sudoInvalidate = orig })
	return calls
}

func runPlainForTest(ctx context.Context, sections []updater.Section) (string, int) {
	var buf bytes.Buffer
	code := runPlain(ctx, "v1.0.0", sections, &buf)
	return buf.String(), code
}

func runPlainStyleForTest(ctx context.Context, sections []updater.Section, style runStyle) (string, int) {
	var buf bytes.Buffer
	code := runPlainChosenStyle(ctx, "v1.0.0", chosenSections(sections), &buf, style)
	return buf.String(), code
}

func assertContainsLine(t *testing.T, out, line string) {
	t.Helper()
	for _, got := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if got == line {
			return
		}
	}
	t.Fatalf("output missing line %q:\n%s", line, out)
}

func assertHasLinePrefix(t *testing.T, out, prefix string) string {
	t.Helper()
	for _, line := range strings.Split(strings.TrimSuffix(out, "\n"), "\n") {
		if strings.HasPrefix(line, prefix) {
			return line
		}
	}
	t.Fatalf("output missing line starting with %q:\n%s", prefix, out)
	return ""
}

var durationPattern = regexp.MustCompile(`^(\d+ms|\d+\.\ds|\d+m\d{2}s)$`)

// assertCountsLine checks the counts line starts with prefix (which ends in
// "elapsed ") and finishes with a format.Duration value.
func assertCountsLine(t *testing.T, out, prefix string) {
	t.Helper()
	line := assertHasLinePrefix(t, out, prefix)
	elapsed := strings.TrimPrefix(line, prefix)
	if !durationPattern.MatchString(elapsed) {
		t.Fatalf("counts elapsed = %q, want format.Duration value in line %q", elapsed, line)
	}
}

func assertNoAllPassed(t *testing.T, out string) {
	t.Helper()
	if strings.Contains(out, "All sections passed") {
		t.Fatalf("output must not claim all sections passed:\n%s", out)
	}
}

// assertDurationResultLine checks a result line starting with prefix (which
// ends in " (") finishes with a format.Duration value and ")".
func assertDurationResultLine(t *testing.T, out, prefix string) {
	t.Helper()
	line := assertHasLinePrefix(t, out, prefix)
	duration := strings.TrimSuffix(strings.TrimPrefix(line, prefix), ")")
	if !durationPattern.MatchString(duration) {
		t.Fatalf("result line = %q, want format.Duration value after %q", line, prefix)
	}
}

func TestPlainVersionAndOK(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}, "brew updated"),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	if lines[0] != "update-all v1.0.0" {
		t.Fatalf("first line = %q, want %q", lines[0], "update-all v1.0.0")
	}
	assertContainsLine(t, out, "━━━ brew ━━━")
	assertContainsLine(t, out, "brew updated")
	assertDurationResultLine(t, out, "✓ brew ok (")
	assertCountsLine(t, out, "ok 1  current 0  skipped 0  failed 0  elapsed ")
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainCurrent(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("npm", true, updater.Result{Status: updater.StatusCurrent}),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	assertContainsLine(t, out, "✓ npm already current")
	assertCountsLine(t, out, "ok 0  current 1  skipped 0  failed 0  elapsed ")
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainSkippedWithAndWithoutNote(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("uv", true, updater.Result{Status: updater.StatusSkipped, Note: "not installed"}),
		fakeSection("pipx", true, updater.Result{Status: updater.StatusSkipped}),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (skipped is not a failure); output:\n%s", code, out)
	}
	assertContainsLine(t, out, "– uv skipped: not installed")
	assertContainsLine(t, out, "– pipx skipped")
	assertCountsLine(t, out, "ok 0  current 0  skipped 2  failed 0  elapsed ")
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainFailedSummaryAndOrder(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}),
		fakeSection("npm", true, updater.Result{Status: updater.StatusFailed, Note: "exit status 1"}),
		fakeSection("uv", true, updater.Result{Status: updater.StatusFailed}),
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	assertContainsLine(t, out, "✗ npm failed: exit status 1")
	assertContainsLine(t, out, "✗ uv failed")
	assertCountsLine(t, out, "ok 1  current 0  skipped 0  failed 2  elapsed ")
	assertContainsLine(t, out, "Failed sections: npm uv")
	assertNoAllPassed(t, out)
}

func TestPlainChoosesOnlyAvailableDefaultSelected(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("missing", false, updater.Result{Status: updater.StatusOK}),
		interactiveFakeSection("release-upgrade"),
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if strings.Contains(out, "missing") || strings.Contains(out, "release-upgrade") {
		t.Fatalf("unavailable/interactive sections must not appear:\n%s", out)
	}
	assertContainsLine(t, out, "━━━ brew ━━━")
	assertCountsLine(t, out, "ok 1  current 0  skipped 0  failed 0  elapsed ")
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainSudoSkipAtCanonicalPosition(t *testing.T) {
	calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
	invalidate := stubSudoInvalidate(t, nil)
	aptRan := false
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		aptRan = true
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}),
		apt,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (sudo skip is not a failure); output:\n%s", code, out)
	}
	if *calls != 1 {
		t.Fatalf("sudo preflight calls = %d, want 1", *calls)
	}
	if *invalidate != 0 {
		t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
	}
	if aptRan {
		t.Fatalf("apt must not run when sudo preflight fails")
	}
	skip := "– apt skipped: needs sudo (no terminal)"
	assertContainsLine(t, out, skip)
	if strings.Contains(out, "━━━ apt ━━━") {
		t.Fatalf("sudo-skipped section must not print a header:\n%s", out)
	}
	brewOK := strings.Index(out, "✓ brew ok")
	if brewOK < 0 || brewOK > strings.Index(out, skip) {
		t.Fatalf("sudo skip line must follow earlier sections:\n%s", out)
	}
	assertCountsLine(t, out, "ok 1  current 0  skipped 1  failed 0  elapsed ")
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainSudoOKRunsOSSection(t *testing.T) {
	calls := stubSudoCheck(t, nil)
	invalidate := stubSudoInvalidate(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	out, code := runPlainForTest(context.Background(), []updater.Section{apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if *calls != 1 {
		t.Fatalf("sudo preflight calls = %d, want 1", *calls)
	}
	if *invalidate != 1 {
		t.Fatalf("sudo invalidate calls = %d, want 1", *invalidate)
	}
	assertContainsLine(t, out, "━━━ apt ━━━")
	assertDurationResultLine(t, out, "✓ apt ok (")
	assertCountsLine(t, out, "ok 1  current 0  skipped 0  failed 0  elapsed ")
}

func TestPlainSudoSkipUsesSudoField(t *testing.T) {
	t.Run("apt ID without Sudo runs without preflight", func(t *testing.T) {
		calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
		invalidate := stubSudoInvalidate(t, nil)
		out, code := runPlainForTest(context.Background(), []updater.Section{
			fakeSection("apt", true, updater.Result{Status: updater.StatusOK}),
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
		}
		if *calls != 0 {
			t.Fatalf("sudo preflight calls = %d, want 0", *calls)
		}
		if *invalidate != 0 {
			t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
		}
		assertContainsLine(t, out, "━━━ apt ━━━")
		assertDurationResultLine(t, out, "✓ apt ok (")
	})

	t.Run("custom ID with Sudo is skipped", func(t *testing.T) {
		calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
		invalidate := stubSudoInvalidate(t, nil)
		customRan := false
		custom := fakeSection("custom", true, updater.Result{Status: updater.StatusOK})
		custom.Sudo = true
		custom.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			customRan = true
			return updater.Result{Status: updater.StatusOK}
		}
		out, code := runPlainForTest(context.Background(), []updater.Section{custom})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
		}
		if *calls != 1 {
			t.Fatalf("sudo preflight calls = %d, want 1", *calls)
		}
		if *invalidate != 0 {
			t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
		}
		if customRan {
			t.Fatal("custom sudo section must not run when sudo preflight fails")
		}
		assertContainsLine(t, out, "– custom skipped: needs sudo (no terminal)")
		if strings.Contains(out, "━━━ custom ━━━") {
			t.Fatalf("sudo-skipped section must not print a header:\n%s", out)
		}
		assertCountsLine(t, out, "ok 0  current 0  skipped 1  failed 0  elapsed ")
		assertContainsLine(t, out, "No sections ran.")
		assertNoAllPassed(t, out)
	})
}

func TestPlainSudoCheckAndCleanupHappenAtSudoSection(t *testing.T) {
	var order []string
	origCheck, origInvalidate := sudoCheckNonInteractive, sudoInvalidate
	sudoCheckNonInteractive = func(context.Context) error { order = append(order, "check"); return nil }
	sudoInvalidate = func(context.Context) error { order = append(order, "cleanup"); return nil }
	t.Cleanup(func() { sudoCheckNonInteractive, sudoInvalidate = origCheck, origInvalidate })

	brew := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
	brew.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		order = append(order, "brew")
		return updater.Result{Status: updater.StatusOK}
	}
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		order = append(order, "apt")
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(context.Background(), []updater.Section{brew, apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if got := strings.Join(order, ","); got != "brew,check,apt,cleanup" {
		t.Fatalf("order = %q, want brew,check,apt,cleanup", got)
	}
}

func TestPlainSudoCleanupRunsWhenSectionFails(t *testing.T) {
	stubSudoCheck(t, nil)
	invalidate := stubSudoInvalidate(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusFailed, Note: "boom"})
	apt.Sudo = true
	out, code := runPlainForTest(context.Background(), []updater.Section{apt})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	if *invalidate != 1 {
		t.Fatalf("invalidate calls = %d, want 1", *invalidate)
	}
}

func TestPlainCancelledBeforeSudoSectionSkipsSudoCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	checkCalls, invalidateCalls := stubSudoCheck(t, errors.New("must not be called")), stubSudoInvalidate(t, errors.New("must not be called"))
	brew := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
	brew.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		cancel()
		return updater.Result{Status: updater.StatusOK}
	}
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	out, _ := runPlainForTest(ctx, []updater.Section{brew, apt})
	if *checkCalls != 0 || *invalidateCalls != 0 {
		t.Fatalf("sudo calls = %d/%d, want 0/0; output:\n%s", *checkCalls, *invalidateCalls, out)
	}
	if !strings.Contains(out, "– apt skipped: cancelled") {
		t.Fatalf("missing cancelled skip:\n%s", out)
	}
}

func TestPlainCancelledDuringSudoProbeReportsCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	orig := sudoCheckNonInteractive
	sudoCheckNonInteractive = func(context.Context) error {
		// SIGINT/SIGTERM interrupts the probe itself: it cancels the
		// run context and fails.
		cancel()
		return errors.New("signal: interrupted")
	}
	t.Cleanup(func() { sudoCheckNonInteractive = orig })
	invalidate := stubSudoInvalidate(t, nil)
	aptRan := false
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		aptRan = true
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(ctx, []updater.Section{apt})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	if aptRan {
		t.Fatal("apt must not run after a cancelled sudo probe")
	}
	if *invalidate != 0 {
		t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
	}
	assertContainsLine(t, out, "– apt skipped: cancelled")
	if strings.Contains(out, "needs sudo (no terminal)") {
		t.Fatalf("cancelled probe must not be reported as a sudo skip:\n%s", out)
	}
	assertContainsLine(t, out, "Cancelled.")
	assertNoAllPassed(t, out)
}

func TestPlainNoSudoCheckWithoutOSSection(t *testing.T) {
	calls := stubSudoCheck(t, errors.New("must not be called"))
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if *calls != 0 {
		t.Fatalf("sudo preflight calls = %d, want 0", *calls)
	}
}

func TestPlainCancelledBetweenSections(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	firstRan := false
	secondRan := false
	first := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
	first.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		firstRan = true
		cancel()
		return updater.Result{Status: updater.StatusOK}
	}
	second := fakeSection("npm", true, updater.Result{Status: updater.StatusOK})
	second.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		secondRan = true
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(ctx, []updater.Section{first, second})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	if !firstRan || secondRan {
		t.Fatalf("firstRan=%v secondRan=%v, want true/false", firstRan, secondRan)
	}
	assertContainsLine(t, out, "– npm skipped: cancelled")
	assertCountsLine(t, out, "ok 1  current 0  skipped 1  failed 0  elapsed ")
	assertContainsLine(t, out, "Cancelled.")
	if strings.Contains(out, "Failed sections:") {
		t.Fatalf("not-started cancelled section must not be listed as failed:\n%s", out)
	}
	assertNoAllPassed(t, out)
}

func TestPlainCancelledDuringSection(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	sec := fakeSection("brew", true, updater.Result{Status: updater.StatusFailed, Note: "cancelled"})
	sec.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		cancel()
		return updater.Result{Status: updater.StatusFailed, Note: "cancelled"}
	}
	out, code := runPlainForTest(ctx, []updater.Section{sec})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	assertContainsLine(t, out, "✗ brew failed: cancelled")
	assertCountsLine(t, out, "ok 0  current 0  skipped 0  failed 1  elapsed ")
	assertContainsLine(t, out, "Failed sections: brew")
	assertContainsLine(t, out, "Cancelled.")
	assertNoAllPassed(t, out)
}

func TestPlainZeroSections(t *testing.T) {
	out, code := runPlainForTest(context.Background(), nil)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	assertCountsLine(t, out, "ok 0  current 0  skipped 0  failed 0  elapsed ")
	assertContainsLine(t, out, "No sections ran.")
	assertNoAllPassed(t, out)
}

func TestPlainZeroChosenSections(t *testing.T) {
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("missing", false, updater.Result{Status: updater.StatusOK}),
		interactiveFakeSection("release-upgrade"),
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	assertCountsLine(t, out, "ok 0  current 0  skipped 0  failed 0  elapsed ")
	assertContainsLine(t, out, "No sections ran.")
	assertNoAllPassed(t, out)
}

func TestPlainSudoSkipOnlySection(t *testing.T) {
	stubSudoCheck(t, errors.New("sudo: a password is required"))
	aptRan := false
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		aptRan = true
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(context.Background(), []updater.Section{apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (sudo skip is not a failure); output:\n%s", code, out)
	}
	if aptRan {
		t.Fatal("apt must not run when sudo preflight fails")
	}
	assertContainsLine(t, out, "– apt skipped: needs sudo (no terminal)")
	assertCountsLine(t, out, "ok 0  current 0  skipped 1  failed 0  elapsed ")
	assertContainsLine(t, out, "No sections ran.")
	assertNoAllPassed(t, out)
}

func TestPlainCountsAndFailedIDs(t *testing.T) {
	bad := fakeSection("bad-id", true, updater.Result{Status: updater.StatusFailed, Note: "boom"})
	bad.Label = "Bad Label"
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("alpha", true, updater.Result{Status: updater.StatusOK}),
		fakeSection("beta", true, updater.Result{Status: updater.StatusCurrent}),
		fakeSection("gamma", true, updater.Result{Status: updater.StatusSkipped, Note: "not installed"}),
		bad,
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	assertContainsLine(t, out, "✗ Bad Label failed: boom")
	assertCountsLine(t, out, "ok 1  current 1  skipped 1  failed 1  elapsed ")
	assertContainsLine(t, out, "Failed sections: bad-id")
	assertNoAllPassed(t, out)
}

func TestPlainFailureMetadataLine(t *testing.T) {
	exitCode := 3
	res := updater.Result{
		Status: updater.StatusFailed,
		Note:   "exit status 3",
		Failure: &updater.Failure{
			StepIndex: 1,
			Command:   "npm update -g",
			ExitCode:  &exitCode,
		},
	}
	out, code := runPlainForTest(context.Background(), []updater.Section{
		fakeSection("npm", true, res),
	})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	assertContainsLine(t, out, `✗ npm failed at step 2 "npm update -g" (exit 3)`)
	if strings.Contains(out, "exit status 3") {
		t.Fatalf("failure line must not fall back to Go exit status note:\n%s", out)
	}
	assertCountsLine(t, out, "ok 0  current 0  skipped 0  failed 1  elapsed ")
	assertContainsLine(t, out, "Failed sections: npm")
	assertNoAllPassed(t, out)
}

func TestPlainFailureMetadataWithoutUsableExitCode(t *testing.T) {
	negative := -1
	cases := []struct {
		name   string
		result updater.Result
		want   string
	}{
		{
			name: "nil exit code uses note",
			result: updater.Result{
				Status:  updater.StatusFailed,
				Note:    "start failed",
				Failure: &updater.Failure{StepIndex: 0, Command: "tool update"},
			},
			want: `✗ tool failed at step 1 "tool update": start failed`,
		},
		{
			name: "negative exit code uses note",
			result: updater.Result{
				Status:  updater.StatusFailed,
				Note:    "signal: killed",
				Failure: &updater.Failure{StepIndex: 2, Command: "sig cmd", ExitCode: &negative},
			},
			want: `✗ tool failed at step 3 "sig cmd": signal: killed`,
		},
		{
			name: "nil exit code and empty note omits colon",
			result: updater.Result{
				Status:  updater.StatusFailed,
				Failure: &updater.Failure{StepIndex: 0, Command: "tool update"},
			},
			want: `✗ tool failed at step 1 "tool update"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out, code := runPlainForTest(context.Background(), []updater.Section{
				fakeSection("tool", true, tc.result),
			})
			if code != 1 {
				t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
			}
			assertContainsLine(t, out, tc.want)
		})
	}
}

func TestPlainResultLineDurations(t *testing.T) {
	cases := []struct {
		elapsed time.Duration
		want    string
	}{
		{0, "✓ slow ok (0ms)"},
		{250 * time.Millisecond, "✓ slow ok (250ms)"},
		{1500 * time.Millisecond, "✓ slow ok (1.5s)"},
		{65 * time.Second, "✓ slow ok (1m05s)"},
	}
	for _, tc := range cases {
		got := plainResultLine("slow", updater.Result{Status: updater.StatusOK}, tc.elapsed)
		if got != tc.want {
			t.Fatalf("plainResultLine(%v) = %q, want %q", tc.elapsed, got, tc.want)
		}
	}
	if got := plainResultLine("npm", updater.Result{Status: updater.StatusCurrent}, 2*time.Second); got != "✓ npm already current" {
		t.Fatalf("current line = %q, want %q", got, "✓ npm already current")
	}
}
