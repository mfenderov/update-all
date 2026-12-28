package tui

import (
	"context"
	"errors"
	"os/exec"
	"strings"
	"time"

	"charm.land/bubbles/v2/progress"
	"charm.land/bubbles/v2/spinner"
	"charm.land/bubbles/v2/viewport"
	tea "charm.land/bubbletea/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// Options configures the TUI model.
type Options struct {
	Version  string
	Sections []updater.Section
	// Context is the parent of the run context: cancelling it cancels the
	// running section. Nil => context.Background(). main passes its
	// signal context here.
	Context context.Context
	// Exec hands a command to the terminal. Nil => tea.ExecProcess. Used for
	// sudo -v and interactive sections; tests inject a recorder.
	Exec func(cmd *exec.Cmd, done func(error) tea.Msg) tea.Cmd
	// Store backs the add/edit/delete flows. Nil disables n/e/d.
	Store SectionStore
}

type phase int

const (
	phaseChecklist phase = iota
	phaseRunning
	phaseSummary
	phaseForm
	phaseConfirm
)

type noteKind int

const (
	noteNone noteKind = iota
	noteInfo
	noteWarn
	noteError
)

// Messages produced while a run is in flight.
type lineMsg struct {
	index int
	line  string
}

type doneMsg struct {
	index  int
	result updater.Result
}

// sudoDoneMsg is delivered when the sudo -v preflight finishes.
type sudoDoneMsg struct {
	err error
}

// interactiveDoneMsg is delivered when an interactive section finishes.
type interactiveDoneMsg struct {
	index   int
	command string
	err     error
}

const (
	defaultWidth  = 80
	defaultHeight = 24
)

// checklistRow is one row of the checklist: an available section with a
// checkbox, or an unavailable section shown dimmed with its reason.
type checklistRow struct {
	sec       updater.Section
	available bool
	reason    string
	checked   bool
}

// Model is the Bubble Tea model for update-all.
type Model struct {
	version string
	rows    []checklistRow
	cursor  int
	offset  int

	phase        phase
	note         string
	noteKind     noteKind
	width        int
	height       int
	quitting     bool
	awaitingSudo bool

	store   SectionStore
	form    *formState
	confirm *confirmState

	execFn    func(cmd *exec.Cmd, done func(error) tea.Msg) tea.Cmd
	parentCtx context.Context
	// bridgeDone is closed by the current section's bridge goroutine when
	// it exits; shutdownRun waits on it briefly after cancelling.
	bridgeDone chan struct{}

	selected            []updater.Section
	results             []updater.Result
	finished            []bool
	logs                [][]string
	durations           []time.Duration
	current             int
	runOffset           int
	runCtx              context.Context
	cancel              context.CancelFunc
	events              chan runMsg
	startedAt           time.Time
	finishedAt          time.Time
	sectionStartedAt    time.Time
	followTail          bool
	runViewport         viewport.Model
	awaitingInteractive bool

	failCursor      int
	showLog         bool
	summaryViewport viewport.Model

	spinner  spinner.Model
	progress progress.Model
}

// NewModel builds the checklist model from opts.
func NewModel(opts Options) Model {
	m := Model{
		version:   opts.Version,
		width:     defaultWidth,
		height:    defaultHeight,
		parentCtx: opts.Context,
		store:     opts.Store,
		spinner:   spinner.New(spinner.WithSpinner(spinner.Dot)),
		progress:  progress.New(progress.WithoutPercentage()),
	}
	if m.version == "" {
		m.version = "dev"
	}
	m.execFn = opts.Exec
	if m.execFn == nil {
		m.execFn = func(cmd *exec.Cmd, done func(error) tea.Msg) tea.Cmd {
			return tea.ExecProcess(cmd, tea.ExecCallback(done))
		}
	}
	m.rows = buildChecklistRows(opts.Sections)
	m.runViewport = newViewport(m.viewportWidth(), m.logHeight())
	m.summaryViewport = newViewport(m.viewportWidth(), m.summaryLogHeight())
	m.progress.SetWidth(m.progressWidth())
	return m
}

func newViewport(width, height int) viewport.Model {
	vp := viewport.New(viewport.WithWidth(maxInt(width, 1)), viewport.WithHeight(maxInt(height, 1)))
	vp.SoftWrap = true
	return vp
}

// --- notes ---------------------------------------------------------------

func (m *Model) setNote(text string, kind noteKind) {
	m.note = text
	m.noteKind = kind
}

func (m *Model) setInfo(text string)  { m.setNote(text, noteInfo) }
func (m *Model) setWarn(text string)  { m.setNote(text, noteWarn) }
func (m *Model) setError(text string) { m.setNote(text, noteError) }

func (m *Model) clearNote() {
	m.note = ""
	m.noteKind = noteNone
}

func sectionAvailability(sec updater.Section) (bool, string) {
	if sec.Available == nil {
		return true, ""
	}
	return sec.Available()
}

// buildChecklistRows orders available sections first (canonical order), then
// unavailable sections (canonical order). Unavailable rows start unchecked.
func buildChecklistRows(sections []updater.Section) []checklistRow {
	available := make([]checklistRow, 0, len(sections))
	var unavailable []checklistRow
	for _, sec := range sections {
		ok, reason := sectionAvailability(sec)
		row := checklistRow{sec: sec, available: ok, reason: reason}
		if ok {
			row.checked = updater.DefaultSelected(sec)
			available = append(available, row)
			continue
		}
		unavailable = append(unavailable, row)
	}
	return append(available, unavailable...)
}

// parentContext returns the context the run context derives from.
func (m Model) parentContext() context.Context {
	if m.parentCtx != nil {
		return m.parentCtx
	}
	return context.Background()
}

func sectionLabel(sec updater.Section) string {
	if sec.Label != "" {
		return sec.Label
	}
	return sec.ID
}

// Init starts no command; the checklist is static until the user acts.
func (m Model) Init() tea.Cmd { return nil }

// ExitCode is 1 when the program ends mid-run or any finished section
// failed, otherwise 0.
func (m Model) ExitCode() int {
	if m.phase == phaseRunning {
		return 1
	}
	for i, result := range m.results {
		if i < len(m.finished) && m.finished[i] && result.Status == updater.StatusFailed {
			return 1
		}
	}
	return 0
}

// Update dispatches messages by phase.
func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.handleResize(msg)
		return m, nil
	case tea.KeyPressMsg:
		return m.updateKey(msg)
	case spinner.TickMsg:
		return m.updateTick(msg)
	case lineMsg:
		return m, m.handleLine(msg)
	case doneMsg:
		return m, m.handleDone(msg)
	case sudoDoneMsg:
		return m, m.handleSudoDone(msg)
	case interactiveDoneMsg:
		return m, m.handleInteractiveDone(msg)
	default:
		return m, nil
	}
}

