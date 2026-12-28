package main

import (
	"encoding/json"
	"fmt"
	"io"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

type listOutputJSON struct {
	Config   string            `json:"config"`
	Sections []listSectionJSON `json:"sections"`
}

type listSectionJSON struct {
	ID              string   `json:"id"`
	Label           string   `json:"label"`
	Source          string   `json:"source"`
	Platform        []string `json:"platform"`
	Require         string   `json:"require"`
	Steps           []string `json:"steps"`
	Available       bool     `json:"available"`
	Reason          string   `json:"reason"`
	Interactive     bool     `json:"interactive"`
	DefaultSelected bool     `json:"default_selected"`
	Sudo            bool     `json:"sudo"`
	Disabled        bool     `json:"disabled"`
}

const listUsage = `Usage: update-all list [--all] [--json]

List updater sections with their status and source.
Built-in sections can be overridden in the config file.

Flags:
  --all       include disabled sections and sections for other platforms
  --json      print one JSON object on stdout
  -h, --help  show this help

Text format: <id>, TAB, <status>, TAB, <source>, followed by " (<reason>)"
when the reason is non-empty.
Status values: available, unavailable, disabled, other-platform.
JSON: {"config":"/path/config.yaml","sections":[{"id":"brew","label":"brew","source":"builtin","platform":["linux","darwin"],"require":"brew","steps":["brew update"],"available":true,"reason":"","interactive":false,"default_selected":true,"sudo":false,"disabled":false}]}
Errors with --json: {"type":"error","code":"config","message":"..."} on stderr.
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 success; 2 usage or config error.
`

func runList(args []string, stdout, stderr io.Writer) int {
	asJSON := hasRawFlag(args, "--json")
	parsed, err := parseArgs(args, nil, map[string]bool{"all": true, "json": true, "help": true})
	if err != nil {
		return writeUsageError(stderr, asJSON, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, listUsage)
		return 0
	}
	if len(parsed.positionals) > 0 {
		return writeUsageError(stderr, asJSON, cliError{Code: "usage", Message: "unexpected argument: " + parsed.positionals[0]})
	}
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	updater.EnsureBrewOnPath()
	entries, err := store.Catalog()
	if err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	if !parsed.bools["all"] {
		entries = defaultListEntries(entries)
	}
	if asJSON {
		writeListJSON(stdout, store.Path(), entries)
	} else {
		writeListText(stdout, entries)
	}
	return 0
}

func defaultListEntries(entries []updater.ListEntry) []updater.ListEntry {
	filtered := make([]updater.ListEntry, 0, len(entries))
	for _, entry := range entries {
		if entry.Disabled || entry.OtherPlatform {
			continue
		}
		filtered = append(filtered, entry)
	}
	return filtered
}

func writeListText(out io.Writer, entries []updater.ListEntry) {
	for _, entry := range entries {
		line := fmt.Sprintf("%s\t%s\t%s", entry.Section.ID, listStatus(entry), entry.Section.Source)
		if entry.Reason != "" {
			line += " (" + entry.Reason + ")"
		}
		fmt.Fprintln(out, line)
	}
}

func listStatus(entry updater.ListEntry) string {
	switch {
	case entry.Disabled:
		return "disabled"
	case entry.OtherPlatform:
		return "other-platform"
	case entry.Available:
		return "available"
	default:
		return "unavailable"
	}
}

func writeListJSON(out io.Writer, configPath string, entries []updater.ListEntry) {
	sections := make([]listSectionJSON, 0, len(entries))
	for _, entry := range entries {
		sections = append(sections, newListSectionJSON(entry))
	}
	_ = json.NewEncoder(out).Encode(listOutputJSON{Config: configPath, Sections: sections})
}

func newListSectionJSON(entry updater.ListEntry) listSectionJSON {
	sec := entry.Section
	return listSectionJSON{
		ID:              sec.ID,
		Label:           sec.Label,
		Source:          string(sec.Source),
		Platform:        nonNilStrings(sec.Platform),
		Require:         sec.Require,
		Steps:           nonNilStrings(sec.Steps),
		Available:       entry.Available,
		Reason:          entry.Reason,
		Interactive:     sec.Interactive != nil,
		DefaultSelected: updater.DefaultSelected(sec),
		Sudo:            sec.Sudo,
		Disabled:        entry.Disabled,
	}
}

func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
