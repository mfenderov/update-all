package main

import (
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

// selectionDetail describes one per-section selection error.
type selectionDetail struct {
	ID      string `json:"id"`
	Code    string `json:"code"`
	Message string `json:"message"`
}

// cliError is a usage, config, write, or selection error reported by the CLI.
type cliError struct {
	Code    string
	Message string
	Details []selectionDetail
}

type cliErrorJSON struct {
	Type    string            `json:"type"`
	Code    string            `json:"code"`
	Message string            `json:"message"`
	Details []selectionDetail `json:"details,omitempty"`
}

type validateOKJSON struct {
	OK     bool   `json:"ok"`
	Config string `json:"config"`
	Exists bool   `json:"exists"`
}

// writeCLIError writes e to stderr in text or single-line JSON form and
// returns exit code 2.
func writeCLIError(stderr io.Writer, asJSON bool, e cliError) int {
	if asJSON {
		_ = json.NewEncoder(stderr).Encode(cliErrorJSON{
			Type:    "error",
			Code:    e.Code,
			Message: e.Message,
			Details: e.Details,
		})
		return 2
	}
	line := "update-all: " + e.Message
	if len(e.Details) > 0 {
		messages := make([]string, len(e.Details))
		for i, detail := range e.Details {
			messages[i] = detail.Message
		}
		line += "; " + strings.Join(messages, "; ")
	}
	fmt.Fprintln(stderr, line)
	return 2
}

// writeUsageError writes a usage error and, in text mode, points to help.
func writeUsageError(stderr io.Writer, asJSON bool, e cliError) int {
	code := writeCLIError(stderr, asJSON, e)
	if !asJSON {
		fmt.Fprintln(stderr, "Run 'update-all help' for usage.")
	}
	return code
}

type parsedArgs struct {
	positionals []string
	values      map[string][]string
	bools       map[string]bool
}

// parseArgs parses flags and positionals in any order. valueFlags and
// boolFlags contain flag names without leading dashes. -h maps to the "help"
// boolean flag. Value flags consume the next token even if it starts with -.
func parseArgs(args []string, valueFlags, boolFlags map[string]bool) (parsedArgs, error) {
	parsed := parsedArgs{
		values: make(map[string][]string),
		bools:  make(map[string]bool),
	}
	endOfFlags := false
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if endOfFlags {
			parsed.positionals = append(parsed.positionals, arg)
			continue
		}
		if arg == "--" {
			endOfFlags = true
			continue
		}
		if arg == "-h" {
			if !boolFlags["help"] {
				return parsed, fmt.Errorf("unknown flag: %s", arg)
			}
			parsed.bools["help"] = true
			continue
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") && arg != "-" {
				return parsed, fmt.Errorf("unknown flag: %s", arg)
			}
			parsed.positionals = append(parsed.positionals, arg)
			continue
		}
		name, value, hasValue := strings.Cut(arg[2:], "=")
		switch {
		case valueFlags[name]:
			if !hasValue {
				if i+1 >= len(args) {
					return parsed, fmt.Errorf("flag --%s requires a value", name)
				}
				i++
				value = args[i]
			}
			parsed.values[name] = append(parsed.values[name], value)
		case boolFlags[name]:
			if hasValue {
				return parsed, fmt.Errorf("flag --%s does not take a value", name)
			}
			parsed.bools[name] = true
		default:
			return parsed, fmt.Errorf("unknown flag: --%s", name)
		}
	}
	return parsed, nil
}

// hasRawFlag reports whether flag appears as a standalone token before "--".
func hasRawFlag(args []string, flag string) bool {
	for _, arg := range args {
		switch arg {
		case "--":
			return false
		case flag:
			return true
		}
	}
	return false
}

func lastValue(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[len(values)-1]
}

// runCommand dispatches a subcommand and returns the process exit code.
func runCommand(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "missing command"})
	}
	switch args[0] {
	case "--version", "-v", "version":
		fmt.Fprintf(stdout, "update-all %s\n", currentVersion())
		return 0
	}
	command, rest := args[0], args[1:]
	switch command {
	case "help", "-h", "--help":
		return runHelp(rest, stdout, stderr)
	case "list":
		return runList(rest, stdout, stderr)
	case "validate":
		return runValidate(rest, stdout, stderr)
	case "init":
		return runInit(rest, stdout, stderr)
	case "add":
		return runAdd(rest, stdout, stderr)
	case "remove":
		return runRemove(rest, stdout, stderr)
	case "run":
		return runRun(rest, stdout, stderr)
	}
	if strings.HasPrefix(command, "-") {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "unknown flag: " + command})
	}
	return writeUsageError(stderr, false, cliError{Code: "usage", Message: fmt.Sprintf("unknown command %q", command)})
}

