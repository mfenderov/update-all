package updater

import (
	"errors"
	"maps"
	"os"
	"slices"
)

// configFileExists reports whether path exists as any directory entry,
// including a symlink. Missing paths report false with a nil error; other
// stat errors propagate.
func configFileExists(path string) (bool, error) {
	_, err := os.Lstat(path)
	if err == nil {
		return true, nil
	}
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return false, err
}

// defaultUserSpecs returns editable user specs for every embedded built-in in
// canonical order, each enabled.
func defaultUserSpecs() []SectionSpec {
	embedded := decodeBuiltinDoc().Sections
	specs := make([]SectionSpec, 0, len(embedded))
	for _, spec := range embedded {
		specs = append(specs, defaultUserSpec(spec))
	}
	return specs
}

func defaultUserSpec(embedded SectionSpec) SectionSpec {
	if embedded.Special != "" {
		return SectionSpec{
			ID:      embedded.ID,
			Special: embedded.Special,
			Enabled: ptrBool(true),
		}
	}
	return SectionSpec{
		ID:          embedded.ID,
		Enabled:     ptrBool(true),
		Label:       embedded.Label,
		Platform:    slices.Clone(embedded.Platform),
		Require:     embedded.Require,
		Sudo:        embedded.Sudo,
		Interactive: embedded.Interactive,
		Steps:       cloneSteps(embedded.Steps),
	}
}

func cloneSteps(steps []StepSpec) []StepSpec {
	if steps == nil {
		return nil
	}
	cloned := make([]StepSpec, len(steps))
	for i, step := range steps {
		step.OKCodes = slices.Clone(step.OKCodes)
		step.OKPatterns = slices.Clone(step.OKPatterns)
		step.Env = maps.Clone(step.Env)
		cloned[i] = step
	}
	return cloned
}

// mergeInitDoc migrates doc into a full editable config: existing built-in
// entries keep their edits at canonical slots, missing built-ins are added,
// legacy disabled entries become enabled: false, and custom sections follow
// in file order.
func mergeInitDoc(doc ConfigDoc) (ConfigDoc, []string) {
	legacy := disabledSet(doc.Disabled)
	existing, customs := splitExistingSpecs(doc.Sections)
	defaults := defaultUserSpecs()
	merged := make([]SectionSpec, 0, len(defaults)+len(customs))
	var added []string
	for _, def := range defaults {
		entry, ok := existing[def.ID]
		switch {
		case ok:
			if legacy[def.ID] && entry.Enabled == nil {
				entry.Enabled = ptrBool(false)
			}
		default:
			if legacy[def.ID] {
				def.Enabled = ptrBool(false)
			}
			entry = def
			added = append(added, def.ID)
		}
		merged = append(merged, entry)
	}
	merged = append(merged, customs...)
	return ConfigDoc{Version: ConfigVersion, Sections: merged}, added
}

func splitExistingSpecs(specs []SectionSpec) (map[string]SectionSpec, []SectionSpec) {
	builtins := builtinAllIDs()
	existing := make(map[string]SectionSpec)
	var customs []SectionSpec
	for _, spec := range specs {
		if _, ok := builtins[spec.ID]; ok {
			existing[spec.ID] = spec
		} else {
			customs = append(customs, spec)
		}
	}
	return existing, customs
}

func ptrBool(value bool) *bool {
	return &value
}
