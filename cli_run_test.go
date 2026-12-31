package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

func selectableEntry(id string) updater.ListEntry {
	return updater.ListEntry{
		Section:   updater.Section{ID: id, Label: id, Source: updater.SourceBuiltin},
		Available: true,
	}
}

func interactiveEntry(id string) updater.ListEntry {
	entry := selectableEntry(id)
	entry.Section.Interactive = func() *exec.Cmd { return exec.Command("true") }
	return entry
}

func TestSelectSectionsNoIDsDefaults(t *testing.T) {
	disabled := selectableEntry("mas")
	disabled.Disabled = true
	disabled.Available = false
	disabled.Reason = "disabled"
	other := selectableEntry("softwareupdate")
	other.OtherPlatform = true
	other.Available = false
	other.Reason = "platform [darwin] does not include linux"
	unavailable := selectableEntry("absent-tool")
	unavailable.Available = false
	unavailable.Reason = "missing command: absent-cmd"
	unavailable.Section.Source = updater.SourceCustom

	cat := []updater.ListEntry{
		selectableEntry("brew"),
		disabled,
		selectableEntry("npm"),
		unavailable,
		interactiveEntry("release-upgrade"),
		selectableEntry("my-tool"),
		other,
	}

	for _, ids := range [][]string{nil, {}} {
		chosen, details := selectSections(cat, ids)
		if len(details) != 0 {
			t.Fatalf("selectSections(%v) details = %+v, want none", ids, details)
		}
		got := make([]string, 0, len(chosen))
		for _, sec := range chosen {
			got = append(got, sec.ID)
		}
		if want := []string{"brew", "npm", "my-tool"}; !slices.Equal(got, want) {
			t.Fatalf("selectSections(%v) IDs = %q, want %q", ids, got, want)
		}
	}
}

func TestSelectSectionsExplicitCanonicalOrderAndDedupe(t *testing.T) {
	other := selectableEntry("softwareupdate")
	other.OtherPlatform = true
	other.Available = false
	other.Reason = "platform [darwin] does not include linux"
	custom := selectableEntry("my-tool")
	custom.Section.Source = updater.SourceCustom
	custom.Section.Label = "My Tool"
	custom.Section.Require = "mytool"

	cat := []updater.ListEntry{
		selectableEntry("brew"),
		selectableEntry("npm"),
		custom,
		selectableEntry("apt"),
		other,
	}

	chosen, details := selectSections(cat, []string{"my-tool", "npm", "brew", "npm", "my-tool"})
	if len(details) != 0 {
		t.Fatalf("details = %+v, want none", details)
	}
	got := make([]string, 0, len(chosen))
	for _, sec := range chosen {
		got = append(got, sec.ID)
	}
	if want := []string{"brew", "npm", "my-tool"}; !slices.Equal(got, want) {
		t.Fatalf("chosen IDs = %q, want canonical order %q", got, want)
	}
	if chosen[2].Label != "My Tool" || chosen[2].Source != updater.SourceCustom || chosen[2].Require != "mytool" {
		t.Fatalf("custom section not preserved: %+v", chosen[2])
	}
}

func TestSelectSectionsErrorCodes(t *testing.T) {
	disabled := selectableEntry("mas")
	disabled.Disabled = true
	disabled.Available = false
	disabled.Reason = "disabled"

	other := selectableEntry("softwareupdate")
	other.OtherPlatform = true
	other.Available = false
	other.Reason = "platform [darwin] does not include linux"

	unavailable := selectableEntry("absent-tool")
	unavailable.Available = false
	unavailable.Reason = "missing command: absent-cmd"

	unavailableNoReason := selectableEntry("no-reason")
	unavailableNoReason.Available = false

	cat := []updater.ListEntry{
		selectableEntry("brew"),
		disabled,
		other,
		unavailable,
		unavailableNoReason,
		interactiveEntry("release-upgrade"),
	}

	cases := []struct {
		name     string
		id       string
		wantCode string
		want     []string
	}{
		{"unknown", "nope", "unknown_section", []string{"nope", "unknown"}},
		{"disabled", "mas", "disabled_section", []string{"mas", "disabled"}},
		{"other platform", "softwareupdate", "platform_mismatch", []string{"softwareupdate", "platform [darwin] does not include linux"}},
		{"unavailable", "absent-tool", "unavailable_section", []string{"absent-tool", "unavailable", "missing command: absent-cmd"}},
		{"unavailable without reason", "no-reason", "unavailable_section", []string{"no-reason", "unavailable"}},
		{"interactive", "release-upgrade", "interactive_section", []string{"release-upgrade", "interactive", "TUI"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			chosen, details := selectSections(cat, []string{tc.id})
			if chosen != nil {
				t.Fatalf("chosen = %+v, want nil on error", chosen)
			}
			if len(details) != 1 {
				t.Fatalf("details = %+v, want exactly 1", details)
			}
			detail := details[0]
			if detail.ID != tc.id || detail.Code != tc.wantCode {
				t.Fatalf("detail = %+v, want id=%q code=%q", detail, tc.id, tc.wantCode)
			}
			for _, want := range tc.want {
				if !strings.Contains(detail.Message, want) {
					t.Fatalf("detail.Message = %q, want containing %q", detail.Message, want)
				}
			}
		})
	}
}

