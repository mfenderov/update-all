package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/mfenderov/update-all/v2/internal/format"
	"github.com/mfenderov/update-all/v2/internal/updater"
)

// View renders the current phase on the alternate screen.
func (m Model) View() tea.View {
	var content string
	switch m.phase {
	case phaseRunning:
		content = m.runningView()
	case phaseSummary:
		content = m.summaryView()
	case phaseForm:
		content = m.formView()
	case phaseConfirm:
		content = m.checklistView()
	default:
		content = m.checklistView()
	}
	v := tea.NewView(content)
	v.AltScreen = true
	return v
}

// --- sizing helpers ------------------------------------------------------

func (m Model) compact() bool { return m.width < 60 || m.height < 15 }

func (m Model) viewportWidth() int { return maxInt(m.width-4, 1) }

func (m Model) progressWidth() int {
	if w := m.width/3 - 10; w >= 1 {
		return w
	}
	return 1
}

func (m Model) logHeight() int {
	if m.compact() {
		return 1
	}
	return clampInt(m.height/4, 3, 10)
}

func (m Model) summaryLogHeight() int {
	return clampInt(m.height/3, 3, 12)
}

func (m Model) checklistCapacity() int {
	// Fixed lines: header, blank, blank after rows, preview, hints, count.
	reserved := 6
	if m.note != "" {
		reserved++
	}
	if m.confirm != nil {
		reserved++
	}
	return clampInt(m.height-reserved, 1, 10000)
}

func (m Model) runningCapacity() int {
	reserved := 6
	if !m.compact() {
		reserved += m.logHeight() + 2
	}
	return clampInt(m.height-reserved, 1, 10000)
}

func (m Model) summaryCapacity() int {
	reserved := 7
	if m.showLog && !m.compact() {
		reserved += m.summaryLogHeight() + 2
	}
	return clampInt(m.height-reserved, 1, 10000)
}

// adjustOffset returns a scroll offset that keeps cursor visible.
func adjustOffset(offset, cursor, capacity, count int) int {
	if count <= 0 {
		return 0
	}
	if capacity < 1 {
		capacity = 1
	}
	cursor = clampInt(cursor, 0, count-1)
	if cursor < offset {
		offset = cursor
	}
	if cursor >= offset+capacity {
		offset = cursor - capacity + 1
	}
	return clampInt(offset, 0, maxInt(count-capacity, 0))
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func joinLines(lines []string) string { return strings.Join(lines, "\n") }

// truncateShort shortens s to at most maxWidth cells with an ellipsis.
// ANSI escape sequences are copied whole (never split, never counted).
func truncateShort(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	var b strings.Builder
	width := 0
	styled := false
	for i := 0; i < len(s); {
		if s[i] == 0x1b {
			end := skipEscapeSeq(s, i)
			b.WriteString(s[i:end])
			styled = true
			i = end
			continue
		}
		r, size := utf8.DecodeRuneInString(s[i:])
		rw := lipgloss.Width(string(r))
		if width+rw > maxWidth-1 {
			break
		}
		b.WriteRune(r)
		width += rw
		i += size
	}
	if styled {
		b.WriteString("\x1b[0m")
	}
	return b.String() + "…"
}

func (m Model) header() string {
	return titleStyle.Render(truncateShort("update-all "+m.version, m.width))
}

// --- checklist view ------------------------------------------------------

func (m Model) checklistView() string {
	lines := []string{m.header(), ""}
	lines = append(lines, m.checklistRows()...)
	lines = append(lines, "")
	lines = append(lines, m.previewLine())
	if m.note != "" {
		lines = append(lines, m.noteStyle().Render(truncateShort(m.note, m.width)))
	}
	if m.confirm != nil {
		prompt := "delete " + m.confirm.confirmID + "? y/n"
		lines = append(lines, dimStyle.Render(truncateShort(prompt, m.width)))
	}
	lines = append(lines, dimStyle.Render(m.checklistHints()))
	lines = append(lines, dimStyle.Render(m.checklistCountLine()))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m Model) previewText() string {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return ""
	}
	return sectionPreview(m.rows[m.cursor].sec)
}

func sectionPreview(sec updater.Section) string {
	steps := strings.Join(sec.Steps, " · ")
	if sec.Interactive != nil {
		if steps == "" {
			return "interactive"
		}
		return "interactive: " + steps
	}
	if steps == "" {
		return "runs: Go-managed section"
	}
	return "runs: " + steps
}

