package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// sectionStart is the first NDJSON event for a running section.
type sectionStart struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Label string `json:"label"`
}

// lineEvent is one output line emitted by a running section.
type lineEvent struct {
	Type string `json:"type"`
	ID   string `json:"id"`
	Line string `json:"line"`
}

// failedStep identifies the first required step failure of a section.
type failedStep struct {
	Index   int    `json:"index"`
	Command string `json:"command"`
}

// sectionResult is emitted when a section finishes or is skipped.
type sectionResult struct {
	Type       string      `json:"type"`
	ID         string      `json:"id"`
	Label      string      `json:"label"`
	Status     string      `json:"status"`
	Note       string      `json:"note"`
	DurationMS int64       `json:"duration_ms"`
	ExitCode   *int        `json:"exit_code,omitempty"`
	FailedStep *failedStep `json:"failed_step,omitempty"`
}

// summaryEvent is the final NDJSON event of a run.
type summaryEvent struct {
	Type       string   `json:"type"`
	OK         bool     `json:"ok"`
	Failed     []string `json:"failed"`
	Skipped    []string `json:"skipped"`
	Ran        int      `json:"ran"`
	Cancelled  bool     `json:"cancelled"`
	DurationMS int64    `json:"duration_ms"`
	Version    string   `json:"version"`
}

