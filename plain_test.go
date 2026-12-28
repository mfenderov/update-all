package main

import (
	"bytes"
	"context"
	"errors"
	"os/exec"
	"strings"
	"testing"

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

func runPlainForTest(ctx context.Context, sections []updater.Section) (string, int) {
	var buf bytes.Buffer
	code := runPlain(ctx, "v1.0.0", sections, &buf)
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
	assertContainsLine(t, out, "✓ brew ok (0s)")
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
	assertContainsLine(t, out, "Failed sections: npm uv")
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
}

func TestPlainSudoSkipAtCanonicalPosition(t *testing.T) {
	calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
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
	assertContainsLine(t, out, "All sections passed ✓")
}

func TestPlainSudoOKRunsOSSection(t *testing.T) {
	calls := stubSudoCheck(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	out, code := runPlainForTest(context.Background(), []updater.Section{apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if *calls != 1 {
		t.Fatalf("sudo preflight calls = %d, want 1", *calls)
	}
	assertContainsLine(t, out, "━━━ apt ━━━")
	assertContainsLine(t, out, "✓ apt ok (0s)")
}

func TestPlainSudoSkipUsesSudoField(t *testing.T) {
	t.Run("apt ID without Sudo runs without preflight", func(t *testing.T) {
		calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
		out, code := runPlainForTest(context.Background(), []updater.Section{
			fakeSection("apt", true, updater.Result{Status: updater.StatusOK}),
		})
		if code != 0 {
			t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
		}
		if *calls != 0 {
			t.Fatalf("sudo preflight calls = %d, want 0", *calls)
		}
		assertContainsLine(t, out, "━━━ apt ━━━")
		assertContainsLine(t, out, "✓ apt ok (0s)")
	})

	t.Run("custom ID with Sudo is skipped", func(t *testing.T) {
		calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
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
		if customRan {
			t.Fatal("custom sudo section must not run when sudo preflight fails")
		}
		assertContainsLine(t, out, "– custom skipped: needs sudo (no terminal)")
		if strings.Contains(out, "━━━ custom ━━━") {
			t.Fatalf("sudo-skipped section must not print a header:\n%s", out)
		}
	})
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
	assertContainsLine(t, out, "Failed sections: npm")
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
	assertContainsLine(t, out, "Failed sections: brew")
}
