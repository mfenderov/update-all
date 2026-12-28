package tui

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// --- fakes and helpers ---------------------------------------------------

type addRecord struct {
	in    updater.AddInput
	force bool
}

type updateRecord struct {
	id, label, run string
}

type fakeStore struct {
	addFn    func(updater.AddInput, bool) ([]updater.Section, error)
	updateFn func(string, string, string) ([]updater.Section, error)
	removeFn func(string) ([]updater.Section, error)

	adds    []addRecord
	updates []updateRecord
	removes []string
}

func (s *fakeStore) Add(in updater.AddInput, force bool) ([]updater.Section, error) {
	s.adds = append(s.adds, addRecord{in: in, force: force})
	if s.addFn != nil {
		return s.addFn(in, force)
	}
	return nil, nil
}

func (s *fakeStore) UpdateSimple(id, label, run string) ([]updater.Section, error) {
	s.updates = append(s.updates, updateRecord{id: id, label: label, run: run})
	if s.updateFn != nil {
		return s.updateFn(id, label, run)
	}
	return nil, nil
}

func (s *fakeStore) Remove(id string) ([]updater.Section, error) {
	s.removes = append(s.removes, id)
	if s.removeFn != nil {
		return s.removeFn(id)
	}
	return nil, nil
}

// formCustom builds an available, editable custom section.
func formCustom(id, label, command string) updater.Section {
	return updater.Section{
		ID:       id,
		Label:    label,
		Source:   updater.SourceCustom,
		Platform: []string{"linux", "darwin"},
		Require:  id,
		Steps:    []string{command},
		Editable: true,
	}
}

func formModel(store SectionStore, sections ...updater.Section) Model {
	return NewModel(Options{Version: "test", Sections: sections, Store: store})
}

func typeText(m Model, text string) Model {
	for _, r := range text {
		m, _ = sendKey(m, runeKey(r))
	}
	return m
}

func pressTab(m Model) Model {
	m, _ = sendKey(m, specialKey(tea.KeyTab))
	return m
}

func pressShiftTab(m Model) Model {
	m, _ = sendKey(m, tea.KeyPressMsg{Code: tea.KeyTab, Mod: tea.ModShift})
	return m
}

func pressCtrlU(m Model) Model {
	m, _ = sendKey(m, tea.KeyPressMsg{Code: 'u', Mod: tea.ModCtrl})
	return m
}

func findRowIndex(t *testing.T, m Model, id string) int {
	t.Helper()
	for i, row := range m.rows {
		if row.sec.ID == id {
			return i
		}
	}
	t.Fatalf("row %q not found in %v", id, rowIDs(m.rows))
	return -1
}

func requireFormPhase(t *testing.T, m Model) {
	t.Helper()
	if m.phase != phaseForm || m.form == nil {
		t.Fatalf("phase = %v form = %v, want phaseForm with form; view:\n%s", m.phase, m.form, stripANSI(viewText(m)))
	}
}

func fillAddForm(m Model, id, label, command string) Model {
	m = typeText(m, id)
	m = pressTab(m)
	m = typeText(m, label)
	m = pressTab(m)
	m = typeText(m, command)
	return m
}

// --- tests ---------------------------------------------------------------

func TestTUIAddSectionFormFlow(t *testing.T) {
	added := formCustom("my-tool", "My Tool", "my-tool update")
	store := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
		return []updater.Section{testAvailableSection("brew"), added}, nil
	}}
	m := formModel(store, testAvailableSection("brew"))

	m, _ = sendKey(m, runeKey('n'))
	requireFormPhase(t, m)
	if m.form.editing {
		t.Fatal("add form should not be in editing mode")
	}
	if m.form.focus != 0 {
		t.Fatalf("focus = %d, want 0 (ID)", m.form.focus)
	}
	view := stripANSI(viewText(m))
	for _, want := range []string{
		"add section", "id:", "label:", "command:",
		"platform: linux, darwin",
		"tab/↑↓ move  enter save  esc cancel",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("add form view missing %q:\n%s", want, view)
		}
	}

	m = typeText(m, "my-tool")
	if view := stripANSI(viewText(m)); !strings.Contains(view, "require: my-tool") {
		t.Errorf("add form view missing dynamic require line:\n%s", view)
	}
	m = pressTab(m)
	m = typeText(m, "My Tool")
	m = pressTab(m)
	m = typeText(m, "my-tool update")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))

	if m.phase != phaseChecklist || m.form != nil {
		t.Fatalf("phase = %v form = %v, want checklist without form; view:\n%s", m.phase, m.form, stripANSI(viewText(m)))
	}
	if len(store.adds) != 1 {
		t.Fatalf("Add calls = %d, want 1", len(store.adds))
	}
	got := store.adds[0]
	if got.force {
		t.Error("Add force = true, want false")
	}
	want := updater.AddInput{ID: "my-tool", Label: "My Tool", Require: "my-tool", Steps: []string{"my-tool update"}}
	if !reflect.DeepEqual(got.in, want) {
		t.Errorf("AddInput = %+v, want %+v", got.in, want)
	}

	idx := findRowIndex(t, m, "my-tool")
	if m.cursor != idx {
		t.Errorf("cursor = %d, want added row %d", m.cursor, idx)
	}
	if !m.rows[idx].available || !m.rows[idx].checked {
		t.Errorf("added row available=%v checked=%v, want true/true", m.rows[idx].available, m.rows[idx].checked)
	}
	if !strings.Contains(stripANSI(viewText(m)), "(custom)") {
		t.Errorf("checklist view missing (custom) after add:\n%s", stripANSI(viewText(m)))
	}
	if m.note != "" {
		t.Errorf("note = %q after successful add, want empty", m.note)
	}
}

