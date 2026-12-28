package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	lipgloss "charm.land/lipgloss/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

func previewLineOf(m Model) string {
	for _, line := range strings.Split(stripANSI(viewText(m)), "\n") {
		if strings.HasPrefix(line, "runs: ") || strings.HasPrefix(line, "interactive: ") {
			return strings.TrimRight(line, " ")
		}
	}
	return ""
}

func countLineOf(m Model) string {
	for _, line := range strings.Split(stripANSI(viewText(m)), "\n") {
		if strings.Contains(line, " selected") {
			return strings.TrimRight(line, " ")
		}
	}
	return ""
}

func rowLineWith(m Model, substr string) string {
	for _, line := range strings.Split(stripANSI(viewText(m)), "\n") {
		if strings.Contains(line, substr) {
			return line
		}
	}
	return ""
}

func TestChecklistPreviewLine(t *testing.T) {
	steps := testAvailableSection("brew")
	steps.Steps = []string{"brew update", "brew upgrade"}
	interactive := testInteractiveSection("release-upgrade", "do-release-upgrade")
	interactive.Steps = []string{"do-release-upgrade"}
	special := testAvailableSection("oh-my-zsh")

	m := NewModel(Options{Version: "test", Sections: []updater.Section{steps, interactive, special}})

	if got := previewLineOf(m); got != "runs: brew update · brew upgrade" {
		t.Errorf("preview for steps = %q, want %q", got, "runs: brew update · brew upgrade")
	}

	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if got := previewLineOf(m); got != "interactive: do-release-upgrade" {
		t.Errorf("preview for interactive = %q, want %q", got, "interactive: do-release-upgrade")
	}

	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if got := previewLineOf(m); got != "runs: Go-managed section" {
		t.Errorf("preview for no steps = %q, want %q", got, "runs: Go-managed section")
	}
}

func TestChecklistPreviewTruncatesToWidth(t *testing.T) {
	sec := testAvailableSection("long")
	sec.Steps = []string{"first very long command that will not fit in forty columns", "second command"}
	m := NewModel(Options{Version: "test", Sections: []updater.Section{sec}})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 20})

	line := previewLineOf(m)
	if line == "" {
		t.Fatalf("checklist view missing preview line:\n%s", stripANSI(viewText(m)))
	}
	if !strings.HasSuffix(line, "…") {
		t.Errorf("narrow preview not truncated: %q", line)
	}
	if w := lipgloss.Width(line); w > 40 {
		t.Errorf("preview width = %d, want <= 40: %q", w, line)
	}
}

func TestChecklistRowSuffixOrderAndTruncation(t *testing.T) {
	sec := testInteractiveSection("custom-tool", "custom-tool upgrade")
	sec.Source = updater.SourceCustom
	sec.Sudo = true
	sec.Label = "a-very-long-custom-sudo-interactive-label"
	m := NewModel(Options{Version: "test", Sections: []updater.Section{sec}})

	row := rowLineWith(m, "a-very-long")
	if row == "" {
		t.Fatalf("view missing custom row:\n%s", stripANSI(viewText(m)))
	}
	for _, want := range []string{"(interactive)", "(sudo)", "(custom)"} {
		if !strings.Contains(row, want) {
			t.Errorf("row missing %q marker: %q", want, row)
		}
	}
	if !(strings.Index(row, "(interactive)") < strings.Index(row, "(sudo)") &&
		strings.Index(row, "(sudo)") < strings.Index(row, "(custom)")) {
		t.Errorf("row marker order wrong: %q", row)
	}

	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 24})
	if !m.compact() {
		t.Fatal("width 40 should be compact")
	}
	row = rowLineWith(m, "a-very-long")
	if row == "" {
		t.Fatalf("compact view missing truncated custom row:\n%s", stripANSI(viewText(m)))
	}
	for _, want := range []string{"…", "(i)", "(sudo)", "(custom)"} {
		if !strings.Contains(row, want) {
			t.Errorf("compact row missing %q: %q", want, row)
		}
	}
	if !(strings.Index(row, "(i)") < strings.Index(row, "(sudo)") &&
		strings.Index(row, "(sudo)") < strings.Index(row, "(custom)")) {
		t.Errorf("compact row marker order wrong: %q", row)
	}
	if strings.Contains(row, "(interactive)") {
		t.Errorf("compact row should use (i), not (interactive): %q", row)
	}
}