// runRun implements the run subcommand: plain or NDJSON output for the
// default-selected sections or the named section IDs.
func runRun(args []string, stdout, stderr io.Writer) int {
	asJSON := hasRawFlag(args, "--json")
	parsed, err := parseArgs(args, nil, map[string]bool{"json": true, "help": true})
	if err != nil {
		return writeUsageError(stderr, asJSON, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, runUsage)
		return 0
	}
	updater.EnsureBrewOnPath()
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	entries, err := store.Catalog()
	if err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	chosen, details := selectSections(entries, parsed.positionals)
	if len(details) > 0 {
		selectionErr := invalidSelectionError(details)
		if !asJSON {
			selectionErr.Details = nil
		}
		return writeCLIError(stderr, asJSON, selectionErr)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if asJSON {
		return runJSON(ctx, currentVersion(), chosen, stdout)
	}
	return runPlainChosen(ctx, currentVersion(), chosen, stdout)
}

// selectSections resolves requested section IDs against cat. With no IDs it
// returns the default-selected available current-platform sections. With IDs
// it returns valid sections in catalog order; if any ID fails selection it
// returns nil and all selection errors.
func selectSections(cat []updater.ListEntry, ids []string) ([]updater.Section, []selectionDetail) {
	if len(ids) == 0 {
		return defaultSelectedSections(cat), nil
	}
	indexByID := make(map[string]int, len(cat))
	for i, entry := range cat {
		indexByID[entry.Section.ID] = i
	}
	chosenIndexes := make(map[int]bool, len(ids))
	seen := make(map[string]bool, len(ids))
	var details []selectionDetail
	for _, id := range ids {
		if seen[id] {
			continue
		}
		seen[id] = true
		index, ok := indexByID[id]
		if !ok {
			details = append(details, selectionDetail{
				ID:      id,
				Code:    "unknown_section",
				Message: fmt.Sprintf("unknown section %q", id),
			})
			continue
		}
		if detail, failed := selectionFailure(id, cat[index]); failed {
			details = append(details, detail)
			continue
		}
		chosenIndexes[index] = true
	}
	if len(details) > 0 {
		return nil, details
	}
	chosen := make([]updater.Section, 0, len(chosenIndexes))
	for i, entry := range cat {
		if chosenIndexes[i] {
			chosen = append(chosen, entry.Section)
		}
	}
	return chosen, nil
}

func defaultSelectedSections(cat []updater.ListEntry) []updater.Section {
	chosen := make([]updater.Section, 0, len(cat))
	for _, entry := range cat {
		if entry.Disabled || entry.OtherPlatform || !entry.Available || !updater.DefaultSelected(entry.Section) {
			continue
		}
		chosen = append(chosen, entry.Section)
	}
	return chosen
}

// selectionFailure checks entry in precedence order and reports whether the
// section cannot be run directly.
func selectionFailure(id string, entry updater.ListEntry) (selectionDetail, bool) {
	switch {
	case entry.Disabled:
		return selectionDetail{
			ID:      id,
			Code:    "disabled_section",
			Message: fmt.Sprintf("section %q is disabled", id),
		}, true
	case entry.OtherPlatform:
		message := fmt.Sprintf("section %q is not supported on this platform", id)
		if entry.Reason != "" {
			message += ": " + entry.Reason
		}
		return selectionDetail{ID: id, Code: "platform_mismatch", Message: message}, true
	case !entry.Available:
		message := fmt.Sprintf("section %q is unavailable", id)
		if entry.Reason != "" {
			message += ": " + entry.Reason
		}
		return selectionDetail{ID: id, Code: "unavailable_section", Message: message}, true
	case entry.Section.Interactive != nil:
		return selectionDetail{
			ID:      id,
			Code:    "interactive_section",
			Message: fmt.Sprintf("section %q is interactive; use the TUI to run it", id),
		}, true
	default:
		return selectionDetail{}, false
	}
}

func invalidSelectionError(details []selectionDetail) cliError {
	parts := make([]string, len(details))
	for i, detail := range details {
		parts[i] = detail.ID + ": " + detail.Message
	}
	return cliError{
		Code:    "invalid_selection",
		Message: "invalid section selection: " + strings.Join(parts, "; "),
		Details: details,
	}
}

// runJSON runs chosen sections sequentially and writes NDJSON events to out.
// It returns 1 when any section failed or the run was cancelled.
func runJSON(ctx context.Context, version string, chosen []updater.Section, out io.Writer) int {
	started := time.Now()
	encoder := json.NewEncoder(out)
	failed := []string{}
	skipped := []string{}
	ran := 0
	cancelled := false
	for _, sec := range chosen {
		if ctx.Err() != nil {
			_ = encoder.Encode(skippedSectionResult(sec, "cancelled"))
			skipped = append(skipped, sec.ID)
			cancelled = true
			continue
		}
		if sec.Sudo && sudoCheckNonInteractive(ctx) != nil {
			// A failed probe usually means sudo needs a password. It can
			// also mean SIGINT/SIGTERM interrupted the probe; a cancelled
			// run must not be reported as a sudo skip.
			note := "needs sudo (no terminal)"
			if ctx.Err() != nil {
				note = "cancelled"
				cancelled = true
			}
			_ = encoder.Encode(skippedSectionResult(sec, note))
			skipped = append(skipped, sec.ID)
			continue
		}
		ran++
		_ = encoder.Encode(sectionStart{Type: "section_start", ID: sec.ID, Label: sec.Label})
		start := time.Now()
		res := updater.RunOne(ctx, sec, func(line string) {
			_ = encoder.Encode(lineEvent{Type: "line", ID: sec.ID, Line: line})
		})
		_ = encoder.Encode(newSectionResult(sec, res, time.Since(start).Milliseconds()))
		switch res.Status {
		case updater.StatusFailed:
			failed = append(failed, sec.ID)
		case updater.StatusSkipped:
			skipped = append(skipped, sec.ID)
		}
		if (res.Status == updater.StatusFailed && res.Note == "cancelled") || ctx.Err() != nil {
			cancelled = true
		}
		if sec.Sudo {
			invalidateSudoAfterSection()
		}
	}
	ok := len(failed) == 0 && !cancelled
	summary := summaryEvent{
		Type:       "summary",
		OK:         ok,
		Failed:     failed,
		Skipped:    skipped,
		Ran:        ran,
		Cancelled:  cancelled,
		DurationMS: time.Since(started).Milliseconds(),
		Version:    version,
	}
	_ = encoder.Encode(summary)
	if ok {
		return 0
	}
	return 1
}

func skippedSectionResult(sec updater.Section, note string) sectionResult {
	return sectionResult{
		Type:   "section_result",
		ID:     sec.ID,
		Label:  sec.Label,
		Status: updater.StatusSkipped.String(),
		Note:   note,
	}
}

func newSectionResult(sec updater.Section, res updater.Result, durationMS int64) sectionResult {
	result := sectionResult{
		Type:       "section_result",
		ID:         sec.ID,
		Label:      sec.Label,
		Status:     res.Status.String(),
		Note:       res.Note,
		DurationMS: durationMS,
	}
	if res.Failure != nil {
		result.FailedStep = &failedStep{Index: res.Failure.StepIndex, Command: res.Failure.Command}
		if res.Failure.ExitCode != nil && *res.Failure.ExitCode >= 0 {
			code := *res.Failure.ExitCode
			result.ExitCode = &code
		}
	}
	return result
}
