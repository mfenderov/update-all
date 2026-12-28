package updater

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"

	"go.yaml.in/yaml/v3"
)

// ConfigVersion is the user config schema version.
const ConfigVersion = 1

var (
	errConfigMissing = errors.New("config file missing")
	errVersion       = errors.New("version must be 1")
	sectionIDPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)
)

// ConfigPath returns the user config path from XDG_CONFIG_HOME or HOME.
func ConfigPath() (string, error) {
	if xdg := os.Getenv("XDG_CONFIG_HOME"); filepath.IsAbs(xdg) {
		return filepath.Join(xdg, "update-all", "config.yaml"), nil
	}
	if home := os.Getenv("HOME"); home != "" {
		return filepath.Join(home, ".config", "update-all", "config.yaml"), nil
	}
	return "", errors.New("cannot resolve config path: set XDG_CONFIG_HOME to an absolute path or HOME")
}

// loadUserDoc reads, strictly decodes, and validates the user config. A
// missing config file yields an empty version 1 document.
func loadUserDoc(path string) (ConfigDoc, error) {
	data, err := readConfigFile(path)
	if errors.Is(err, errConfigMissing) {
		return ConfigDoc{Version: ConfigVersion}, nil
	}
	if err != nil {
		return ConfigDoc{}, wrapConfigError(path, err)
	}
	doc, err := decodeUserDoc(data)
	if err != nil {
		return ConfigDoc{}, wrapConfigError(path, err)
	}
	if err := validateUserDoc(doc); err != nil {
		return ConfigDoc{}, wrapConfigError(path, err)
	}
	return doc, nil
}

func wrapConfigError(path string, err error) error {
	return fmt.Errorf("config %s: %w", path, err)
}

func readConfigFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, errConfigMissing
		}
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if info.Mode()&os.ModeSymlink != 0 && errors.Is(err, os.ErrNotExist) {
			return nil, errors.New("dangling symlink")
		}
		return nil, err
	}
	return data, nil
}

func decodeUserDoc(data []byte) (ConfigDoc, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var doc ConfigDoc
	if err := dec.Decode(&doc); err != nil {
		if errors.Is(err, io.EOF) {
			return ConfigDoc{}, errVersion
		}
		return ConfigDoc{}, err
	}
	var extra any
	err := dec.Decode(&extra)
	if err == nil {
		return ConfigDoc{}, errors.New("multiple YAML documents are not allowed")
	}
	if !errors.Is(err, io.EOF) {
		return ConfigDoc{}, err
	}
	return doc, nil
}

func validateUserDoc(doc ConfigDoc) error {
	if doc.Version != ConfigVersion {
		return errVersion
	}
	builtins := builtinAllIDs()
	if err := validateDisabled(doc.Disabled, builtins, customIDSet(doc.Sections)); err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(doc.Sections))
	for i, spec := range doc.Sections {
		if err := validateSectionSpec(spec, i, seen, builtins); err != nil {
			return err
		}
	}
	return nil
}

func customIDSet(sections []SectionSpec) map[string]struct{} {
	ids := make(map[string]struct{}, len(sections))
	for _, spec := range sections {
		ids[spec.ID] = struct{}{}
	}
	return ids
}

func validateDisabled(disabled []string, builtins, customIDs map[string]struct{}) error {
	seen := make(map[string]bool, len(disabled))
	for _, id := range disabled {
		if seen[id] {
			return fmt.Errorf("duplicate disabled section %q", id)
		}
		seen[id] = true
		if _, ok := builtins[id]; ok {
			continue
		}
		if _, custom := customIDs[id]; custom {
			return fmt.Errorf("disabled section %q is a custom section; only built-ins can be disabled", id)
		}
		return fmt.Errorf("disabled section %q is not a built-in", id)
	}
	return nil
}

func validateSectionSpec(spec SectionSpec, index int, seen, builtins map[string]struct{}) error {
	if err := validateSectionID(spec.ID, index, seen); err != nil {
		return err
	}
	if spec.OS {
		return fmt.Errorf("section %q: os is not allowed in user config", spec.ID)
	}
	if _, builtin := builtins[spec.ID]; builtin {
		return validateBuiltinOverride(spec)
	}
	return validateCustomSpec(spec)
}

func validateSectionID(id string, index int, seen map[string]struct{}) error {
	if !sectionIDPattern.MatchString(id) {
		return fmt.Errorf("section %d: id %q must match %s", index+1, id, sectionIDPattern)
	}
	if _, dup := seen[id]; dup {
		return fmt.Errorf("duplicate section id %q", id)
	}
	seen[id] = struct{}{}
	return nil
}

func validateCustomSpec(spec SectionSpec) error {
	if spec.Special != "" {
		return fmt.Errorf("section %q: special is not allowed in user config", spec.ID)
	}
	return validateSectionFields(spec)
}

func validateBuiltinOverride(spec SectionSpec) error {
	if spec.Special != "" {
		return validateSpecialRef(spec)
	}
	if isToggleOnly(spec) {
		return nil
	}
	if needsFieldValidation(spec) {
		return validateSectionFields(spec)
	}
	return fmt.Errorf("section %q: built-in override needs steps, a matching special, or only enabled", spec.ID)
}

