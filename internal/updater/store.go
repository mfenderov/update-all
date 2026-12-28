package updater

import (
	"errors"
	"fmt"
	"runtime"
	"slices"
	"strings"
	"unicode"
)

// Store owns the user config file path.
type Store struct {
	path string
}

// OpenStore resolves the user config path without reading the file.
func OpenStore() (*Store, error) {
	path, err := ConfigPath()
	if err != nil {
		return nil, err
	}
	return NewStore(path), nil
}

// NewStore returns a store for path.
func NewStore(path string) *Store {
	return &Store{path: path}
}

// Path returns the config file path.
func (s *Store) Path() string {
	return s.path
}

// Validate loads and validates the user config.
func (s *Store) Validate() error {
	_, err := loadUserDoc(s.path)
	return err
}

// Load returns the effective sections for the current OS.
func (s *Store) Load() ([]Section, error) {
	return loadFor(runtime.GOOS, s.path)
}

// InitResult describes the outcome of Store.Init.
type InitResult struct {
	Existed bool
	Added   []string
}

// Init writes a full editable config with every built-in section. A missing
// file is created; an existing config is merged without overwriting edits,
// adding missing built-ins and migrating legacy disabled entries to
// enabled: false. Invalid existing configs return an error without writing.
func (s *Store) Init() (InitResult, error) {
	existed, err := configFileExists(s.path)
	if err != nil {
		return InitResult{}, wrapConfigError(s.path, err)
	}
	doc, err := loadUserDoc(s.path)
	if err != nil {
		return InitResult{}, err
	}
	merged, added := mergeInitDoc(doc)
	if err := saveUserDoc(s.path, merged); err != nil {
		return InitResult{}, err
	}
	return InitResult{Existed: existed, Added: added}, nil
}

// Catalog returns every catalog entry for the current OS.
func (s *Store) Catalog() ([]ListEntry, error) {
	return catalogFor(runtime.GOOS, s.path)
}

// Add adds a custom section. With force it replaces an existing custom
// section in place, resetting all fields not covered by in. Built-in IDs are
// always rejected. It returns the reloaded effective sections.
func (s *Store) Add(in AddInput, force bool) ([]Section, error) {
	if err := validateAddInput(in); err != nil {
		return nil, err
	}
	if IsBuiltinID(in.ID) {
		return nil, fmt.Errorf("section id %q is a built-in; edit built-ins in YAML or run update-all init", in.ID)
	}
	doc, err := loadUserDoc(s.path)
	if err != nil {
		return nil, err
	}
	idx := sectionSpecIndex(doc.Sections, in.ID)
	switch {
	case idx >= 0 && !force:
		return nil, fmt.Errorf("section %s already exists; use --force to replace", in.ID)
	case idx >= 0:
		doc.Sections[idx] = newCustomSpec(in)
	default:
		doc.Sections = append(doc.Sections, newCustomSpec(in))
	}
	if err := saveUserDoc(s.path, doc); err != nil {
		return nil, err
	}
	return s.Load()
}

// Remove removes a custom section and returns the reloaded effective sections.
func (s *Store) Remove(id string) ([]Section, error) {
	doc, err := loadUserDoc(s.path)
	if err != nil {
		return nil, err
	}
	if IsBuiltinID(id) {
		return nil, fmt.Errorf("section %q is a built-in; built-ins cannot be removed; set enabled: false or remove its override in YAML", id)
	}
	idx := sectionSpecIndex(doc.Sections, id)
	if idx < 0 {
		return nil, fmt.Errorf("section %q not found", id)
	}
	doc.Sections = slices.Delete(doc.Sections, idx, idx+1)
	if err := saveUserDoc(s.path, doc); err != nil {
		return nil, err
	}
	return s.Load()
}

// UpdateSimple updates the label and single step run of an editable custom
// section, preserving its position and all other fields. It returns the
// reloaded effective sections.
func (s *Store) UpdateSimple(id, label, run string) ([]Section, error) {
	doc, err := loadUserDoc(s.path)
	if err != nil {
		return nil, err
	}
	idx, err := editableSpecIndex(doc.Sections, id)
	if err != nil {
		return nil, err
	}
	run, err = normalizeSimpleRun(run)
	if err != nil {
		return nil, err
	}
	spec := doc.Sections[idx]
	spec.Label = normalizedLabel(id, label)
	spec.Steps = slices.Clone(spec.Steps)
	spec.Steps[0].Run = run
	doc.Sections[idx] = spec
	if err := saveUserDoc(s.path, doc); err != nil {
		return nil, err
	}
	return s.Load()
}

func validateAddInput(in AddInput) error {
	if !sectionIDPattern.MatchString(in.ID) {
		return fmt.Errorf("id %q must match %s", in.ID, sectionIDPattern)
	}
	if strings.IndexFunc(in.Require, unicode.IsSpace) >= 0 {
		return errors.New("require must not contain whitespace")
	}
	if len(in.Steps) == 0 {
		return errors.New("steps must not be empty")
	}
	for i, run := range in.Steps {
		if strings.TrimSpace(run) == "" {
			return fmt.Errorf("step %d: run must not be empty", i+1)
		}
	}
	return nil
}

func newCustomSpec(in AddInput) SectionSpec {
	spec := SectionSpec{
		ID:      in.ID,
		Label:   normalizedLabel(in.ID, in.Label),
		Require: in.Require,
		Steps:   make([]StepSpec, len(in.Steps)),
	}
	for i, run := range in.Steps {
		spec.Steps[i] = StepSpec{Run: strings.TrimSpace(run)}
	}
	return spec
}

func normalizedLabel(id, label string) string {
	label = strings.TrimSpace(label)
	if label == id {
		return ""
	}
	return label
}

func sectionSpecIndex(specs []SectionSpec, id string) int {
	return slices.IndexFunc(specs, func(spec SectionSpec) bool { return spec.ID == id })
}

func editableSpecIndex(specs []SectionSpec, id string) (int, error) {
	if IsBuiltinID(id) {
		return -1, fmt.Errorf("section %q is a built-in; edit built-ins in YAML or run update-all init", id)
	}
	idx := sectionSpecIndex(specs, id)
	if idx < 0 {
		return -1, fmt.Errorf("section %q not found", id)
	}
	if reason := editableReason(specs[idx]); reason != "" {
		return -1, fmt.Errorf("section %q cannot be edited: %s", id, reason)
	}
	return idx, nil
}

func normalizeSimpleRun(run string) (string, error) {
	if strings.ContainsAny(run, "\r\n") {
		return "", errors.New("run must be a single line")
	}
	run = strings.TrimSpace(run)
	if run == "" {
		return "", errors.New("run must not be empty")
	}
	return run, nil
}
