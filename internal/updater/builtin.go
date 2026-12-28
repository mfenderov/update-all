package updater

import (
	"bytes"
	"context"
	_ "embed"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"
)

//go:embed builtin.yaml
var builtinYAML []byte

// embeddedNonOSSpecs returns the non-OS embedded built-in specs in canonical
// order.
func embeddedNonOSSpecs() []SectionSpec {
	doc := decodeBuiltinDoc()
	specs := make([]SectionSpec, 0, len(doc.Sections))
	for _, spec := range doc.Sections {
		if !spec.OS {
			specs = append(specs, spec)
		}
	}
	return specs
}

// embeddedAllOSSpecs returns every OS embedded built-in spec in canonical
// order.
func embeddedAllOSSpecs() []SectionSpec {
	doc := decodeBuiltinDoc()
	var specs []SectionSpec
	for _, spec := range doc.Sections {
		if spec.OS {
			specs = append(specs, spec)
		}
	}
	return specs
}

// embeddedOSSpecs returns the OS embedded built-in specs for goos in
// canonical order.
func embeddedOSSpecs(goos string) []SectionSpec {
	var specs []SectionSpec
	for _, spec := range embeddedAllOSSpecs() {
		if slices.Contains(sectionPlatform(spec.Platform), goos) {
			specs = append(specs, spec)
		}
	}
	return specs
}

// builtinSections returns the non-OS built-in sections in canonical order.
func builtinSections() []Section {
	specs := embeddedNonOSSpecs()
	sections := make([]Section, 0, len(specs))
	for _, spec := range specs {
		sections = append(sections, builtinSection(spec))
	}
	return sections
}

// builtinOSSections returns the OS built-in sections for goos in canonical
// order.
func builtinOSSections(goos string) []Section {
	specs := embeddedOSSpecs(goos)
	sections := make([]Section, 0, len(specs))
	for _, spec := range specs {
		sections = append(sections, buildSpecSection(spec, SourceBuiltin, false))
	}
	return sections
}

func decodeBuiltinDoc() ConfigDoc {
	dec := yaml.NewDecoder(bytes.NewReader(builtinYAML))
	dec.KnownFields(true)
	var doc ConfigDoc
	if err := dec.Decode(&doc); err != nil {
		panic(fmt.Sprintf("decode embedded builtin.yaml: %v", err))
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		panic("embedded builtin.yaml must contain exactly one YAML document")
	}
	return doc
}

func builtinSection(spec SectionSpec) Section {
	if spec.Special != "" {
		return specialSection(spec)
	}
	return buildSpecSection(spec, SourceBuiltin, false)
}

// effectiveBuiltinSection resolves the effective section for an embedded
// built-in spec with an optional user override. Toggle-only overrides keep
// the embedded definition, special references use the Go constructor, and
// declarative overrides replace the built-in body while staying built-in.
func effectiveBuiltinSection(embedded SectionSpec, override *SectionSpec) Section {
	switch {
	case override == nil:
		return builtinSection(embedded)
	case override.Special != "":
		return specialSection(embedded)
	case isToggleOnly(*override):
		return builtinSection(embedded)
	default:
		spec := *override
		if spec.Platform == nil {
			spec.Platform = embedded.Platform
		}
		return buildSpecSection(spec, SourceBuiltin, false)
	}
}

// isDeclarativeOverride reports whether spec replaces a built-in with a full
// declarative body. Validation rejects other override shapes before loading.
func isDeclarativeOverride(spec SectionSpec) bool {
	return spec.Special == "" && !isToggleOnly(spec)
}

func specialSection(spec SectionSpec) Section {
	ctor, ok := specialSections[spec.Special]
	if !ok {
		panic("unknown special built-in section: " + spec.Special)
	}
	sec := ctor()
	sec.Source = SourceBuiltin
	sec.Platform = []string{"linux", "darwin"}
	sec.Require = spec.Require
	sec.Sudo = false
	sec.Editable = false
	sec.EditBlock = ""
	return sec
}

var specialSections = map[string]func() Section{
	"oh-my-zsh":        ohMyZshSection,
	"opencode-service": opencodeServiceSection,
	"claude":           claudeSection,
	"codex":            codexSection,
	"sdkman":           sdkmanSection,
	"cargo-packages":   cargoPackagesSection,
	"pnpm":             pnpmSection,
}

