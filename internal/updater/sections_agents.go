package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sync"
)

var internalClaudePluginID = regexp.MustCompile(`(@inline|@skills-dir|@synced|@builtin)$`)

// maxClaudePluginListBytes caps how much `claude plugin list --json`
// output is captured in memory.
const maxClaudePluginListBytes = 4 << 20

// cappedBuffer stores at most limit bytes; writes past the limit are
// discarded and recorded in overflow so the caller can skip the result.
// The mutex guards buf and overflow against a copy goroutine still
// writing after cmd.Run returns on the WaitDelay path.
type cappedBuffer struct {
	mu       sync.Mutex
	buf      bytes.Buffer
	limit    int
	overflow bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	n := len(p)
	room := b.limit - b.buf.Len()
	if room <= 0 {
		b.overflow = true
		return n, nil
	}
	if len(p) > room {
		p = p[:room]
		b.overflow = true
	}
	_, _ = b.buf.Write(p)
	return n, nil
}

// bytes snapshots the stored bytes.
func (b *cappedBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf.Bytes()...)
}

// didOverflow reports whether any write exceeded the limit.
func (b *cappedBuffer) didOverflow() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.overflow
}

// agentSections returns the agent sections in canonical order.
func agentSections() []Section {
	return []Section{
		claudeSection(),
		commandSection("pi", "pi",
			commandStep("pi", "update", "--all"),
			commandStep("pi", "update", "--models"),
		),
		commandSection("copilot", "copilot",
			commandStep("copilot", "update"),
			Step{Name: "copilot", Args: []string{"plugin", "marketplace", "update"}, BestEffort: true},
			commandStep("copilot", "plugin", "update", "--all"),
		),
		commandSection("crush-providers", "crush",
			commandStep("crush", "update-providers"),
			commandStep("crush", "update-providers", "--source=hyper"),
		),
		availableSection("codex", codexAvailable,
			commandStep("codex", "update"),
		),
		commandSection("cursor-agent", "cursor-agent",
			commandStep("cursor-agent", "update"),
		),
		commandSection("antigravity-cli", "agy",
			commandStep("agy", "update"),
		),
		commandSection("hermes-agent", "hermes",
			commandStep("hermes", "update"),
		),
	}
}

func claudeSection() Section {
	return Section{
		ID:        "claude",
		Label:     "claude",
		Available: toolAvailable("claude"),
		Run:       runClaude,
	}
}

func runClaude(ctx context.Context, emit Emit) Result {
	fixed := RunSteps(ctx, emit,
		commandStep("claude", "update"),
		Step{Name: "claude", Args: []string{"plugin", "marketplace", "update"}, BestEffort: true},
	)
	return combineResults(fixed, runClaudePluginUpdates(ctx, emit))
}

func runClaudePluginUpdates(ctx context.Context, emit Emit) Result {
	ids := updatableClaudePluginIDs(ctx)
	if len(ids) == 0 {
		if ctx.Err() != nil {
			return cancelled()
		}
		return Result{Status: StatusCurrent}
	}
	steps := make([]Step, 0, len(ids))
	for _, id := range ids {
		steps = append(steps, commandStep("claude", "plugin", "update", "-y", id))
	}
	return RunSteps(ctx, emit, steps...)
}

func updatableClaudePluginIDs(ctx context.Context) []string {
	cmd := newCommand(ctx, commandStep("claude", "plugin", "list", "--json"))
	stdout := &cappedBuffer{limit: maxClaudePluginListBytes}
	cmd.Stdout = stdout
	// Stderr stays nil, so os/exec discards it to the null device.
	if err := cmd.Run(); err != nil {
		return nil
	}
	if stdout.didOverflow() {
		// Oversized output: treat as no plugin list (fail-open).
		return nil
	}
	var plugins []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stdout.bytes(), &plugins); err != nil {
		return nil
	}
	var ids []string
	for _, plugin := range plugins {
		if isUpdatableClaudePlugin(plugin.ID) {
			ids = append(ids, plugin.ID)
		}
	}
	return ids
}

func isUpdatableClaudePlugin(id string) bool {
	return id != "" && !internalClaudePluginID.MatchString(id)
}

// combineResults merges two sequential results, keeping the first required
// failure (including its Failure metadata) and preserving Current only when
// both results are Current.
func combineResults(first, second Result) Result {
	if first.Status == StatusFailed {
		return first
	}
	if second.Status == StatusFailed {
		return second
	}
	if first.Status == StatusCurrent && second.Status == StatusCurrent {
		return Result{Status: StatusCurrent}
	}
	return Result{Status: StatusOK}
}

func codexAvailable() (bool, string) {
	path, err := exec.LookPath("codex")
	if err != nil {
		return false, ""
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return false, "package-manager install"
	}
	if filepath.Dir(path) != filepath.Join(home, ".local", "bin") {
		return false, "package-manager install"
	}
	return true, ""
}