func isToggleOnly(spec SectionSpec) bool {
	if needsFieldValidation(spec) || spec.Special != "" || spec.OS {
		return false
	}
	return isZeroOverrideFields(spec)
}

// needsFieldValidation reports whether spec carries a declarative body or a
// declared empty list that existing field validators must reject.
func needsFieldValidation(spec SectionSpec) bool {
	return spec.Steps != nil || spec.Interactive || isDeclaredEmptyPlatform(spec)
}

func isDeclaredEmptyPlatform(spec SectionSpec) bool {
	return spec.Platform != nil && len(spec.Platform) == 0
}

func isZeroOverrideFields(spec SectionSpec) bool {
	return spec.Label == "" && spec.Platform == nil &&
		spec.Require == "" && !spec.Sudo
}

func validateSpecialRef(spec SectionSpec) error {
	if spec.Special != spec.ID {
		return fmt.Errorf("section %q: special %q must match id", spec.ID, spec.Special)
	}
	if _, known := specialSections[spec.Special]; !known {
		return fmt.Errorf("section %q: unknown special %q", spec.ID, spec.Special)
	}
	if hasSpecialRefExtraFields(spec) {
		return fmt.Errorf("section %q: special reference allows only id, special, and enabled", spec.ID)
	}
	return nil
}

func hasSpecialRefExtraFields(spec SectionSpec) bool {
	if spec.Label != "" || spec.Platform != nil || spec.Require != "" {
		return true
	}
	return spec.Sudo || spec.Interactive || spec.Steps != nil || spec.OS
}

func validateSectionFields(spec SectionSpec) error {
	if err := validatePlatform(spec); err != nil {
		return err
	}
	if strings.IndexFunc(spec.Require, unicode.IsSpace) >= 0 {
		return fmt.Errorf("section %q: require must not contain whitespace", spec.ID)
	}
	return validateSectionSteps(spec)
}

func validatePlatform(spec SectionSpec) error {
	if spec.Platform == nil {
		return nil
	}
	if len(spec.Platform) == 0 {
		return fmt.Errorf("section %q: platform must not be empty", spec.ID)
	}
	for _, platform := range spec.Platform {
		if platform != "linux" && platform != "darwin" {
			return fmt.Errorf("section %q: invalid platform %q; allowed: linux, darwin", spec.ID, platform)
		}
	}
	return nil
}

func validateSectionSteps(spec SectionSpec) error {
	if spec.Interactive {
		return validateInteractiveSteps(spec)
	}
	if len(spec.Steps) == 0 {
		return fmt.Errorf("section %q: steps must not be empty", spec.ID)
	}
	return validateStepSpecs(spec.ID, spec.Steps)
}

func validateInteractiveSteps(spec SectionSpec) error {
	if len(spec.Steps) != 1 {
		return fmt.Errorf("section %q: interactive sections need exactly one step", spec.ID)
	}
	if spec.Sudo {
		return fmt.Errorf("section %q: interactive sections cannot set sudo", spec.ID)
	}
	if err := validateInteractiveStepFlags(spec.ID, spec.Steps[0]); err != nil {
		return err
	}
	return validateStepSpecs(spec.ID, spec.Steps)
}

func validateInteractiveStepFlags(sectionID string, step StepSpec) error {
	switch {
	case step.BestEffort:
		return fmt.Errorf("section %q: interactive sections cannot set best_effort", sectionID)
	case len(step.OKCodes) > 0:
		return fmt.Errorf("section %q: interactive sections cannot set ok_codes", sectionID)
	case len(step.OKPatterns) > 0:
		return fmt.Errorf("section %q: interactive sections cannot set ok_patterns", sectionID)
	}
	return nil
}

func validateStepSpecs(sectionID string, steps []StepSpec) error {
	for i, step := range steps {
		if err := validateStepSpec(sectionID, i, step); err != nil {
			return err
		}
	}
	return nil
}

func validateStepSpec(sectionID string, index int, step StepSpec) error {
	if strings.TrimSpace(step.Run) == "" {
		return fmt.Errorf("section %q step %d: run must not be empty", sectionID, index+1)
	}
	if err := validateStepOKCodes(sectionID, index, step.OKCodes); err != nil {
		return err
	}
	if err := validateStepPatterns(sectionID, index, step.OKPatterns); err != nil {
		return err
	}
	return validateStepEnv(sectionID, index, step.Env)
}

func validateStepOKCodes(sectionID string, index int, codes []int) error {
	for _, code := range codes {
		if code < 0 || code > 255 {
			return fmt.Errorf("section %q step %d: ok_codes value %d must be in 0..255", sectionID, index+1, code)
		}
	}
	return nil
}

func validateStepPatterns(sectionID string, index int, patterns []string) error {
	for _, pattern := range patterns {
		if pattern == "" {
			return fmt.Errorf("section %q step %d: ok_patterns must not contain empty patterns", sectionID, index+1)
		}
	}
	return nil
}

func validateStepEnv(sectionID string, index int, env map[string]string) error {
	for key := range env {
		if key == "" {
			return fmt.Errorf("section %q step %d: env key must not be empty", sectionID, index+1)
		}
		if strings.Contains(key, "=") {
			return fmt.Errorf("section %q step %d: env key %q must not contain '='", sectionID, index+1, key)
		}
	}
	return nil
}