func (m *Model) handleResize(msg tea.WindowSizeMsg) {
	if msg.Width > 0 {
		m.width = msg.Width
	}
	if msg.Height > 0 {
		m.height = msg.Height
	}
	m.progress.SetWidth(m.progressWidth())
	if m.form != nil {
		m.form.setWidths(m.width)
	}
	m.offset = adjustOffset(m.offset, m.cursor, m.checklistCapacity(), len(m.rows))
	m.runOffset = adjustOffset(m.runOffset, m.current, m.runningCapacity(), len(m.selected))
	m.prepareRunViewport()
	if m.showLog {
		m.syncSummaryViewport()
	}
}

func (m Model) updateTick(msg spinner.TickMsg) (tea.Model, tea.Cmd) {
	updated, cmd := m.spinner.Update(msg)
	m.spinner = updated
	if m.phase != phaseRunning || m.awaitingInteractive {
		return m, nil
	}
	return m, cmd
}

func (m Model) updateKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch m.phase {
	case phaseRunning:
		return m.updateRunningKey(msg)
	case phaseSummary:
		return m.updateSummaryKey(msg)
	case phaseForm:
		return m.updateFormKey(msg)
	case phaseConfirm:
		return m.updateConfirmKey(msg)
	default:
		return m.updateChecklistKey(msg)
	}
}

func keyName(msg tea.KeyPressMsg) string { return msg.String() }

