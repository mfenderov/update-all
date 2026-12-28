package updater

import (
	"context"
	"os/exec"
	"path/filepath"
	"strings"
)

// pnpmSection builds the pnpm section. Corepack manages pnpm itself, so
// Corepack installs skip self-update and only update global packages.
func pnpmSection() Section {
	commands := pnpmCommands(pnpmCorepack())
	steps := make([]Step, len(commands))
	for i, command := range commands {
		steps[i] = Step{Name: "pnpm", Shell: command}
	}
	return Section{
		ID:        "pnpm",
		Label:     "pnpm",
		Available: toolAvailable("pnpm"),
		Steps:     commands,
		Run: func(ctx context.Context, emit Emit) Result {
			return RunSteps(ctx, emit, steps...)
		},
	}
}

func pnpmCommands(corepack bool) []string {
	if corepack {
		return []string{"pnpm update -g"}
	}
	return []string{"pnpm self-update", "pnpm update -g"}
}

func pnpmCorepack() bool {
	path, err := exec.LookPath("pnpm")
	if err != nil {
		return false
	}
	if isCorepackPnpmPath(path) {
		return true
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	return isCorepackPnpmPath(resolved)
}

func isCorepackPnpmPath(path string) bool {
	return strings.Contains(strings.ToLower(path), "corepack")
}