func TestTUIAddValidationErrorsStayInForm(t *testing.T) {
	cases := []struct {
		name string
		id   string
		want string
	}{
		{"bad id", "Bad_ID", "id must match ^[a-z0-9][a-z0-9._-]*$"},
		{"duplicate", "existing", "id already exists — cancel and press e to edit"},
		{"builtin", "brew", "id is a built-in — edit built-ins in YAML (run update-all init)"},
		{"empty command", "new-tool", "command is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
				t.Fatal("store.Add called despite validation error")
				return nil, nil
			}}
			m := formModel(store,
				testAvailableSection("brew"),
				formCustom("existing", "Existing", "existing update"))
			m, _ = sendKey(m, runeKey('n'))
			m = typeText(m, tc.id)
			m, _ = sendKey(m, specialKey(tea.KeyEnter))
			requireFormPhase(t, m)
			if m.form.err != tc.want {
				t.Fatalf("form err = %q, want %q", m.form.err, tc.want)
			}
			if m.noteKind != noteNone {
				t.Errorf("form validation set checklist noteKind = %v, want noteNone", m.noteKind)
			}
			raw := viewText(m)
			if !strings.Contains(stripANSI(raw), tc.want) {
				t.Errorf("form view missing error %q:\n%s", tc.want, stripANSI(raw))
			}
			if !strings.Contains(raw, errorStyle.Render(tc.want)) {
				t.Errorf("form error %q not rendered with errorStyle:\n%q", tc.want, raw)
			}
			if len(store.adds) != 0 {
				t.Errorf("store.Add calls = %d, want 0", len(store.adds))
			}
		})
	}
}

func TestTUIAddUnavailableCustomShowsRowAndNote(t *testing.T) {
	missing := formCustom("missing", "Missing Tool", "missing update")
	missing.Require = "missing"
	missing.Available = func() (bool, string) { return false, "missing command: missing" }
	store := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
		return []updater.Section{testAvailableSection("brew"), missing}, nil
	}}
	m := formModel(store, testAvailableSection("brew"))

	m, _ = sendKey(m, runeKey('n'))
	m = fillAddForm(m, "missing", "Missing Tool", "missing update")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))

	if m.phase != phaseChecklist || m.form != nil {
		t.Fatalf("phase = %v form = %v, want checklist", m.phase, m.form)
	}
	idx := findRowIndex(t, m, "missing")
	if idx != len(m.rows)-1 {
		t.Errorf("unavailable row index = %d, want last (%d)", idx, len(m.rows)-1)
	}
	if m.cursor != idx {
		t.Errorf("cursor = %d, want unavailable row %d", m.cursor, idx)
	}
	if m.rows[idx].checked {
		t.Error("unavailable row checked = true, want false")
	}
	wantNote := "added missing (unavailable: missing command: missing)"
	if m.note != wantNote {
		t.Fatalf("note = %q, want %q", m.note, wantNote)
	}
	if m.noteKind != noteWarn {
		t.Errorf("added unavailable noteKind = %v, want noteWarn", m.noteKind)
	}
	raw := viewText(m)
	plain := stripANSI(raw)
	if !strings.Contains(plain, wantNote) {
		t.Errorf("view missing note %q:\n%s", wantNote, plain)
	}
	if !strings.Contains(raw, warnStyle.Render(wantNote)) {
		t.Errorf("added unavailable note not warnStyle:\n%q", raw)
	}
	if strings.Contains(raw, errorStyle.Render(wantNote)) {
		t.Errorf("added unavailable note rendered as error:\n%q", raw)
	}
	if !strings.Contains(plain, "(unavailable: missing command: missing)") {
		t.Errorf("view missing unavailable reason:\n%s", plain)
	}

	// The row is navigable and stays reachable.
	m, _ = sendKey(m, specialKey(tea.KeyUp))
	if m.cursor != 0 {
		t.Fatalf("cursor after up = %d, want 0", m.cursor)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.cursor != idx {
		t.Fatalf("cursor after down = %d, want %d", m.cursor, idx)
	}

	// e opens the prefilled edit form for the unavailable custom section.
	m, _ = sendKey(m, runeKey('e'))
	requireFormPhase(t, m)
	if !m.form.editing {
		t.Fatal("e on custom row should open edit form")
	}
	if m.form.focus != 1 {
		t.Errorf("edit focus = %d, want 1 (Label)", m.form.focus)
	}
	view := stripANSI(viewText(m))
	for _, want := range []string{
		"edit section", "missing", "Missing Tool", "missing update",
		"require: missing", "platform: linux, darwin",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("edit form view missing %q:\n%s", want, view)
		}
	}
}

