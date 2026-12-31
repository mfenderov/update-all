package tui

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"reflect"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// --- fake sections -------------------------------------------------------

func testAvailableSection(id string) updater.Section {
	return updater.Section{
		ID:        id,
		Label:     id,
		Available: func() (bool, string) { return true, "" },
		Run: func(ctx context.Context, emit updater.Emit) updater.Result {
			return updater.Result{Status: updater.StatusOK}
		},
	}
}

func testUnavailableSection(id string) updater.Section {
	sec := testAvailableSection(id)
	sec.Available = func() (bool, string) { return false, "" }
	return sec
}

func testInteractiveSection(id, cmdName string) updater.Section {
	return updater.Section{
		ID:        id,
		Label:     id,
		Available: func() (bool, string) { return true, "" },
		Interactive: func() *exec.Cmd {
			return exec.Command(cmdName)
		},
	}
}

// --- exec recorder -------------------------------------------------------

type testExecRecorder struct {
	cmds  []*exec.Cmd
	dones []func(error) tea.Msg
}

func (r *testExecRecorder) exec(cmd *exec.Cmd, done func(error) tea.Msg) tea.Cmd {
	r.cmds = append(r.cmds, cmd)
	r.dones = append(r.dones, done)
	return func() tea.Msg { return nil }
}

func (r *testExecRecorder) lastCmd() *exec.Cmd {
	if len(r.cmds) == 0 {
		return nil
	}
	return r.cmds[len(r.cmds)-1]
}

func (r *testExecRecorder) lastDone() func(error) tea.Msg {
	if len(r.dones) == 0 {
		return nil
	}
	return r.dones[len(r.dones)-1]
}

// --- update helpers ------------------------------------------------------

func sendKey(m Model, msg tea.Msg) (Model, tea.Cmd) {
	return sendMsg(m, msg)
}

func sendMsg(m Model, msg tea.Msg) (Model, tea.Cmd) {
	updated, cmd := m.Update(msg)
	next, ok := updated.(Model)
	if !ok {
		// Update returned a different concrete model type; fail loudly via panic
		// caught by the test harness as a failure.
		panic(fmt.Sprintf("Update returned %T, want Model", updated))
	}
	return next, cmd
}

func runeKey(r rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: r, Text: string(r)}
}

func specialKey(code rune) tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: code}
}

func ctrlCKey() tea.KeyPressMsg {
	return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
}

func viewText(m Model) string {
	return m.View().Content
}

func stripANSI(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			i = skipEscapeSeq(s, i)
			continue
		}
		b.WriteByte(s[i])
		i++
	}
	return b.String()
}

func rowIDs(rows []checklistRow) []string {
	out := make([]string, len(rows))
	for i, row := range rows {
		out[i] = row.sec.ID
	}
	return out
}

func sectionIDs(sections []updater.Section) []string {
	out := make([]string, len(sections))
	for i, sec := range sections {
		out[i] = sec.ID
	}
	return out
}

func startRun(t *testing.T, m Model) Model {
	t.Helper()
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseRunning {
		t.Fatalf("phase = %v, want running; view:\n%s", m.phase, viewText(m))
	}
	return m
}

// --- tests ---------------------------------------------------------------

func TestChecklistDefaultsAndToggles(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
			testUnavailableSection("missing-tool"),
			testAvailableSection("npm"),
		},
	})

	// Rows: available sections first (canonical order), unavailable last.
	wantOrder := []string{"brew", "release-upgrade", "npm", "missing-tool"}
	gotOrder := rowIDs(m.rows)
	if strings.Join(gotOrder, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("row order = %v, want %v", gotOrder, wantOrder)
	}
	wantChecked := []bool{true, false, true, false}
	wantAvailable := []bool{true, true, true, false}
	for i, want := range wantChecked {
		row := m.rows[i]
		if row.checked != want {
			t.Errorf("rows[%d] (%s) checked = %v, want %v", i, row.sec.ID, row.checked, want)
		}
		if row.available != wantAvailable[i] {
			t.Errorf("rows[%d] (%s) available = %v, want %v", i, row.sec.ID, row.available, wantAvailable[i])
		}
	}

	// Unavailable section renders as its own row in the view.
	view := viewText(m)
	if !strings.Contains(view, "missing-tool") {
		t.Errorf("view does not mention unavailable section missing-tool:\n%s", view)
	}

	// Space toggles the current row.
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if m.rows[0].checked {
		t.Error("space should have unchecked brew")
	}
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if !m.rows[0].checked {
		t.Error("second space should have re-checked brew")
	}

	// Down moves; navigation wraps (down from last -> first, up from first -> last).
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d, want 1 after down", m.cursor)
	}
	m, _ = sendKey(m, runeKey('j'))
	if m.cursor != 2 {
		t.Fatalf("cursor = %d, want 2 after j", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 3 {
		t.Fatalf("cursor = %d, want 3 after down to unavailable row", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 0 {
		t.Fatalf("cursor = %d, want wrap to 0 after down from last", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyUp))
	if m.cursor != 3 {
		t.Fatalf("cursor = %d, want wrap to 3 after up from first", m.cursor)
	}
	m, _ = sendKey(m, runeKey('k'))
	if m.cursor != 2 {
		t.Fatalf("cursor = %d, want 2 after k", m.cursor)
	}

	// 'a' clears all available rows when every available non-interactive row
	// is already checked, then selects only non-interactive rows.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		if row.checked {
			t.Errorf("after first a (clear all): rows[%d] (%s) checked = true, want false", i, row.sec.ID)
		}
	}
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		wantChecked := row.available && row.sec.Interactive == nil
		if row.checked != wantChecked {
			t.Errorf("after second a (select non-interactive): rows[%d] (%s) checked = %v, want %v",
				i, row.sec.ID, row.checked, wantChecked)
		}
	}
}