func quitModel(m Model) (tea.Model, tea.Cmd) {
	m.quitting = true
	return m, tea.Quit
}

// --- checklist -----------------------------------------------------------

func (m Model) updateChecklistKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	if m.awaitingSudo {
		return m, nil
	}
	switch keyName(msg) {
	case "ctrl+c", "q":
		return quitModel(m)
	case "up", "k":
		m.moveCursor(-1)
		return m, nil
	case "down", "j":
		m.moveCursor(1)
		return m, nil
	case "space", " ":
		m.toggleCurrent()
		return m, nil
	case "a":
		m.toggleAll()
		return m, nil
	case "enter":
		return m, m.confirmStart()
	case "n":
		return m.openAddForm()
	case "e":
		return m.handleChecklistEdit()
	case "d":
		return m.handleChecklistDelete()
	default:
		return m, nil
	}
}

func (m *Model) moveCursor(delta int) {
	if len(m.rows) == 0 {
		return
	}
	n := len(m.rows)
	m.cursor = ((m.cursor+delta)%n + n) % n
	m.clearNote()
	m.offset = adjustOffset(m.offset, m.cursor, m.checklistCapacity(), n)
}

func (m *Model) toggleCurrent() {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return
	}
	row := &m.rows[m.cursor]
	if !row.available {
		return
	}
	row.checked = !row.checked
	m.clearNote()
}

func (m *Model) toggleAll() {
	if m.availableCount() == 0 {
		return
	}
	clearAll := allNonInteractiveSelected(m.rows)
	for i := range m.rows {
		toggleAllRow(&m.rows[i], clearAll)
	}
	m.clearNote()
}

func allNonInteractiveSelected(rows []checklistRow) bool {
	for _, row := range rows {
		if row.available && row.sec.Interactive == nil && !row.checked {
			return false
		}
	}
	return true
}

func toggleAllRow(row *checklistRow, clearAll bool) {
	if !row.available {
		return
	}
	if clearAll {
		row.checked = false
		return
	}
	if row.sec.Interactive == nil {
		row.checked = true
	}
}

func (m Model) availableCount() int {
	n := 0
	for _, row := range m.rows {
		if row.available {
			n++
		}
	}
	return n
}

// selectedCount reports how many available sections are checked.
func (m Model) selectedCount() int {
	n := 0
	for _, row := range m.rows {
		if row.available && row.checked {
			n++
		}
	}
	return n
}

// selectedSections snapshots the checked available sections in order.
func (m Model) selectedSections() []updater.Section {
	var out []updater.Section
	for _, row := range m.rows {
		if row.available && row.checked {
			out = append(out, row.sec)
		}
	}
	return out
}

func (m *Model) confirmStart() tea.Cmd {
	selected := m.selectedSections()
	if len(selected) == 0 {
		m.setWarn("nothing selected — toggle at least one section")
		return nil
	}
	m.clearNote()
	if updater.RequiresSudo(selected) {
		m.awaitingSudo = true
		return m.execFn(exec.Command("sudo", "-v"), func(err error) tea.Msg {
			return sudoDoneMsg{err: err}
		})
	}
	return m.beginRun(selected)
}

func (m *Model) handleSudoDone(msg sudoDoneMsg) tea.Cmd {
	if !m.awaitingSudo {
		return nil
	}
	m.awaitingSudo = false
	if msg.err != nil {
		m.setError("sudo authentication failed")
		return nil
	}
	selected := m.selectedSections()
	if len(selected) == 0 {
		m.setWarn("nothing selected — toggle at least one section")
		return nil
	}
	return m.beginRun(selected)
}

// --- run lifecycle -------------------------------------------------------

func (m *Model) beginRun(selected []updater.Section) tea.Cmd {
	m.phase = phaseRunning
	m.selected = selected
	m.results = make([]updater.Result, len(selected))
	m.finished = make([]bool, len(selected))
	m.logs = make([][]string, len(selected))
	m.durations = make([]time.Duration, len(selected))
	m.current = 0
	m.runOffset = 0
	m.failCursor = 0
	m.showLog = false
	m.followTail = true
	m.awaitingInteractive = false
	m.startedAt = time.Now()
	m.finishedAt = time.Time{}
	m.runCtx, m.cancel = context.WithCancel(m.parentContext())
	return m.startCurrentSection()
}