func TestTUIEditSimpleCustomPreservesRequireAndPlatform(t *testing.T) {
	original := formCustom("my-tool", "My Tool", "old cmd")
	original.Require = "tool-bin"
	original.Platform = []string{"linux", "darwin"}
	updated := formCustom("my-tool", "New Label", "new cmd")
	updated.Require = "tool-bin"
	updated.Platform = []string{"linux", "darwin"}
	store := &fakeStore{updateFn: func(id, label, run string) ([]updater.Section, error) {
		return []updater.Section{updated}, nil
	}}
	m := formModel(store, original)
	m, _ = sendKey(m, specialKey(tea.KeySpace)) // uncheck the custom row
	if m.rows[0].checked {
		t.Fatal("setup: original should be unchecked")
	}

	m, _ = sendKey(m, runeKey('e'))
	requireFormPhase(t, m)
	if !m.form.editing {
		t.Fatal("e on editable custom row should open edit form")
	}
	if m.form.focus != 1 {
		t.Fatalf("edit focus = %d, want 1 (Label)", m.form.focus)
	}
	view := stripANSI(viewText(m))
	for _, want := range []string{
		"edit section", "id: my-tool", "My Tool", "old cmd",
		"require: tool-bin", "platform: linux, darwin",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("edit form view missing %q:\n%s", want, view)
		}
	}

	// Focus never lands on the locked ID field.
	m = pressShiftTab(m)
	if m.form.focus != 2 {
		t.Fatalf("focus after shift+tab = %d, want 2 (Command, skipping locked ID)", m.form.focus)
	}
	m = pressTab(m)
	if m.form.focus != 1 {
		t.Fatalf("focus after tab = %d, want 1 (Label)", m.form.focus)
	}

	// The ID stays locked while typing into the editable fields.
	m = pressCtrlU(m)
	m = typeText(m, "New Label")
	if got := m.form.inputs[formFieldID].Value(); got != "my-tool" {
		t.Fatalf("ID input = %q after editing label, want my-tool", got)
	}
	m = pressTab(m)
	if m.form.focus != 2 {
		t.Fatalf("focus after tab = %d, want 2 (Command)", m.form.focus)
	}
	m = pressCtrlU(m)
	m = typeText(m, "new cmd")
	if got := m.form.inputs[formFieldID].Value(); got != "my-tool" {
		t.Fatalf("ID input = %q after editing command, want my-tool", got)
	}
	m, _ = sendKey(m, specialKey(tea.KeyEnter))

	if m.phase != phaseChecklist || m.form != nil {
		t.Fatalf("phase = %v form = %v, want checklist; view:\n%s", m.phase, m.form, stripANSI(viewText(m)))
	}
	if len(store.updates) != 1 {
		t.Fatalf("UpdateSimple calls = %d, want 1", len(store.updates))
	}
	wantCall := updateRecord{id: "my-tool", label: "New Label", run: "new cmd"}
	if store.updates[0] != wantCall {
		t.Errorf("UpdateSimple args = %+v, want %+v", store.updates[0], wantCall)
	}
	if m.cursor != 0 || m.rows[0].sec.ID != "my-tool" {
		t.Errorf("cursor = %d row0 = %q, want edited row at index 0", m.cursor, m.rows[0].sec.ID)
	}
	if m.rows[0].checked {
		t.Error("edited row checked = true, want unchecked state preserved from before edit")
	}
	if m.rows[0].sec.Require != "tool-bin" {
		t.Errorf("edited row Require = %q, want tool-bin preserved", m.rows[0].sec.Require)
	}
	if !reflect.DeepEqual(m.rows[0].sec.Platform, []string{"linux", "darwin"}) {
		t.Errorf("edited row Platform = %q, want preserved", m.rows[0].sec.Platform)
	}
	if !strings.Contains(stripANSI(viewText(m)), "New Label") {
		t.Errorf("checklist does not show updated label:\n%s", stripANSI(viewText(m)))
	}
}

