package main

import (
	"context"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/mfenderov/update-all/v2/internal/format"
	"github.com/mfenderov/update-all/v2/internal/updater"
)

// sudoCheckNonInteractive is the plain-mode sudo preflight. It is a variable
// so tests can substitute a fake.
var sudoCheckNonInteractive = updater.SudoCheckNonInteractive

// runPlain runs the default-selected available sections sequentially and
// streams plain-text progress to out. It returns 0 when every section passed
// or no section ran (sudo skips do not fail the run) and 1 otherwise.
func runPlain(ctx context.Context, version string, sections []updater.Section, out io.Writer) int {
	return runPlainChosen(ctx, version, chosenSections(sections), out)
}

// runPlainChosen runs chosen sections sequentially and streams plain-text
// progress to out. It returns 0 when every section passed or no section ran
// (sudo skips do not fail the run) and 1 otherwise.
func runPlainChosen(ctx context.Context, version string, chosen []updater.Section, out io.Writer) int {
	return runPlainChosenStyle(ctx, version, chosen, out, newRunStyle(out))
}

func runPlainChosenStyle(ctx context.Context, version string, chosen []updater.Section, out io.Writer, style runStyle) int {
	started := time.Now()
	fmt.Fprintf(out, "update-all %s\n", version)
	runner := &plainRun{ctx: ctx, out: out, style: style, chosen: chosen}
	sudoSkipped := sudoSkippedSections(ctx, chosen)
	for i, sec := range chosen {
		runner.section(i+1, sec, sudoSkipped[sec.ID])
	}
	runner.footer(time.Since(started))
	if runner.stats.failed > 0 || runner.stats.cancelled {
		return 1
	}
	return 0
}

type plainStats struct {
	ok        int
	current   int
	skipped   int
	failed    int
	ran       int
	failedIDs []string
	cancelled bool
}

func (s *plainStats) record(id string, res updater.Result) {
	switch res.Status {
	case updater.StatusOK:
		s.ok++
	case updater.StatusCurrent:
		s.current++
	case updater.StatusSkipped:
		s.skipped++
	case updater.StatusFailed:
		s.failed++
		s.failedIDs = append(s.failedIDs, id)
	}
}

type plainRun struct {
	ctx    context.Context
	out    io.Writer
	style  runStyle
	chosen []updater.Section
	stats  plainStats
}

func (r *plainRun) section(index int, sec updater.Section, sudoSkipped bool) {
	if r.ctx.Err() != nil {
		r.skipped(fmt.Sprintf("– %s skipped: cancelled", sec.Label))
		r.stats.skipped++
		r.stats.cancelled = true
		return
	}
	if sudoSkipped {
		r.skipped(fmt.Sprintf("– %s skipped: needs sudo (no terminal)", sec.Label))
		r.stats.skipped++
		return
	}
	r.execute(index, sec)
}

func (r *plainRun) skipped(line string) {
	fmt.Fprintln(r.out, r.style.dim(line))
}

func (r *plainRun) execute(index int, sec updater.Section) {
	r.stats.ran++
	fmt.Fprintln(r.out, r.style.header(index, len(r.chosen), sec.Label))
	start := time.Now()
	res := updater.RunOne(r.ctx, sec, func(line string) {
		fmt.Fprintln(r.out, r.style.child(line))
	})
	line := plainResultLine(sec.Label, res, time.Since(start))
	fmt.Fprintln(r.out, r.style.result(res.Status, line))
	r.stats.record(sec.ID, res)
	if (res.Status == updater.StatusFailed && res.Note == "cancelled") || r.ctx.Err() != nil {
		r.stats.cancelled = true
	}
}

func (r *plainRun) footer(elapsed time.Duration) {
	counts := fmt.Sprintf("ok %d  current %d  skipped %d  failed %d  elapsed %s",
		r.stats.ok, r.stats.current, r.stats.skipped, r.stats.failed, format.Duration(elapsed))
	fmt.Fprintln(r.out, r.style.footerCounts(counts))
	if len(r.stats.failedIDs) > 0 {
		fmt.Fprintf(r.out, "Failed sections: %s\n", strings.Join(r.stats.failedIDs, " "))
	}
	if r.stats.cancelled {
		fmt.Fprintln(r.out, "Cancelled.")
	}
	r.verdict()
}

func (r *plainRun) verdict() {
	if r.stats.cancelled || len(r.stats.failedIDs) > 0 {
		return
	}
	if r.stats.ran > 0 {
		fmt.Fprintln(r.out, r.style.allPassed("All sections passed ✓"))
		return
	}
	fmt.Fprintln(r.out, "No sections ran.")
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

func plainResultLine(label string, res updater.Result, elapsed time.Duration) string {
	switch res.Status {
	case updater.StatusOK:
		return fmt.Sprintf("✓ %s ok (%s)", label, format.Duration(elapsed))
	case updater.StatusCurrent:
		return fmt.Sprintf("✓ %s already current", label)
	case updater.StatusFailed:
		return plainFailureLine(label, res)
	default:
		return plainWithNote(fmt.Sprintf("– %s skipped", label), res.Note)
	}
}

func plainFailureLine(label string, res updater.Result) string {
	if res.Failure == nil {
		return plainWithNote(fmt.Sprintf("✗ %s failed", label), res.Note)
	}
	line := fmt.Sprintf("✗ %s failed at step %d %q", label, res.Failure.StepIndex+1, res.Failure.Command)
	if res.Failure.ExitCode != nil && *res.Failure.ExitCode >= 0 {
		return fmt.Sprintf("%s (exit %d)", line, *res.Failure.ExitCode)
	}
	return plainWithNote(line, res.Note)
}

func plainWithNote(line, note string) string {
	if note == "" {
		return line
	}
	return line + ": " + note
}
