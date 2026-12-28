package main

import (
	"bytes"
	"context"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

var ansiEscapePattern = regexp.MustCompile(`\x1b\[[0-9;]*m`)

func stripANSI(s string) string {
	return ansiEscapePattern.ReplaceAllString(s, "")
}

func TestDetectRunStyle(t *testing.T) {
	cases := []struct {
		name       string
		isTerminal bool
		termName   string
		noColor    string
		want       runStyle
	}{
		{"terminal with color", true, "xterm-256color", "", runStyle{tty: true, color: true}},
		{"terminal with NO_COLOR", true, "xterm-256color", "1", runStyle{tty: true}},
		{"not a terminal", false, "xterm-256color", "", runStyle{}},
		{"empty TERM", true, "", "", runStyle{}},
		{"dumb TERM", true, "dumb", "", runStyle{}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := detectRunStyle(tc.isTerminal, tc.termName, tc.noColor)
			if got != tc.want {
				t.Fatalf("detectRunStyle(%v, %q, %q) = %+v, want %+v",
					tc.isTerminal, tc.termName, tc.noColor, got, tc.want)
			}
		})
	}
}

func TestNewRunStyleRejectsNonTerminalWriters(t *testing.T) {
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("NO_COLOR", "")
	if got := newRunStyle(&bytes.Buffer{}); got != (runStyle{}) {
		t.Fatalf("newRunStyle(buffer) = %+v, want zero style", got)
	}
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatalf("os.Pipe: %v", err)
	}
	defer r.Close()
	defer w.Close()
	if got := newRunStyle(w); got != (runStyle{}) {
		t.Fatalf("newRunStyle(pipe) = %+v, want zero style", got)
	}
}

func TestRunStyleHeaderAndChild(t *testing.T) {
	color := runStyle{tty: true, color: true}
	header := color.header(1, 2, "brew")
	if !strings.HasPrefix(header, "\x1b[1m") {
		t.Fatalf("TTY header = %q, want bold ANSI", header)
	}
	if stripped := stripANSI(header); stripped != "━━━ [1/2] brew ━━━" {
		t.Fatalf("stripped TTY header = %q, want indexed header", stripped)
	}
	if got := color.child("brew updated"); got != "  │ brew updated" {
		t.Fatalf("TTY child line = %q, want prefixed line", got)
	}

	noColor := runStyle{tty: true}
	if got := noColor.header(2, 2, "npm"); got != "━━━ [2/2] npm ━━━" {
		t.Fatalf("NO_COLOR header = %q, want indexed header without ANSI", got)
	}
	if got := noColor.child("npm updated"); got != "  │ npm updated" {
		t.Fatalf("NO_COLOR child line = %q, want prefixed line", got)
	}

	plain := runStyle{}
	if got := plain.header(1, 2, "brew"); got != "━━━ brew ━━━" {
		t.Fatalf("plain header = %q, want unindexed header", got)
	}
	if got := plain.child("brew updated"); got != "brew updated" {
		t.Fatalf("plain child line = %q, want unprefixed line", got)
	}
}

func TestRunStyleResultColors(t *testing.T) {
	color := runStyle{tty: true, color: true}
	okLine := color.result(updater.StatusOK, "✓ x ok (250ms)")
	if okLine != "\x1b[32m✓\x1b[0m x ok (250ms)" {
		t.Fatalf("ok result line = %q, want green glyph", okLine)
	}
	failLine := color.result(updater.StatusFailed, "✗ x failed: boom")
	if failLine != "\x1b[31m✗\x1b[0m x failed: boom" {
		t.Fatalf("failed result line = %q, want red glyph", failLine)
	}
	if got := color.result(updater.StatusSkipped, "– x skipped"); !strings.HasPrefix(got, "\x1b[2m") {
		t.Fatalf("skipped result line = %q, want dim line", got)
	}

	noColor := runStyle{tty: true}
	if got := noColor.result(updater.StatusOK, "✓ x ok (250ms)"); got != "✓ x ok (250ms)" {
		t.Fatalf("NO_COLOR result line = %q, want unstyled line", got)
	}
}

func TestPlainTTYStyling(t *testing.T) {
	out, code := runPlainStyleForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}, "brew updated"),
		fakeSection("npm", true, updater.Result{Status: updater.StatusCurrent}),
	}, runStyle{tty: true, color: true})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if !strings.Contains(out, "\x1b[") {
		t.Fatalf("TTY output missing ANSI styling:\n%q", out)
	}
	stripped := stripANSI(out)
	assertContainsLine(t, stripped, "━━━ [1/2] brew ━━━")
	assertContainsLine(t, stripped, "  │ brew updated")
	assertDurationResultLine(t, stripped, "✓ brew ok (")
	assertContainsLine(t, stripped, "━━━ [2/2] npm ━━━")
	assertContainsLine(t, stripped, "✓ npm already current")
	assertContainsLine(t, stripped, "All sections passed ✓")
	if !strings.Contains(out, "\x1b[1m━━━ [1/2] brew ━━━\x1b[0m") {
		t.Fatalf("TTY header must be bold:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[2mok 1  current 1  skipped 0  failed 0  elapsed ") {
		t.Fatalf("TTY counts footer must be dim:\n%q", out)
	}
	if !strings.Contains(out, "\x1b[32m✓\x1b[0m") {
		t.Fatalf("TTY OK glyph must be green:\n%q", out)
	}
}

func TestPlainTTYWithoutColor(t *testing.T) {
	out, code := runPlainStyleForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}, "brew updated"),
	}, runStyle{tty: true})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("NO_COLOR output must not contain ANSI escapes:\n%q", out)
	}
	assertContainsLine(t, out, "━━━ [1/1] brew ━━━")
	assertContainsLine(t, out, "  │ brew updated")
	assertDurationResultLine(t, out, "✓ brew ok (")
}

func TestPlainNonTTYNoStyling(t *testing.T) {
	out, code := runPlainStyleForTest(context.Background(), []updater.Section{
		fakeSection("brew", true, updater.Result{Status: updater.StatusOK}, "brew updated"),
	}, runStyle{})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("non-TTY output must not contain ANSI escapes:\n%q", out)
	}
	if strings.Contains(out, "[1/1]") {
		t.Fatalf("non-TTY output must not contain section index:\n%s", out)
	}
	if strings.Contains(out, "  │ ") {
		t.Fatalf("non-TTY output must not contain child prefix:\n%s", out)
	}
	assertContainsLine(t, out, "━━━ brew ━━━")
	assertContainsLine(t, out, "brew updated")
}
