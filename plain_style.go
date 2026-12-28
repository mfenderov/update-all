package main

import (
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/mfenderov/update-all/v2/internal/updater"
	"golang.org/x/term"
)

const (
	ansiReset = "\x1b[0m"
	ansiBold  = "\x1b[1m"
	ansiDim   = "\x1b[2m"
	ansiRed   = "\x1b[31m"
	ansiGreen = "\x1b[32m"
)

// runStyle controls TTY-only layout and color for plain output.
type runStyle struct {
	tty   bool
	color bool
}

// newRunStyle detects whether out is a usable terminal for styled plain output.
func newRunStyle(out io.Writer) runStyle {
	file, ok := out.(*os.File)
	if !ok || file == nil {
		return runStyle{}
	}
	return detectRunStyle(term.IsTerminal(int(file.Fd())), os.Getenv("TERM"), os.Getenv("NO_COLOR"))
}

func detectRunStyle(isTerminal bool, termName, noColor string) runStyle {
	if !isTerminal || termName == "" || termName == "dumb" {
		return runStyle{}
	}
	return runStyle{tty: true, color: noColor == ""}
}

func (s runStyle) wrap(code, text string) string {
	if !s.color {
		return text
	}
	return code + text + ansiReset
}

func (s runStyle) bold(text string) string {
	return s.wrap(ansiBold, text)
}

func (s runStyle) dim(text string) string {
	return s.wrap(ansiDim, text)
}

func (s runStyle) header(index, total int, label string) string {
	if !s.tty {
		return fmt.Sprintf("━━━ %s ━━━", label)
	}
	return s.bold(fmt.Sprintf("━━━ [%d/%d] %s ━━━", index, total, label))
}

func (s runStyle) child(line string) string {
	if !s.tty {
		return line
	}
	return "  │ " + line
}

func (s runStyle) result(status updater.Status, line string) string {
	if !s.color {
		return line
	}
	switch status {
	case updater.StatusOK, updater.StatusCurrent:
		return s.colorGlyph(ansiGreen, line)
	case updater.StatusFailed:
		return s.colorGlyph(ansiRed, line)
	default:
		return s.dim(line)
	}
}

func (s runStyle) colorGlyph(code, line string) string {
	glyph, rest, found := strings.Cut(line, " ")
	if !found {
		return code + line + ansiReset
	}
	return code + glyph + ansiReset + " " + rest
}

func (s runStyle) footerCounts(line string) string {
	return s.dim(line)
}

func (s runStyle) allPassed(line string) string {
	return s.wrap(ansiGreen, line)
}