func TestToggleAllInteractiveBehavior(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
			testAvailableSection("npm"),
			testUnavailableSection("missing-tool"),
		},
	})
	if m.rows[0].checked != true || m.rows[1].checked != false || m.rows[2].checked != true {
		t.Fatalf("setup checked = %v/%v/%v, want true/false/true",
			m.rows[0].checked, m.rows[1].checked, m.rows[2].checked)
	}

	// Space toggles the interactive row explicitly.
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d, want 1 (interactive)", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if !m.rows[1].checked {
		t.Fatal("space did not check interactive row")
	}
	if m.selectedCount() != 3 {
		t.Fatalf("selectedCount = %d, want 3 after space", m.selectedCount())
	}

	// All non-interactive rows are checked, so 'a' clears every available row
	// including the manually checked interactive row.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		if row.checked {
			t.Errorf("after a clear: rows[%d] (%s) checked = true, want false", i, row.sec.ID)
		}
	}
	if m.selectedCount() != 0 {
		t.Fatalf("selectedCount = %d, want 0 after clearing a", m.selectedCount())
	}

	// Next 'a' selects non-interactive rows and leaves the interactive row
	// unchecked.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		wantChecked := row.available && row.sec.Interactive == nil
		if row.checked != wantChecked {
			t.Errorf("after a select: rows[%d] (%s) checked = %v, want %v",
				i, row.sec.ID, row.checked, wantChecked)
		}
	}
	if m.selectedCount() != 2 {
		t.Fatalf("selectedCount = %d, want 2 after selecting non-interactive", m.selectedCount())
	}

	// From that state, 'a' clears all available rows again.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		if row.checked {
			t.Errorf("after second clear: rows[%d] (%s) checked = true, want false", i, row.sec.ID)
		}
	}
}

func TestEnterWithNoneSelectedStays(t *testing.T) {
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew"), testAvailableSection("npm")},
	})
	// Uncheck all via 'a' once (defaults are all checked for these two).
	m, _ = sendKey(m, runeKey('a'))
	if m.rows[0].checked || m.rows[1].checked {
		t.Fatal("setup: expected all unchecked after a from all-checked")
	}

	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseChecklist {
		t.Fatalf("phase = %v, want checklist after enter with nothing selected", m.phase)
	}
	if m.noteKind != noteWarn {
		t.Errorf("nothing selected noteKind = %v, want noteWarn", m.noteKind)
	}
	raw := viewText(m)
	if !strings.Contains(raw, "nothing selected") {
		t.Errorf("view lacks 'nothing selected' note:\n%s", raw)
	}
	if !strings.Contains(raw, warnStyle.Render(m.note)) {
		t.Errorf("nothing selected note not warnStyle:\n%q", raw)
	}
	if strings.Contains(raw, errorStyle.Render(m.note)) {
		t.Errorf("nothing selected note rendered as error:\n%q", raw)
	}
}

func TestChecklistViewContainsKeysAndVersion(t *testing.T) {
	m := NewModel(Options{
		Version:  "v9.9.9",
		Sections: []updater.Section{testAvailableSection("brew"), testAvailableSection("npm")},
	})
	v := m.View()
	if !v.AltScreen {
		t.Error("View().AltScreen = false, want true")
	}
	view := v.Content
	for _, want := range []string{"update-all", "v9.9.9", "brew", "npm", "space", "enter", "q"} {
		if !strings.Contains(view, want) {
			t.Errorf("checklist view missing %q:\n%s", want, view)
		}
	}
}

func TestChecklistSelectedCountAndUnavailableReason(t *testing.T) {
	codex := testAvailableSection("codex")
	codex.Available = func() (bool, string) { return false, "package-manager install" }
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testAvailableSection("npm"),
			codex,
			testUnavailableSection("missing-tool"),
		},
	})

	view := viewText(m)
	for _, want := range []string{
		"2/2 selected · 2 unavailable",
		"codex (unavailable: package-manager install)",
		"missing-tool (unavailable)",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("checklist view missing %q:\n%s", want, view)
		}
	}
	found := false
	for _, row := range m.rows {
		if row.sec.ID == "codex" && !row.available && row.reason == "package-manager install" {
			found = true
		}
	}
	if !found {
		t.Errorf("rows = %+v, want unavailable codex row with reason", m.rows)
	}

	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if !strings.Contains(viewText(m), "1/2 selected · 2 unavailable") {
		t.Errorf("view after unchecking brew missing %q:\n%s", "1/2 selected", viewText(m))
	}
}