func TestTUIEditFormShowsEmptyRequireAndDefaultPlatform(t *testing.T) {
	sec := formCustom("my-tool", "My Tool", "my-tool update")
	sec.Require = ""
	sec.Platform = nil
	store := &fakeStore{}
	m := formModel(store, sec)
	m, _ = sendKey(m, runeKey('e'))
	requireFormPhase(t, m)
	view := stripANSI(viewText(m))
	if !strings.Contains(view, "require: (none)") {
		t.Errorf("edit view should show (none) for empty require:\n%s", view)
	}
	if strings.Contains(view, "require: my-tool") {
		t.Errorf("edit view must not fabricate require from ID:\n%s", view)
	}
	if !strings.Contains(view, "platform: linux, darwin") {
		t.Errorf("edit view missing default platform:\n%s", view)
	}
}

func TestTUIEditRefusals(t *testing.T) {
	builtin := testAvailableSection("brew")
	envCustom := formCustom("env-tool", "Env Tool", "env-tool update")
	envCustom.Editable = false
	envCustom.EditBlock = "env"
	multiCustom := formCustom("multi-tool", "Multi Tool", "multi update")
	multiCustom.Editable = false
	multiCustom.EditBlock = "multiline command"
	blankCustom := formCustom("plain-tool", "Plain Tool", "plain update")
	blankCustom.Editable = false
	blankCustom.EditBlock = ""
	store := &fakeStore{updateFn: func(string, string, string) ([]updater.Section, error) {
		t.Fatal("UpdateSimple called for non-editable section")
		return nil, nil
	}}
	m := formModel(store, builtin, envCustom, multiCustom, blankCustom)

	m, _ = sendKey(m, runeKey('e'))
	if m.phase != phaseChecklist || m.form != nil {
		t.Fatalf("built-in e entered phase %v, want checklist", m.phase)
	}
	if m.note != "edit built-ins in YAML (run update-all init)" {
		t.Fatalf("built-in e note = %q, want %q", m.note, "edit built-ins in YAML (run update-all init)")
	}
	if m.noteKind != noteInfo {
		t.Errorf("built-in e noteKind = %v, want noteInfo", m.noteKind)
	}
	plain := stripANSI(viewText(m))
	if !strings.Contains(plain, "edit built-ins in YAML (run update-all init)") {
		t.Errorf("view missing built-in edit note:\n%s", plain)
	}
	if strings.Contains(viewText(m), errorStyle.Render(m.note)) {
		t.Errorf("built-in edit note rendered with errorStyle:\n%q", viewText(m))
	}

	refusals := []struct {
		id   string
		note string
	}{
		{"env-tool", "edit in YAML: env"},
		{"multi-tool", "edit in YAML: multiline command"},
		{"plain-tool", "edit in YAML"},
	}
	for _, tc := range refusals {
		m, _ = sendKey(m, specialKey(tea.KeyDown))
		if m.cursor < 0 || m.cursor >= len(m.rows) || m.rows[m.cursor].sec.ID != tc.id {
			t.Fatalf("setup: cursor row = %v, want %s", rowIDs(m.rows), tc.id)
		}
		m, _ = sendKey(m, runeKey('e'))
		if m.phase != phaseChecklist || m.form != nil {
			t.Fatalf("%s e entered phase %v, want checklist", tc.id, m.phase)
		}
		if m.note != tc.note {
			t.Fatalf("%s e note = %q, want %q", tc.id, m.note, tc.note)
		}
		if m.noteKind != noteInfo {
			t.Errorf("%s e noteKind = %v, want noteInfo", tc.id, m.noteKind)
		}
		plain = stripANSI(viewText(m))
		if !strings.Contains(plain, tc.note) {
			t.Errorf("%s view missing note %q:\n%s", tc.id, tc.note, plain)
		}
		if strings.Contains(viewText(m), errorStyle.Render(tc.note)) {
			t.Errorf("%s note rendered as error:\n%q", tc.id, viewText(m))
		}
	}
	if len(store.updates) != 0 {
		t.Errorf("UpdateSimple calls = %d, want 0", len(store.updates))
	}

	// Built-in delete is refused with a note and no confirmation phase.
	for m.cursor != 0 {
		m, _ = sendKey(m, specialKey(tea.KeyUp))
	}
	m, _ = sendKey(m, runeKey('d'))
	if m.phase != phaseChecklist || m.confirm != nil {
		t.Fatalf("built-in d entered phase %v confirm %v, want checklist", m.phase, m.confirm)
	}
	if m.note != "set enabled: false in YAML" {
		t.Fatalf("built-in d note = %q, want %q", m.note, "set enabled: false in YAML")
	}
	if m.noteKind != noteInfo {
		t.Errorf("built-in d noteKind = %v, want noteInfo", m.noteKind)
	}
	if strings.Contains(viewText(m), errorStyle.Render(m.note)) {
		t.Errorf("built-in delete note rendered with errorStyle:\n%q", viewText(m))
	}
}