func (m Model) previewLine() string {
	return dimStyle.Render(truncateShort(m.previewText(), m.width))
}

func (m Model) noteStyle() lipgloss.Style {
	switch m.noteKind {
	case noteInfo:
		return infoStyle
	case noteWarn:
		return warnStyle
	case noteError:
		return errorStyle
	default:
		return errorStyle
	}
}

// checklistWindow returns the visible row offset and count for current cursor.
func (m Model) checklistWindow() (offset, visible int) {
	total := len(m.rows)
	if total == 0 {
		return 0, 0
	}
	cap := m.checklistCapacity()
	offset = adjustOffset(m.offset, m.cursor, cap, total)
	return offset, minInt(cap, total-offset)
}

func (m Model) checklistRows() []string {
	if len(m.rows) == 0 {
		return []string{dimStyle.Render("(no available sections)")}
	}
	offset, visible := m.checklistWindow()
	rows := make([]string, 0, visible)
	for i := offset; i < offset+visible; i++ {
		rows = append(rows, m.checklistRow(i))
	}
	return rows
}

func (m Model) checklistCountLine() string {
	count := fmt.Sprintf("%d/%d selected", m.selectedCount(), m.availableCount())
	if unavailable := len(m.rows) - m.availableCount(); unavailable > 0 {
		count += fmt.Sprintf(" · %d unavailable", unavailable)
	}
	offset, visible := m.checklistWindow()
	if above := offset; above > 0 {
		count += fmt.Sprintf(" · ↑%d more", above)
	}
	if below := len(m.rows) - offset - visible; below > 0 {
		count += fmt.Sprintf(" · ↓%d more", below)
	}
	return truncateShort(count, m.width)
}

func (m Model) checklistRow(i int) string {
	row := m.rows[i]
	marker := "  "
	if i == m.cursor {
		marker = "> "
	}
	var prefix, suffix, shortSuffix string
	label := sectionLabel(row.sec)
	if row.available {
		box := "[ ]"
		if row.checked {
			box = "[x]"
		}
		prefix = marker + box + " "
		suffix = m.rowMarkers(row.sec)
		shortSuffix = m.rowShortMarkers(row.sec)
	} else {
		prefix = marker + "    "
		suffix = " (unavailable"
		if row.reason != "" {
			suffix += ": " + row.reason
		}
		suffix += ")" + m.rowMarkers(row.sec)
		shortSuffix = " (unavailable)" + m.rowShortMarkers(row.sec)
	}
	text := fitChecklistRow(prefix, label, suffix, shortSuffix, m.width)
	if !row.available {
		text = dimStyle.Render(text)
	}
	if i == m.cursor {
		text = cursorStyle.Render(text)
	}
	return text
}

// rowMarkers returns the full row suffix markers in display order.
func (m Model) rowMarkers(sec updater.Section) string {
	return m.markerString(sec, true)
}

// rowShortMarkers drops the optional interactive marker when width is tight.
func (m Model) rowShortMarkers(sec updater.Section) string {
	return m.markerString(sec, false)
}

func (m Model) markerString(sec updater.Section, includeInteractive bool) string {
	var b strings.Builder
	if includeInteractive && sec.Interactive != nil {
		if m.compact() {
			b.WriteString(" (i)")
		} else {
			b.WriteString(" (interactive)")
		}
	}
	if sec.Sudo {
		b.WriteString(" (sudo)")
	}
	if sec.Source == updater.SourceCustom {
		b.WriteString(" (custom)")
	}
	return b.String()
}

// fitChecklistRow truncates the label so the suffix (markers such as
// "(custom)" or "(unavailable)") stays visible at narrow widths. When the
// full suffix (for example an unavailable reason) cannot fit, shortSuffix
// keeps the markers visible instead.
func fitChecklistRow(prefix, label, suffix, shortSuffix string, width int) string {
	if width <= 0 {
		return ""
	}
	full := prefix + label + suffix
	if lipgloss.Width(full) <= width {
		return full
	}
	prefixW := lipgloss.Width(prefix)
	if budget := width - prefixW - lipgloss.Width(suffix); budget >= 1 {
		return prefix + truncateShort(label, budget) + suffix
	}
	if budget := width - prefixW - lipgloss.Width(shortSuffix); budget >= 1 {
		return prefix + truncateShort(label, budget) + shortSuffix
	}
	return truncateShort(full, width)
}