func TestChecklistUnavailableRowsAreNavigable(t *testing.T) {
	solo := testUnavailableSection("solo")
	solo.Available = func() (bool, string) { return false, "inside opencode terminal" }
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
			solo,
			testAvailableSection("npm"),
		},
	})

	// Available rows keep canonical order; the unavailable row sorts last.
	wantOrder := []string{"brew", "release-upgrade", "npm", "solo"}
	if got := rowIDs(m.rows); strings.Join(got, ",") != strings.Join(wantOrder, ",") {
		t.Fatalf("row order = %v, want %v", got, wantOrder)
	}
	last := m.rows[len(m.rows)-1]
	if last.available || last.checked || last.reason != "inside opencode terminal" {
		t.Fatalf("last row = %+v, want unavailable, unchecked, with reason", last)
	}

	// View shows available rows first, then the unavailable row with reason.
	plain := stripANSI(viewText(m))
	prev := -1
	for _, id := range wantOrder {
		idx := strings.Index(plain, id)
		if idx < 0 {
			t.Fatalf("view missing row %q:\n%s", id, plain)
		}
		if idx <= prev {
			t.Errorf("view row order wrong: %q at %d after %d:\n%s", id, idx, prev, plain)
		}
		prev = idx
	}
	if !strings.Contains(plain, "solo (unavailable: inside opencode terminal)") {
		t.Errorf("view missing unavailable reason row:\n%s", plain)
	}
	if !strings.Contains(plain, "2/3 selected") {
		t.Errorf("view missing initial count 2/3 selected:\n%s", plain)
	}

	// Cursor navigates down onto the unavailable row.
	for i := 0; i < 3; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyDown))
	}
	if m.cursor != 3 {
		t.Fatalf("cursor = %d, want 3 on unavailable row", m.cursor)
	}

	// Space and 'a' never toggle an unavailable row.
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if m.rows[3].checked {
		t.Error("space toggled unavailable solo row")
	}
	if !strings.Contains(stripANSI(viewText(m)), "2/3 selected") {
		t.Errorf("count changed after space on unavailable row:\n%s", stripANSI(viewText(m)))
	}

	// All non-interactive rows are checked, so 'a' clears all available rows.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		if row.checked {
			t.Errorf("after first a: rows[%d] (%s) checked = true, want false", i, row.sec.ID)
		}
	}
	if !strings.Contains(stripANSI(viewText(m)), "0/3 selected") {
		t.Errorf("view missing count 0/3 selected:\n%s", stripANSI(viewText(m)))
	}

	// Second 'a' selects only non-interactive rows; interactive stays untouched.
	m, _ = sendKey(m, runeKey('a'))
	for i, row := range m.rows {
		wantChecked := row.available && row.sec.Interactive == nil
		if row.checked != wantChecked {
			t.Errorf("after second a: rows[%d] (%s) checked = %v, want %v",
				i, row.sec.ID, row.checked, wantChecked)
		}
	}
	if !strings.Contains(stripANSI(viewText(m)), "2/3 selected") {
		t.Errorf("view missing count 2/3 selected:\n%s", stripANSI(viewText(m)))
	}

	// Leave only npm checked, then enter from the unavailable row.
	for i := 0; i < 3; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyUp))
	}
	if m.cursor != 0 {
		t.Fatalf("cursor = %d, want 0 (brew)", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if m.rows[0].checked {
		t.Fatal("setup: space did not uncheck brew")
	}
	for i := 0; i < 3; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyDown))
	}
	if m.cursor != 3 {
		t.Fatalf("cursor = %d, want 3 (solo)", m.cursor)
	}
	m = startRun(t, m)
	if got := sectionIDs(m.selected); strings.Join(got, ",") != "npm" {
		t.Fatalf("selected = %v, want only npm", got)
	}
}

func TestChecklistCustomMarkerAndHints(t *testing.T) {
	custom := testAvailableSection("my-custom-tool")
	custom.Label = "my-custom-tool-with-a-very-long-name"
	custom.Source = updater.SourceCustom
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"),
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
			custom,
		},
	})

	// Default width shows full base hints, without edit/delete actions.
	baseHints := "↑/↓ move  space toggle  a all  enter start  n add  q quit"
	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, baseHints) {
		t.Errorf("checklist view missing full base hints %q:\n%s", baseHints, plain)
	}
	if strings.Contains(plain, "e edit") || strings.Contains(plain, "d delete") {
		t.Errorf("base hints unexpectedly include edit/delete:\n%s", plain)
	}

	// At 40 columns (compact) the custom marker survives label truncation
	// while (interactive) is dropped.
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 40, Height: 20})
	if !m.compact() {
		t.Fatal("width 40 should be compact")
	}
	plain = stripANSI(viewText(m))
	foundCustom := false
	for _, line := range strings.Split(plain, "\n") {
		if !strings.Contains(line, "my-custom-tool-with-a") {
			continue
		}
		foundCustom = true
		if !strings.Contains(line, "…") {
			t.Errorf("long custom label not truncated at width 40: %q", line)
		}
		if !strings.Contains(line, "(custom)") {
			t.Errorf("truncated custom row lost (custom) marker: %q", line)
		}
	}
	if !foundCustom {
		t.Errorf("view missing truncated custom row:\n%s", plain)
	}
	if strings.Contains(plain, "(interactive)") {
		t.Errorf("compact view should omit (interactive):\n%s", plain)
	}
	if !strings.Contains(plain, "(i)") {
		t.Errorf("compact view missing short (i) interactive marker:\n%s", plain)
	}
	if !strings.Contains(plain, "enter start") || !strings.Contains(plain, "q quit") {
		t.Errorf("compact hints missing enter start or q quit:\n%s", plain)
	}

	// Back at default width, moving clears the note and toggles custom hints.
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = sendKey(m, runeKey('a'))
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseChecklist || m.note == "" {
		t.Fatalf("setup: phase=%v note=%q, want checklist with note", m.phase, m.note)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 1 {
		t.Fatalf("cursor = %d, want 1 after down", m.cursor)
	}
	if m.note != "" {
		t.Errorf("note = %q after moving cursor, want empty", m.note)
	}
	if strings.Contains(stripANSI(viewText(m)), "e edit") {
		t.Errorf("builtin row shows custom edit hint:\n%s", stripANSI(viewText(m)))
	}

	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 2 {
		t.Fatalf("cursor = %d, want 2 (custom row) after down", m.cursor)
	}
	customHints := "↑/↓ move  space toggle  a all  enter start  n add  e edit  d delete  q quit"
	plain = stripANSI(viewText(m))
	if !strings.Contains(plain, customHints) {
		t.Errorf("custom row missing full hints %q:\n%s", customHints, plain)
	}

	// Moving off the custom row hides edit/delete again.
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != 0 {
		t.Fatalf("cursor = %d, want wrap to 0", m.cursor)
	}
	plain = stripANSI(viewText(m))
	if strings.Contains(plain, "e edit") || strings.Contains(plain, "d delete") {
		t.Errorf("edit/delete hints remain off custom row:\n%s", plain)
	}
	if !strings.Contains(plain, "n add") {
		t.Errorf("base hints missing n add:\n%s", plain)
	}
}