func TestTUIDeleteConfirmCancelAndConfirm(t *testing.T) {
	brew := testAvailableSection("brew")
	a := formCustom("a", "A", "a update")
	b := formCustom("b", "B", "b update")
	c := formCustom("c", "C", "c update")
	removeResults := map[string][]updater.Section{
		"a": {brew, b, c},
		"c": {brew, a, b},
	}
	store := &fakeStore{removeFn: func(id string) ([]updater.Section, error) {
		return removeResults[id], nil
	}}
	m := formModel(store, brew, a, b, c)
	m, _ = sendKey(m, specialKey(tea.KeySpace)) // uncheck brew
	if m.rows[0].checked {
		t.Fatal("setup: brew should be unchecked")
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown)) // cursor on a
	if m.cursor != 1 {
		t.Fatalf("setup: cursor = %d, want 1", m.cursor)
	}

	m, _ = sendKey(m, runeKey('d'))
	if m.phase != phaseConfirm || m.confirm == nil || m.confirm.confirmID != "a" {
		t.Fatalf("phase = %v confirm = %+v, want confirm for a", m.phase, m.confirm)
	}
	raw := viewText(m)
	if !strings.Contains(raw, "delete a? y/n") {
		t.Fatalf("confirm view missing prompt:\n%s", stripANSI(raw))
	}
	if !strings.Contains(raw, dimStyle.Render("delete a? y/n")) {
		t.Errorf("confirm prompt not dim-styled:\n%q", raw)
	}
	if strings.Contains(raw, errorStyle.Render("delete a? y/n")) {
		t.Errorf("confirm prompt must not use error style:\n%q", raw)
	}

	// n cancels.
	m, _ = sendKey(m, runeKey('n'))
	if m.phase != phaseChecklist || m.confirm != nil || m.note != "" {
		t.Fatalf("n: phase=%v confirm=%v note=%q, want checklist with cleared note", m.phase, m.confirm, m.note)
	}
	if len(store.removes) != 0 {
		t.Fatalf("Remove calls after cancel = %d, want 0", len(store.removes))
	}

	// esc cancels.
	m, _ = sendKey(m, runeKey('d'))
	m, _ = sendKey(m, specialKey(tea.KeyEscape))
	if m.phase != phaseChecklist || m.confirm != nil || len(store.removes) != 0 {
		t.Fatalf("esc cancel: phase=%v confirm=%v removes=%d", m.phase, m.confirm, len(store.removes))
	}

	// Any other key cancels too.
	m, _ = sendKey(m, runeKey('d'))
	m, _ = sendKey(m, runeKey('x'))
	if m.phase != phaseChecklist || m.confirm != nil || len(store.removes) != 0 {
		t.Fatalf("other-key cancel: phase=%v confirm=%v removes=%d", m.phase, m.confirm, len(store.removes))
	}

	// ctrl+c quits during confirmation.
	m, _ = sendKey(m, runeKey('d'))
	m, cmd := sendKey(m, ctrlCKey())
	if !m.quitting || cmd == nil {
		t.Fatalf("ctrl+c during confirm: quitting=%v cmd=%v, want quit", m.quitting, cmd)
	}
	if len(store.removes) != 0 {
		t.Fatalf("Remove calls after ctrl+c = %d, want 0", len(store.removes))
	}

	// Store error returns to checklist with an error note and unchanged rows.
	m = formModel(store, brew, a, b, c)
	store.removeFn = func(string) ([]updater.Section, error) {
		return nil, errors.New("disk full")
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	m, _ = sendKey(m, runeKey('d'))
	m, _ = sendKey(m, runeKey('y'))
	if m.phase != phaseChecklist || m.confirm != nil {
		t.Fatalf("remove error: phase=%v confirm=%v, want checklist", m.phase, m.confirm)
	}
	if m.note != "disk full" {
		t.Fatalf("remove error note = %q, want %q", m.note, "disk full")
	}
	if m.noteKind != noteError {
		t.Errorf("remove error noteKind = %v, want noteError", m.noteKind)
	}
	if !strings.Contains(stripANSI(viewText(m)), "disk full") {
		t.Errorf("view missing remove error note:\n%s", stripANSI(viewText(m)))
	}
	if !strings.Contains(viewText(m), errorStyle.Render("disk full")) {
		t.Errorf("remove error note not errorStyle:\n%q", viewText(m))
	}
	if got := strings.Join(rowIDs(m.rows), ","); got != "brew,a,b,c" {
		t.Errorf("rows after failed remove = %s, want unchanged", got)
	}
	if !m.rows[0].checked {
		t.Error("rows changed after failed remove: brew should stay checked")
	}

	// Success: checked map preserved and cursor clamped to old row index.
	store.removeFn = func(id string) ([]updater.Section, error) {
		return removeResults[id], nil
	}
	m = formModel(store, brew, a, b, c)
	m, _ = sendKey(m, specialKey(tea.KeySpace)) // uncheck brew
	m, _ = sendKey(m, specialKey(tea.KeyDown))  // cursor on a (row 1)
	m, _ = sendKey(m, runeKey('d'))
	m, _ = sendKey(m, runeKey('y'))
	if m.phase != phaseChecklist || m.confirm != nil || m.form != nil {
		t.Fatalf("delete success: phase=%v confirm=%v form=%v", m.phase, m.confirm, m.form)
	}
	if got := strings.Join(rowIDs(m.rows), ","); got != "brew,b,c" {
		t.Fatalf("rows after delete = %s, want brew,b,c", got)
	}
	if m.rows[0].checked {
		t.Error("brew checked state not preserved after delete")
	}
	if !m.rows[1].checked || !m.rows[2].checked {
		t.Error("remaining custom rows lost checked state after delete")
	}
	if m.cursor != 1 {
		t.Errorf("cursor after delete = %d, want clamped old index 1", m.cursor)
	}
	if m.note != "" {
		t.Errorf("note after delete = %q, want empty", m.note)
	}

	// Deleting the last row clamps the cursor into the new row count.
	m = formModel(store, brew, a, b, c)
	for i := 0; i < 3; i++ {
		m, _ = sendKey(m, specialKey(tea.KeyDown))
	}
	if m.cursor != 3 {
		t.Fatalf("setup: cursor = %d, want 3 (c)", m.cursor)
	}
	m, _ = sendKey(m, runeKey('d'))
	m, _ = sendKey(m, runeKey('y'))
	if len(m.rows) != 3 {
		t.Fatalf("rows after deleting last = %d, want 3", len(m.rows))
	}
	if m.cursor != 2 {
		t.Errorf("cursor after deleting last row = %d, want 2", m.cursor)
	}
}

