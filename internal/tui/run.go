package tui

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// runMsg is any message produced by a running section.
type runMsg = tea.Msg

const (
	// maxLogLines bounds the per-section log ring.
	maxLogLines = 2000
	// eventsBufferSize bounds in-flight bridge messages.
	eventsBufferSize = 256
	// bridgeShutdownTimeout bounds how long Run waits for the bridge
	// goroutine after cancelling the run context, so an external signal
	// still exits promptly while the process-group kill lands.
	bridgeShutdownTimeout = time.Second
)

// Run starts the Bubble Tea program and returns the model exit code.
// Whatever way the program ends — including an external signal that
// Bubble Tea turns into a quit or interrupt — the run context is
// cancelled and the bridge goroutine is awaited briefly before
// returning, so a still-running section's process group is killed
// rather than orphaned.
func Run(opts Options) (int, error) {
	final, err := tea.NewProgram(NewModel(opts)).Run()
	if m, ok := final.(Model); ok {
		m.shutdownRun()
		if err != nil {
			return 1, err
		}
		return m.ExitCode(), nil
	}
	if err != nil {
		return 1, err
	}
	return 0, nil
}

// shutdownRun cancels the run context and waits briefly for the
// current bridge goroutine to exit. It is a no-op in checklist phase.
func (m Model) shutdownRun() {
	if m.cancel != nil {
		m.cancel()
	}
	if m.bridgeDone == nil {
		return
	}
	select {
	case <-m.bridgeDone:
	case <-time.After(bridgeShutdownTimeout):
	}
}

// runSectionBridge runs one section and forwards its output lines and final
// result onto events. It runs until the section finishes.
func runSectionBridge(ctx context.Context, index int, section updater.Section, events chan<- runMsg) {
	if ctx == nil {
		ctx = context.Background()
	}
	result := updater.RunOne(ctx, section, func(line string) {
		events <- lineMsg{index: index, line: line}
	})
	events <- doneMsg{index: index, result: result}
}

// startSectionCmd launches the bridge goroutine for a section and returns the
// first message it produces. bridgeDone (may be nil) is closed when the
// bridge goroutine exits.
func startSectionCmd(ctx context.Context, index int, section updater.Section, events chan runMsg, bridgeDone chan struct{}) tea.Cmd {
	return func() tea.Msg {
		go func() {
			if bridgeDone != nil {
				defer close(bridgeDone)
			}
			runSectionBridge(ctx, index, section, events)
		}()
		return readNext(events)
	}
}

// nextSectionCmd returns a command that blocks for the next bridge message.
func nextSectionCmd(events chan runMsg) tea.Cmd {
	return func() tea.Msg { return readNext(events) }
}

func readNext(events <-chan runMsg) tea.Msg {
	msg, ok := <-events
	if !ok {
		return nil
	}
	return msg
}

// appendLog stores one sanitized line in a section's bounded log ring.
func (m *Model) appendLog(index int, line string) {
	if index < 0 || index >= len(m.logs) {
		return
	}
	log := m.logs[index]
	if len(log) < maxLogLines {
		m.logs[index] = append(log, sanitizeLogLine(line))
		return
	}
	copy(log, log[1:])
	log[len(log)-1] = sanitizeLogLine(line)
	m.logs[index] = log
}

// sanitizeLogLine strips ANSI escape sequences and control bytes (except tab)
// from a log line. Lines from updater.RunOne are already sanitized; this is a
// defensive pass so hostile output can never corrupt the terminal.
func sanitizeLogLine(line string) string {
	var out strings.Builder
	for i := 0; i < len(line); {
		if line[i] == 0x1b {
			i = skipEscapeSeq(line, i)
			continue
		}
		r, size := utf8.DecodeRuneInString(line[i:])
		if r == '\t' || !unicode.IsControl(r) {
			out.WriteString(line[i : i+size])
		}
		i += size
	}
	return out.String()
}

func skipEscapeSeq(s string, i int) int {
	i++ // skip ESC
	if i >= len(s) {
		return i
	}
	switch s[i] {
	case '[':
		return skipCSISeq(s, i+1)
	case ']':
		return skipOSCSeq(s, i+1)
	default:
		return i + 1
	}
}

func skipCSISeq(s string, i int) int {
	for i < len(s) && !(s[i] >= 0x40 && s[i] <= 0x7e) {
		i++
	}
	if i < len(s) {
		return i + 1
	}
	return i
}

func skipOSCSeq(s string, i int) int {
	for i < len(s) {
		if s[i] == 0x07 {
			return i + 1
		}
		if strings.HasPrefix(s[i:], "\x1b\\") {
			return i + 2
		}
		i++
	}
	return i
}

// elapsedText formats a duration as whole seconds, e.g. "3s".
func elapsedText(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	return fmt.Sprintf("%ds", int(d.Seconds()))
}
