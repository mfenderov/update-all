package tui

import (
	"fmt"
	"regexp"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// SectionStore is the config store surface the TUI uses to add, edit, and
// delete custom sections. *updater.Store satisfies it.
type SectionStore interface {
	Add(in updater.AddInput, force bool) ([]updater.Section, error)
	Remove(id string) ([]updater.Section, error)
	UpdateSimple(id, label, run string) ([]updater.Section, error)
}

var _ SectionStore = (*updater.Store)(nil)

const (
	formFieldID = iota
	formFieldLabel
	formFieldCommand
	formFieldCount
)

var formIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// formState holds the add/edit form inputs and read-only metadata.
type formState struct {
	editing  bool
	id       string
	require  string
	platform string
	focus    int
	err      string
	inputs   [formFieldCount]textinput.Model
}

// confirmState holds the pending delete confirmation.
type confirmState struct {
	confirmID string
	origRow   int
}

func newForm(editing bool, sec updater.Section, screenWidth int) *formState {
	f := &formState{
		editing:  editing,
		platform: formPlatform(sec),
	}
	prompts := [formFieldCount]string{"id: ", "label: ", "command: "}
	for i := range f.inputs {
		input := textinput.New()
		input.Prompt = prompts[i]
		f.inputs[i] = input
	}
	if editing {
		f.id = sec.ID
		f.require = formRequire(sec)
		f.inputs[formFieldID].SetValue(sec.ID)
		f.inputs[formFieldLabel].SetValue(sec.Label)
		f.inputs[formFieldCommand].SetValue(formCommand(sec))
		f.focus = formFieldLabel
	} else {
		f.focus = formFieldID
	}
	f.setWidths(screenWidth)
	for i := range f.inputs {
		f.inputs[i].Blur()
	}
	f.inputs[f.focus].Focus()
	return f
}

func formRequire(sec updater.Section) string {
	if sec.Require != "" {
		return sec.Require
	}
	return sec.ID
}

func formPlatform(sec updater.Section) string {
	if len(sec.Platform) == 0 {
		return "linux, darwin"
	}
	return strings.Join(sec.Platform, ", ")
}

func formCommand(sec updater.Section) string {
	if len(sec.Steps) == 0 {
		return ""
	}
	return sec.Steps[0]
}

// setWidths updates every input width for the current screen width.
func (f *formState) setWidths(screenWidth int) {
	width := maxInt(screenWidth-12, 1)
	for i := range f.inputs {
		f.inputs[i].SetWidth(width)
		f.inputs[i].SetCursor(f.inputs[i].Position())
	}
}

// editableFields returns the focusable field indexes. Edit mode locks ID.
func (f *formState) editableFields() []int {
	if f.editing {
		return []int{formFieldLabel, formFieldCommand}
	}
	return []int{formFieldID, formFieldLabel, formFieldCommand}
}

// moveFocus cycles focus through the editable fields.
func (f *formState) moveFocus(delta int) {
	fields := f.editableFields()
	pos := 0
	for i, field := range fields {
		if field == f.focus {
			pos = i
			break
		}
	}
	pos = ((pos+delta)%len(fields) + len(fields)) % len(fields)
	f.inputs[f.focus].Blur()
	f.focus = fields[pos]
	f.inputs[f.focus].Focus()
}

// values returns the trimmed field values. Edit mode uses the locked ID.
func (f *formState) values() (id, label, command string) {
	id = f.id
	if !f.editing {
		id = strings.TrimSpace(f.inputs[formFieldID].Value())
	}
	label = strings.TrimSpace(f.inputs[formFieldLabel].Value())
	command = strings.TrimSpace(f.inputs[formFieldCommand].Value())
	return id, label, command
}

// displayRequire returns the read-only require line value.
func (f *formState) displayRequire() string {
	if f.editing {
		return f.require
	}
	id, _, _ := f.values()
	return id
}

// --- model form/confirm methods ------------------------------------------

func (m Model) openAddForm() (tea.Model, tea.Cmd) {
	if m.store == nil {
		return m, nil
	}
	m.form = newForm(false, updater.Section{}, m.width)
	m.confirm = nil
	m.phase = phaseForm
	m.note = ""
	return m, nil
}

func (m Model) openEditForm(sec updater.Section) (tea.Model, tea.Cmd) {
	m.form = newForm(true, sec, m.width)
	m.confirm = nil
	m.phase = phaseForm
	m.note = ""
	return m, nil
}

func (m Model) handleChecklistEdit() (tea.Model, tea.Cmd) {
	if m.store == nil || m.cursor < 0 || m.cursor >= len(m.rows) {
		return m, nil
	}
	row := m.rows[m.cursor]
	if row.sec.Source != updater.SourceCustom {
		m.note = "built-in sections cannot be edited"
		return m, nil
	}
	if !row.sec.Editable {
		if row.sec.EditBlock == "" {
			m.note = "edit in YAML"
		} else {
			m.note = "edit in YAML: " + row.sec.EditBlock
		}
		return m, nil
	}
	return m.openEditForm(row.sec)
}

func (m Model) handleChecklistDelete() (tea.Model, tea.Cmd) {
	if m.store == nil || m.cursor < 0 || m.cursor >= len(m.rows) {
		return m, nil
	}
	row := m.rows[m.cursor]
	if row.sec.Source != updater.SourceCustom {
		m.note = "disable built-in sections in YAML"
		return m, nil
	}
	m.confirm = &confirmState{confirmID: row.sec.ID, origRow: m.cursor}
	m.form = nil
	m.phase = phaseConfirm
	m.note = ""
	return m, nil
}

// updateFormKey handles form keys before forwarding the rest to the focused
// textinput. Focus keys must not reach textinput's suggestion bindings.
func (m Model) updateFormKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.form == nil {
		m.phase = phaseChecklist
		return m, nil
	}
	switch keyName(msg) {
	case "ctrl+c":
		return quitModel(m)
	case "esc":
		m.form = nil
		m.phase = phaseChecklist
		m.note = ""
		return m, nil
	case "enter":
		return m.saveForm()
	case "tab", "down":
		m.form.moveFocus(1)
		return m, nil
	case "shift+tab", "up":
		m.form.moveFocus(-1)
		return m, nil
	default:
		idx := m.form.focus
		updated, cmd := m.form.inputs[idx].Update(msg)
		m.form.inputs[idx] = updated
		return m, cmd
	}
}

