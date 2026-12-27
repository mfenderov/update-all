package updater

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
)

// coreSections returns the core sections in canonical order.
func coreSections() []Section {
	return []Section{
		commandSection("brew", "brew",
			commandStep("brew", "update"),
			commandStep("brew", "upgrade"),
			commandStep("brew", "cleanup"),
		),
		ohMyZshSection(),
		commandSection("npm", "npm",
			commandStep("npm", "install", "-g", "npm"),
			commandStep("npm", "update", "-g"),
		),
		commandSection("pnpm", "pnpm",
			commandStep("pnpm", "self-update"),
			commandStep("pnpm", "update", "-g"),
		),
		commandSection("bun", "bun",
			Step{Name: "bun", Args: []string{"upgrade"}, BestEffort: true},
			commandStep("bun", "update", "-g"),
		),
		commandSection("rustup", "rustup",
			commandStep("rustup", "update"),
		),
		commandSection("opencode", "opencode",
			commandStep("opencode", "update"),
			commandStep("opencode", "plugin", "update"),
		),
		opencodeServiceSection(),
	}
}

func ohMyZshSection() Section {
	return Section{
		ID:    "oh-my-zsh",
		Label: "oh-my-zsh",
		Available: func() (bool, string) {
			return ohMyZshScript(ohMyZshDir()) != "", ""
		},
		Run: runOhMyZsh,
	}
}

func ohMyZshDir() string {
	if dir := os.Getenv("ZSH"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".oh-my-zsh")
}

func ohMyZshScript(root string) string {
	if root == "" {
		return ""
	}
	path := filepath.Join(root, "tools", "upgrade.sh")
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return ""
	}
	return path
}

func runOhMyZsh(ctx context.Context, emit Emit) Result {
	root := ohMyZshDir()
	script := ohMyZshScript(root)
	if script == "" {
		return RunSteps(ctx, emit)
	}
	steps := []Step{commandStep("zsh", script)}
	steps = append(steps, ohMyZshPluginSteps(root)...)
	return RunSteps(ctx, emit, steps...)
}

func ohMyZshPluginSteps(root string) []Step {
	entries, err := os.ReadDir(filepath.Join(root, "custom", "plugins"))
	if err != nil {
		return nil
	}
	var steps []Step
	for _, entry := range entries {
		dir := filepath.Join(root, "custom", "plugins", entry.Name())
		if !hasGitDir(dir) {
			continue
		}
		steps = append(steps, commandStep("git", "-C", dir, "pull", "--ff-only"))
	}
	return steps
}

func hasGitDir(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

func opencodeServiceSection() Section {
	return Section{
		ID:        "opencode-service",
		Label:     "opencode-service",
		Available: opencodeServiceAvailable,
		Run: func(ctx context.Context, emit Emit) Result {
			return RunSteps(ctx, emit, commandStep("opencode", "service", "restart"))
		},
	}
}

func opencodeServiceAvailable() (bool, string) {
	if os.Getenv("OPENCODE_TERMINAL") != "" {
		return false, "inside opencode terminal"
	}
	if _, err := exec.LookPath("opencode"); err != nil {
		return false, ""
	}
	return true, ""
}
