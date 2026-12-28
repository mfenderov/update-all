package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/mfenderov/update-all/v2/internal/updater"
)

type cliTestEnv struct {
	xdgDir string
	binDir string
	path   string
}

func newCLITestEnv(t *testing.T) *cliTestEnv {
	t.Helper()
	root := t.TempDir()
	env := &cliTestEnv{
		xdgDir: filepath.Join(root, "config"),
		binDir: filepath.Join(root, "bin"),
	}
	for _, dir := range []string{env.xdgDir, env.binDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	t.Setenv("XDG_CONFIG_HOME", env.xdgDir)
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("PATH", env.binDir)
	env.path = filepath.Join(env.xdgDir, "update-all", "config.yaml")
	return env
}

func (e *cliTestEnv) installStub(t *testing.T, name string) {
	t.Helper()
	path := filepath.Join(e.binDir, name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
}

func (e *cliTestEnv) writeConfig(t *testing.T, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(e.path), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(e.path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

func runCLI(args ...string) (stdout, stderr string, code int) {
	var outBuf, errBuf bytes.Buffer
	code = runCommand(args, &outBuf, &errBuf)
	return outBuf.String(), errBuf.String(), code
}

func requireWarning(require, id string) string {
	return fmt.Sprintf("warning: command \"%s\" is not on PATH; section \"%s\" is unavailable. Re-add with --no-require or --require <command> to change it.\n", require, id)
}

type testListJSON struct {
	Config   string            `json:"config"`
	Version  string            `json:"version"`
	Sections []testListSection `json:"sections"`
}

type testListSection struct {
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

func parseListJSON(t *testing.T, out string) testListJSON {
	t.Helper()
	var got testListJSON
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("list JSON invalid: %v\n%s", err, out)
	}
	return got
}

func sectionByID(t *testing.T, list testListJSON, id string) testListSection {
	t.Helper()
	for _, sec := range list.Sections {
		if sec.ID == id {
			return sec
		}
	}
	t.Fatalf("section %q not found in list", id)
	return testListSection{}
}

func assertNoSection(t *testing.T, list testListJSON, id string) {
	t.Helper()
	for _, sec := range list.Sections {
		if sec.ID == id {
			t.Fatalf("section %q must not be listed: %+v", id, sec)
		}
	}
}

func otherPlatformSectionID(goos string) string {
	switch goos {
	case "linux":
		return "softwareupdate"
	case "darwin":
		return "apt"
	default:
		return ""
	}
}

func otherPlatformName(goos string) string {
	if goos == "linux" {
		return "darwin"
	}
	return "linux"
}

func TestParseArgsInterspersedFlags(t *testing.T) {
	parsed, err := parseArgs(
		[]string{"my-tool", "--run", "-x", "--label", "L"},
		map[string]bool{"run": true, "label": true},
		map[string]bool{},
	)
	if err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if !slices.Equal(parsed.positionals, []string{"my-tool"}) {
		t.Fatalf("positionals = %q, want [my-tool]", parsed.positionals)
	}
	if !slices.Equal(parsed.values["run"], []string{"-x"}) {
		t.Fatalf("values[run] = %q, want [-x]", parsed.values["run"])
	}
	if !slices.Equal(parsed.values["label"], []string{"L"}) {
		t.Fatalf("values[label] = %q, want [L]", parsed.values["label"])
	}

	parsed, err = parseArgs(
		[]string{"brew", "--json", "--", "npm"},
		map[string]bool{},
		map[string]bool{"json": true},
	)
	if err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if !slices.Equal(parsed.positionals, []string{"brew", "npm"}) {
		t.Fatalf("positionals = %q, want [brew npm]", parsed.positionals)
	}
	if !parsed.bools["json"] {
		t.Fatal("bools[json] = false, want true")
	}
	if len(parsed.values) != 0 {
		t.Fatalf("values = %v, want empty", parsed.values)
	}
}

func TestParseArgsForms(t *testing.T) {
	valueFlags := map[string]bool{"run": true, "label": true, "require": true}
	boolFlags := map[string]bool{"json": true, "all": true, "help": true}

	parsed, err := parseArgs([]string{"--require=", "--run", "a", "--run=b", "--label", "--json", "-h"}, valueFlags, boolFlags)
	if err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if !slices.Equal(parsed.values["require"], []string{""}) {
		t.Fatalf("values[require] = %q, want empty string value", parsed.values["require"])
	}
	if !slices.Equal(parsed.values["run"], []string{"a", "b"}) {
		t.Fatalf("values[run] = %q, want [a b]", parsed.values["run"])
	}
	if !slices.Equal(parsed.values["label"], []string{"--json"}) {
		t.Fatalf("values[label] = %q, want [--json]", parsed.values["label"])
	}
	if parsed.bools["json"] {
		t.Fatal("bools[json] = true, want false (consumed as --label value)")
	}
	if !parsed.bools["help"] {
		t.Fatal("bools[help] = false, want true for -h")
	}

	parsed, err = parseArgs([]string{"--", "--json", "-x"}, valueFlags, boolFlags)
	if err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if !slices.Equal(parsed.positionals, []string{"--json", "-x"}) {
		t.Fatalf("positionals = %q, want [--json -x]", parsed.positionals)
	}

	parsed, err = parseArgs([]string{"-", "--json", "--json"}, valueFlags, boolFlags)
	if err != nil {
		t.Fatalf("parseArgs() error = %v", err)
	}
	if !slices.Equal(parsed.positionals, []string{"-"}) {
		t.Fatalf("positionals = %q, want [-]", parsed.positionals)
	}
	if !parsed.bools["json"] {
		t.Fatal("bools[json] = false, want true")
	}

	errCases := []struct {
		name string
		args []string
		want string
	}{
		{"missing value", []string{"--label"}, "requires a value"},
		{"unknown long flag", []string{"--bogus"}, "unknown flag"},
		{"unknown short flag", []string{"-x"}, "unknown flag"},
		{"bool with value", []string{"--json=true"}, "does not take a value"},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := parseArgs(tc.args, valueFlags, boolFlags); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("parseArgs(%q) error = %v, want containing %q", tc.args, err, tc.want)
			}
		})
	}
}

func TestWriteCLIError(t *testing.T) {
	var stderr bytes.Buffer
	if code := writeCLIError(&stderr, false, cliError{Code: "config", Message: "bad config"}); code != 2 {
		t.Fatalf("writeCLIError() = %d, want 2", code)
	}
	if got := stderr.String(); got != "update-all: bad config\n" {
		t.Fatalf("text error = %q, want %q", got, "update-all: bad config\n")
	}

	stderr.Reset()
	code := writeCLIError(&stderr, false, cliError{
		Code:    "invalid_selection",
		Message: "selection failed",
		Details: []selectionDetail{
			{ID: "a", Code: "unknown_section", Message: "unknown section a"},
			{ID: "b", Code: "disabled_section", Message: "section b is disabled"},
		},
	})
	if code != 2 {
		t.Fatalf("writeCLIError() = %d, want 2", code)
	}
	want := "update-all: selection failed; unknown section a; section b is disabled\n"
	if got := stderr.String(); got != want {
		t.Fatalf("text error with details = %q, want %q", got, want)
	}

	stderr.Reset()
	if code := writeCLIError(&stderr, true, cliError{Code: "config", Message: `bad "config"`}); code != 2 {
		t.Fatalf("writeCLIError() = %d, want 2", code)
	}
	wantJSON := "{\"type\":\"error\",\"code\":\"config\",\"message\":\"bad \\\"config\\\"\"}\n"
	if got := stderr.String(); got != wantJSON {
		t.Fatalf("JSON error = %q, want %q", got, wantJSON)
	}

	stderr.Reset()
	code = writeCLIError(&stderr, true, cliError{
		Code:    "invalid_selection",
		Message: "selection failed",
		Details: []selectionDetail{
			{ID: "a", Code: "unknown_section", Message: "unknown section a"},
		},
	})
	if code != 2 {
		t.Fatalf("writeCLIError() = %d, want 2", code)
	}
	if strings.Count(stderr.String(), "\n") != 1 || !strings.HasSuffix(stderr.String(), "\n") {
		t.Fatalf("JSON error must be one line, got %q", stderr.String())
	}
	var got struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
		Details []struct {
			ID      string `json:"id"`
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"details"`
	}
	if err := json.Unmarshal(stderr.Bytes(), &got); err != nil {
		t.Fatalf("JSON error invalid: %v\n%s", err, stderr.String())
	}
	if got.Type != "error" || got.Code != "invalid_selection" || got.Message != "selection failed" {
		t.Fatalf("JSON error = %+v", got)
	}
	if len(got.Details) != 1 || got.Details[0].ID != "a" || got.Details[0].Code != "unknown_section" || got.Details[0].Message != "unknown section a" {
		t.Fatalf("JSON error details = %+v", got.Details)
	}
}

func TestCLIListTextAndJSON(t *testing.T) {
	env := newCLITestEnv(t)
	env.installStub(t, "brew")
	env.installStub(t, "mytool")
	env.writeConfig(t, `version: 1
disabled:
  - mas
sections:
  - id: my-tool
    label: My Tool
    require: mytool
    steps:
      - run: mytool update
      - run: mytool extra
  - id: absent-tool
    require: absent-cmd
    steps:
      - run: absent-cmd update
`)

	stdout, stderr, code := runCLI("list")
	if code != 0 || stderr != "" {
		t.Fatalf("list: code = %d, stderr = %q", code, stderr)
	}
	lines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	for _, want := range []string{
		"brew\tavailable\tbuiltin",
		"my-tool\tavailable\tcustom",
		"absent-tool\tunavailable\tcustom (missing command: absent-cmd)",
	} {
		if !slices.Contains(lines, want) {
			t.Fatalf("list text missing line %q:\n%s", want, stdout)
		}
	}
	for _, line := range lines {
		if strings.HasPrefix(line, "mas\t") {
			t.Fatalf("disabled section mas listed without --all:\n%s", stdout)
		}
		if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" && strings.HasPrefix(line, otherID+"\t") {
			t.Fatalf("other-platform section %s listed without --all:\n%s", otherID, stdout)
		}
	}

	stdout, stderr, code = runCLI("list", "--all")
	if code != 0 || stderr != "" {
		t.Fatalf("list --all: code = %d, stderr = %q", code, stderr)
	}
	allLines := strings.Split(strings.TrimSuffix(stdout, "\n"), "\n")
	for _, want := range []string{
		"mas\tdisabled\tbuiltin (disabled)",
	} {
		if !slices.Contains(allLines, want) {
			t.Fatalf("list --all text missing line %q:\n%s", want, stdout)
		}
	}
	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		want := fmt.Sprintf("%s\tother-platform\tbuiltin (platform [%s] does not include %s)",
			otherID, otherPlatformName(runtime.GOOS), runtime.GOOS)
		if !slices.Contains(allLines, want) {
			t.Fatalf("list --all text missing line %q:\n%s", want, stdout)
		}
	}

	stdout, stderr, code = runCLI("list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json: code = %d, stderr = %q", code, stderr)
	}
	if strings.Count(stdout, "\n") != 1 {
		t.Fatalf("list --json must be one line:\n%s", stdout)
	}
	if strings.Contains(stdout, `"steps":null`) {
		t.Fatalf("list --json steps must be arrays, never null:\n%s", stdout)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(stdout), &top); err != nil {
		t.Fatalf("list --json invalid: %v\n%s", err, stdout)
	}
	if len(top) != 3 || top["config"] == nil || top["version"] == nil || top["sections"] == nil {
		t.Fatalf("list --json top-level keys = %v, want config, version, and sections", top)
	}
	var rawSections struct {
		Sections []map[string]json.RawMessage `json:"sections"`
	}
	if err := json.Unmarshal([]byte(stdout), &rawSections); err != nil {
		t.Fatalf("list --json sections invalid: %v", err)
	}
	for _, sec := range rawSections.Sections {
		if len(sec) != 13 {
			t.Fatalf("section JSON keys = %d (%v), want 13", len(sec), sec)
		}
	}
	list := parseListJSON(t, stdout)
	if list.Config != env.path {
		t.Fatalf("config = %q, want %q", list.Config, env.path)
	}
	if list.Version != currentVersion() || list.Version == "" {
		t.Fatalf("version = %q, want %q", list.Version, currentVersion())
	}
	mine := sectionByID(t, list, "my-tool")
	if mine.Label != "My Tool" || mine.Source != "custom" ||
		!slices.Equal(mine.Platform, []string{"linux", "darwin"}) ||
		mine.Require != "mytool" || !slices.Equal(mine.Steps, []string{"mytool update", "mytool extra"}) ||
		!mine.Available || mine.Status != "available" || mine.Reason != "" || mine.Interactive ||
		!mine.DefaultSelected || mine.Sudo || mine.Disabled {
		t.Fatalf("my-tool JSON = %+v", mine)
	}
	absent := sectionByID(t, list, "absent-tool")
	if absent.Available || absent.Status != "unavailable" || absent.Reason != "missing command: absent-cmd" || absent.Source != "custom" {
		t.Fatalf("absent-tool JSON = %+v", absent)
	}
	brew := sectionByID(t, list, "brew")
	if brew.Label != "brew" || brew.Source != "builtin" ||
		!slices.Equal(brew.Platform, []string{"linux", "darwin"}) ||
		brew.Require != "brew" ||
		!slices.Equal(brew.Steps, []string{"brew update", "brew upgrade", "brew cleanup"}) ||
		!brew.Available || brew.Status != "available" || brew.Reason != "" || brew.Interactive ||
		!brew.DefaultSelected || brew.Sudo || brew.Disabled {
		t.Fatalf("brew JSON = %+v", brew)
	}
	special := sectionByID(t, list, "claude")
	if special.Steps == nil || len(special.Steps) != 0 {
		t.Fatalf("special section steps = %+v, want empty array", special.Steps)
	}
	wantSpecialStatus := "unavailable"
	if special.Available {
		wantSpecialStatus = "available"
	}
	if special.Source != "builtin" || !special.DefaultSelected || special.Status != wantSpecialStatus {
		t.Fatalf("special section JSON = %+v", special)
	}
	assertNoSection(t, list, "mas")
	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		assertNoSection(t, list, otherID)
	}

	stdout, stderr, code = runCLI("list", "--all", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --all --json: code = %d, stderr = %q", code, stderr)
	}
	all := parseListJSON(t, stdout)
	mas := sectionByID(t, all, "mas")
	if !mas.Disabled || mas.Available || mas.Status != "disabled" || mas.Reason != "disabled" {
		t.Fatalf("mas JSON = %+v, want disabled with reason", mas)
	}
	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		other := sectionByID(t, all, otherID)
		wantReason := fmt.Sprintf("platform [%s] does not include %s", otherPlatformName(runtime.GOOS), runtime.GOOS)
		if other.Disabled || other.Available || other.Status != "other-platform" || other.Reason != wantReason {
			t.Fatalf("%s JSON = %+v, want other-platform reason %q", otherID, other, wantReason)
		}
	}
}

func TestCLIValidateOKAndError(t *testing.T) {
	env := newCLITestEnv(t)

	stdout, stderr, code := runCLI("validate")
	if code != 0 || stderr != "" {
		t.Fatalf("validate missing config: code = %d, stderr = %q", code, stderr)
	}
	if want := "config ok: " + env.path + " (no file; using built-in defaults)\n"; stdout != want {
		t.Fatalf("validate stdout = %q, want %q", stdout, want)
	}

	stdout, stderr, code = runCLI("validate", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("validate --json missing config: code = %d, stderr = %q", code, stderr)
	}
	pathJSON, _ := json.Marshal(env.path)
	if want := "{\"ok\":true,\"config\":" + string(pathJSON) + ",\"exists\":false}\n"; stdout != want {
		t.Fatalf("validate --json stdout = %q, want %q", stdout, want)
	}

	env.writeConfig(t, "version: 1\n")
	stdout, stderr, code = runCLI("validate")
	if code != 0 || stderr != "" {
		t.Fatalf("validate existing config: code = %d, stderr = %q", code, stderr)
	}
	if want := "config ok: " + env.path + "\n"; stdout != want {
		t.Fatalf("validate existing stdout = %q, want %q", stdout, want)
	}
	stdout, stderr, code = runCLI("validate", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("validate --json existing config: code = %d, stderr = %q", code, stderr)
	}
	if want := "{\"ok\":true,\"config\":" + string(pathJSON) + ",\"exists\":true}\n"; stdout != want {
		t.Fatalf("validate --json existing stdout = %q, want %q", stdout, want)
	}

	env.writeConfig(t, "version: 2\n")
	wantErr := fmt.Sprintf("update-all: config %s: version must be 1\n", env.path)
	stdout, stderr, code = runCLI("validate")
	if code != 2 || stdout != "" || stderr != wantErr {
		t.Fatalf("validate invalid config: code = %d, stdout = %q, stderr = %q, want stderr %q", code, stdout, stderr, wantErr)
	}

	stdout, stderr, code = runCLI("validate", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("validate --json invalid config: code = %d, stdout = %q", code, stdout)
	}
	if strings.Count(stderr, "\n") != 1 || strings.Contains(stderr, "Run 'update-all help'") {
		t.Fatalf("validate --json error must be one line: %q", stderr)
	}
	var got struct {
		Type    string          `json:"type"`
		Code    string          `json:"code"`
		Message string          `json:"message"`
		Details json.RawMessage `json:"details"`
	}
	if err := json.Unmarshal([]byte(stderr), &got); err != nil {
		t.Fatalf("validate --json error invalid: %v\n%s", err, stderr)
	}
	if got.Type != "error" || got.Code != "config" || !strings.Contains(got.Message, "version must be 1") ||
		!strings.Contains(got.Message, env.path) || len(got.Details) != 0 {
		t.Fatalf("validate --json error = %+v", got)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	stdout, stderr, code = runCLI("validate")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "update-all: cannot resolve config path") {
		t.Fatalf("validate unresolved path: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestCLIAddRemoveRoundTrip(t *testing.T) {
	env := newCLITestEnv(t)

	stdout, stderr, code := runCLI("add", "my-tool", "--run", "my-tool update", "--label", "My Tool", "--require", "mytool")
	if code != 0 || stderr != requireWarning("mytool", "my-tool") || stdout != "added my-tool\n" {
		t.Fatalf("add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	data, err := os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	for _, want := range []string{"version: 1", "id: my-tool", "label: My Tool", "require: mytool", "run: my-tool update"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("config missing %q:\n%s", want, data)
		}
	}

	stdout, stderr, code = runCLI("list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list after add: code = %d, stderr = %q", code, stderr)
	}
	mine := sectionByID(t, parseListJSON(t, stdout), "my-tool")
	if mine.Label != "My Tool" || mine.Source != "custom" || mine.Require != "mytool" ||
		!slices.Equal(mine.Steps, []string{"my-tool update"}) || mine.Available {
		t.Fatalf("my-tool after add = %+v", mine)
	}

	stdout, stderr, code = runCLI("add", "my-tool", "--run", "other")
	if code != 2 || stdout != "" || stderr != "update-all: section my-tool already exists; use --force to replace\n" {
		t.Fatalf("duplicate add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("add", "my-tool", "--run", "other cmd", "--label", "Replaced", "--force")
	if code != 0 || stderr != requireWarning("my-tool", "my-tool") || stdout != "replaced my-tool\n" {
		t.Fatalf("force add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	stdout, stderr, code = runCLI("list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list after replace: code = %d, stderr = %q", code, stderr)
	}
	mine = sectionByID(t, parseListJSON(t, stdout), "my-tool")
	if mine.Label != "Replaced" || mine.Require != "my-tool" || !slices.Equal(mine.Steps, []string{"other cmd"}) {
		t.Fatalf("my-tool after replace = %+v", mine)
	}

	stdout, stderr, code = runCLI("remove", "my-tool")
	if code != 0 || stderr != "" || stdout != "removed my-tool\n" {
		t.Fatalf("remove: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	stdout, stderr, code = runCLI("list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list after remove: code = %d, stderr = %q", code, stderr)
	}
	assertNoSection(t, parseListJSON(t, stdout), "my-tool")

	stdout, stderr, code = runCLI("remove", "my-tool")
	if code != 2 || stdout != "" || !strings.Contains(stderr, `update-all: section "my-tool" not found`) {
		t.Fatalf("remove missing: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	stdout, stderr, code = runCLI("remove", "brew")
	wantRemove := "update-all: section \"brew\" is a built-in; built-ins cannot be removed; set enabled: false or remove its override in YAML\n"
	if code != 2 || stdout != "" || stderr != wantRemove {
		t.Fatalf("remove builtin: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantRemove)
	}
	stdout, stderr, code = runCLI("add", "brew", "--run", "x", "--force")
	wantAdd := "update-all: section id \"brew\" is a built-in; edit built-ins in YAML or run update-all init\n"
	if code != 2 || stdout != "" || stderr != wantAdd {
		t.Fatalf("add builtin: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantAdd)
	}
}

func TestCLIInitNewAndExisting(t *testing.T) {
	env := newCLITestEnv(t)

	stdout, stderr, code := runCLI("init")
	if code != 0 || stderr != "" || stdout != "initialized "+env.path+"\n" {
		t.Fatalf("init new: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	raw, err := os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read initialized config: %v", err)
	}
	for _, want := range []string{
		"version: 1", "id: brew", "id: claude", "special: claude",
		"id: apt", "id: mas", "enabled: true",
	} {
		assertContains(t, string(raw), want)
	}
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "os:") {
			t.Fatalf("initialized config contains internal os field:\n%s", raw)
		}
	}

	stdout, stderr, code = runCLI("validate")
	if code != 0 || stderr != "" || stdout != "config ok: "+env.path+"\n" {
		t.Fatalf("validate after init: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("init")
	if code != 0 || stderr != "" || stdout != "updated "+env.path+"\n" {
		t.Fatalf("second init: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	rawSecond, err := os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read config after second init: %v", err)
	}
	if string(rawSecond) != string(raw) {
		t.Fatal("second init changed initialized config")
	}

	env.writeConfig(t, `version: 1
disabled: [mas, brew]
sections:
  - id: my-tool
    steps:
      - run: my-tool update
`)
	stdout, stderr, code = runCLI("init")
	if code != 0 || stderr != "" {
		t.Fatalf("init existing: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if !strings.HasPrefix(stdout, "updated "+env.path+" (added: brew, oh-my-zsh, ") ||
		!strings.HasSuffix(stdout, ", mas)\n") {
		t.Fatalf("init existing stdout = %q, want updated with added list", stdout)
	}
	assertNotContains(t, stdout, "my-tool")
	raw, err = os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read merged config: %v", err)
	}
	assertNotContains(t, string(raw), "disabled:")
	for _, want := range []string{"id: my-tool", "run: my-tool update"} {
		assertContains(t, string(raw), want)
	}

	stdout, stderr, code = runCLI("list", "--all", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --all --json: code = %d, stderr = %q", code, stderr)
	}
	list := parseListJSON(t, stdout)
	if !sectionByID(t, list, "brew").Disabled || !sectionByID(t, list, "mas").Disabled {
		t.Fatalf("legacy disabled entries not migrated: brew=%+v mas=%+v",
			sectionByID(t, list, "brew"), sectionByID(t, list, "mas"))
	}
	mine := sectionByID(t, list, "my-tool")
	if mine.Source != "custom" || !slices.Equal(mine.Steps, []string{"my-tool update"}) {
		t.Fatalf("my-tool after init = %+v", mine)
	}

	stdout, stderr, code = runCLI("init")
	if code != 0 || stderr != "" || stdout != "updated "+env.path+"\n" {
		t.Fatalf("init after migration: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestCLIInitErrorsAndHelp(t *testing.T) {
	env := newCLITestEnv(t)
	env.writeConfig(t, "version: 2\n")
	before, err := os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read invalid config: %v", err)
	}

	stdout, stderr, code := runCLI("init")
	wantErr := fmt.Sprintf("update-all: config %s: version must be 1\n", env.path)
	if code != 2 || stdout != "" || stderr != wantErr {
		t.Fatalf("init invalid config: code = %d, stdout = %q, stderr = %q, want %q",
			code, stdout, stderr, wantErr)
	}
	after, err := os.ReadFile(env.path)
	if err != nil {
		t.Fatalf("read invalid config after: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("failed init changed invalid config")
	}

	usageCases := []struct {
		name string
		args []string
		want string
	}{
		{name: "positional", args: []string{"init", "extra"}, want: "unexpected argument: extra"},
		{name: "json", args: []string{"init", "--json"}, want: "unknown flag: --json"},
		{name: "unknown flag", args: []string{"init", "--bogus"}, want: "unknown flag: --bogus"},
	}
	for _, tc := range usageCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) ||
				!strings.Contains(stderr, "Run 'update-all help' for usage.") ||
				strings.HasPrefix(stderr, "{") {
				t.Fatalf("code = %d, stdout = %q, stderr = %q, want text usage error %q",
					code, stdout, stderr, tc.want)
			}
		})
	}

	for _, args := range [][]string{{"help", "init"}, {"init", "--help"}, {"init", "-h"}} {
		out, errOut, code := runCLI(args...)
		if code != 0 || errOut != "" {
			t.Fatalf("%v: code = %d, stderr = %q", args, code, errOut)
		}
		for _, want := range []string{"Usage: update-all init", "--help", "initialized", "updated", "enabled: false"} {
			assertContains(t, out, want)
		}
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	stdout, stderr, code = runCLI("init")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "update-all: cannot resolve config path") {
		t.Fatalf("init unresolved path: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestCLIAddFlagsDefaults(t *testing.T) {
	newCLITestEnv(t)

	adds := []struct {
		args       []string
		id         string
		wantStderr string
	}{
		{[]string{"add", "plain-tool", "--run", "plain-tool update"}, "plain-tool", requireWarning("plain-tool", "plain-tool")},
		{[]string{"add", "no-req", "--no-require", "--run", "no-req update"}, "no-req", ""},
		{[]string{"add", "empty-req", "--run", "empty-req update", "--require", ""}, "empty-req", ""},
		{[]string{"add", "custom-label", "--label", "Custom Label", "--run", "custom-label update"}, "custom-label", requireWarning("custom-label", "custom-label")},
		{[]string{"add", "multi", "--run", "first", "--run", "-second", "--label", "Multi"}, "multi", requireWarning("multi", "multi")},
	}
	for _, tc := range adds {
		stdout, stderr, code := runCLI(tc.args...)
		if code != 0 || stderr != tc.wantStderr || stdout != "added "+tc.id+"\n" {
			t.Fatalf("add %q: code = %d, stdout = %q, stderr = %q, want stderr %q", tc.args, code, stdout, stderr, tc.wantStderr)
		}
	}

	stdout, stderr, code := runCLI("list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json: code = %d, stderr = %q", code, stderr)
	}
	list := parseListJSON(t, stdout)

	plain := sectionByID(t, list, "plain-tool")
	if plain.Label != "plain-tool" || plain.Require != "plain-tool" || !slices.Equal(plain.Steps, []string{"plain-tool update"}) {
		t.Fatalf("plain-tool = %+v", plain)
	}
	if plain.Available || plain.Reason != "missing command: plain-tool" {
		t.Fatalf("plain-tool availability = %+v, want unavailable missing require", plain)
	}
	noReq := sectionByID(t, list, "no-req")
	if noReq.Require != "" || !noReq.Available || noReq.Reason != "" || !slices.Equal(noReq.Steps, []string{"no-req update"}) {
		t.Fatalf("no-req = %+v", noReq)
	}
	emptyReq := sectionByID(t, list, "empty-req")
	if emptyReq.Require != "" || !emptyReq.Available || emptyReq.Reason != "" {
		t.Fatalf("empty-req = %+v", emptyReq)
	}
	customLabel := sectionByID(t, list, "custom-label")
	if customLabel.Label != "Custom Label" || customLabel.Require != "custom-label" {
		t.Fatalf("custom-label = %+v", customLabel)
	}
	multi := sectionByID(t, list, "multi")
	if multi.Label != "Multi" || multi.Require != "multi" || !slices.Equal(multi.Steps, []string{"first", "-second"}) {
		t.Fatalf("multi = %+v", multi)
	}

	errCases := []struct {
		name     string
		args     []string
		want     string
		wantHint bool
	}{
		{"mutually exclusive", []string{"add", "both", "--require", "x", "--no-require", "--run", "y"}, "mutually exclusive", true},
		{"missing run", []string{"add", "norun"}, "--run", true},
		{"missing id", []string{"add"}, "id", true},
		{"extra positional", []string{"add", "a", "b", "--run", "x"}, "exactly one", true},
		{"require whitespace", []string{"add", "space", "--require", "a b", "--run", "x"}, "whitespace", false},
		{"empty run", []string{"add", "empty", "--run", "  "}, "run must not be empty", false},
		{"bad id", []string{"add", "Bad_ID", "--run", "x"}, "must match", false},
	}
	for _, tc := range errCases {
		t.Run(tc.name, func(t *testing.T) {
			stdout, stderr, code := runCLI(tc.args...)
			if code != 2 || stdout != "" || !strings.Contains(stderr, tc.want) {
				t.Fatalf("code = %d, stdout = %q, stderr = %q, want contains %q", code, stdout, stderr, tc.want)
			}
			hasHint := strings.Contains(stderr, "Run 'update-all help' for usage.")
			if tc.wantHint && !hasHint {
				t.Fatalf("stderr missing help hint: %q", stderr)
			}
		})
	}
}

func TestCLIHelp(t *testing.T) {
	mainOut, mainErr, code := runCLI("help")
	if code != 0 || mainErr != "" {
		t.Fatalf("help: code = %d, stderr = %q", code, mainErr)
	}
	for _, want := range []string{
		"list", "run", "add", "remove", "init", "validate", "help", "version",
		"--all", "--json", "--label", "--require", "--no-require", "--run", "--force",
		"XDG_CONFIG_HOME", "Exit codes", "Examples:",
		"update-all list --json",
		"update-all run brew npm",
		"update-all add mytool --run 'mytool update' --no-require",
		"update-all --version",
	} {
		assertContains(t, mainOut, want)
	}
	for _, unwanted := range []string{
		"Flag parsing:",
		`"type":"section_start"`,
		`"type":"section_result"`,
		`"type":"summary"`,
		`"type":"error"`,
		`"sections"`,
	} {
		assertNotContains(t, mainOut, unwanted)
	}

	for _, args := range [][]string{{"--help"}, {"-h"}} {
		out, errOut, code := runCLI(args...)
		if code != 0 || errOut != "" || out != mainOut {
			t.Fatalf("%v: code = %d, stderr = %q, stdout differs from help", args, code, errOut)
		}
	}

	commands := map[string][]string{
		"list":     {"--all", "--json", "overridden", `"status"`, `"version"`},
		"validate": {"--json", `"exists"`, "no file"},
		"add":      {"--label", "--require", "--no-require", "--run", "--force"},
		"remove":   {"<id>", "enabled: false"},
		"init":     {"--help", "initialized", "updated"},
		"run":      {"--json", `"type":"section_start"`, `"type":"summary"`},
		"help":     {"[command]"},
	}
	for cmd, wants := range commands {
		variants := [][]string{{"help", cmd}, {cmd, "--help"}, {cmd, "-h"}}
		for _, args := range variants {
			out, errOut, code := runCLI(args...)
			if code != 0 || errOut != "" {
				t.Fatalf("%v: code = %d, stderr = %q", args, code, errOut)
			}
			assertContains(t, out, "Usage: update-all "+cmd)
			for _, want := range wants {
				assertContains(t, out, want)
			}
		}
	}
	versionOut, versionErr, versionCode := runCLI("help", "version")
	if versionCode != 0 || versionErr != "" {
		t.Fatalf("help version: code = %d, stderr = %q", versionCode, versionErr)
	}
	assertContains(t, versionOut, "Usage: update-all version")

	unknownCases := [][]string{
		{"frobnicate"},
		{"help", "frobnicate"},
		{"list", "--bogus"},
		{"add", "foo", "--run", "x", "--bogus"},
		{"--bogus"},
		{"list", "extra"},
		{"validate", "extra"},
		{"remove"},
		{"remove", "a", "b"},
		{"init", "extra"},
		{"init", "--bogus"},
		{"help", "list", "extra"},
	}
	for _, args := range unknownCases {
		out, errOut, code := runCLI(args...)
		if code != 2 || out != "" {
			t.Fatalf("%v: code = %d, stdout = %q, want exit 2 with empty stdout", args, code, out)
		}
		assertContains(t, errOut, "Run 'update-all help' for usage.")
	}
	for _, args := range [][]string{{"frobnicate"}, {"help", "frobnicate"}} {
		_, errOut, _ := runCLI(args...)
		assertContains(t, errOut, "unknown command")
	}
	_, errOut, _ := runCLI("list", "--bogus")
	assertContains(t, errOut, "unknown flag: --bogus")

	out, errOut, code := runCLI("list", "--bogus", "--json")
	if code != 2 || out != "" {
		t.Fatalf("list --bogus --json: code = %d, stdout = %q", code, out)
	}
	if strings.Count(errOut, "\n") != 1 {
		t.Fatalf("list --bogus --json stderr must be one JSON line: %q", errOut)
	}
	var got struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(errOut), &got); err != nil {
		t.Fatalf("list --bogus --json error invalid: %v\n%s", err, errOut)
	}
	if got.Type != "error" || got.Code != "usage" || !strings.Contains(got.Message, "unknown flag") {
		t.Fatalf("list --bogus --json error = %+v", got)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	helpOut, helpErr, helpCode := runCLI("help")
	if helpCode != 0 || helpErr != "" || !strings.Contains(helpOut, "Usage:") {
		t.Fatalf("help without config path: code = %d, stderr = %q", helpCode, helpErr)
	}
}

func TestCLIListConfigErrors(t *testing.T) {
	env := newCLITestEnv(t)
	env.writeConfig(t, "version: 2\n")

	wantText := fmt.Sprintf("update-all: config %s: version must be 1\n", env.path)
	stdout, stderr, code := runCLI("list")
	if code != 2 || stdout != "" || stderr != wantText {
		t.Fatalf("list invalid config: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("list", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("list --json invalid config: code = %d, stdout = %q", code, stdout)
	}
	var got struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(stderr), &got); err != nil {
		t.Fatalf("list --json error invalid: %v\n%s", err, stderr)
	}
	if got.Type != "error" || got.Code != "config" || !strings.Contains(got.Message, "version must be 1") ||
		!strings.Contains(got.Message, env.path) {
		t.Fatalf("list --json error = %+v", got)
	}
}

func TestEffectiveVersion(t *testing.T) {
	if got := effectiveVersion("v9.9.9"); got != "v9.9.9" {
		t.Fatalf("effectiveVersion(v9.9.9) = %q, want v9.9.9", got)
	}
	if got := effectiveVersion("dev"); got == "" {
		t.Fatal("effectiveVersion(dev) must not be empty")
	}
	if got := effectiveVersion(""); got == "" {
		t.Fatal("effectiveVersion(\"\") must not be empty")
	}
	oldVersion := version
	version = "v1.2.3"
	t.Cleanup(func() { version = oldVersion })
	if got := currentVersion(); got != "v1.2.3" {
		t.Fatalf("currentVersion() = %q, want v1.2.3", got)
	}
}

func TestCLIVersionCommands(t *testing.T) {
	oldVersion := version
	version = "v9.9.9"
	t.Cleanup(func() { version = oldVersion })

	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		stdout, stderr, code := runCLI(args...)
		if code != 0 || stderr != "" || stdout != "update-all v9.9.9\n" {
			t.Fatalf("%v: code = %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
		}
	}

	// Version commands short-circuit before config path resolution.
	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		stdout, stderr, code := runCLI(args...)
		if code != 0 || stderr != "" || stdout != "update-all v9.9.9\n" {
			t.Fatalf("%v without config env: code = %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
		}
	}

	stdout, stderr, code := runCLI("frobnicate")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "unknown command") {
		t.Fatalf("unknown command: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestCLIAddUnavailableWarning(t *testing.T) {
	env := newCLITestEnv(t)

	stdout, stderr, code := runCLI("add", "missing-tool", "--run", "missing-tool update")
	if code != 0 || stdout != "added missing-tool\n" || stderr != requireWarning("missing-tool", "missing-tool") {
		t.Fatalf("add missing require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	env.installStub(t, "tool-found")
	stdout, stderr, code = runCLI("add", "found-tool", "--run", "found update", "--require", "tool-found")
	if code != 0 || stdout != "added found-tool\n" || stderr != "" {
		t.Fatalf("add found require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("add", "no-req-tool", "--run", "no-req update", "--no-require")
	if code != 0 || stdout != "added no-req-tool\n" || stderr != "" {
		t.Fatalf("add --no-require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("add", "empty-req-tool", "--run", "empty update", "--require", "")
	if code != 0 || stdout != "added empty-req-tool\n" || stderr != "" {
		t.Fatalf("add empty require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("add", "missing-tool", "--force", "--run", "missing-tool update", "--require", "")
	if code != 0 || stdout != "replaced missing-tool\n" || stderr != "" {
		t.Fatalf("replace with empty require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = runCLI("add", "found-tool", "--force", "--run", "found update", "--require", "still-missing")
	if code != 0 || stdout != "replaced found-tool\n" || stderr != requireWarning("still-missing", "found-tool") {
		t.Fatalf("replace with missing require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}

func TestWriteListTextTTYAndPiped(t *testing.T) {
	entries := []updater.ListEntry{
		{Section: updater.Section{ID: "brew", Source: updater.SourceBuiltin}, Available: true},
		{Section: updater.Section{ID: "absent-tool", Source: updater.SourceCustom}, Reason: "missing command: absent-cmd"},
		{Section: updater.Section{ID: "mas", Source: updater.SourceBuiltin}, Disabled: true, Reason: "disabled"},
		{Section: updater.Section{ID: "softwareupdate", Source: updater.SourceBuiltin}, OtherPlatform: true, Reason: "platform [darwin] does not include linux"},
	}

	var piped bytes.Buffer
	if stdoutIsTerminal(&piped) {
		t.Fatal("bytes.Buffer must not be detected as a terminal")
	}
	writeListText(&piped, entries, false)
	wantPiped := "brew\tavailable\tbuiltin\n" +
		"absent-tool\tunavailable\tcustom (missing command: absent-cmd)\n" +
		"mas\tdisabled\tbuiltin (disabled)\n" +
		"softwareupdate\tother-platform\tbuiltin (platform [darwin] does not include linux)\n"
	if got := piped.String(); got != wantPiped {
		t.Fatalf("piped list text = %q, want %q", got, wantPiped)
	}

	var tty bytes.Buffer
	writeListText(&tty, entries, true)
	wantTTY := "ID              STATUS          SOURCE\n" +
		"brew            available       builtin\n" +
		"absent-tool     unavailable     custom (missing command: absent-cmd)\n" +
		"mas             disabled        builtin (disabled)\n" +
		"softwareupdate  other-platform  builtin (platform [darwin] does not include linux)\n" +
		"\n4 sections · 1 available · 1 unavailable · 1 disabled · 1 other-platform\n"
	if got := tty.String(); got != wantTTY {
		t.Fatalf("tty list text = %q, want %q", got, wantTTY)
	}
}