func runValidate(args []string, stdout, stderr io.Writer) int {
	asJSON := hasRawFlag(args, "--json")
	parsed, err := parseArgs(args, nil, map[string]bool{"json": true, "help": true})
	if err != nil {
		return writeUsageError(stderr, asJSON, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, validateUsage)
		return 0
	}
	if len(parsed.positionals) > 0 {
		return writeUsageError(stderr, asJSON, cliError{Code: "usage", Message: "unexpected argument: " + parsed.positionals[0]})
	}
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	if err := store.Validate(); err != nil {
		return writeCLIError(stderr, asJSON, cliError{Code: "config", Message: err.Error()})
	}
	_, statErr := os.Stat(store.Path())
	exists := statErr == nil
	if asJSON {
		_ = json.NewEncoder(stdout).Encode(validateOKJSON{OK: true, Config: store.Path(), Exists: exists})
		return 0
	}
	if !exists {
		fmt.Fprintf(stdout, "config ok: %s (no file; using built-in defaults)\n", store.Path())
		return 0
	}
	fmt.Fprintf(stdout, "config ok: %s\n", store.Path())
	return 0
}

func runInit(args []string, stdout, stderr io.Writer) int {
	parsed, err := parseArgs(args, nil, map[string]bool{"help": true})
	if err != nil {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, initUsage)
		return 0
	}
	if len(parsed.positionals) > 0 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "unexpected argument: " + parsed.positionals[0]})
	}
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	result, err := store.Init()
	if err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	if !result.Existed {
		fmt.Fprintf(stdout, "initialized %s\n", store.Path())
		return 0
	}
	if len(result.Added) > 0 {
		fmt.Fprintf(stdout, "updated %s (added: %s)\n", store.Path(), strings.Join(result.Added, ", "))
		return 0
	}
	fmt.Fprintf(stdout, "updated %s\n", store.Path())
	return 0
}

func runHelp(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, mainUsage)
		return 0
	}
	if len(args) > 1 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "help takes at most one command"})
	}
	usage, ok := usageFor(args[0])
	if !ok {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: fmt.Sprintf("unknown command %q", args[0])})
	}
	fmt.Fprint(stdout, usage)
	return 0
}

func usageFor(command string) (string, bool) {
	switch command {
	case "help", "-h", "--help":
		return helpUsage, true
	case "list":
		return listUsage, true
	case "validate":
		return validateUsage, true
	case "version":
		return versionUsage, true
	case "init":
		return initUsage, true
	case "add":
		return addUsage, true
	case "remove":
		return removeUsage, true
	case "run":
		return runUsage, true
	}
	return "", false
}

func runAdd(args []string, stdout, stderr io.Writer) int {
	parsed, err := parseArgs(
		args,
		map[string]bool{"label": true, "require": true, "run": true},
		map[string]bool{"no-require": true, "force": true, "help": true},
	)
	if err != nil {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, addUsage)
		return 0
	}
	if len(parsed.positionals) == 0 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "add requires an id"})
	}
	if len(parsed.positionals) > 1 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "add takes exactly one id"})
	}
	id := parsed.positionals[0]
	requireValues, hasRequire := parsed.values["require"]
	if hasRequire && parsed.bools["no-require"] {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "--require and --no-require are mutually exclusive"})
	}
	runs := parsed.values["run"]
	if len(runs) == 0 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "add requires at least one --run"})
	}
	label := id
	if vals := parsed.values["label"]; len(vals) > 0 {
		label = lastValue(vals)
	}
	require := id
	switch {
	case parsed.bools["no-require"]:
		require = ""
	case hasRequire:
		require = lastValue(requireValues)
	}
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	existed, err := customSectionExists(store, id)
	if err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	input := updater.AddInput{ID: id, Label: label, Require: require, Steps: runs}
	if _, err := store.Add(input, parsed.bools["force"]); err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	if existed {
		fmt.Fprintf(stdout, "replaced %s\n", id)
	} else {
		fmt.Fprintf(stdout, "added %s\n", id)
	}
	if require != "" {
		updater.EnsureBrewOnPath()
		if _, err := exec.LookPath(require); err != nil {
			fmt.Fprintf(stderr, "warning: command %q is not on PATH; section %q is unavailable. Re-add with --no-require or --require <command> to change it.\n", require, id)
		}
	}
	return 0
}

func customSectionExists(store *updater.Store, id string) (bool, error) {
	entries, err := store.Catalog()
	if err != nil {
		return false, err
	}
	for _, entry := range entries {
		if entry.Section.ID == id && entry.Section.Source == updater.SourceCustom {
			return true, nil
		}
	}
	return false, nil
}

func runRemove(args []string, stdout, stderr io.Writer) int {
	parsed, err := parseArgs(args, nil, map[string]bool{"help": true})
	if err != nil {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: err.Error()})
	}
	if parsed.bools["help"] {
		fmt.Fprint(stdout, removeUsage)
		return 0
	}
	if len(parsed.positionals) == 0 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "remove requires an id"})
	}
	if len(parsed.positionals) > 1 {
		return writeUsageError(stderr, false, cliError{Code: "usage", Message: "remove takes exactly one id"})
	}
	id := parsed.positionals[0]
	store, err := updater.OpenStore()
	if err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	if _, err := store.Remove(id); err != nil {
		return writeCLIError(stderr, false, cliError{Code: "config", Message: err.Error()})
	}
	fmt.Fprintf(stdout, "removed %s\n", id)
	return 0
}