func TestTUIFormKeyInterception(t *testing.T) {
	store := &fakeStore{}
	m := formModel(store, testAvailableSection("brew"))
	m.note = "stale note"
	m, _ = sendKey(m, runeKey('n'))
	requireFormPhase(t, m)
	if m.note != "" {
		t.Errorf("note = %q after opening add form, want cleared", m.note)
	}

	m = typeText(m, "abc")
	if got := m.form.inputs[0].Value(); got != "abc" {
		t.Fatalf("ID value = %q, want abc", got)
	}
	m = pressTab(m)
	if m.form.focus != 1 {
		t.Fatalf("focus after tab = %d, want 1", m.form.focus)
	}
	if got := m.form.inputs[0].Value(); got != "abc" {
		t.Errorf("tab changed ID value to %q", got)
	}
	m, _ = sendKey(m, specialKey(tea.KeyDown))
	if m.form.focus != 2 {
		t.Fatalf("focus after down = %d, want 2", m.form.focus)
	}
	m, _ = sendKey(m, specialKey(tea.KeyUp))
	if m.form.focus != 1 {
		t.Fatalf("focus after up = %d, want 1", m.form.focus)
	}
	m = pressShiftTab(m)
	if m.form.focus != 0 {
		t.Fatalf("focus after shift+tab = %d, want 0", m.form.focus)
	}
	m, _ = sendKey(m, specialKey(tea.KeyUp))
	if m.form.focus != 2 {
		t.Fatalf("focus after up from first = %d, want 2 (wrap)", m.form.focus)
	}
	m = typeText(m, "run-it")
	if got := m.form.inputs[2].Value(); got != "run-it" {
		t.Errorf("Command value = %q, want run-it", got)
	}
	if got := m.form.inputs[0].Value(); got != "abc" {
		t.Errorf("ID value = %q after typing into Command, want abc", got)
	}
	if got := m.form.inputs[1].Value(); got != "" {
		t.Errorf("Label value = %q, want empty", got)
	}
	m = pressTab(m)
	if m.form.focus != 0 {
		t.Fatalf("focus after tab from last = %d, want 0 (wrap)", m.form.focus)
	}

	// esc cancels back to the checklist with a cleared note.
	m, _ = sendKey(m, specialKey(tea.KeyEscape))
	if m.phase != phaseChecklist || m.form != nil || m.note != "" {
		t.Fatalf("esc: phase=%v form=%v note=%q, want checklist cleared", m.phase, m.form, m.note)
	}
	if len(store.adds) != 0 {
		t.Errorf("store.Add calls after esc = %d, want 0", len(store.adds))
	}

	// ctrl+c quits from the form.
	m, _ = sendKey(m, runeKey('n'))
	requireFormPhase(t, m)
	m, cmd := sendKey(m, ctrlCKey())
	if !m.quitting || cmd == nil {
		t.Fatalf("ctrl+c in form: quitting=%v cmd=%v, want quit", m.quitting, cmd)
	}
}