func TestChecklistCountLineScrollIndicatorsAndUnavailable(t *testing.T) {
	sections := make([]updater.Section, 0, 27)
	for i := 0; i < 27; i++ {
		sections = append(sections, testAvailableSection(fmt.Sprintf("tool-%02d", i)))
	}
	m := NewModel(Options{Version: "test", Sections: sections})
	if count := countLineOf(m); count != "27/27 selected · ↓9 more" {
		t.Errorf("default count line = %q, want %q", count, "27/27 selected · ↓9 more")
	}
	if strings.Contains(countLineOf(m), "↑") {
		t.Errorf("count line unexpectedly has above indicator: %q", countLineOf(m))
	}

	for i := 0; i < 20; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyDown))
	}
	want := "27/27 selected · ↑3 more · ↓6 more"
	if got := countLineOf(m); got != want {
		t.Errorf("scrolled count line = %q, want %q", got, want)
	}

	// Unavailable count appears only when there are unavailable rows.
	withUnavailable := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testAvailableSection("npm"),
			testUnavailableSection("ghost-a"),
			testUnavailableSection("ghost-b"),
		},
	})
	if got := countLineOf(withUnavailable); got != "2/2 selected · 2 unavailable" {
		t.Errorf("unavailable count line = %q, want %q", got, "2/2 selected · 2 unavailable")
	}
	noUnavailable := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("brew")}})
	if strings.Contains(countLineOf(noUnavailable), "unavailable") {
		t.Errorf("count line should omit zero unavailable count: %q", countLineOf(noUnavailable))
	}
}

func TestChecklistCapacityReservesNoteAndConfirm(t *testing.T) {
	sections := make([]updater.Section, 0, 12)
	for i := 0; i < 12; i++ {
		sections = append(sections, testAvailableSection(fmt.Sprintf("tool-%02d", i)))
	}
	m := NewModel(Options{Version: "test", Sections: sections})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 80, Height: 9})
	m.note = "something went wrong"
	m.confirm = &confirmState{confirmID: "tool-00", origRow: 0}

	plain := stripANSI(viewText(m))
	lines := strings.Split(plain, "\n")
	if len(lines) > 9 {
		t.Errorf("checklist view has %d lines at height 9, want <= 9:\n%s", len(lines), plain)
	}
	for _, want := range []string{"something went wrong", "delete tool-00? y/n", "enter start", "q quit", "selected"} {
		if !strings.Contains(plain, want) {
			t.Errorf("checklist view missing %q at height 9:\n%s", want, plain)
		}
	}
}

func TestChecklistNarrowHintsKeepEnterAndQuit(t *testing.T) {
	custom := formCustom("my-tool", "My Tool", "my-tool update")
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew"), custom},
	})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 24})

	m, _ = sendKey(m, specialKey(tea.KeyDown))
	plain := stripANSI(viewText(m))
	for _, want := range []string{"enter start", "q quit", "e/d"} {
		if !strings.Contains(plain, want) {
			t.Errorf("narrow custom hints missing %q:\n%s", want, plain)
		}
	}

	m, _ = sendKey(m, specialKey(tea.KeyDown))
	plain = stripANSI(viewText(m))
	for _, want := range []string{"enter start", "q quit"} {
		if !strings.Contains(plain, want) {
			t.Errorf("narrow hints missing %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "e/d") || strings.Contains(plain, "e edit") {
		t.Errorf("narrow builtin hints unexpectedly include edit/delete:\n%s", plain)
	}
}

func TestChecklistCompactInteractiveShortMarker(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
		},
	})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 24})
	row := rowLineWith(m, "release-upgrade")
	if !strings.Contains(row, "(i)") {
		t.Errorf("compact interactive row missing (i): %q", row)
	}
	if strings.Contains(row, "(interactive)") {
		t.Errorf("compact interactive row should not show (interactive): %q", row)
	}
}

