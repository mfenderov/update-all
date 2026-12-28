package tui

import (
	lipgloss "charm.land/lipgloss/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

var (
	titleStyle  = lipgloss.NewStyle().Bold(true)
	cursorStyle = lipgloss.NewStyle().Bold(true)
	dimStyle    = lipgloss.NewStyle().Faint(true).Foreground(lipgloss.Color("240"))
	infoStyle   = lipgloss.NewStyle()
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("3"))
	errorStyle  = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))

	okStyle     = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
	failedStyle = lipgloss.NewStyle().Bold(true).Foreground(lipgloss.Color("1"))
	paneStyle   = lipgloss.NewStyle().
			Border(lipgloss.NormalBorder()).
			BorderForeground(lipgloss.Color("240")).
			Padding(0, 1)
)

// statusText returns the status word shown next to a section glyph.
func statusText(status updater.Status) string {
	switch status {
	case updater.StatusOK:
		return "ok"
	case updater.StatusCurrent:
		return "current"
	case updater.StatusSkipped:
		return "skipped"
	case updater.StatusFailed:
		return "failed"
	default:
		return "queued"
	}
}

// statusGlyph returns the glyph for a finished section status.
func statusGlyph(status updater.Status) string {
	switch status {
	case updater.StatusOK, updater.StatusCurrent:
		return "✓"
	case updater.StatusSkipped:
		return "–"
	case updater.StatusFailed:
		return "✗"
	default:
		return "○"
	}
}

// statusStyle returns the style for a finished section status.
func statusStyle(status updater.Status) lipgloss.Style {
	switch status {
	case updater.StatusOK:
		return okStyle
	case updater.StatusCurrent:
		return okStyle
	case updater.StatusFailed:
		return failedStyle
	default:
		return dimStyle
	}
}
