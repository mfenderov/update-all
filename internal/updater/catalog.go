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

// loadFor returns the effective sections for goos from built-ins and user config.
func loadFor(goos, path string) ([]Section, error) {
	doc, err := loadUserDoc(path)
	if err != nil {
		return nil, err
	}
	disabled := disabledSet(doc.Disabled)
	sections := activeSections(builtinSections(), disabled)
	sections = append(sections, customSections(doc.Sections, goos)...)
	return append(sections, activeSections(builtinOSSections(goos), disabled)...), nil
}

func activeSections(sections []Section, disabled map[string]bool) []Section {
	var active []Section
	for _, sec := range sections {
		if !disabled[sec.ID] {
			active = append(active, sec)
		}
	}
	return active
}

func customSections(specs []SectionSpec, goos string) []Section {
	var sections []Section
	for _, spec := range specs {
		sec := buildSpecSection(spec, SourceCustom, true)
		if slices.Contains(sec.Platform, goos) {
			sections = append(sections, sec)
		}
	}
	return sections
}

// catalogFor returns every section for goos, including disabled and
// other-platform entries, in catalog order.
func catalogFor(goos, path string) ([]ListEntry, error) {
	doc, err := loadUserDoc(path)
	if err != nil {
		return nil, err
	}
	disabled := disabledSet(doc.Disabled)
	entries := sectionEntries(builtinSections(), disabled, false, goos)
	entries = append(entries, customEntries(doc.Sections, goos)...)
	entries = append(entries, sectionEntries(builtinOSSections(goos), disabled, false, goos)...)
	for _, platform := range otherPlatforms(goos) {
		entries = append(entries, sectionEntries(builtinOSSections(platform), disabled, true, goos)...)
	}
	return entries, nil
}

func sectionEntries(sections []Section, disabled map[string]bool, other bool, goos string) []ListEntry {
	entries := make([]ListEntry, 0, len(sections))
	for _, sec := range sections {
		entries = append(entries, newListEntry(sec, disabled[sec.ID], other, goos))
	}
	return entries
}

func customEntries(specs []SectionSpec, goos string) []ListEntry {
	entries := make([]ListEntry, 0, len(specs))
	for _, spec := range specs {
		sec := buildSpecSection(spec, SourceCustom, true)
		other := !slices.Contains(sec.Platform, goos)
		entries = append(entries, newListEntry(sec, false, other, goos))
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

// IsBuiltinID reports whether id is a built-in section ID on any platform.
func IsBuiltinID(id string) bool {
	_, ok := builtinAllIDs()[id]
	return ok
}
