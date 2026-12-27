package updater

import (
	"context"
	"os/exec"
	"runtime"
)

// All returns every section in canonical order for the current OS.
func All() []Section {
	return allFor(runtime.GOOS)
}

// allFor returns every section in canonical order for goos.
func allFor(goos string) []Section {
	sections := coreSections()
	sections = append(sections, agentSections()...)
	sections = append(sections, toolSections()...)
	sections = append(sections, osSections(goos)...)
	return sections
}

// toolAvailable reports whether name is on PATH. Missing tools carry no reason.
func toolAvailable(name string) func() (bool, string) {
	return func() (bool, string) {
		if _, err := exec.LookPath(name); err != nil {
			return false, ""
		}
		return true, ""
	}
}

// commandStep builds a step that runs name with args.
func commandStep(name string, args ...string) Step {
	return Step{Name: name, Args: args}
}

// commandSection builds a section that runs steps when tool is on PATH.
func commandSection(id, tool string, steps ...Step) Section {
	return Section{
		ID:        id,
		Label:     id,
		Available: toolAvailable(tool),
		Run: func(ctx context.Context, emit Emit) Result {
			return RunSteps(ctx, emit, steps...)
		},
	}
}