func TestRowDurationUsesFormatDuration(t *testing.T) {
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("one"), testAvailableSection("two")},
	})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	m.durations[0] = 1500 * time.Millisecond
	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "(1.5s)") {
		t.Errorf("finished row duration not formatted with format.Duration:\n%s", plain)
	}
	// The running row uses time.Since; a minute-scale age renders stably
	// across scheduling jitter.
	m.sectionStartedAt = time.Now().Add(-90 * time.Second)
	if got := stripANSI(m.rowSuffix(m.current)); !strings.HasPrefix(got, " (1m30s") {
		t.Errorf("running row suffix = %q, want prefix %q", got, " (1m30s")
	}
}

func TestRunningOverallElapsedUsesFormatDuration(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	m = startRun(t, m)
	m.startedAt = time.Now().Add(-90 * time.Second)
	if got := m.overallElapsed(); got != "1m30s" {
		t.Errorf("running overallElapsed = %q, want %q", got, "1m30s")
	}
}

func TestRunningHintsCompactAndScrolled(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	m = startRun(t, m)
	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "ctrl+c cancel  pgup/pgdn scroll") {
		t.Errorf("running view missing noncompact hints:\n%s", plain)
	}
	if strings.Contains(plain, "scrolled — pgdown to follow") {
		t.Errorf("running view shows scrolled hint before scrolling:\n%s", plain)
	}

	// A short log cannot scroll, so pgup must keep followTail true.
	m, _ = sendMsg(m, lineMsg{index: 0, line: "short line"})
	m, _ = sendKey(m, specialKey(tea.KeyPgUp))
	plain = stripANSI(viewText(m))
	if !m.followTail {
		t.Error("short log pgup cleared followTail, want still following")
	}
	if strings.Contains(plain, "scrolled") {
		t.Errorf("short log pgup shows scrolled hint:\n%s", plain)
	}

	for i := 1; i <= 30; i++ {
		m, _ = sendMsg(m, lineMsg{index: 0, line: fmt.Sprintf("line %d", i)})
	}
	m, _ = sendKey(m, specialKey(tea.KeyPgUp))
	plain = stripANSI(viewText(m))
	want := "ctrl+c cancel  pgup/pgdn scroll  · scrolled — pgdown to follow"
	if !strings.Contains(plain, want) {
		t.Errorf("running view missing scrolled hint %q:\n%s", want, plain)
	}
	for i := 0; i < 10 && !m.followTail; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyPgDown))
	}
	plain = stripANSI(viewText(m))
	if !m.followTail {
		t.Error("pgdown to bottom did not resume following")
	}
	if strings.Contains(plain, "scrolled") {
		t.Errorf("running view still shows scrolled hint after returning to bottom:\n%s", plain)
	}

	compact := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	compact, _ = sendMsg(compact, tea.WindowSizeMsg{Width: 40, Height: 20})
	compact = startRun(t, compact)
	plain = stripANSI(viewText(compact))
	if !strings.Contains(plain, "ctrl+c cancel") {
		t.Errorf("compact running view missing ctrl+c cancel:\n%s", plain)
	}
	if strings.Contains(plain, "pgup/pgdn") {
		t.Errorf("compact running view (log hidden) shows scroll hint:\n%s", plain)
	}
}

func TestRunningRowSpinnerSingleSpace(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	m = startRun(t, m)
	row := stripANSI(m.runningRow(0))
	if !strings.Contains(row, " running") {
		t.Fatalf("running row missing status word: %q", row)
	}
	if strings.Contains(row, "  running") {
		t.Errorf("running row has double space before running: %q", row)
	}
}

func TestSummaryElapsedFrozenAtFinish(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
	if m.finishedAt.IsZero() {
		t.Fatal("finishedAt is zero after finishRun")
	}

	m.startedAt = time.Now().Add(-5 * time.Second)
	m.finishedAt = m.startedAt.Add(1500 * time.Millisecond)
	first := m.overallElapsed()
	if first != "1.5s" {
		t.Errorf("summary overallElapsed = %q, want %q", first, "1.5s")
	}
	time.Sleep(25 * time.Millisecond)
	if got := m.overallElapsed(); got != first {
		t.Errorf("summary elapsed grew after finish: %q -> %q", first, got)
	}
	if plain := stripANSI(viewText(m)); !strings.Contains(plain, "elapsed 1.5s") {
		t.Errorf("summary view missing frozen elapsed:\n%s", plain)
	}

	cancelled := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	cancelled = startRun(t, cancelled)
	cancelled, _ = sendKey(cancelled, ctrlCKey())
	if cancelled.phase != phaseSummary {
		t.Fatalf("cancelled phase = %v, want summary", cancelled.phase)
	}
	if cancelled.finishedAt.IsZero() {
		t.Error("finishedAt is zero after cancelRun")
	}
}