func TestChecklistUnavailableReasonRendered(t *testing.T) {
	foo := testUnavailableSection("foo")
	foo.Available = func() (bool, string) { return false, "missing command: foo" }
	custom := testUnavailableSection("my-tool")
	custom.Label = "my-tool"
	custom.Source = updater.SourceCustom
	custom.Available = func() (bool, string) { return false, "missing command: my-tool" }
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew"), foo, custom},
	})

	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "foo (unavailable: missing command: foo)") {
		t.Errorf("view missing unavailable reason row:\n%s", plain)
	}
	if !strings.Contains(plain, "my-tool (unavailable: missing command: my-tool) (custom)") {
		t.Errorf("view missing custom unavailable row:\n%s", plain)
	}
	for _, line := range strings.Split(plain, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "unavailable:") {
			t.Errorf("old unavailable footer still rendered: %q", line)
		}
	}

	// Long unavailable labels truncate while keeping the marker visible.
	long := testUnavailableSection("long-unavailable-section-name")
	m2 := NewModel(Options{Version: "test", Sections: []updater.Section{long}})
	m2, _ = sendMsg(m2, tea.WindowSizeMsg{Width: 40, Height: 20})
	plain = stripANSI(viewText(m2))
	if !strings.Contains(plain, "…") || !strings.Contains(plain, "(unavailable)") {
		t.Errorf("narrow unavailable row lost marker or truncation:\n%s", plain)
	}

	// Even when a reason is too long at a narrow width, the markers stay.
	narrow := testUnavailableSection("narrow")
	narrow.Label = "narrow-unavailable-section"
	narrow.Source = updater.SourceCustom
	narrow.Available = func() (bool, string) { return false, "missing command: narrow" }
	m3 := NewModel(Options{Version: "test", Sections: []updater.Section{narrow}})
	m3, _ = sendMsg(m3, tea.WindowSizeMsg{Width: 40, Height: 20})
	plain = stripANSI(viewText(m3))
	if !strings.Contains(plain, "(unavailable) (custom)") {
		t.Errorf("narrow custom unavailable row lost markers:\n%s", plain)
	}
}

func TestExitCodeWhileRunningIsOne(t *testing.T) {
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("one"), testAvailableSection("two")},
	})
	if m.ExitCode() != 0 {
		t.Fatalf("checklist ExitCode() = %d, want 0", m.ExitCode())
	}
	m = startRun(t, m)
	if m.ExitCode() != 1 {
		t.Errorf("running ExitCode() = %d, want 1 before any section finishes", m.ExitCode())
	}
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if m.ExitCode() != 1 {
		t.Errorf("running ExitCode() after one ok = %d, want 1 while still running", m.ExitCode())
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusOK}})
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
	if m.ExitCode() != 0 {
		t.Errorf("summary ExitCode() = %d, want 0 after all-ok run", m.ExitCode())
	}
}

// executeFirstBatchCmd runs the first sub-command of a batch cmd (the
// section bridge, per Batch order in startCurrentSection) and returns a
// channel that receives its result message.
func executeFirstBatchCmd(t *testing.T, cmd tea.Cmd) chan tea.Msg {
	t.Helper()
	if cmd == nil {
		t.Fatal("start returned nil cmd, want section bridge cmd")
	}
	msg := cmd()
	batch, ok := msg.(tea.BatchMsg)
	if !ok || len(batch) == 0 || batch[0] == nil {
		t.Fatalf("start cmd result = %T, want non-empty BatchMsg", msg)
	}
	resultCh := make(chan tea.Msg, 1)
	go func() { resultCh <- batch[0]() }()
	return resultCh
}

