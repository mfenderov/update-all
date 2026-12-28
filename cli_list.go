package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"text/tabwriter"

	"github.com/mfenderov/update-all/v2/internal/updater"
	"golang.org/x/term"
)

type listOutputJSON struct {
	Config   string            `json:"config"`
	Version  string            `json:"version"`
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
	Status          string   `json:"status"`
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

Text format (piped): <id>, TAB, <status>, TAB, <source>, followed by " (<reason>)"
when the reason is non-empty.
On a terminal, list prints an aligned table with ID, STATUS, and SOURCE columns
and a summary footer.
Status values: available, unavailable, disabled, other-platform.
JSON: {"config":"/path/config.yaml","version":"v2.2.0","sections":[{"id":"brew","label":"brew","source":"builtin","platform":["linux","darwin"],"require":"brew","steps":["brew update"],"available":true,"status":"available","reason":"","interactive":false,"default_selected":true,"sudo":false,"disabled":false}]}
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
		writeListText(stdout, entries, stdoutIsTerminal(stdout))
	}
	return 0
}

// stdoutIsTerminal reports whether out is a usable terminal for a table layout.
func stdoutIsTerminal(out io.Writer) bool {
	file, ok := out.(*os.File)
	if !ok || file == nil || os.Getenv("TERM") == "dumb" {
		return false
	}
	return term.IsTerminal(int(file.Fd()))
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

func writeListText(out io.Writer, entries []updater.ListEntry, tty bool) {
	if !tty {
		for _, entry := range entries {
			id, status, source := listTextColumns(entry)
			fmt.Fprintf(out, "%s\t%s\t%s\n", id, status, source)
		}
		return
	}
	writeListTable(out, entries)
}

func listTextColumns(entry updater.ListEntry) (id, status, source string) {
	source = string(entry.Section.Source)
	if entry.Reason != "" {
		source += " (" + entry.Reason + ")"
	}
	return entry.Section.ID, listStatus(entry), source
}

func writeListTable(out io.Writer, entries []updater.ListEntry) {
	tw := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "ID\tSTATUS\tSOURCE")
	counts := make(map[string]int)
	for _, entry := range entries {
		id, status, source := listTextColumns(entry)
		counts[status]++
		fmt.Fprintf(tw, "%s\t%s\t%s\n", id, status, source)
	}
	_ = tw.Flush()
	fmt.Fprintf(out, "\n%d sections · %d available · %d unavailable · %d disabled · %d other-platform\n",
		len(entries), counts["available"], counts["unavailable"], counts["disabled"], counts["other-platform"])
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
	_ = json.NewEncoder(out).Encode(listOutputJSON{Config: configPath, Version: currentVersion(), Sections: sections})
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
		Status:          listStatus(entry),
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
