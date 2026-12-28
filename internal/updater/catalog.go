package updater

import (
	"fmt"
	"slices"
	"strings"
)

// ListEntry is one row of the full section catalog.
type ListEntry struct {
	Section       Section
	Disabled      bool
	OtherPlatform bool
	Available     bool
	Reason        string
}

var configPlatforms = []string{"linux", "darwin"}

// userSections splits user section entries into built-in overrides keyed by
// ID and new custom sections in file order.
type userSections struct {
	overrides map[string]SectionSpec
	custom    []SectionSpec
}

func splitUserSections(specs []SectionSpec) userSections {
	builtins := builtinAllIDs()
	out := userSections{overrides: make(map[string]SectionSpec)}
	for _, spec := range specs {
		if _, ok := builtins[spec.ID]; ok {
			out.overrides[spec.ID] = spec
		} else {
			out.custom = append(out.custom, spec)
		}
	}
	return out
}

func (u userSections) override(id string) *SectionSpec {
	spec, ok := u.overrides[id]
	if !ok {
		return nil
	}
	return &spec
}

// loadFor returns the effective sections for goos from built-ins and user config.
func loadFor(goos, path string) ([]Section, error) {
	doc, err := loadUserDoc(path)
	if err != nil {
		return nil, err
	}
	user := splitUserSections(doc.Sections)
	legacy := disabledSet(doc.Disabled)
	sections := builtinLoadSections(goos, user, legacy)
	sections = append(sections, customSections(user.custom, goos)...)
	return append(sections, osLoadSections(goos, user, legacy)...), nil
}

func builtinLoadSections(goos string, user userSections, legacy map[string]bool) []Section {
	specs := embeddedNonOSSpecs()
	sections := make([]Section, 0, len(specs))
	for _, spec := range specs {
		override := user.override(spec.ID)
		if sectionDisabled(spec.ID, override, legacy) || declarativeOverrideExcludes(override, goos) {
			continue
		}
		sections = append(sections, effectiveBuiltinSection(spec, override))
	}
	return sections
}

func osLoadSections(goos string, user userSections, legacy map[string]bool) []Section {
	specs := embeddedOSSpecs(goos)
	sections := make([]Section, 0, len(specs))
	for _, spec := range specs {
		override := user.override(spec.ID)
		if sectionDisabled(spec.ID, override, legacy) {
			continue
		}
		sections = append(sections, effectiveBuiltinSection(spec, override))
	}
	return sections
}

func customSections(specs []SectionSpec, goos string) []Section {
	var sections []Section
	for _, spec := range specs {
		if specDisabled(spec) {
			continue
		}
		sec := buildSpecSection(spec, SourceCustom, true)
		if slices.Contains(sec.Platform, goos) {
			sections = append(sections, sec)
		}
	}
	return sections
}

// declarativeOverrideExcludes reports whether a full built-in override sets
// an explicit platform that excludes goos on linux or darwin. Non-OS built-ins
// stay unfiltered on other GOOS values for parity with embedded defaults.
func declarativeOverrideExcludes(override *SectionSpec, goos string) bool {
	if override == nil || !isDeclarativeOverride(*override) || len(override.Platform) == 0 {
		return false
	}
	if !slices.Contains(configPlatforms, goos) {
		return false
	}
	return !slices.Contains(override.Platform, goos)
}

// catalogFor returns every section for goos, including disabled and
// other-platform entries, in catalog order.
func catalogFor(goos, path string) ([]ListEntry, error) {
	doc, err := loadUserDoc(path)
	if err != nil {
		return nil, err
	}
	user := splitUserSections(doc.Sections)
	legacy := disabledSet(doc.Disabled)
	entries := builtinCatalogEntries(goos, user, legacy)
	entries = append(entries, customEntries(user.custom, goos)...)
	entries = append(entries, osCatalogEntries(goos, user, legacy, false, goos)...)
	for _, platform := range otherPlatforms(goos) {
		entries = append(entries, osCatalogEntries(platform, user, legacy, true, goos)...)
	}
	return entries, nil
}

func builtinCatalogEntries(goos string, user userSections, legacy map[string]bool) []ListEntry {
	specs := embeddedNonOSSpecs()
	entries := make([]ListEntry, 0, len(specs))
	for _, spec := range specs {
		override := user.override(spec.ID)
		sec := effectiveBuiltinSection(spec, override)
		disabled := sectionDisabled(spec.ID, override, legacy)
		other := declarativeOverrideExcludes(override, goos)
		entries = append(entries, newListEntry(sec, disabled, other, goos))
	}
	return entries
}

func osCatalogEntries(platform string, user userSections, legacy map[string]bool, other bool, goos string) []ListEntry {
	specs := embeddedOSSpecs(platform)
	entries := make([]ListEntry, 0, len(specs))
	for _, spec := range specs {
		override := user.override(spec.ID)
		sec := effectiveBuiltinSection(spec, override)
		disabled := sectionDisabled(spec.ID, override, legacy)
		entries = append(entries, newListEntry(sec, disabled, other, goos))
	}
	return entries
}

func customEntries(specs []SectionSpec, goos string) []ListEntry {
	entries := make([]ListEntry, 0, len(specs))
	for _, spec := range specs {
		sec := buildSpecSection(spec, SourceCustom, true)
		other := !slices.Contains(sec.Platform, goos)
		entries = append(entries, newListEntry(sec, specDisabled(spec), other, goos))
	}
	return entries
}

func newListEntry(sec Section, disabled, other bool, goos string) ListEntry {
	entry := ListEntry{Section: sec, Disabled: disabled, OtherPlatform: other}
	switch {
	case disabled:
		entry.Reason = "disabled"
	case other:
		entry.Reason = fmt.Sprintf("platform [%s] does not include %s", strings.Join(sec.Platform, " "), goos)
	default:
		if sec.Available != nil {
			entry.Available, entry.Reason = sec.Available()
		} else {
			entry.Available = true
		}
	}
	return entry
}

func otherPlatforms(goos string) []string {
	var others []string
	for _, platform := range configPlatforms {
		if platform != goos {
			others = append(others, platform)
		}
	}
	return others
}

func disabledSet(disabled []string) map[string]bool {
	set := make(map[string]bool, len(disabled))
	for _, id := range disabled {
		set[id] = true
	}
	return set
}

// sectionDisabled reports whether id is disabled. An explicit enabled value
// on the user entry wins; otherwise legacy disabled-list membership applies.
func sectionDisabled(id string, spec *SectionSpec, legacy map[string]bool) bool {
	if spec != nil && spec.Enabled != nil {
		return specDisabled(*spec)
	}
	return legacy[id]
}

// specDisabled reports whether spec sets an explicit enabled false.
func specDisabled(spec SectionSpec) bool {
	return spec.Enabled != nil && !*spec.Enabled
}

// IsBuiltinID reports whether id is a built-in section ID on any platform.
func IsBuiltinID(id string) bool {
	_, ok := builtinAllIDs()[id]
	return ok
}