func TestOptionsContextCancelsRunningSection(t *testing.T) {
	started := make(chan struct{})
	blocking := testAvailableSection("blocker")
	blocking.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		close(started)
		<-ctx.Done()
		return updater.Result{Status: updater.StatusFailed, Note: "cancelled"}
	}
	parent, cancelParent := context.WithCancel(context.Background())
	m := NewModel(Options{
		Version:  "test",
		Context:  parent,
		Sections: []updater.Section{blocking},
	})

	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseRunning {
		t.Fatalf("phase = %v, want running; view:\n%s", m.phase, viewText(m))
	}
	if m.runCtx == nil || m.runCtx.Err() != nil {
		t.Fatalf("runCtx before cancel = %v, want live context", m.runCtx)
	}
	resultCh := executeFirstBatchCmd(t, cmd)

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking section did not start")
	}
	cancelParent()

	select {
	case msg := <-resultCh:
		dm, ok := msg.(doneMsg)
		if !ok {
			t.Fatalf("bridge result = %T, want doneMsg", msg)
		}
		if dm.result.Status != updater.StatusFailed || dm.result.Note != "cancelled" {
			t.Errorf("bridge result = %+v, want Failed/cancelled", dm.result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("cancelling options context did not cancel the running section")
	}
	if m.runCtx.Err() == nil {
		t.Error("runCtx still live after options context cancel, want derived cancellation")
	}
	select {
	case <-m.bridgeDone:
	case <-time.After(2 * time.Second):
		t.Fatal("bridgeDone not closed after bridge goroutine exited")
	}
}

func TestShutdownRunCancelsRunningSection(t *testing.T) {
	started := make(chan struct{})
	blocking := testAvailableSection("blocker")
	blocking.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		close(started)
		<-ctx.Done()
		return updater.Result{Status: updater.StatusFailed, Note: "cancelled"}
	}
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{blocking},
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseRunning {
		t.Fatalf("phase = %v, want running", m.phase)
	}
	resultCh := executeFirstBatchCmd(t, cmd)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("blocking section did not start")
	}

	// shutdownRun is what tui.Run calls when the program ends: it must
	// cancel the run context (killing the section) and return once the
	// bridge goroutine has exited.
	done := make(chan struct{})
	go func() {
		m.shutdownRun()
		close(done)
	}()
	select {
	case msg := <-resultCh:
		dm, ok := msg.(doneMsg)
		if !ok {
			t.Fatalf("bridge result = %T, want doneMsg", msg)
		}
		if dm.result.Status != updater.StatusFailed || dm.result.Note != "cancelled" {
			t.Errorf("bridge result = %+v, want Failed/cancelled", dm.result)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("shutdownRun did not cancel the running section")
	}
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("shutdownRun did not return after bridge exited")
	}
	if m.runCtx.Err() == nil {
		t.Error("runCtx still live after shutdownRun, want cancelled")
	}
}

func TestSummaryEnterQuitsOnAllPass(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("good")}})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}

	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	if !m.quitting {
		t.Error("quitting = false after enter on all-pass summary, want true")
	}
	if cmd == nil {
		t.Fatal("enter on all-pass summary returned nil cmd, want tea.Quit")
	}
	if msg := cmd(); msg == nil {
		t.Error("enter cmd returned nil msg, want QuitMsg")
	}
	if m.ExitCode() != 0 {
		t.Errorf("ExitCode() = %d, want 0", m.ExitCode())
	}
}

func TestSudoAuthenticationIsDeferredToSudoSection(t *testing.T) {
	brew := testAvailableSection("brew")
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	checkCalls := 0
	invalidateCalls := 0
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{brew, apt},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			checkCalls++
			return errors.New("password required")
		},
		SudoInvalidate: func(context.Context) error {
			invalidateCalls++
			return nil
		},
	})
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseRunning {
		t.Fatalf("phase = %v, want running", m.phase)
	}
	if len(rec.cmds) != 0 || checkCalls != 0 {
		t.Fatalf("sudo used before reaching sudo section: cmds=%d checks=%d", len(rec.cmds), checkCalls)
	}
	m, cmd := sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if cmd == nil {
		t.Fatal("reaching sudo section returned nil cmd, want sudo check cmd")
	}
	msg, ok := cmd().(sudoCheckDoneMsg)
	if !ok || msg.index != 1 || msg.err == nil || checkCalls != 1 {
		t.Fatalf("sudo check msg = %#v, ok=%v, calls=%d", msg, ok, checkCalls)
	}
	m, _ = sendMsg(m, msg)
	if len(rec.cmds) != 1 || strings.Join(rec.cmds[0].Args, " ") != "sudo -v" {
		t.Fatalf("exec cmds = %v, want sudo -v", rec.cmds)
	}
	if invalidateCalls != 0 {
		t.Fatalf("invalidate called before section: %d", invalidateCalls)
	}
	m, _ = sendMsg(m, rec.lastDone()(nil))
	if !m.sudoActive {
		t.Fatal("sudoActive = false after sudo -v success")
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusOK}})
	if invalidateCalls != 1 {
		t.Fatalf("invalidate calls = %d, want 1", invalidateCalls)
	}
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
}

func TestSudoCheckSuccessSkipsPromptAndInvalidatesAfterFailure(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	invalidateCalls := 0
	m := NewModel(Options{
		Version:        "test",
		Sections:       []updater.Section{apt},
		Exec:           rec.exec,
		SudoCheck:      func(context.Context) error { return nil },
		SudoInvalidate: func(context.Context) error { invalidateCalls++; return nil },
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	if len(rec.cmds) != 0 {
		t.Fatalf("exec called despite valid ticket: %v", rec.cmds)
	}
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	if invalidateCalls != 1 {
		t.Fatalf("invalidate calls = %d, want 1", invalidateCalls)
	}
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
}

func TestSudoAuthFailureSkipsSectionAndContinues(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	brew := testAvailableSection("brew")
	rec := &testExecRecorder{}
	invalidateCalls := 0
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{apt, brew},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			return errors.New("password required")
		},
		SudoInvalidate: func(context.Context) error { invalidateCalls++; return nil },
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	m, _ = sendMsg(m, rec.lastDone()(errors.New("exit status 1")))
	if m.results[0].Status != updater.StatusSkipped || m.results[0].Note != "sudo authentication failed" {
		t.Fatalf("apt result = %+v, want skipped auth failure", m.results[0])
	}
	if invalidateCalls != 0 {
		t.Fatalf("invalidate calls = %d, want 0 after auth failure", invalidateCalls)
	}
	if m.phase != phaseRunning || m.current != 1 {
		t.Fatalf("phase/current = %v/%d, want running/1", m.phase, m.current)
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusOK}})
	if m.phase != phaseSummary || m.ExitCode() != 0 {
		t.Fatalf("phase/exit = %v/%d, want summary/0", m.phase, m.ExitCode())
	}
}