const mainUsage = `update-all — update your tools and system packages

Usage:
  update-all                            run updater (TUI on a terminal, plain mode otherwise)
  update-all list [--all] [--json]
  update-all run [--json] [id...]
  update-all add <id> [--label LABEL] [--require COMMAND | --no-require] [--run COMMAND]... [--force]
  update-all remove <id>
  update-all init [--help]
  update-all validate [--json]
  update-all version | --version | -v
  update-all help [command]
  update-all -h | --help

Commands:
  list      list updater sections and their status
  run       run default-selected sections, or the named section ids
  add       add a custom section, or replace one with --force
  remove    remove a custom section
  init      write a full editable config with all built-in sections
  validate  validate the config file without running anything
  version   print the update-all version
  help      show general help or help for one command

Examples:
  update-all
  update-all list --json
  update-all run brew npm
  update-all add mytool --run 'mytool update' --no-require
  update-all init
  update-all --version

Config:
  $XDG_CONFIG_HOME/update-all/config.yaml when XDG_CONFIG_HOME is absolute,
  otherwise $HOME/.config/update-all/config.yaml

Exit codes:
  0  success (or run finished with no failures)
  1  run finished with failures or was cancelled
  2  usage, config, write, or selection error

Run 'update-all help <command>' for command help.
`

const validateUsage = `Usage: update-all validate [--json]

Validate the user config file and built-in data without running anything.

Flags:
  --json      print {"ok":true,"config":"<path>","exists":true} on success
  -h, --help  show this help

Success (text): config ok: <path>
  No config file: config ok: <path> (no file; using built-in defaults)
Success (JSON): {"ok":true,"config":"<path>","exists":true}
  exists is false when the config file does not exist.
Errors with --json: {"type":"error","code":"config","message":"..."} on stderr.
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 config ok; 2 usage or config error.
`

const versionUsage = `Usage: update-all version | --version | -v

Print the update-all version to stdout.
Exit codes: 0 always.
`

const initUsage = `Usage: update-all init [--help]

Write a full editable config with every built-in section, or merge missing
built-in sections into an existing config without overwriting edits.
Legacy disabled entries are migrated to enabled: false.

Flags:
  -h, --help  show this help

New file prints "initialized <path>" to stdout.
Existing file prints "updated <path>", plus " (added: id1, id2)" when entries
were added.
Errors print to stderr and exit 2.
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 success; 2 usage, config, or write error.
`

const addUsage = `Usage: update-all add <id> [--label LABEL] [--require COMMAND | --no-require] [--run COMMAND]... [--force]

Add a custom updater section, or replace an existing custom section with --force.

Flags:
  --label LABEL       display label (default: <id>)
  --require COMMAND   command that must be on PATH (default: <id>); "" means no requirement
  --no-require        make the section always available
  --run COMMAND       step command to run; repeat for multiple steps (at least one required)
  --force             replace an existing custom section with the same id
  -h, --help          show this help

--require and --no-require are mutually exclusive. Built-in ids cannot be added;
edit built-ins in YAML (run update-all init).
Success prints "added <id>" or "replaced <id>" to stdout. If the effective
require command is not on PATH, a warning prints to stderr; the section stays
unavailable and the exit code is still 0.
Errors print to stderr and exit 2.
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 success; 2 usage, config, or write error.
`

const removeUsage = `Usage: update-all remove <id>

Remove a custom updater section.

Flags:
  -h, --help  show this help

Built-ins cannot be removed; set enabled: false in the config file or remove
the override entry from YAML.
Success prints "removed <id>" to stdout.
Errors print to stderr and exit 2.
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 success; 2 usage, config, or write error.
`

const runUsage = `Usage: update-all run [--json] [id...]

Run default-selected available sections, or the named section ids in canonical order.

Flags:
  --json      print NDJSON events on stdout, one per line
  -h, --help  show this help

Events:
  {"type":"section_start","id":"brew","label":"brew"}
  {"type":"line","id":"brew","line":"..."}
  {"type":"section_result","id":"brew","label":"brew","status":"ok","note":"","duration_ms":1234}
  {"type":"summary","ok":true,"failed":[],"skipped":[],"ran":1,"cancelled":false,"duration_ms":1234,"version":"v2.2.0"}
Errors with --json (one object on stderr):
  {"type":"error","code":"invalid_selection","message":"...","details":[{"id":"x","code":"unknown_section","message":"..."}]}
Config: $XDG_CONFIG_HOME/update-all/config.yaml or $HOME/.config/update-all/config.yaml
Exit codes: 0 success; 1 failure or cancelled; 2 usage, config, or selection error.
`

const helpUsage = `Usage: update-all help [command]

Show general help, or help for one command: list, run, add, remove, init, validate, version, help.
Exit codes: 0 success; 2 unknown command.
`
