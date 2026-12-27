package updater

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
)

var internalClaudePluginID = regexp.MustCompile(`(@inline|@skills-dir|@synced|@builtin)$`)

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
	var stdout bytes.Buffer
	cmd.Stdout = &stdout
	// Stderr stays nil, so os/exec discards it to the null device.
	if err := cmd.Run(); err != nil {
		return nil
	}
	var plugins []struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &plugins); err != nil {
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
// failure and preserving Current only when both results are Current.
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