func (m Model) formValidationError(f *formState, id, command string) string {
	if !f.editing {
		if !formIDPattern.MatchString(id) {
			return "id must match ^[a-z0-9][a-z0-9._-]*$"
		}
		if updater.IsBuiltinID(id) {
			return "id is a built-in — built-ins cannot be edited"
		}
		if m.hasCustomRow(id) {
			return "id already exists — cancel and press e to edit"
		}
	}
	if command == "" {
		return "command is required"
	}
	return ""
}

func (m Model) hasCustomRow(id string) bool {
	for _, row := range m.rows {
		if row.sec.Source == updater.SourceCustom && row.sec.ID == id {
			return true
		}
	}
	return false
}

func (m Model) saveForm() (tea.Model, tea.Cmd) {
	f := m.form
	id, label, command := f.values()
	if msg := m.formValidationError(f, id, command); msg != "" {
		f.err = msg
		return m, nil
	}
	var sections []updater.Section
	var err error
	if f.editing {
		sections, err = m.store.UpdateSimple(id, label, command)
	} else {
		sections, err = m.store.Add(updater.AddInput{
			ID:      id,
			Label:   label,
			Require: id,
			Steps:   []string{command},
		}, false)
	}
	if err != nil {
		f.err = err.Error()
		return m, nil
	}
	checked := m.checkedByID()
	m.rows = rebuildChecklistRows(sections, checked)
	m.form = nil
	m.phase = phaseChecklist
	m.note = ""
	if idx := m.rowIndexByID(id); idx >= 0 {
		m.cursor = idx
	} else {
		m.cursor = clampRow(m.cursor, len(m.rows))
	}
	m.offset = adjustOffset(0, m.cursor, m.checklistCapacity(), len(m.rows))
	if !f.editing {
		if idx := m.rowIndexByID(id); idx >= 0 && !m.rows[idx].available {
			m.note = fmt.Sprintf("added %s (unavailable: %s)", id, m.rows[idx].reason)
		}
	}
	return m, nil
}

func (m Model) updateConfirmKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "ctrl+c":
		return quitModel(m)
	case "y":
		return m.performDelete()
	default:
		m.confirm = nil
		m.phase = phaseChecklist
		m.note = ""
		return m, nil
	}
}

func (m Model) performDelete() (tea.Model, tea.Cmd) {
	c := m.confirm
	if c == nil {
		m.phase = phaseChecklist
		return m, nil
	}
	sections, err := m.store.Remove(c.confirmID)
	if err != nil {
		m.confirm = nil
		m.phase = phaseChecklist
		m.note = err.Error()
		return m, nil
	}
	checked := m.checkedByID()
	m.rows = rebuildChecklistRows(sections, checked)
	m.confirm = nil
	m.phase = phaseChecklist
	m.note = ""
	m.cursor = clampRow(c.origRow, len(m.rows))
	m.offset = adjustOffset(m.offset, m.cursor, m.checklistCapacity(), len(m.rows))
	return m, nil
}

// rebuildChecklistRows rebuilds rows from reloaded sections, preserving the
// checked state of previously available rows by ID. Unavailable rows stay
// unchecked and new available rows use DefaultSelected.
func rebuildChecklistRows(sections []updater.Section, checked map[string]bool) []checklistRow {
	rows := buildChecklistRows(sections)
	for i := range rows {
		if !rows[i].available {
			rows[i].checked = false
			continue
		}
		if value, ok := checked[rows[i].sec.ID]; ok {
			rows[i].checked = value
		}
	}
	return rows
}

func (m Model) checkedByID() map[string]bool {
	checked := make(map[string]bool, len(m.rows))
	for _, row := range m.rows {
		if row.available {
			checked[row.sec.ID] = row.checked
		}
	}
	return checked
}

func (m Model) rowIndexByID(id string) int {
	for i, row := range m.rows {
		if row.sec.ID == id {
			return i
		}
	}
	return -1
}

func clampRow(cursor, count int) int {
	if count <= 0 {
		return 0
	}
	return clampInt(cursor, 0, count-1)
}

// formView renders the add/edit form.
func (m Model) formView() string {
	f := m.form
	if f == nil {
		return m.checklistView()
	}
	title := "add section"
	if f.editing {
		title = "edit section"
	}
	lines := []string{m.header(), "", titleStyle.Render(truncateShort(title, m.width)), ""}
	for i := range f.inputs {
		marker := "  "
		if i == f.focus {
			marker = "> "
		}
		lines = append(lines, truncateShort(marker+f.inputs[i].View(), m.width))
	}
	lines = append(lines, "")
	lines = append(lines, truncateShort("require: "+f.displayRequire(), m.width))
	lines = append(lines, truncateShort("platform: "+f.platform, m.width))
	lines = append(lines, "")
	if f.err != "" {
		lines = append(lines, errorStyle.Render(truncateShort(f.err, m.width)))
	}
	lines = append(lines, dimStyle.Render(truncateShort("tab/↑↓ move  enter save  esc cancel", m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}