func TestTUIFormReloadCheckedMapAndCursor(t *testing.T) {
	brew := testAvailableSection("brew")
	existing := formCustom("existing", "Existing", "existing update")
	newTool := formCustom("new-tool", "New Tool", "new-tool update")
	ghost := formCustom("ghost", "Ghost", "ghost update")
	ghost.Available = func() (bool, string) { return false, "missing command: ghost" }
	store := &fakeStore{}
	store.addFn = func(in updater.AddInput, force bool) ([]updater.Section, error) {
		switch in.ID {
		case "new-tool":
			return []updater.Section{brew, existing, newTool}, nil
		case "ghost":
			return []updater.Section{brew, existing, newTool, ghost}, nil
		}
		return nil, nil
	}
	m := formModel(store, brew, existing)

	m, _ = sendKey(m, specialKey(tea.KeyDown)) // cursor on existing
	m, _ = sendKey(m, specialKey(tea.KeySpace))
	if m.rows[1].checked {
		t.Fatal("setup: existing should be unchecked")
	}

	m, _ = sendKey(m, runeKey('n'))
	m = fillAddForm(m, "new-tool", "New Tool", "new-tool update")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseChecklist {
		t.Fatalf("phase after add = %v, want checklist", m.phase)
	}
	if !m.rows[0].checked {
		t.Error("brew checked state lost on reload")
	}
	if m.rows[1].checked {
		t.Error("existing checked state lost on reload")
	}
	if !m.rows[2].checked {
		t.Error("new available section should be checked by DefaultSelected")
	}
	if m.cursor != 2 {
		t.Errorf("cursor = %d after add, want 2 (new-tool)", m.cursor)
	}
	if m.note != "" {
		t.Errorf("note = %q after available add, want empty", m.note)
	}

	m, _ = sendKey(m, runeKey('n'))
	m = fillAddForm(m, "ghost", "Ghost", "ghost update")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseChecklist {
		t.Fatalf("phase after ghost add = %v, want checklist", m.phase)
	}
	if m.cursor != 3 {
		t.Errorf("cursor = %d after unavailable add, want 3 (ghost)", m.cursor)
	}
	if m.rows[3].checked {
		t.Error("new unavailable section checked = true, want false")
	}
	if !m.rows[0].checked || m.rows[1].checked || !m.rows[2].checked {
		t.Errorf("checked after ghost add = [%v %v %v], want [true false true]",
			m.rows[0].checked, m.rows[1].checked, m.rows[2].checked)
	}
	wantNote := "added ghost (unavailable: missing command: ghost)"
	if m.note != wantNote {
		t.Errorf("note = %q, want %q", m.note, wantNote)
	}
}

func TestTUIAddTrimsValuesAndAllowsEmptyLabel(t *testing.T) {
	store := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
		return []updater.Section{formCustom("my-tool", "my-tool", "my-tool update")}, nil
	}}
	m := formModel(store)

	m, _ = sendKey(m, runeKey('n'))
	m = fillAddForm(m, "  my-tool  ", "   ", "  my-tool update  ")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseChecklist {
		t.Fatalf("phase = %v, want checklist; form err = %q", m.phase, m.formErrForTest())
	}
	if len(store.adds) != 1 {
		t.Fatalf("Add calls = %d, want 1", len(store.adds))
	}
	want := updater.AddInput{ID: "my-tool", Label: "", Require: "my-tool", Steps: []string{"my-tool update"}}
	if !reflect.DeepEqual(store.adds[0].in, want) {
		t.Errorf("AddInput = %+v, want %+v", store.adds[0].in, want)
	}
}

func TestTUIFormStoreErrorStaysInForm(t *testing.T) {
	addStore := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
		return nil, errors.New("write failed")
	}}
	m := formModel(addStore, testAvailableSection("brew"))
	m, _ = sendKey(m, runeKey('n'))
	m = fillAddForm(m, "my-tool", "My Tool", "my-tool update")
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	requireFormPhase(t, m)
	if m.form.err != "write failed" {
		t.Fatalf("add store err = %q, want %q", m.form.err, "write failed")
	}
	if !strings.Contains(stripANSI(viewText(m)), "write failed") {
		t.Errorf("form view missing add store error:\n%s", stripANSI(viewText(m)))
	}

	custom := formCustom("my-tool", "My Tool", "my-tool update")
	updateStore := &fakeStore{updateFn: func(string, string, string) ([]updater.Section, error) {
		return nil, errors.New("update failed")
	}}
	m = formModel(updateStore, custom)
	m, _ = sendKey(m, runeKey('e'))
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	requireFormPhase(t, m)
	if m.form.err != "update failed" {
		t.Fatalf("edit store err = %q, want %q", m.form.err, "update failed")
	}
	if !strings.Contains(stripANSI(viewText(m)), "update failed") {
		t.Errorf("form view missing edit store error:\n%s", stripANSI(viewText(m)))
	}
}