func TestCancelWhileAwaitingSudoInvalidatesPendingTicket(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	invalidateCalls := 0
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{apt},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			return errors.New("password required")
		},
		SudoInvalidate: func(context.Context) error { invalidateCalls++; return nil },
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	if !m.awaitingSudo || m.sudoActive {
		t.Fatalf("state = awaitingSudo:%v sudoActive:%v, want true/false", m.awaitingSudo, m.sudoActive)
	}
	m, _ = sendKey(m, ctrlCKey())
	if invalidateCalls != 1 || m.phase != phaseSummary {
		t.Fatalf("calls/phase = %d/%v, want 1/summary", invalidateCalls, m.phase)
	}
	// sudo -v may already have been running when Ctrl+C arrived and can
	// still finish successfully afterwards, so a late auth success must
	// clear the cached ticket before the result is discarded.
	m, _ = sendMsg(m, sudoAuthDoneMsg{index: 0, err: nil})
	if invalidateCalls != 2 {
		t.Fatalf("invalidate calls = %d after late auth success, want 2", invalidateCalls)
	}
	if m.phase != phaseSummary || m.sudoActive || m.sudoAuthPending {
		t.Fatalf("late auth state = phase:%v sudoActive:%v pending:%v, want summary/false/false",
			m.phase, m.sudoActive, m.sudoAuthPending)
	}
	// A late auth failure (for example a cancelled Start) cached no
	// ticket, so it needs no further cleanup.
	m, _ = sendMsg(m, sudoAuthDoneMsg{index: 0, err: context.Canceled})
	if invalidateCalls != 2 {
		t.Fatalf("invalidate calls = %d after late auth failure, want 2", invalidateCalls)
	}
}

func TestSudoHandoverIsBoundToRunContext(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{apt},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			return errors.New("password required")
		},
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	handover := rec.lastCmd()
	if handover == nil || strings.Join(handover.Args, " ") != "sudo -v" {
		t.Fatalf("handover cmd = %v, want sudo -v", handover)
	}
	// Binding the handover to the run context keeps a cancelled run from
	// starting sudo -v once the queued handover executes: Cmd.Start
	// refuses to launch a process whose context is already done.
	if handover.Cancel == nil {
		t.Fatal("sudo -v handover was not built with exec.CommandContext")
	}
	bound := reflect.ValueOf(handover).Elem().FieldByName("ctx")
	if !bound.IsValid() || bound.IsNil() {
		t.Fatal("sudo -v handover has no bound context")
	}
	if bound.Elem().Kind() != reflect.Pointer || bound.Elem().Pointer() != reflect.ValueOf(m.runCtx).Pointer() {
		t.Fatalf("handover context = %v, want the run context", bound.Elem())
	}
	if !m.sudoAuthPending {
		t.Fatal("sudoAuthPending = false while the handover is in flight")
	}
}

func TestCancelAndShutdownInvalidateActiveSudo(t *testing.T) {
	newActive := func(t *testing.T, invalidations *int) Model {
		apt := testAvailableSection("apt")
		apt.Sudo = true
		m := NewModel(Options{
			Version:        "test",
			Sections:       []updater.Section{apt},
			SudoCheck:      func(context.Context) error { return nil },
			SudoInvalidate: func(context.Context) error { *invalidations++; return nil },
		})
		m, cmd := sendKey(m, specialKey(tea.KeyEnter))
		m, _ = sendMsg(m, cmd())
		if !m.sudoActive {
			t.Fatal("sudoActive = false before cancel/shutdown check")
		}
		return m
	}
	t.Run("ctrl+c", func(t *testing.T) {
		calls := 0
		m := newActive(t, &calls)
		m, _ = sendKey(m, ctrlCKey())
		if calls != 1 || m.phase != phaseSummary {
			t.Fatalf("calls/phase = %d/%v, want 1/summary", calls, m.phase)
		}
	})
	t.Run("shutdownRun", func(t *testing.T) {
		calls := 0
		m := newActive(t, &calls)
		m.bridgeDone = nil
		m.cancel = nil
		m.shutdownRun()
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})
}

func TestInteractiveSectionHandover(t *testing.T) {
	// Nil error: marked OK and the next section starts.
	rec := &testExecRecorder{}
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testInteractiveSection("release-upgrade", "do-release-upgrade"),
			testAvailableSection("next-tool"),
		},
		Exec: rec.exec,
	})
	// Interactive sections are unchecked by default; check it.
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	m = startRun(t, m)

	got := rec.lastCmd()
	if got == nil || strings.Join(got.Args, " ") != "do-release-upgrade" {
		t.Fatalf("interactive Exec cmd = %v, want [do-release-upgrade]", got)
	}
	done := rec.lastDone()
	if done == nil {
		t.Fatal("no interactive done callback captured")
	}
	m, cmd := sendMsg(m, done(nil))
	if m.results[0].Status != updater.StatusOK {
		t.Errorf("interactive result = %+v, want OK", m.results[0])
	}
	if m.results[0].Failure != nil {
		t.Errorf("interactive success Failure = %+v, want nil", m.results[0].Failure)
	}
	if m.current != 1 {
		t.Errorf("current = %d, want 1 (next section started)", m.current)
	}
	if cmd == nil {
		t.Error("advancing past interactive section returned nil cmd, want bridge cmd for next")
	}

	// Start error: Failed with Failure metadata and note fallback (nil exit code).
	rec2 := &testExecRecorder{}
	m2 := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testInteractiveSection("release-upgrade", "do-release-upgrade")},
		Exec:     rec2.exec,
	})
	m2, _ = sendKey(m2, specialKey(tea.KeySpace))
	m2 = startRun(t, m2)
	done2 := rec2.lastDone()
	if done2 == nil {
		t.Fatal("no interactive done callback captured (error case)")
	}
	m2, _ = sendMsg(m2, done2(errors.New("start failed")))
	if m2.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary after sole interactive section fails", m2.phase)
	}
	res2 := m2.results[0]
	if res2.Status != updater.StatusFailed {
		t.Errorf("interactive error result = %+v, want Failed", res2)
	}
	if res2.Note != "start failed" {
		t.Errorf("interactive error note = %q, want start failed", res2.Note)
	}
	if res2.Failure == nil || res2.Failure.StepIndex != 0 ||
		res2.Failure.Command != "do-release-upgrade" || res2.Failure.ExitCode != nil {
		t.Errorf("interactive failure = %+v, want step 0 do-release-upgrade with nil exit code", res2.Failure)
	}
	plain := stripANSI(viewText(m2))
	wantRow := `failed at step 1 "do-release-upgrade": start failed`
	if !strings.Contains(plain, wantRow) {
		t.Errorf("summary view missing %q:\n%s", wantRow, plain)
	}
	if m2.ExitCode() != 1 {
		t.Errorf("ExitCode() = %d, want 1 after interactive failure", m2.ExitCode())
	}
}

