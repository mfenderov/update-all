package tui

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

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
	if m.compact() {
		return 1
	}
	return clampInt(m.height/3, 3, 12)
}

func (m Model) checklistCapacity() int { return clampInt(m.height-6, 1, 10000) }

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
	if m.note != "" {
		lines = append(lines, errorStyle.Render(truncateShort(m.note, m.width)))
	}
	if m.confirm != nil {
		prompt := "delete " + m.confirm.confirmID + "? y/n"
		lines = append(lines, dimStyle.Render(truncateShort(prompt, m.width)))
	}
	lines = append(lines, dimStyle.Render(m.checklistHints()))
	count := fmt.Sprintf("%d/%d selected", m.selectedCount(), m.availableCount())
	lines = append(lines, dimStyle.Render(truncateShort(count, m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
}

func (m Model) checklistRows() []string {
	if len(m.rows) == 0 {
		return []string{dimStyle.Render("(no available sections)")}
	}
	offset := adjustOffset(m.offset, m.cursor, m.checklistCapacity(), len(m.rows))
	end := minInt(offset+m.checklistCapacity(), len(m.rows))
	rows := make([]string, 0, end-offset)
	for i := offset; i < end; i++ {
		rows = append(rows, m.checklistRow(i))
	}
	return rows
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
		if row.sec.Interactive != nil && !m.compact() {
			suffix += " (interactive)"
		}
		if row.sec.Source == updater.SourceCustom {
			suffix += " (custom)"
		}
		shortSuffix = suffix
	} else {
		prefix = marker + "    "
		customSuffix := ""
		if row.sec.Source == updater.SourceCustom {
			customSuffix = " (custom)"
		}
		shortSuffix = " (unavailable)" + customSuffix
		suffix = " (unavailable"
		if row.reason != "" {
			suffix += ": " + row.reason
		}
		suffix += ")" + customSuffix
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
	hints := "↑/↓ move  space toggle  a all  enter start  n add"
	if m.cursorOnCustom() {
		hints += "  e edit  d delete"
	}
	hints += "  q quit"
	return truncateShort(hints, m.width)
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
	lines = append(lines, dimStyle.Render(truncateShort("ctrl+c cancel  pgup/pgdown scroll", m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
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
		return "0s"
	}
	return elapsedText(time.Since(m.startedAt))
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
			return m.spinner.View() + " running"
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
		suffix = " (" + elapsedText(m.durations[i]) + ")"
		if m.results[i].Note != "" && !m.compact() {
			suffix += " — " + m.results[i].Note
		}
		return suffix
	}
	if i == m.current {
		return " (" + elapsedText(time.Since(m.sectionStartedAt)) + ")"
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
	lines := []string{m.header(), m.countsLine(), ""}
	failed := m.failedIndexes()
	if len(failed) == 0 {
		lines = append(lines, "all done — no failures")
	} else {
		lines = append(lines, m.failedRows(failed)...)
	}
	lines = append(lines, "")
	if m.showLog && len(failed) > 0 && !m.compact() {
		lines = append(lines, m.summaryLogPane(failed))
	}
	lines = append(lines, dimStyle.Render(truncateShort("↑/↓ select  enter log  q quit", m.width)))
	return lipgloss.JoinVertical(lipgloss.Left, lines...)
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
	if note := m.results[index].Note; note != "" {
		row += " — " + note
	}
	row = failedStyle.Render(truncateShort(row, m.width))
	if selected {
		row = cursorStyle.Render(row)
	}
	return row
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
