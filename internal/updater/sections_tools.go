package updater

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const sdkmanInitCommand = `source "$SDKMAN_DIR/bin/sdkman-init.sh" || exit 1; sdkman_auto_answer=true; sdk "$1"`

// availableSection builds a section with custom availability and fixed steps.
func availableSection(id string, available func() (bool, string), steps ...Step) Section {
	return Section{
		ID:        id,
		Label:     id,
		Available: available,
		Run: func(ctx context.Context, emit Emit) Result {
			return RunSteps(ctx, emit, steps...)
		},
	}
}

func sdkmanSection() Section {
	return Section{
		ID:        "sdkman",
		Label:     "sdkman",
		Available: sdkmanAvailable,
		Run: func(ctx context.Context, emit Emit) Result {
			return RunSteps(ctx, emit, sdkmanSteps(sdkmanDir())...)
		},
	}
}

func sdkmanDir() string {
	if dir := os.Getenv("SDKMAN_DIR"); dir != "" {
		return dir
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".sdkman")
}

func sdkmanAvailable() (bool, string) {
	dir := sdkmanDir()
	if dir == "" {
		return false, ""
	}
	info, err := os.Stat(filepath.Join(dir, "bin", "sdkman-init.sh"))
	return err == nil && !info.IsDir(), ""
}

func sdkmanSteps(dir string) []Step {
	commands := []string{"update", "upgrade"}
	if sdkmanSelfupdateEnabled(dir) {
		commands = append([]string{"selfupdate"}, commands...)
	}
	steps := make([]Step, 0, len(commands))
	for _, command := range commands {
		steps = append(steps, Step{
			Name: "bash",
			Args: []string{"-c", sdkmanInitCommand, "_", command},
			Env:  []string{"SDKMAN_DIR=" + dir},
		})
	}
	return steps
}

func sdkmanSelfupdateEnabled(dir string) bool {
	data, err := os.ReadFile(filepath.Join(dir, "etc", "config"))
	if err != nil {
		return false
	}
	for _, line := range strings.Split(string(data), "\n") {
		if isSelfupdateConfigLine(line) {
			return true
		}
	}
	return false
}

func isSelfupdateConfigLine(line string) bool {
	key, value, ok := parseConfigLine(line)
	return ok && key == "sdkman_selfupdate_feature" && value == "true"
}

func parseConfigLine(line string) (string, string, bool) {
	line = strings.TrimSpace(line)
	line = strings.TrimPrefix(line, "export ")
	key, value, ok := strings.Cut(line, "=")
	if !ok {
		return "", "", false
	}
	key = strings.TrimSpace(key)
	value = strings.TrimSpace(value)
	value = strings.Trim(value, `"'`)
	return key, value, true
}

func cargoPackagesSection() Section {
	return availableSection("cargo-packages", cargoPackagesAvailable,
		commandStep("cargo", "install-update", "-a"),
	)
}

func cargoPackagesAvailable() (bool, string) {
	if _, err := exec.LookPath("cargo-install-update"); err == nil {
		return true, ""
	}
	if _, err := exec.LookPath("cargo"); err == nil {
		return false, "install cargo-update"
	}
	return false, ""
}