func TestSelectSectionsErrorPrecedence(t *testing.T) {
	cases := []struct {
		name  string
		entry updater.ListEntry
		code  string
	}{
		{"disabled over other platform and interactive", func() updater.ListEntry {
			entry := interactiveEntry("entry")
			entry.Disabled = true
			entry.OtherPlatform = true
			entry.Available = false
			entry.Reason = "disabled"
			return entry
		}(), "disabled_section"},
		{"platform over unavailable and interactive", func() updater.ListEntry {
			entry := interactiveEntry("entry")
			entry.OtherPlatform = true
			entry.Available = false
			entry.Reason = "platform [darwin] does not include linux"
			return entry
		}(), "platform_mismatch"},
		{"unavailable over interactive", func() updater.ListEntry {
			entry := interactiveEntry("entry")
			entry.Available = false
			entry.Reason = "missing command: entry"
			return entry
		}(), "unavailable_section"},
		{"interactive", interactiveEntry("entry"), "interactive_section"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cat := []updater.ListEntry{selectableEntry("brew"), tc.entry}
			chosen, details := selectSections(cat, []string{"entry"})
			if chosen != nil {
				t.Fatalf("chosen = %+v, want nil", chosen)
			}
			if len(details) != 1 || details[0].Code != tc.code {
				t.Fatalf("details = %+v, want code %q", details, tc.code)
			}
		})
	}
}

func TestSelectSectionsErrorsAllAtOnce(t *testing.T) {
	disabled := selectableEntry("mas")
	disabled.Disabled = true
	disabled.Available = false
	disabled.Reason = "disabled"
	other := selectableEntry("softwareupdate")
	other.OtherPlatform = true
	other.Available = false
	other.Reason = "platform [darwin] does not include linux"
	unavailable := selectableEntry("absent-tool")
	unavailable.Available = false
	unavailable.Reason = "missing command: absent-cmd"

	cat := []updater.ListEntry{
		selectableEntry("brew"),
		disabled,
		other,
		unavailable,
		interactiveEntry("release-upgrade"),
	}

	chosen, details := selectSections(cat, []string{"nope", "mas", "softwareupdate", "absent-tool", "release-upgrade", "brew", "nope"})
	if chosen != nil {
		t.Fatalf("chosen = %+v, want nil when any selection fails", chosen)
	}
	wantIDs := []string{"nope", "mas", "softwareupdate", "absent-tool", "release-upgrade"}
	wantCodes := []string{"unknown_section", "disabled_section", "platform_mismatch", "unavailable_section", "interactive_section"}
	if len(details) != len(wantIDs) {
		t.Fatalf("details = %+v, want %d errors", details, len(wantIDs))
	}
	for i, detail := range details {
		if detail.ID != wantIDs[i] || detail.Code != wantCodes[i] {
			t.Fatalf("detail[%d] = %+v, want id=%q code=%q", i, detail, wantIDs[i], wantCodes[i])
		}
		if detail.Message == "" {
			t.Fatalf("detail[%d] message is empty", i)
		}
	}
}

type testFailedStep struct {
	Index   int    `json:"index"`
	Command string `json:"command"`
}

type testRunEvent struct {
	Type       string          `json:"type"`
	ID         string          `json:"id"`
	Label      string          `json:"label"`
	Line       string          `json:"line"`
	Status     string          `json:"status"`
	Note       string          `json:"note"`
	DurationMS *int64          `json:"duration_ms"`
	ExitCode   *int            `json:"exit_code"`
	FailedStep *testFailedStep `json:"failed_step"`
	OK         *bool           `json:"ok"`
	Failed     []string        `json:"failed"`
	Skipped    []string        `json:"skipped"`
	Ran        *int            `json:"ran"`
	Cancelled  *bool           `json:"cancelled"`
	Version    string          `json:"version"`
	raw        map[string]any
}