func TestChecklistNoteKindsAndStyles(t *testing.T) {
	// Built-in edit/delete guidance is info, not red error.
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew")},
		Store:    &fakeStore{},
	})
	m, _ = sendKey(m, runeKey('e'))
	if m.noteKind != noteInfo {
		t.Errorf("built-in edit noteKind = %v, want noteInfo", m.noteKind)
	}
	raw := viewText(m)
	if !strings.Contains(raw, infoStyle.Render(m.note)) {
		t.Errorf("info note not rendered with infoStyle:\n%q", raw)
	}
	if strings.Contains(raw, errorStyle.Render(m.note)) {
		t.Errorf("info note rendered with errorStyle:\n%q", raw)
	}
	m, _ = sendKey(m, runeKey('d'))
	if m.noteKind != noteInfo {
		t.Errorf("built-in delete noteKind = %v, want noteInfo", m.noteKind)
	}
	if m.note != "set enabled: false in YAML" {
		t.Errorf("built-in delete note = %q, want %q", m.note, "set enabled: false in YAML")
	}

	// Nothing selected is a warning, not red error.
	warn := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew")},
	})
	warn, _ = sendKey(warn, runeKey('a'))
	warn, _ = sendKey(warn, specialKey(tea.KeyEnter))
	if warn.noteKind != noteWarn {
		t.Errorf("nothing selected noteKind = %v, want noteWarn", warn.noteKind)
	}
	raw = viewText(warn)
	if !strings.Contains(raw, warnStyle.Render(warn.note)) {
		t.Errorf("warning note not rendered with warnStyle:\n%q", raw)
	}
	if strings.Contains(raw, errorStyle.Render(warn.note)) {
		t.Errorf("warning note rendered with errorStyle:\n%q", raw)
	}
	warn, _ = sendKey(warn, specialKey(tea.KeyDown))
	if warn.note != "" || warn.noteKind != noteNone {
		t.Errorf("after cursor move: note=%q kind=%v, want cleared noteNone", warn.note, warn.noteKind)
	}

	// Sudo authentication failure stays an error.
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	sudo := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{apt},
		Exec:     rec.exec,
	})
	sudo, _ = sendKey(sudo, specialKey(tea.KeyEnter))
	sudo, _ = sendMsg(sudo, sudoDoneMsg{err: errors.New("exit status 1")})
	if sudo.noteKind != noteError {
		t.Errorf("sudo failure noteKind = %v, want noteError", sudo.noteKind)
	}
	if !strings.Contains(viewText(sudo), errorStyle.Render("sudo authentication failed")) {
		t.Errorf("sudo failure not rendered with errorStyle:\n%q", viewText(sudo))
	}

	// Delete store failure stays an error.
	store := &fakeStore{removeFn: func(string) ([]updater.Section, error) {
		return nil, errors.New("disk full")
	}}
	del := formModel(store, formCustom("my-tool", "My Tool", "my-tool update"))
	del, _ = sendKey(del, runeKey('d'))
	del, _ = sendKey(del, runeKey('y'))
	if del.noteKind != noteError {
		t.Errorf("delete failure noteKind = %v, want noteError", del.noteKind)
	}
	if !strings.Contains(viewText(del), errorStyle.Render("disk full")) {
		t.Errorf("delete failure not rendered with errorStyle:\n%q", viewText(del))
	}

	// An accidental note without a kind must not render as an error.
	benign := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew")},
	})
	benign.note = "plain note"
	if got := benign.noteStyle().Render("plain note"); got != infoStyle.Render("plain note") {
		t.Errorf("noteNone style = %q, want infoStyle %q", got, infoStyle.Render("plain note"))
	}
	if strings.Contains(viewText(benign), errorStyle.Render("plain note")) {
		t.Errorf("noteNone rendered with errorStyle:\n%q", viewText(benign))
	}
}