func TestTUIStoreNilNoOp(t *testing.T) {
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{testAvailableSection("brew"), formCustom("my-tool", "My Tool", "my-tool update")},
	})
	before := viewText(m)
	for _, key := range []tea.KeyPressMsg{runeKey('n'), runeKey('e'), runeKey('d')} {
		m, _ = sendKey(m, key)
		if m.phase != phaseChecklist || m.form != nil || m.confirm != nil {
			t.Fatalf("key %q with nil store: phase=%v form=%v confirm=%v, want no-op",
				key.String(), m.phase, m.form, m.confirm)
		}
		if m.note != "" {
			t.Errorf("key %q with nil store set note %q, want empty", key.String(), m.note)
		}
		if viewText(m) != before {
			t.Errorf("key %q with nil store changed the view", key.String())
		}
	}
}

func TestTUIDeleteUnavailableCustomAllowed(t *testing.T) {
	missing := formCustom("missing", "Missing", "missing update")
	missing.Available = func() (bool, string) { return false, "missing command: missing" }
	store := &fakeStore{}
	m := formModel(store, missing)
	m, _ = sendKey(m, runeKey('d'))
	if m.phase != phaseConfirm || m.confirm == nil || m.confirm.confirmID != "missing" {
		t.Fatalf("phase = %v confirm = %+v, want confirm for unavailable custom", m.phase, m.confirm)
	}
}

func TestTUITinyFormNoPanic(t *testing.T) {
	custom := formCustom("my-tool", "My Tool", "my-tool update")
	store := &fakeStore{addFn: func(updater.AddInput, bool) ([]updater.Section, error) {
		return []updater.Section{custom}, nil
	}}
	sizes := []tea.WindowSizeMsg{
		{Width: 20, Height: 5},
		{Width: 60, Height: 15},
		{Width: 120, Height: 40},
		{Width: 0, Height: 0},
	}

	// Add form with a validation error stays visible at every size.
	add := formModel(store, testAvailableSection("brew"))
	add, _ = sendKey(add, runeKey('n'))
	add, _ = sendKey(add, specialKey(tea.KeyEnter))
	requireFormPhase(t, add)
	if add.form.err == "" {
		t.Fatal("setup: expected validation error")
	}
	for _, size := range sizes {
		add, _ = sendMsg(add, size)
		view := viewText(add)
		if view == "" {
			t.Errorf("add form view empty at %dx%d", size.Width, size.Height)
		}
		plain := stripANSI(view)
		if !strings.Contains(plain, "id must match") {
			t.Errorf("add form error line not visible at %dx%d:\n%s", size.Width, size.Height, plain)
		}
		if !strings.Contains(plain, "tab/") {
			t.Errorf("add form hints not visible at %dx%d:\n%s", size.Width, size.Height, plain)
		}
	}

	// Input widths follow resize.
	add, _ = sendMsg(add, tea.WindowSizeMsg{Width: 20, Height: 5})
	narrow := add.form.inputs[0].Width()
	add, _ = sendMsg(add, tea.WindowSizeMsg{Width: 120, Height: 40})
	wide := add.form.inputs[0].Width()
	if wide <= narrow {
		t.Errorf("input width did not grow on resize: narrow=%d wide=%d", narrow, wide)
	}

	// Edit form at every size.
	edit := formModel(store, custom)
	edit, _ = sendKey(edit, runeKey('e'))
	requireFormPhase(t, edit)
	for _, size := range sizes {
		edit, _ = sendMsg(edit, size)
		if viewText(edit) == "" {
			t.Errorf("edit form view empty at %dx%d", size.Width, size.Height)
		}
		plain := stripANSI(viewText(edit))
		if !strings.Contains(plain, "edit section") {
			t.Errorf("edit form title missing at %dx%d:\n%s", size.Width, size.Height, plain)
		}
	}

	// Confirm view at every size.
	confirm := formModel(store, custom)
	confirm, _ = sendKey(confirm, runeKey('d'))
	if confirm.phase != phaseConfirm {
		t.Fatalf("phase = %v, want confirm", confirm.phase)
	}
	for _, size := range sizes {
		confirm, _ = sendMsg(confirm, size)
		if viewText(confirm) == "" {
			t.Errorf("confirm view empty at %dx%d", size.Width, size.Height)
		}
		if !strings.Contains(stripANSI(viewText(confirm)), "delete my-tool? y/n") {
			t.Errorf("confirm prompt missing at %dx%d:\n%s", size.Width, size.Height, stripANSI(viewText(confirm)))
		}
	}
}

// formErrForTest returns the active form error, or empty when no form exists.
func (m Model) formErrForTest() string {
	if m.form == nil {
		return ""
	}
	return m.form.err
}