func TestInteractiveCommandDisplay(t *testing.T) {
	withSteps := updater.Section{Steps: []string{"do-release-upgrade"}}
	if got := interactiveCommandDisplay(withSteps, exec.Command("other", "arg")); got != "do-release-upgrade" {
		t.Errorf("display with Steps = %q, want do-release-upgrade", got)
	}
	noSteps := updater.Section{}
	if got := interactiveCommandDisplay(noSteps, exec.Command("tool", "update", "-g")); got != "tool update -g" {
		t.Errorf("display with cmd args = %q, want %q", got, "tool update -g")
	}
	if got := interactiveCommandDisplay(noSteps, &exec.Cmd{Path: "/usr/bin/tool"}); got != "/usr/bin/tool" {
		t.Errorf("display with cmd path = %q, want /usr/bin/tool", got)
	}
}

func TestInteractiveExitErrorSummaryDetails(t *testing.T) {
	err := exec.Command("/bin/sh", "-c", "exit 1").Run()
	if err == nil {
		t.Fatal("setup: expected exit error")
	}
	sec := testInteractiveSection("release-upgrade", "do-release-upgrade")
	sec.Steps = []string{"do-release-upgrade"}
	rec := &testExecRecorder{}
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{sec},
		Exec:     rec.exec,
	})
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	m = startRun(t, m)
	done := rec.lastDone()
	if done == nil {
		t.Fatal("no interactive done callback captured")
	}
	m, _ = sendMsg(m, done(err))
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
	res := m.results[0]
	if res.Status != updater.StatusFailed || res.Failure == nil {
		t.Fatalf("result = %+v, want Failed with Failure", res)
	}
	if res.Failure.StepIndex != 0 || res.Failure.Command != "do-release-upgrade" {
		t.Fatalf("Failure = %+v, want step 0 do-release-upgrade", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
		t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
	}
	plain := stripANSI(viewText(m))
	wantRow := `failed at step 1 "do-release-upgrade" (exit 1)`
	if !strings.Contains(plain, wantRow) {
		t.Errorf("summary view missing %q:\n%s", wantRow, plain)
	}
}

func TestCancelMovesToSummary(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("one"),
			testAvailableSection("two"),
			testAvailableSection("three"),
		},
	})
	m = startRun(t, m)

	m, _ = sendKey(m, ctrlCKey())
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary after ctrl+c during run", m.phase)
	}
	if m.ExitCode() != 1 {
		t.Errorf("ExitCode() = %d, want 1 after cancel", m.ExitCode())
	}
	if m.results[0].Status != updater.StatusFailed || m.results[0].Note != "cancelled" {
		t.Errorf("current after cancel = %+v, want Failed/cancelled", m.results[0])
	}
	for i := 1; i < 3; i++ {
		if m.results[i].Status != updater.StatusSkipped || m.results[i].Note != "cancelled" {
			t.Errorf("remaining[%d] after cancel = %+v, want Skipped/cancelled", i, m.results[i])
		}
	}
	if m.runCtx == nil || m.runCtx.Err() == nil {
		t.Error("run context not cancelled after ctrl+c")
	}
}