// allFor returns every section in canonical order for goos.
func allFor(goos string) []Section {
	return append(builtinSections(), builtinOSSections(goos)...)
}

// builtinAllIDs returns every embedded built-in section ID across all
// platforms.
func builtinAllIDs() map[string]struct{} {
	doc := decodeBuiltinDoc()
	ids := make(map[string]struct{}, len(doc.Sections))
	for _, spec := range doc.Sections {
		ids[spec.ID] = struct{}{}
	}
	return ids
}

// buildSpecSection builds a declarative section from spec. For custom
// sections, editable reports whether editability metadata is computed.
func buildSpecSection(spec SectionSpec, source Source, editable bool) Section {
	sec := Section{
		ID:        spec.ID,
		Label:     sectionLabel(spec),
		Available: sectionAvailable(spec.Require, source),
		Source:    source,
		Platform:  sectionPlatform(spec.Platform),
		Require:   spec.Require,
		Steps:     specRunLines(spec.Steps),
		Sudo:      spec.Sudo,
	}
	if source == SourceCustom && editable {
		sec.EditBlock = editableReason(spec)
		sec.Editable = sec.EditBlock == ""
	}
	buildSectionRun(&sec, spec)
	return sec
}

func sectionLabel(spec SectionSpec) string {
	if spec.Label == "" {
		return spec.ID
	}
	return spec.Label
}

func sectionPlatform(platform []string) []string {
	if len(platform) == 0 {
		return []string{"linux", "darwin"}
	}
	return slices.Clone(platform)
}

func sectionAvailable(require string, source Source) func() (bool, string) {
	if require == "" {
		return nil
	}
	if source == SourceBuiltin {
		return toolAvailable(require)
	}
	return func() (bool, string) {
		if _, err := exec.LookPath(require); err != nil {
			return false, "missing command: " + require
		}
		return true, ""
	}
}

func specRunLines(steps []StepSpec) []string {
	if len(steps) == 0 {
		return nil
	}
	lines := make([]string, len(steps))
	for i, step := range steps {
		lines[i] = step.Run
	}
	return lines
}

func buildSectionRun(sec *Section, spec SectionSpec) {
	if spec.Interactive {
		if len(spec.Steps) == 0 {
			return
		}
		step := spec.Steps[0]
		env := envEntries(step.Env)
		sec.Interactive = func() *exec.Cmd {
			cmd := exec.Command("/bin/sh", "-c", step.Run)
			if len(env) > 0 {
				cmd.Env = append(os.Environ(), env...)
			}
			return cmd
		}
		return
	}
	steps := stepsFromSpec(spec)
	sec.Run = func(ctx context.Context, emit Emit) Result {
		return RunSteps(ctx, emit, steps...)
	}
}

func stepsFromSpec(spec SectionSpec) []Step {
	steps := make([]Step, len(spec.Steps))
	for i, stepSpec := range spec.Steps {
		steps[i] = Step{
			Name:       spec.ID,
			Shell:      stepSpec.Run,
			Env:        envEntries(stepSpec.Env),
			OKCodes:    slices.Clone(stepSpec.OKCodes),
			OKPatterns: slices.Clone(stepSpec.OKPatterns),
			BestEffort: stepSpec.BestEffort,
		}
	}
	return steps
}

func envEntries(env map[string]string) []string {
	if len(env) == 0 {
		return nil
	}
	keys := make([]string, 0, len(env))
	for key := range env {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	entries := make([]string, 0, len(keys))
	for _, key := range keys {
		entries = append(entries, key+"="+env[key])
	}
	return entries
}

// editableReason returns the first field that blocks TUI editing of a custom
// section, or "" when the section is editable.
func editableReason(spec SectionSpec) string {
	if spec.Interactive {
		return "interactive"
	}
	if spec.Sudo {
		return "sudo"
	}
	if len(spec.Steps) != 1 {
		return "multiple steps"
	}
	step := spec.Steps[0]
	if strings.ContainsAny(step.Run, "\r\n") {
		return "multiline command"
	}
	if len(step.Env) > 0 {
		return "env"
	}
	if len(step.OKCodes) > 0 {
		return "ok_codes"
	}
	if len(step.OKPatterns) > 0 {
		return "ok_patterns"
	}
	if step.BestEffort {
		return "best_effort"
	}
	return ""
}