// startCurrentSection starts the section at m.current and returns its command.
func (m *Model) startCurrentSection() tea.Cmd {
	if m.current < 0 || m.current >= len(m.selected) {
		return nil
	}
	m.sectionStartedAt = time.Now()
	sec := m.selected[m.current]
	if sec.Interactive != nil {
		return m.startInteractive(sec)
	}
	m.events = make(chan runMsg, eventsBufferSize)
	m.bridgeDone = make(chan struct{})
	cmd := startSectionCmd(m.runCtx, m.current, sec, m.events, m.bridgeDone)
	return tea.Batch(cmd, m.spinner.Tick)
}

func (m *Model) startInteractive(sec updater.Section) tea.Cmd {
	m.awaitingInteractive = true
	index := m.current
	cmd := sec.Interactive()
	display := interactiveCommandDisplay(sec, cmd)
	return m.execFn(cmd, func(err error) tea.Msg {
		return interactiveDoneMsg{index: index, command: display, err: err}
	})
}

func interactiveCommandDisplay(sec updater.Section, cmd *exec.Cmd) string {
	if len(sec.Steps) > 0 {
		return sec.Steps[0]
	}
	if cmd == nil {
		return ""
	}
	if len(cmd.Args) > 0 {
		return strings.Join(cmd.Args, " ")
	}
	return cmd.Path
}

func (m *Model) handleLine(msg lineMsg) tea.Cmd {
	if m.phase != phaseRunning || m.awaitingInteractive {
		return nil
	}
	if msg.index != m.current {
		return nil
	}
	m.appendLog(msg.index, msg.line)
	if m.events == nil {
		return nil
	}
	return nextSectionCmd(m.events)
}

func (m *Model) handleDone(msg doneMsg) tea.Cmd {
	if m.phase != phaseRunning || m.awaitingInteractive {
		return nil
	}
	if msg.index != m.current || m.isFinished(msg.index) {
		return nil
	}
	return m.advanceAfterResult(msg.index, msg.result)
}

func (m *Model) handleInteractiveDone(msg interactiveDoneMsg) tea.Cmd {
	if m.phase != phaseRunning || !m.awaitingInteractive {
		return nil
	}
	if msg.index != m.current || m.isFinished(msg.index) {
		return nil
	}
	m.awaitingInteractive = false
	result := updater.Result{Status: updater.StatusOK}
	if msg.err != nil {
		result = interactiveFailure(msg.command, msg.err)
	}
	return m.advanceAfterResult(msg.index, result)
}

func interactiveFailure(command string, err error) updater.Result {
	return updater.Result{
		Status: updater.StatusFailed,
		Note:   err.Error(),
		Failure: &updater.Failure{
			StepIndex: 0,
			Command:   command,
			ExitCode:  interactiveExitCode(err),
		},
	}
}

func interactiveExitCode(err error) *int {
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		return nil
	}
	code := exitErr.ExitCode()
	return &code
}

func (m *Model) isFinished(index int) bool {
	return index >= 0 && index < len(m.finished) && m.finished[index]
}

// advanceAfterResult records a result and starts the next section or summary.
func (m *Model) advanceAfterResult(index int, result updater.Result) tea.Cmd {
	m.recordResult(index, result)
	if index+1 >= len(m.selected) {
		m.finishRun()
		return nil
	}
	m.current = index + 1
	m.runOffset = adjustOffset(m.runOffset, m.current, m.runningCapacity(), len(m.selected))
	m.followTail = true
	return m.startCurrentSection()
}

func (m *Model) recordResult(index int, result updater.Result) {
	if index < 0 || index >= len(m.results) {
		return
	}
	m.results[index] = result
	m.finished[index] = true
	m.durations[index] = time.Since(m.sectionStartedAt)
}

func (m *Model) finishRun() {
	m.phase = phaseSummary
	m.finishedAt = time.Now()
	m.awaitingInteractive = false
	m.failCursor = 0
	m.showLog = false
	if m.cancel != nil {
		m.cancel()
	}
	m.syncSummaryViewport()
}