func (m Model) checklistHints() string {
	const (
		fullBase   = "↑/↓ move  space toggle  a all  enter start  n add"
		fullCustom = "  e edit  d delete"
		medBase    = "↑↓ move  space toggle  a all  enter start  n add"
		medCustom  = "  e edit  d delete"
		narrowBase = "↑↓ space  enter start"
		narrowEdit = "  e/d"
		hintQuit   = "  q quit"
		shortest   = "enter start  q quit"
	)
	custom := m.cursorOnCustom()
	switch {
	case m.width >= 78:
		hints := fullBase
		if custom {
			hints += fullCustom
		}
		return truncateShort(hints+hintQuit, m.width)
	case m.width >= 50:
		if custom {
			candidate := medBase + medCustom + hintQuit
			if lipgloss.Width(candidate) <= m.width {
				return candidate
			}
		}
		candidate := medBase + hintQuit
		if lipgloss.Width(candidate) <= m.width {
			return candidate
		}
	}
	if custom {
		candidate := narrowBase + narrowEdit + hintQuit
		if lipgloss.Width(candidate) <= m.width {
			return candidate
		}
	}
	candidate := narrowBase + hintQuit
	if lipgloss.Width(candidate) > m.width {
		candidate = shortest
	}
	return truncateShort(candidate, m.width)
}

func (m Model) cursorOnCustom() bool {
	if m.cursor < 0 || m.cursor >= len(m.rows) {
		return false
	}
	return m.rows[m.cursor].sec.Source == updater.SourceCustom
}

// --- running view --------------------------------------------------------