func parseRunEvents(t *testing.T, out string) []testRunEvent {
	t.Helper()
	if out == "" {
		t.Fatal("NDJSON output is empty")
	}
	if !strings.HasSuffix(out, "\n") {
		t.Fatalf("NDJSON output must end with newline: %q", out)
	}
	lines := strings.Split(strings.TrimSuffix(out, "\n"), "\n")
	events := make([]testRunEvent, 0, len(lines))
	for i, line := range lines {
		var ev testRunEvent
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatalf("event %d is not valid JSON: %v\n%s", i, err, line)
		}
		if err := json.Unmarshal([]byte(line), &ev.raw); err != nil {
			t.Fatalf("event %d raw decode: %v\n%s", i, err, line)
		}
		events = append(events, ev)
	}
	return events
}

func eventsByType(events []testRunEvent, typ string) []testRunEvent {
	var matched []testRunEvent
	for _, ev := range events {
		if ev.Type == typ {
			matched = append(matched, ev)
		}
	}
	return matched
}

func lastEvent(t *testing.T, events []testRunEvent, typ string) testRunEvent {
	t.Helper()
	if len(events) == 0 {
		t.Fatalf("no events, want %q", typ)
	}
	last := events[len(events)-1]
	if last.Type != typ {
		t.Fatalf("last event type = %q, want %q", last.Type, typ)
	}
	return last
}

func assertJSONStrings(t *testing.T, ev testRunEvent, key string, want []string) {
	t.Helper()
	value, ok := ev.raw[key]
	if !ok {
		t.Fatalf("event missing %q: %v", key, ev.raw)
	}
	items, ok := value.([]any)
	if !ok {
		t.Fatalf("event %q = %#v, want array", key, value)
	}
	got := make([]string, len(items))
	for i, item := range items {
		got[i], _ = item.(string)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("event %q = %q, want %q", key, got, want)
	}
}

