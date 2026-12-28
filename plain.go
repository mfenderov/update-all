package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// sudoCheckNonInteractive is the plain-mode sudo preflight. It is a variable
// so tests can substitute a fake.
var sudoCheckNonInteractive = updater.SudoCheckNonInteractive

// runPlain runs the default-selected available sections sequentially and
// streams plain-text progress to out. It returns 0 when every section passed
// (sudo skips do not fail the run) and 1 otherwise.
func runPlain(ctx context.Context, version string, sections []updater.Section, out io.Writer) int {
	return runPlainChosen(ctx, version, chosenSections(sections), out)
}

// runPlainChosen runs chosen sections sequentially and streams plain-text
// progress to out. It returns 0 when every section passed (sudo skips do not
// fail the run) and 1 otherwise.
func runPlainChosen(ctx context.Context, version string, chosen []updater.Section, out io.Writer) int {
	fmt.Fprintf(out, "update-all %s\n", version)
	sudoSkipped := sudoSkippedSections(ctx, chosen)
	var failed []string
	for _, sec := range chosen {
		if ctx.Err() != nil {
			fmt.Fprintf(out, "– %s skipped: cancelled\n", sec.Label)
			failed = append(failed, sec.Label)
			continue
		}
		if sudoSkipped[sec.ID] {
			fmt.Fprintf(out, "– %s skipped: needs sudo (no terminal)\n", sec.Label)
			continue
		}
		if runPlainSection(ctx, sec, out) {
			failed = append(failed, sec.Label)
		}
	}
	if len(failed) == 0 {
		fmt.Fprintln(out, "All sections passed ✓")
		return 0
	}
	fmt.Fprintf(out, "Failed sections: %s\n", strings.Join(failed, " "))
	return 1
}

// chosenSections returns the available, default-selected sections in their
// canonical order. Interactive sections are never default-selected.
func chosenSections(sections []updater.Section) []updater.Section {
	var chosen []updater.Section
	for _, sec := range sections {
		if !sectionAvailable(sec) || !updater.DefaultSelected(sec) {
			continue
		}
		chosen = append(chosen, sec)
	}
	return chosen
}

func sectionAvailable(sec updater.Section) bool {
	if sec.Available == nil {
		return true
	}
	available, _ := sec.Available()
	return available
}

// sudoSkippedSections reports the section IDs to skip because sudo would need
// a password and there is no terminal to prompt on.
func sudoSkippedSections(ctx context.Context, chosen []updater.Section) map[string]bool {
	skipped := map[string]bool{}
	if !updater.RequiresSudo(chosen) {
		return skipped
	}
	if sudoCheckNonInteractive(ctx) == nil {
		return skipped
	}
	for _, sec := range chosen {
		if sec.Sudo {
			skipped[sec.ID] = true
		}
	}
	return skipped
}

// runPlainSection runs one section, streaming its lines and result line.
// It reports whether the section failed.
func runPlainSection(ctx context.Context, sec updater.Section, out io.Writer) bool {
	fmt.Fprintf(out, "━━━ %s ━━━\n", sec.Label)
	start := time.Now()
	res := updater.RunOne(ctx, sec, func(line string) {
		fmt.Fprintln(out, line)
	})
	fmt.Fprintln(out, plainResultLine(sec.Label, res, time.Since(start)))
	return res.Status == updater.StatusFailed
}

func plainResultLine(label string, res updater.Result, elapsed time.Duration) string {
	switch res.Status {
	case updater.StatusOK:
		return fmt.Sprintf("✓ %s ok (%ds)", label, int(elapsed.Seconds()))
	case updater.StatusCurrent:
		return fmt.Sprintf("✓ %s already current", label)
	case updater.StatusFailed:
		return plainWithNote(fmt.Sprintf("✗ %s failed", label), res.Note)
	default:
		return plainWithNote(fmt.Sprintf("– %s skipped", label), res.Note)
	}
}

func plainWithNote(line, note string) string {
	if note == "" {
		return line
	}
	return line + ": " + note
}