func TestSummaryHintsByState(t *testing.T) {
	ok := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	ok = startRun(t, ok)
	ok, _ = sendMsg(ok, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	plain := stripANSI(viewText(ok))
	if !strings.Contains(plain, "enter/q quit") {
		t.Errorf("all-ok summary missing enter/q quit hint:\n%s", plain)
	}

	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("bad")}})
	m = startRun(t, m)
	m, _ = sendMsg(m, lineMsg{index: 0, line: "output"})
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	wantClosed := "↑/↓ select  enter show log  q quit"
	if plain := stripANSI(viewText(m)); !strings.Contains(plain, wantClosed) {
		t.Errorf("summary closed-log hints missing %q:\n%s", wantClosed, plain)
	}
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	wantOpen := "↑/↓ select  enter hide log  pgup/pgdn scroll  q quit"
	if plain := stripANSI(viewText(m)); !strings.Contains(plain, wantOpen) {
		t.Errorf("summary open-log hints missing %q:\n%s", wantOpen, plain)
	}
}

func TestSummaryVerdictAndCountsStyles(t *testing.T) {
	ok := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("one")}})
	ok = startRun(t, ok)
	ok, _ = sendMsg(ok, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	raw := viewText(ok)
	if !strings.Contains(raw, okStyle.Render("all done — no failures")) {
		t.Errorf("all-ok verdict not okStyle:\n%q", raw)
	}
	if !strings.Contains(raw, dimStyle.Render(ok.countsLine())) {
		t.Errorf("counts line not dimStyle:\n%q", raw)
	}

	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("bad"),
			testAvailableSection("bad-two"),
		},
	})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusFailed, Note: "kaboom"}})
	raw = viewText(m)
	wantRow := failedStyle.Render("  ✗ bad-two — kaboom")
	if !strings.Contains(raw, wantRow) {
		t.Errorf("failed summary row not failedStyle, want %q:\n%q", wantRow, raw)
	}
}

func TestSummaryFailedRowShowsFailureDetails(t *testing.T) {
	exit := 2
	negative := -1
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("bad"),
			testAvailableSection("bad-two"),
			testAvailableSection("bad-three"),
			testAvailableSection("bad-four"),
		},
	})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{
		Status:  updater.StatusFailed,
		Note:    "exit status 2",
		Failure: &updater.Failure{StepIndex: 1, Command: "brew upgrade", ExitCode: &exit},
	}})
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{
		Status:  updater.StatusFailed,
		Note:    "start failed",
		Failure: &updater.Failure{StepIndex: 0, Command: "tool update"},
	}})
	m, _ = sendMsg(m, doneMsg{index: 2, result: updater.Result{
		Status: updater.StatusFailed,
		Note:   "plain note",
	}})
	m, _ = sendMsg(m, doneMsg{index: 3, result: updater.Result{
		Status:  updater.StatusFailed,
		Failure: &updater.Failure{StepIndex: 0, Command: "sig cmd", ExitCode: &negative},
	}})
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary; view:\n%s", m.phase, viewText(m))
	}
	plain := stripANSI(viewText(m))
	for _, want := range []string{
		`bad — failed at step 2 "brew upgrade" (exit 2)`,
		`bad-two — failed at step 1 "tool update": start failed`,
		`bad-three — plain note`,
		`bad-four — failed at step 1 "sig cmd"`,
	} {
		if !strings.Contains(plain, want) {
			t.Errorf("summary view missing failed row %q:\n%s", want, plain)
		}
	}
	if strings.Contains(plain, "bad — exit status 2") {
		t.Errorf("failed row dropped Failure metadata and kept only Note:\n%s", plain)
	}
}