func TestSummaryNavigationAndExitCode(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("good"),
			testAvailableSection("bad"),
			testAvailableSection("bad-two"),
		},
	})
	m = startRun(t, m)
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	m, _ = sendMsg(m, lineMsg{index: 1, line: "bad output line"})
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	m, _ = sendMsg(m, lineMsg{index: 2, line: "second output line"})
	m, _ = sendMsg(m, doneMsg{index: 2, result: updater.Result{Status: updater.StatusFailed, Note: "kaboom"}})

	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary; view:\n%s", m.phase, viewText(m))
	}
	view := viewText(m)
	for _, want := range []string{"bad", "boom", "bad-two", "kaboom"} {
		if !strings.Contains(view, want) {
			t.Errorf("summary view missing %q:\n%s", want, view)
		}
	}
	if m.ExitCode() != 1 {
		t.Errorf("ExitCode() = %d, want 1 with failures", m.ExitCode())
	}

	// Arrows move the failure selection; enter toggles the log viewer.
	if m.failCursor != 0 {
		t.Fatalf("failCursor = %d, want 0 initially", m.failCursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.failCursor != 1 {
		t.Fatalf("failCursor = %d, want 1 after down", m.failCursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if !m.showLog {
		t.Fatal("showLog = false after enter on a failure, want true")
	}
	if !strings.Contains(viewText(m), "second output line") {
		t.Errorf("log viewer does not show selected failure log:\n%s", viewText(m))
	}
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.showLog {
		t.Error("showLog still true after second enter, want toggled off")
	}

	// q quits with exit code 1.
	m, cmd := sendKey(m, runeKey('q'))
	if !m.quitting {
		t.Error("quitting = false after q in summary")
	}
	if cmd == nil {
		t.Fatal("q in summary returned nil cmd, want tea.Quit")
	}
	if msg := cmd(); msg == nil {
		t.Error("q cmd returned nil msg, want QuitMsg")
	}
	if m.ExitCode() != 1 {
		t.Errorf("ExitCode() after q = %d, want 1", m.ExitCode())
	}

	// All-ok run: exit code 0.
	ok := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("good")}})
	ok = startRun(t, ok)
	ok, _ = sendMsg(ok, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if ok.phase != phaseSummary {
		t.Fatalf("all-ok phase = %v, want summary", ok.phase)
	}
	if ok.ExitCode() != 0 {
		t.Errorf("all-ok ExitCode() = %d, want 0", ok.ExitCode())
	}
	ok, _ = sendKey(ok, runeKey('q'))
	if !ok.quitting || ok.ExitCode() != 0 {
		t.Errorf("all-ok after q: quitting=%v ExitCode=%d, want true/0", ok.quitting, ok.ExitCode())
	}
}

func TestLogRingCapAndSanitizedLines(t *testing.T) {
	m := NewModel(Options{Version: "test", Sections: []updater.Section{testAvailableSection("noisy")}})
	m = startRun(t, m)

	for i := 1; i <= 2505; i++ {
		m, _ = sendMsg(m, lineMsg{index: 0, line: fmt.Sprintf("line %d", i)})
	}
	log := m.logs[0]
	if len(log) != 2000 {
		t.Fatalf("stored log length = %d, want 2000", len(log))
	}
	if log[0] != "line 506" {
		t.Errorf("first retained line = %q, want %q", log[0], "line 506")
	}
	if log[len(log)-1] != "line 2505" {
		t.Errorf("last retained line = %q, want %q", log[len(log)-1], "line 2505")
	}

	// Hostile lines are sanitized before storage.
	m, _ = sendMsg(m, lineMsg{index: 0, line: "ok\x1b[31mred\x1b[0m\x07end"})
	stored := m.logs[0][len(m.logs[0])-1]
	if strings.ContainsRune(stored, '\x1b') || strings.ContainsRune(stored, '\a') {
		t.Errorf("stored line contains escape/control bytes: %q", stored)
	}
	if stored != "okredend" {
		t.Errorf("sanitized line = %q, want %q", stored, "okredend")
	}
}

func TestTinyTerminalDoesNotPanic(t *testing.T) {
	sizes := []tea.WindowSizeMsg{
		{Width: 20, Height: 5},
		{Width: 60, Height: 15},
		{Width: 120, Height: 40},
		{Width: 0, Height: 0},
	}

	// Checklist at every size.
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("brew"), testAvailableSection("npm"),
			testAvailableSection("pnpm"), testAvailableSection("bun"),
		},
	})
	if viewText(m) == "" {
		t.Error("checklist view empty before first WindowSizeMsg")
	}
	for _, size := range sizes {
		m, _ = sendMsg(m, size)
		if viewText(m) == "" {
			t.Errorf("checklist view empty at %dx%d", size.Width, size.Height)
		}
	}

	// Running at every size.
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 20, Height: 5})
	m = startRun(t, m)
	m, _ = sendMsg(m, lineMsg{index: 0, line: "some output"})
	for _, size := range sizes {
		m, _ = sendMsg(m, size)
		if viewText(m) == "" {
			t.Errorf("running view empty at %dx%d", size.Width, size.Height)
		}
	}

	// Summary at every size (fail first, succeed the rest for a mixed view).
	m, _ = sendMsg(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	for i := 1; i < 4; i++ {
		m, _ = sendMsg(m, doneMsg{index: i, result: updater.Result{Status: updater.StatusOK}})
	}
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
	for _, size := range sizes {
		m, _ = sendMsg(m, size)
		if viewText(m) == "" {
			t.Errorf("summary view empty at %dx%d", size.Width, size.Height)
		}
		// Also with the log viewer open.
		m2 := m
		m2.showLog = true
		if viewText(m2) == "" {
			t.Errorf("summary log view empty at %dx%d", size.Width, size.Height)
		}
	}
}

func TestProgressAndStatusGlyphs(t *testing.T) {
	m := NewModel(Options{
		Version: "test",
		Sections: []updater.Section{
			testAvailableSection("one"),
			testAvailableSection("two"),
			testAvailableSection("three"),
		},
	})
	m = startRun(t, m)

	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	view := viewText(m)
	if !strings.Contains(view, "1/3") {
		t.Errorf("running view missing progress 1/3:\n%s", view)
	}
	if !strings.Contains(view, "✓") {
		t.Errorf("running view missing ok glyph:\n%s", view)
	}

	m, _ = sendMsg(m, lineMsg{index: 1, line: "working"})
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusFailed, Note: "nope"}})
	view = viewText(m)
	if !strings.Contains(view, "2/3") {
		t.Errorf("running view missing progress 2/3:\n%s", view)
	}
	if !strings.Contains(view, "✓") || !strings.Contains(view, "✗") {
		t.Errorf("running view missing ok/failed glyphs:\n%s", view)
	}
}