// cancelRun fails the current section, skips the rest, and shows the summary.
func (m *Model) cancelRun() {
	if m.cancel != nil {
		m.cancel()
	}
	m.failCurrentAndRest()
	m.phase = phaseSummary
	m.finishedAt = time.Now()
	m.awaitingInteractive = false
	m.failCursor = 0
	m.showLog = false
	m.syncSummaryViewport()
}

func (m *Model) failCurrentAndRest() {
	for i := range m.selected {
		if m.isFinished(i) {
			continue
		}
		if i == m.current {
			m.recordResult(i, updater.Result{Status: updater.StatusFailed, Note: "cancelled"})
			continue
		}
		if i > m.current {
			m.results[i] = updater.Result{Status: updater.StatusSkipped, Note: "cancelled"}
			m.finished[i] = true
			m.durations[i] = 0
		}
	}
}

// --- running keys --------------------------------------------------------

func (m Model) updateRunningKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "ctrl+c":
		m.cancelRun()
		return m, nil
	case "pgup", "pgdown":
		m.scrollRunViewport(msg)
		return m, nil
	default:
		return m, nil
	}
}

// prepareRunViewport syncs the stored run viewport size and (when following
// the tail) scrolls it to the bottom of the current section's log.
func (m *Model) prepareRunViewport() {
	m.runViewport.SetWidth(m.viewportWidth())
	m.runViewport.SetHeight(m.logHeight())
	if m.current < 0 || m.current >= len(m.logs) {
		return
	}
	m.runViewport.SetContent(joinLines(m.logs[m.current]))
	if m.followTail {
		m.runViewport.GotoBottom()
	}
}

func (m *Model) scrollRunViewport(msg tea.KeyPressMsg) {
	m.prepareRunViewport()
	updated, _ := m.runViewport.Update(msg)
	m.runViewport = updated
	m.followTail = m.runViewport.AtBottom()
}

// --- summary -------------------------------------------------------------

func (m Model) updateSummaryKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	switch keyName(msg) {
	case "ctrl+c", "q":
		return quitModel(m)
	case "up", "k":
		m.moveFailCursor(-1)
		return m, nil
	case "down", "j":
		m.moveFailCursor(1)
		return m, nil
	case "enter":
		if len(m.failedIndexes()) == 0 {
			return quitModel(m)
		}
		m.toggleLogViewer()
		return m, nil
	case "pgup", "pgdown":
		m.scrollSummaryViewport(msg)
		return m, nil
	default:
		return m, nil
	}
}

func (m Model) failedIndexes() []int {
	var out []int
	for i, result := range m.results {
		if m.isFinished(i) && result.Status == updater.StatusFailed {
			out = append(out, i)
		}
	}
	return out
}

func (m *Model) moveFailCursor(delta int) {
	failed := m.failedIndexes()
	if len(failed) == 0 {
		return
	}
	m.failCursor = clampInt(m.failCursor+delta, 0, len(failed)-1)
	if m.showLog {
		m.syncSummaryViewport()
	}
}

func (m *Model) toggleLogViewer() {
	if len(m.failedIndexes()) == 0 {
		return
	}
	m.showLog = !m.showLog
	if m.showLog {
		m.syncSummaryViewport()
	}
}

func (m *Model) syncSummaryViewport() {
	m.summaryViewport.SetWidth(m.viewportWidth())
	m.summaryViewport.SetHeight(m.summaryLogHeight())
	failed := m.failedIndexes()
	if len(failed) == 0 {
		m.summaryViewport.SetContent("")
		m.summaryViewport.GotoBottom()
		return
	}
	index := failed[clampInt(m.failCursor, 0, len(failed)-1)]
	if index < 0 || index >= len(m.logs) {
		m.summaryViewport.SetContent("")
		m.summaryViewport.GotoBottom()
		return
	}
	m.summaryViewport.SetContent(joinLines(m.logs[index]))
	m.summaryViewport.GotoBottom()
}

func (m *Model) scrollSummaryViewport(msg tea.KeyPressMsg) {
	if !m.showLog {
		return
	}
	updated, _ := m.summaryViewport.Update(msg)
	m.summaryViewport = updated
}