func (m Model) runningView() string {
	lines := []string{m.header(), m.progressLine(), ""}
	lines = append(lines, m.runningRows()...)
	lines = append(lines, "")
	if !m.compact() {
		lines = append(lines, m.logPane())
	}
	lines = append(lines, dimStyle.Render(truncateShort(m.runningHints(), m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m Model) runningHints() string {
	hints := "ctrl+c cancel"
	if !m.compact() {
		hints += "  pgup/pgdn scroll"
	}
	if !m.followTail {
		hints += "  · scrolled — pgdown to follow"
	}
	return hints
}

func (m Model) doneCount() int {
	n := 0
	for _, f := range m.finished {
		if f {
			n++
		}
	}
	return n
}

func (m Model) progressLine() string {
	total := len(m.selected)
	pct := 0.0
	if total > 0 {
		pct = float64(m.doneCount()) / float64(total)
	}
	bar := m.progress.ViewAs(pct)
	left := fmt.Sprintf("%s %d/%d  %s", bar, m.doneCount(), total, m.overallElapsed())
	return truncateShort(left, maxInt(m.width, 1))
}

func (m Model) overallElapsed() string {
	if m.startedAt.IsZero() {
		return format.Duration(0)
	}
	if !m.finishedAt.IsZero() {
		return format.Duration(m.finishedAt.Sub(m.startedAt))
	}
	return format.Duration(time.Since(m.startedAt))
}

func (m Model) runningRows() []string {
	if len(m.selected) == 0 {
		return nil
	}
	offset := adjustOffset(m.runOffset, m.current, m.runningCapacity(), len(m.selected))
	end := minInt(offset+m.runningCapacity(), len(m.selected))
	var rows []string
	for i := offset; i < end; i++ {
		rows = append(rows, m.runningRow(i))
	}
	return rows
}

func (m Model) runningRow(i int) string {
	marker := "  "
	if i == m.current && m.phase == phaseRunning {
		marker = "> "
	}
	label := sectionLabel(m.selected[i])
	status := m.rowStatus(i)
	row := marker + status + " " + label + m.rowSuffix(i)
	return truncateShort(row, m.width)
}

// rowStatus renders glyph + word for one running-phase row.
func (m Model) rowStatus(i int) string {
	if !m.isFinished(i) {
		if i == m.current {
			return strings.TrimRight(m.spinner.View(), " ") + " running"
		}
		return "○ queued"
	}
	result := m.results[i]
	text := statusGlyph(result.Status) + " " + statusText(result.Status)
	return statusStyle(result.Status).Render(text)
}

func (m Model) rowSuffix(i int) string {
	suffix := ""
	if m.isFinished(i) {
		suffix = " (" + format.Duration(m.durations[i]) + ")"
		if m.results[i].Note != "" && !m.compact() {
			suffix += " — " + m.results[i].Note
		}
		return suffix
	}
	if i == m.current {
		return " (" + format.Duration(time.Since(m.sectionStartedAt)) + ")"
	}
	return suffix
}

func (m Model) logPane() string {
	vp := m.runViewport
	vp.SetWidth(m.viewportWidth())
	vp.SetHeight(m.logHeight())
	if m.current >= 0 && m.current < len(m.logs) {
		vp.SetContent(joinLines(m.logs[m.current]))
	}
	if m.followTail {
		vp.GotoBottom()
	}
	title := "log"
	if m.current >= 0 && m.current < len(m.selected) {
		title = "log: " + sectionLabel(m.selected[m.current])
	}
	body := titleStyle.Render(title) + "\n" + vp.View()
	return paneStyle.Render(body)
}

// --- summary view --------------------------------------------------------

func (m Model) summaryView() string {
	lines := []string{m.header(), dimStyle.Render(m.countsLine()), ""}
	failed := m.failedIndexes()
	compactLog := m.showLog && len(failed) > 0 && m.compact()
	switch {
	case len(failed) == 0:
		lines = append(lines, okStyle.Render(truncateShort("all done — no failures", m.width)))
	case compactLog:
		lines = append(lines, m.summaryLogPane(failed))
	default:
		lines = append(lines, m.failedRows(failed)...)
	}
	lines = append(lines, "")
	if m.showLog && len(failed) > 0 && !m.compact() {
		lines = append(lines, m.summaryLogPane(failed))
	}
	lines = append(lines, dimStyle.Render(m.summaryHints(failed)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m Model) summaryHints(failed []int) string {
	var hints string
	switch {
	case len(failed) == 0:
		hints = "enter/q quit"
	case m.showLog:
		hints = "↑/↓ select  enter hide log  pgup/pgdn scroll  q quit"
	default:
		hints = "↑/↓ select  enter show log  q quit"
	}
	return truncateShort(hints, m.width)
}

func (m Model) countsLine() string {
	var ok, current, skipped, failed int
	for i, result := range m.results {
		if !m.isFinished(i) {
			continue
		}
		switch result.Status {
		case updater.StatusOK:
			ok++
		case updater.StatusCurrent:
			current++
		case updater.StatusSkipped:
			skipped++
		case updater.StatusFailed:
			failed++
		}
	}
	line := fmt.Sprintf("ok %d  current %d  skipped %d  failed %d  elapsed %s",
		ok, current, skipped, failed, m.overallElapsed())
	return truncateShort(line, maxInt(m.width, 1))
}

func (m Model) failedRows(failed []int) []string {
	capacity := m.summaryCapacity()
	cursor := clampInt(m.failCursor, 0, len(failed)-1)
	// Stateless window: keep the selected failure visible.
	offset := adjustOffset(0, cursor, capacity, len(failed))
	end := minInt(offset+capacity, len(failed))
	rows := make([]string, 0, end-offset)
	for pos := offset; pos < end; pos++ {
		rows = append(rows, m.failedRow(failed[pos], pos == cursor))
	}
	return rows
}

func (m Model) failedRow(index int, selected bool) string {
	marker := "  "
	if selected {
		marker = "> "
	}
	row := marker + "✗ " + sectionLabel(m.selected[index])
	if detail := failureDetail(m.results[index]); detail != "" {
		row += " — " + detail
	}
	row = failedStyle.Render(truncateShort(row, m.width))
	if selected {
		row = cursorStyle.Render(row)
	}
	return row
}

// failureDetail mirrors plainFailureLine's wording: the first failing step
// and command (with exit code when known), falling back to the result note.
func failureDetail(res updater.Result) string {
	if res.Failure == nil {
		return res.Note
	}
	detail := fmt.Sprintf("failed at step %d %q", res.Failure.StepIndex+1, res.Failure.Command)
	if res.Failure.ExitCode != nil && *res.Failure.ExitCode >= 0 {
		return fmt.Sprintf("%s (exit %d)", detail, *res.Failure.ExitCode)
	}
	if res.Note != "" {
		return detail + ": " + res.Note
	}
	return detail
}

func (m Model) summaryLogPane(failed []int) string {
	vp := m.summaryViewport
	vp.SetWidth(m.viewportWidth())
	vp.SetHeight(m.summaryLogHeight())
	cursor := clampInt(m.failCursor, 0, len(failed)-1)
	index := failed[cursor]
	if index >= 0 && index < len(m.logs) {
		vp.SetContent(joinLines(m.logs[index]))
	}
	title := "log: " + sectionLabel(m.selected[index])
	body := titleStyle.Render(truncateShort(title, m.viewportWidth())) + "\n" + vp.View()
	return paneStyle.Render(body)
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