type testCLIErrorJSON struct {
	Type    string `json:"type"`
	Code    string `json:"code"`
	Message string `json:"message"`
	Details []struct {
		ID      string `json:"id"`
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"details"`
}

func parseCLIErrorJSON(t *testing.T, out string) testCLIErrorJSON {
	t.Helper()
	if strings.Count(out, "\n") != 1 || !strings.HasSuffix(out, "\n") {
		t.Fatalf("JSON error must be one line: %q", out)
	}
	var got testCLIErrorJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("JSON error invalid: %v\n%s", err, out)
	}
	if got.Type != "error" {
		t.Fatalf("JSON error type = %q, want error", got.Type)
	}
	return got
}

func writeScriptStub(t *testing.T, env *cliTestEnv, name, body string) {
	t.Helper()
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(env.binDir, name), []byte(script), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
}

func runJSONEventsForTest(t *testing.T, ctx context.Context, version string, chosen []updater.Section) ([]testRunEvent, int) {
	t.Helper()
	var buf bytes.Buffer
	code := runJSON(ctx, version, chosen, &buf)
	return parseRunEvents(t, buf.String()), code
}

func assertSummaryMetadata(t *testing.T, summary testRunEvent, version string, ran int, cancelled bool) {
	t.Helper()
	if summary.Ran == nil || *summary.Ran != ran {
		t.Fatalf("summary ran = %v, want %d", summary.Ran, ran)
	}
	if summary.Cancelled == nil || *summary.Cancelled != cancelled {
		t.Fatalf("summary cancelled = %v, want %v", summary.Cancelled, cancelled)
	}
	if summary.DurationMS == nil || *summary.DurationMS < 0 {
		t.Fatalf("summary duration_ms = %v, want non-negative number", summary.DurationMS)
	}
	if summary.Version != version {
		t.Fatalf("summary version = %q, want %q", summary.Version, version)
	}
	for _, key := range []string{"ran", "cancelled", "duration_ms", "version"} {
		if _, ok := summary.raw[key]; !ok {
			t.Fatalf("summary missing %q: %v", key, summary.raw)
		}
	}
}

func TestRunUsageErrors(t *testing.T) {
	stdout, stderr, code := runCLI("run", "--bogus")
	if code != 2 || stdout != "" {
		t.Fatalf("run --bogus: code = %d, stdout = %q", code, stdout)
	}
	for _, want := range []string{"unknown flag: --bogus", "Run 'update-all help' for usage."} {
		if !strings.Contains(stderr, want) {
			t.Fatalf("run --bogus stderr = %q, want containing %q", stderr, want)
		}
	}

	stdout, stderr, code = runCLI("run", "--bogus", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("run --bogus --json: code = %d, stdout = %q", code, stdout)
	}
	got := parseCLIErrorJSON(t, stderr)
	if got.Code != "usage" || !strings.Contains(got.Message, "unknown flag") {
		t.Fatalf("run --json usage error = %+v", got)
	}
}

func TestRunJSONEventsSuccess(t *testing.T) {
	env := newCLITestEnv(t)
	writeScriptStub(t, env, "brew", `echo "brew line one"`)
	writeScriptStub(t, env, "npm", `echo "npm line one"`)

	stdout, stderr, code := runCLI("run", "--json", "brew", "npm")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	if strings.Contains(stdout, "All sections passed") || strings.Contains(stdout, "━━━") || strings.HasPrefix(stdout, "update-all ") {
		t.Fatalf("JSON mode must not print human text:\n%s", stdout)
	}
	events := parseRunEvents(t, stdout)
	if events[0].Type != "section_start" || events[0].ID != "brew" || events[0].Label != "brew" {
		t.Fatalf("first event = %+v, want section_start brew", events[0])
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || !*summary.OK {
		t.Fatalf("summary ok = %v, want true", summary.OK)
	}
	assertJSONStrings(t, summary, "failed", []string{})
	assertJSONStrings(t, summary, "skipped", []string{})
	assertSummaryMetadata(t, summary, currentVersion(), 2, false)

	results := eventsByType(events, "section_result")
	if len(results) != 2 || results[0].ID != "brew" || results[1].ID != "npm" {
		t.Fatalf("section_result events = %+v, want brew then npm", results)
	}
	for _, res := range results {
		if res.Status != "ok" || res.Note != "" || res.Label != res.ID {
			t.Fatalf("section_result = %+v, want ok with empty note and matching label", res)
		}
		if res.DurationMS == nil || *res.DurationMS < 0 {
			t.Fatalf("section_result duration_ms = %v, want non-negative number", res.DurationMS)
		}
		if _, ok := res.raw["exit_code"]; ok {
			t.Fatalf("successful section_result must omit exit_code: %v", res.raw)
		}
		if _, ok := res.raw["failed_step"]; ok {
			t.Fatalf("successful section_result must omit failed_step: %v", res.raw)
		}
	}

	brewStart, brewLine, brewResult, npmStart := -1, -1, -1, -1
	for i, ev := range events {
		switch {
		case ev.Type == "section_start" && ev.ID == "brew":
			brewStart = i
		case ev.Type == "line" && ev.ID == "brew":
			if brewLine < 0 {
				brewLine = i
			}
			if ev.Line != "brew line one" {
				t.Fatalf("brew line = %q, want %q", ev.Line, "brew line one")
			}
		case ev.Type == "section_result" && ev.ID == "brew":
			brewResult = i
		case ev.Type == "section_start" && ev.ID == "npm":
			npmStart = i
		}
	}
	if brewStart < 0 || brewLine < 0 || brewResult < 0 || npmStart < 0 {
		t.Fatalf("missing ordered events (brew=%d line=%d result=%d npm=%d)\n%s", brewStart, brewLine, brewResult, npmStart, stdout)
	}
	if !(brewStart < brewLine && brewLine < brewResult && brewResult < npmStart) {
		t.Fatalf("event order wrong (brew=%d line=%d result=%d npm=%d)", brewStart, brewLine, brewResult, npmStart)
	}

	var npmLines []string
	for _, ev := range eventsByType(events, "line") {
		if ev.ID == "npm" {
			npmLines = append(npmLines, ev.Line)
		}
	}
	if len(npmLines) == 0 || npmLines[0] != "npm line one" {
		t.Fatalf("npm lines = %q, want npm line one", npmLines)
	}
}

func TestRunJSONFailedSectionMetadata(t *testing.T) {
	env := newCLITestEnv(t)
	writeScriptStub(t, env, "mytool", "echo boom\nexit 7")
	env.writeConfig(t, `version: 1
sections:
  - id: failing
    require: mytool
    steps:
      - run: mytool first
      - run: mytool second
`)

	stdout, stderr, code := runCLI("run", "--json", "failing")
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	events := parseRunEvents(t, stdout)
	if events[0].Type != "section_start" || events[0].ID != "failing" || events[0].Label != "failing" {
		t.Fatalf("first event = %+v, want section_start failing", events[0])
	}
	results := eventsByType(events, "section_result")
	if len(results) != 1 {
		t.Fatalf("section_result count = %d, want 1", len(results))
	}
	res := results[0]
	if res.Status != "failed" || res.Note != "exit status 7" {
		t.Fatalf("section_result = %+v, want failed exit status 7", res)
	}
	if res.ExitCode == nil || *res.ExitCode != 7 {
		t.Fatalf("exit_code = %v, want 7", res.ExitCode)
	}
	if res.FailedStep == nil || res.FailedStep.Index != 0 || res.FailedStep.Command != "mytool first" {
		t.Fatalf("failed_step = %+v, want index 0 command %q", res.FailedStep, "mytool first")
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || *summary.OK {
		t.Fatalf("summary ok = %v, want false", summary.OK)
	}
	assertJSONStrings(t, summary, "failed", []string{"failing"})
	assertJSONStrings(t, summary, "skipped", []string{})
	assertSummaryMetadata(t, summary, currentVersion(), 1, false)
	lines := eventsByType(events, "line")
	if len(lines) == 0 || lines[0].ID != "failing" || lines[0].Line != "boom" {
		t.Fatalf("line events = %+v, want failing boom", lines)
	}
}

func TestRunJSONFailureMetadataOmitted(t *testing.T) {
	negative := -1
	cases := []struct {
		name          string
		result        updater.Result
		wantStep      *testFailedStep
		wantCancelled bool
	}{
		{
			name:     "nil exit code",
			result:   updater.Result{Status: updater.StatusFailed, Note: "start failed", Failure: &updater.Failure{StepIndex: 1, Command: "cmd arg"}},
			wantStep: &testFailedStep{Index: 1, Command: "cmd arg"},
		},
		{
			name:     "negative exit code",
			result:   updater.Result{Status: updater.StatusFailed, Note: "signal: killed", Failure: &updater.Failure{StepIndex: 2, Command: "sig cmd", ExitCode: &negative}},
			wantStep: &testFailedStep{Index: 2, Command: "sig cmd"},
		},
		{
			name:          "no failure metadata",
			result:        updater.Result{Status: updater.StatusFailed, Note: "cancelled"},
			wantCancelled: true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			events, code := runJSONEventsForTest(t, context.Background(), "v-test", []updater.Section{
				fakeSection("sec", true, tc.result),
			})
			if code != 1 {
				t.Fatalf("exit code = %d, want 1", code)
			}
			results := eventsByType(events, "section_result")
			if len(results) != 1 {
				t.Fatalf("section_result count = %d, want 1", len(results))
			}
			res := results[0]
			if res.Status != "failed" || res.Note != tc.result.Note {
				t.Fatalf("section_result = %+v, want failed note %q", res, tc.result.Note)
			}
			if res.ExitCode != nil {
				t.Fatalf("exit_code = %v, want omitted", res.ExitCode)
			}
			if _, ok := res.raw["exit_code"]; ok {
				t.Fatalf("failed section_result must omit exit_code: %v", res.raw)
			}
			if tc.wantStep == nil {
				if res.FailedStep != nil {
					t.Fatalf("failed_step = %+v, want omitted", res.FailedStep)
				}
				if _, ok := res.raw["failed_step"]; ok {
					t.Fatalf("failed section_result must omit failed_step: %v", res.raw)
				}
			} else {
				if res.FailedStep == nil || res.FailedStep.Index != tc.wantStep.Index || res.FailedStep.Command != tc.wantStep.Command {
					t.Fatalf("failed_step = %+v, want %+v", res.FailedStep, tc.wantStep)
				}
				if _, ok := res.raw["failed_step"]; !ok {
					t.Fatalf("failed section_result missing failed_step: %v", res.raw)
				}
			}
			summary := lastEvent(t, events, "summary")
			if summary.OK == nil || *summary.OK {
				t.Fatalf("summary ok = %v, want false", summary.OK)
			}
			assertJSONStrings(t, summary, "failed", []string{"sec"})
			assertJSONStrings(t, summary, "skipped", []string{})
			assertSummaryMetadata(t, summary, "v-test", 1, tc.wantCancelled)
		})
	}
}

func TestRunJSONSudoSkip(t *testing.T) {
	calls := stubSudoCheck(t, errors.New("sudo: a password is required"))
	invalidate := stubSudoInvalidate(t, nil)
	aptRan := false
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		aptRan = true
		return updater.Result{Status: updater.StatusOK}
	}
	brew := fakeSection("brew", true, updater.Result{Status: updater.StatusOK}, "brew output")

	events, code := runJSONEventsForTest(t, context.Background(), "v-test", []updater.Section{brew, apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if *calls != 1 {
		t.Fatalf("sudo preflight calls = %d, want 1", *calls)
	}
	if *invalidate != 0 {
		t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
	}
	if aptRan {
		t.Fatal("apt must not run when sudo preflight fails")
	}
	if starts := eventsByType(events, "section_start"); len(starts) != 1 || starts[0].ID != "brew" {
		t.Fatalf("section_start events = %+v, want only brew", starts)
	}
	if lines := eventsByType(events, "line"); len(lines) != 1 || lines[0].ID != "brew" || lines[0].Line != "brew output" {
		t.Fatalf("line events = %+v, want only brew output", lines)
	}
	results := eventsByType(events, "section_result")
	if len(results) != 2 || results[0].ID != "brew" || results[1].ID != "apt" {
		t.Fatalf("section_result events = %+v, want brew then apt", results)
	}
	if results[0].Status != "ok" || results[1].Status != "skipped" || results[1].Note != "needs sudo (no terminal)" {
		t.Fatalf("section results = %+v, want brew ok and apt skipped for sudo", results)
	}
	if results[1].DurationMS == nil || *results[1].DurationMS != 0 {
		t.Fatalf("skipped duration_ms = %v, want 0", results[1].DurationMS)
	}
	if _, ok := results[1].raw["exit_code"]; ok {
		t.Fatalf("skipped section_result must omit exit_code: %v", results[1].raw)
	}
	if _, ok := results[1].raw["failed_step"]; ok {
		t.Fatalf("skipped section_result must omit failed_step: %v", results[1].raw)
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || !*summary.OK {
		t.Fatalf("summary ok = %v, want true", summary.OK)
	}
	assertJSONStrings(t, summary, "failed", []string{})
	assertJSONStrings(t, summary, "skipped", []string{"apt"})
	assertSummaryMetadata(t, summary, "v-test", 1, false)
}

func TestRunJSONSudoRunsAndInvalidates(t *testing.T) {
	stubSudoCheck(t, nil)
	invalidate := stubSudoInvalidate(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	events, code := runJSONEventsForTest(t, context.Background(), "v-test", []updater.Section{apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if *invalidate != 1 {
		t.Fatalf("invalidate calls = %d, want 1", *invalidate)
	}
	results := eventsByType(events, "section_result")
	if len(results) != 1 || results[0].Status != "ok" {
		t.Fatalf("section_result events = %+v, want apt ok", results)
	}
}

func TestRunJSONCancelledDuringSudoProbeReportsCancelled(t *testing.T) {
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
	events, code := runJSONEventsForTest(t, ctx, "v-test", []updater.Section{apt})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1", code)
	}
	if aptRan {
		t.Fatal("apt must not run after a cancelled sudo probe")
	}
	if *invalidate != 0 {
		t.Fatalf("sudo invalidate calls = %d, want 0", *invalidate)
	}
	if starts := eventsByType(events, "section_start"); len(starts) != 0 {
		t.Fatalf("section_start events = %+v, want none", starts)
	}
	results := eventsByType(events, "section_result")
	if len(results) != 1 || results[0].ID != "apt" || results[0].Status != "skipped" || results[0].Note != "cancelled" {
		t.Fatalf("section results = %+v, want apt skipped cancelled", results)
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || *summary.OK {
		t.Fatalf("summary ok = %v, want false", summary.OK)
	}
	if summary.Cancelled == nil || !*summary.Cancelled {
		t.Fatalf("summary cancelled = %v, want true", summary.Cancelled)
	}
	assertJSONStrings(t, summary, "failed", []string{})
	assertJSONStrings(t, summary, "skipped", []string{"apt"})
	assertSummaryMetadata(t, summary, "v-test", 0, true)
}

func TestRunJSONCancellation(t *testing.T) {
	t.Run("before first section", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		ran := false
		sec := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
		sec.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			ran = true
			return updater.Result{Status: updater.StatusOK}
		}
		events, code := runJSONEventsForTest(t, ctx, "v-test", []updater.Section{sec})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if ran {
			t.Fatal("cancelled section must not run")
		}
		if starts := eventsByType(events, "section_start"); len(starts) != 0 {
			t.Fatalf("section_start events = %+v, want none", starts)
		}
		results := eventsByType(events, "section_result")
		if len(results) != 1 || results[0].ID != "brew" || results[0].Status != "skipped" || results[0].Note != "cancelled" {
			t.Fatalf("section results = %+v, want brew skipped cancelled", results)
		}
		if _, ok := results[0].raw["exit_code"]; ok {
			t.Fatalf("skipped section_result must omit exit_code: %v", results[0].raw)
		}
		summary := lastEvent(t, events, "summary")
		if summary.OK == nil || *summary.OK {
			t.Fatalf("summary ok = %v, want false", summary.OK)
		}
		assertJSONStrings(t, summary, "failed", []string{})
		assertJSONStrings(t, summary, "skipped", []string{"brew"})
		assertSummaryMetadata(t, summary, "v-test", 0, true)
	})

	t.Run("between sections", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		first := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
		first.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			emit("brew done")
			cancel()
			return updater.Result{Status: updater.StatusOK}
		}
		secondRan := false
		second := fakeSection("npm", true, updater.Result{Status: updater.StatusOK})
		second.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			secondRan = true
			return updater.Result{Status: updater.StatusOK}
		}
		events, code := runJSONEventsForTest(t, ctx, "v-test", []updater.Section{first, second})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if secondRan {
			t.Fatal("second section must not run after cancellation")
		}
		if starts := eventsByType(events, "section_start"); len(starts) != 1 || starts[0].ID != "brew" {
			t.Fatalf("section_start events = %+v, want only brew", starts)
		}
		results := eventsByType(events, "section_result")
		if len(results) != 2 {
			t.Fatalf("section results = %+v, want 2", results)
		}
		if results[0].ID != "brew" || results[0].Status != "ok" {
			t.Fatalf("first result = %+v, want brew ok", results[0])
		}
		if results[1].ID != "npm" || results[1].Status != "skipped" || results[1].Note != "cancelled" {
			t.Fatalf("second result = %+v, want npm skipped cancelled", results[1])
		}
		summary := lastEvent(t, events, "summary")
		if summary.OK == nil || *summary.OK {
			t.Fatalf("summary ok = %v, want false", summary.OK)
		}
		assertJSONStrings(t, summary, "failed", []string{})
		assertJSONStrings(t, summary, "skipped", []string{"npm"})
		assertSummaryMetadata(t, summary, "v-test", 1, true)
	})

	t.Run("during section", func(t *testing.T) {
		ctx, cancel := context.WithCancel(context.Background())
		first := fakeSection("brew", true, updater.Result{Status: updater.StatusFailed, Note: "cancelled"})
		first.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			emit("working")
			cancel()
			return updater.Result{Status: updater.StatusFailed, Note: "cancelled"}
		}
		secondRan := false
		second := fakeSection("npm", true, updater.Result{Status: updater.StatusOK})
		second.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
			secondRan = true
			return updater.Result{Status: updater.StatusOK}
		}
		events, code := runJSONEventsForTest(t, ctx, "v-test", []updater.Section{first, second})
		if code != 1 {
			t.Fatalf("exit code = %d, want 1", code)
		}
		if secondRan {
			t.Fatal("second section must not run after cancellation")
		}
		results := eventsByType(events, "section_result")
		if len(results) != 2 {
			t.Fatalf("section results = %+v, want 2", results)
		}
		if results[0].ID != "brew" || results[0].Status != "failed" || results[0].Note != "cancelled" {
			t.Fatalf("first result = %+v, want brew failed cancelled", results[0])
		}
		if results[1].ID != "npm" || results[1].Status != "skipped" || results[1].Note != "cancelled" {
			t.Fatalf("second result = %+v, want npm skipped cancelled", results[1])
		}
		if _, ok := results[0].raw["exit_code"]; ok {
			t.Fatalf("cancelled section_result must omit exit_code: %v", results[0].raw)
		}
		if _, ok := results[0].raw["failed_step"]; ok {
			t.Fatalf("cancelled section_result must omit failed_step: %v", results[0].raw)
		}
		summary := lastEvent(t, events, "summary")
		if summary.OK == nil || *summary.OK {
			t.Fatalf("summary ok = %v, want false", summary.OK)
		}
		assertJSONStrings(t, summary, "failed", []string{"brew"})
		assertJSONStrings(t, summary, "skipped", []string{"npm"})
		assertSummaryMetadata(t, summary, "v-test", 1, true)
	})
}

func TestRunJSONZeroSectionsSummary(t *testing.T) {
	var buf bytes.Buffer
	code := runJSON(context.Background(), "vX", nil, &buf)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, buf.String())
	}
	events := parseRunEvents(t, buf.String())
	if len(events) != 1 {
		t.Fatalf("events = %+v, want only the summary", events)
	}
	summary := events[0]
	if summary.Type != "summary" {
		t.Fatalf("event type = %q, want summary", summary.Type)
	}
	if summary.OK == nil || !*summary.OK {
		t.Fatalf("summary ok = %v, want true", summary.OK)
	}
	assertSummaryMetadata(t, summary, "vX", 0, false)
	assertJSONStrings(t, summary, "failed", []string{})
	assertJSONStrings(t, summary, "skipped", []string{})
}

func TestRunTextExplicitSelectionAndOrder(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the linux apt section; skipped on non-linux platforms (e.g. darwin)")
	}
	env := newCLITestEnv(t)
	t.Setenv("ZSH", "")
	t.Setenv("SDKMAN_DIR", "")
	t.Setenv("OPENCODE_TERMINAL", "")
	logPath := filepath.Join(t.TempDir(), "run.log")
	if err := os.WriteFile(logPath, nil, 0o644); err != nil {
		t.Fatalf("create run log: %v", err)
	}
	t.Setenv("RUN_LOG", logPath)
	writeScriptStub(t, env, "brew", `printf 'brew\n' >> "$RUN_LOG"`)
	writeScriptStub(t, env, "npm", `printf 'npm\n' >> "$RUN_LOG"`)
	writeScriptStub(t, env, "sudo", `if [ "$1" = "-n" ]; then exit 0; fi
printf 'sudo\n' >> "$RUN_LOG"`)
	writeScriptStub(t, env, "apt", "exit 0")

	const wantLog = "brew\nbrew\nbrew\nnpm\nnpm\nsudo\nsudo\nsudo\nsudo\n"

	truncateLog := func(t *testing.T) {
		t.Helper()
		if err := os.WriteFile(logPath, nil, 0o644); err != nil {
			t.Fatalf("truncate run log: %v", err)
		}
	}
	readLog := func(t *testing.T) string {
		t.Helper()
		data, err := os.ReadFile(logPath)
		if err != nil {
			t.Fatalf("read run log: %v", err)
		}
		return string(data)
	}

	t.Run("explicit ids canonical order and dedupe", func(t *testing.T) {
		truncateLog(t)
		stdout, stderr, code := runCLI("run", "apt", "npm", "brew", "npm")
		if code != 0 || stderr != "" {
			t.Fatalf("run: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
		}
		if !strings.HasPrefix(stdout, "update-all "+version+"\n") {
			t.Fatalf("stdout missing version header:\n%s", stdout)
		}
		if got := readLog(t); got != wantLog {
			t.Fatalf("stub log = %q, want %q", got, wantLog)
		}
		brewAt := strings.Index(stdout, "━━━ brew ━━━")
		npmAt := strings.Index(stdout, "━━━ npm ━━━")
		aptAt := strings.Index(stdout, "━━━ apt ━━━")
		if brewAt < 0 || npmAt < 0 || aptAt < 0 || !(brewAt < npmAt && npmAt < aptAt) {
			t.Fatalf("section order wrong (brew=%d npm=%d apt=%d):\n%s", brewAt, npmAt, aptAt, stdout)
		}
		if strings.Count(stdout, "━━━ npm ━━━") != 1 {
			t.Fatalf("npm must run once:\n%s", stdout)
		}
	})

	t.Run("no ids uses defaults", func(t *testing.T) {
		truncateLog(t)
		stdout, stderr, code := runCLI("run")
		if code != 0 || stderr != "" {
			t.Fatalf("run: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
		}
		if got := readLog(t); got != wantLog {
			t.Fatalf("stub log = %q, want %q", got, wantLog)
		}
		assertContainsLine(t, stdout, "All sections passed ✓")
	})

	t.Run("explicit subset", func(t *testing.T) {
		truncateLog(t)
		stdout, stderr, code := runCLI("run", "npm")
		if code != 0 || stderr != "" {
			t.Fatalf("run npm: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
		}
		if got := readLog(t); got != "npm\nnpm\n" {
			t.Fatalf("stub log = %q, want npm twice", got)
		}
		if strings.Contains(stdout, "━━━ brew ━━━") || strings.Contains(stdout, "━━━ apt ━━━") {
			t.Fatalf("explicit subset must not run unselected sections:\n%s", stdout)
		}
	})
}