func TestSummaryFailedRowTruncatesFailureDetail(t *testing.T) {
	exit := 127
	sec := testAvailableSection("long-failing-section-name")
	m := NewModel(Options{Version: "test", Sections: []updater.Section{sec}})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 48, Height: 24})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{
		Status:  updater.StatusFailed,
		Failure: &updater.Failure{StepIndex: 0, Command: "a-very-long-command-name-that-exceeds-width", ExitCode: &exit},
	}})
	row := rowLineWith(m, "✗")
	if row == "" {
		t.Fatalf("summary view missing failed row:\n%s", stripANSI(viewText(m)))
	}
	if !strings.Contains(row, "…") {
		t.Errorf("long failed row not truncated: %q", row)
	}
	row = strings.TrimRight(row, " ")
	if w := lipgloss.Width(row); w > 48 {
		t.Errorf("failed row width = %d, want <= 48: %q", w, row)
	}
}

func TestSummaryLogOpensAtTailAndCursorMove(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("bad"),
			testAvailableSection("bad-two"),
		},
	})
	m = startRun(t, m)
	for i := 1; i <= 60; i++ {
		m, _ = sendMsg(m, lineMsg{index: 0, line: fmt.Sprintf("first failure line %d", i)})
	}
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	for i := 1; i <= 60; i++ {
		m, _ = sendMsg(m, lineMsg{index: 1, line: fmt.Sprintf("second failure line %d", i)})
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusFailed, Note: "kaboom"}})

	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if !m.showLog {
		t.Fatal("showLog = false after enter on failure, want true")
	}
	if !m.summaryViewport.AtBottom() {
		t.Fatal("summary log did not open at bottom (tail)")
	}
	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "first failure line 60") {
		t.Errorf("summary log missing tail line:\n%s", plain)
	}

	m, _ = sendKey(m, specialKey(tea.KeyPgUp))
	if m.summaryViewport.AtBottom() {
		t.Fatal("pgup did not scroll away from bottom")
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.failCursor != 1 {
		t.Fatalf("failCursor = %d, want 1 after down", m.failCursor)
	}
	if !m.summaryViewport.AtBottom() {
		t.Fatal("cursor move while log open did not reset viewport to bottom")
	}
	plain = stripANSI(viewText(m))
	if !strings.Contains(plain, "second failure line 60") {
		t.Errorf("summary log after cursor move missing second failure tail:\n%s", plain)
	}
	if strings.Contains(plain, "first failure line") {
		t.Errorf("summary log still shows previous failure log:\n%s", plain)
	}
}

func TestCompactSummaryLogToggle(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("bad")}})
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 20})
	if !m.compact() {
		t.Fatal("setup: 40x20 should be compact")
	}
	if m.summaryLogHeight() < 3 {
		t.Fatalf("compact summaryLogHeight = %d, want >= 3", m.summaryLogHeight())
	}
	short := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("bad")}})
	short, _ = sendMsg(short, tea.WindowSizeMsg{Width: 40, Height: 8})
	if short.summaryLogHeight() < 3 {
		t.Errorf("short compact summaryLogHeight = %d, want >= 3", short.summaryLogHeight())
	}

	m = startRun(t, m)
	m, _ = sendMsg(m, lineMsg{index: 0, line: "visible failure output"})
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})

	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "enter show log") {
		t.Errorf("compact summary closed-log hints missing show log:\n%s", plain)
	}
	if strings.Contains(plain, "visible failure output") {
		t.Errorf("compact summary shows log while closed:\n%s", plain)
	}

	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if !m.showLog {
		t.Fatal("showLog = false after enter, want true")
	}
	plain = stripANSI(viewText(m))
	if !strings.Contains(plain, "visible failure output") {
		t.Errorf("compact summary log pane missing output after enter:\n%s", plain)
	}
	if !strings.Contains(plain, "enter hide log") {
		t.Errorf("compact summary open-log hints missing hide log:\n%s", plain)
	}
	if strings.Contains(plain, "✗") {
		t.Errorf("compact summary log open should replace failed rows:\n%s", plain)
	}

	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	plain = stripANSI(viewText(m))
	if strings.Contains(plain, "visible failure output") {
		t.Errorf("compact summary still shows log after hiding:\n%s", plain)
	}
	if !strings.Contains(plain, "enter show log") {
		t.Errorf("compact summary after hide missing show log hint:\n%s", plain)
	}
	if !strings.Contains(plain, "✗") {
		t.Errorf("compact summary after hide missing failed row:\n%s", plain)
	}
}
