package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

// integrationBinaryPath is the built update-all binary under test, created
// once by TestMain in a temp dir (never the repo root, which still holds the
// old zsh script).
var integrationBinaryPath string

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "update-all-integration-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	integrationBinaryPath = filepath.Join(dir, "update-all")
	cmd := exec.Command("go", "build", "-ldflags", "-X main.version=v9.9.9", "-o", integrationBinaryPath, ".")
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	if err := cmd.Run(); err != nil {
		fmt.Fprintln(os.Stderr, "building update-all for integration tests:", err)
		os.Exit(1)
	}
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

const integrationStubLogScript = `printf '%s' "${0##*/}" >> "$STUB_LOG"
for __arg in "$@"; do
	printf ' %s' "$__arg" >> "$STUB_LOG"
done
printf '\n' >> "$STUB_LOG"
`

// integrationEnv is an isolated run environment: PATH contains only the stub
// dir, HOME and XDG_CONFIG_HOME are temp dirs, TERM=dumb (plain mode).
// Ambient SDKMAN_DIR, ZSH, and OPENCODE_TERMINAL are cleared by omission from
// the child env.
type integrationEnv struct {
	binDir    string
	homeDir   string
	configDir string
	logPath   string
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	root := t.TempDir()
	env := &integrationEnv{
		binDir:    filepath.Join(root, "bin"),
		homeDir:   filepath.Join(root, "home"),
		configDir: filepath.Join(root, "config"),
		logPath:   filepath.Join(root, "stub.log"),
	}
	for _, dir := range []string{env.binDir, env.homeDir, env.configDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(env.logPath, nil, 0o644); err != nil {
		t.Fatalf("create stub log: %v", err)
	}
	return env
}

func (e *integrationEnv) configPath() string {
	return filepath.Join(e.configDir, "update-all", "config.yaml")
}

func (e *integrationEnv) writeConfig(t *testing.T, content string) {
	t.Helper()
	path := e.configPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir config dir: %v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config: %v", err)
	}
}

// installStub writes an executable /bin/sh stub (builtins only) that logs
// "name args" to $STUB_LOG, then runs body.
func (e *integrationEnv) installStub(t *testing.T, name, body string) {
	t.Helper()
	script := "#!/bin/sh\n" + integrationStubLogScript
	if body != "" {
		script += body + "\n"
	}
	path := filepath.Join(e.binDir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
}

// installSudoStub writes a sudo stub logging its args; it exits nExit when
// the first arg is -n (the non-interactive preflight) and 0 otherwise.
func (e *integrationEnv) installSudoStub(t *testing.T, nExit int) {
	t.Helper()
	e.installStub(t, "sudo", fmt.Sprintf(`if [ "$1" = "-n" ]; then exit %d; fi`, nExit))
}

func (e *integrationEnv) run(t *testing.T, args ...string) (stdout, stderr string, exitCode int) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, integrationBinaryPath, args...)
	cmd.Env = []string{
		"PATH=" + e.binDir,
		"HOME=" + e.homeDir,
		"XDG_CONFIG_HOME=" + e.configDir,
		"TERM=dumb",
		"STUB_LOG=" + e.logPath,
	}
	var outBuf, errBuf bytes.Buffer
	cmd.Stdout = &outBuf
	cmd.Stderr = &errBuf
	err := cmd.Run()
	if err != nil {
		var exitErr *exec.ExitError
		if !errors.As(err, &exitErr) {
			t.Fatalf("run update-all %v: %v", args, err)
		}
		exitCode = exitErr.ExitCode()
	}
	return outBuf.String(), errBuf.String(), exitCode
}

func (e *integrationEnv) log(t *testing.T) string {
	t.Helper()
	data, err := os.ReadFile(e.logPath)
	if err != nil {
		t.Fatalf("read stub log: %v", err)
	}
	return string(data)
}

func assertContains(t *testing.T, out, want string) {
	t.Helper()
	if !strings.Contains(out, want) {
		t.Fatalf("output missing %q:\n%s", want, out)
	}
}

func assertNotContains(t *testing.T, out, unwanted string) {
	t.Helper()
	if strings.Contains(out, unwanted) {
		t.Fatalf("output must not contain %q:\n%s", unwanted, out)
	}
}

func TestIntegrationPlainOrderAndVersion(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the linux apt section; skipped on non-linux platforms (e.g. darwin)")
	}
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "npm", "")
	env.installStub(t, "apt", "")
	env.installStub(t, "cloudflared", "exit 11")
	env.installStub(t, "do-release-upgrade", "")
	env.installSudoStub(t, 0)

	stdout, stderr, code := env.run(t)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s\nstderr:\n%s", code, stdout, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	assertContains(t, stdout, "update-all v9.9.9")
	brewAt := strings.Index(stdout, "━━━ brew ━━━")
	npmAt := strings.Index(stdout, "━━━ npm ━━━")
	aptAt := strings.Index(stdout, "━━━ apt ━━━")
	if brewAt < 0 || npmAt < 0 || aptAt < 0 {
		t.Fatalf("missing section headers (brew=%d npm=%d apt=%d):\n%s", brewAt, npmAt, aptAt, stdout)
	}
	if !(brewAt < npmAt && npmAt < aptAt) {
		t.Fatalf("section order wrong (brew=%d npm=%d apt=%d):\n%s", brewAt, npmAt, aptAt, stdout)
	}
	if rest := stdout[aptAt:]; strings.Contains(strings.TrimPrefix(rest, "━━━ apt ━━━"), "━━━") {
		t.Fatalf("apt must be the last section:\n%s", stdout)
	}
	assertContains(t, stdout, "✓ cloudflared ok")
	assertContains(t, stdout, "All sections passed ✓")
	if log := env.log(t); !strings.Contains(log, "sudo -k") {
		t.Fatalf("missing sudo -k cleanup; log:\n%s", log)
	}
	if log := env.log(t); strings.Contains(log, "do-release-upgrade") {
		t.Fatalf("interactive do-release-upgrade must never run in plain mode; log:\n%s", log)
	}
}

func TestIntegrationFailureExitCode(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "cloudflared", "exit 1")
	env.installSudoStub(t, 0)

	stdout, _, code := env.run(t)
	if code != 1 {
		t.Fatalf("exit code = %d, want 1\nstdout:\n%s", code, stdout)
	}
	assertContains(t, stdout, "✗ cloudflared failed")
	assertContains(t, stdout, "Failed sections: cloudflared")
}

func TestIntegrationOSSkipsWithoutPasswordlessSudo(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the linux apt section; skipped on non-linux platforms (e.g. darwin)")
	}
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "apt", "")
	env.installSudoStub(t, 1)

	stdout, _, code := env.run(t)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (sudo skip is not a failure)\nstdout:\n%s", code, stdout)
	}
	assertContains(t, stdout, "– apt skipped: needs sudo (no terminal)")
	assertContains(t, stdout, "All sections passed ✓")
	log := env.log(t)
	assertContains(t, log, "sudo -n -v")
	assertNotContains(t, log, "sudo -k")
	assertContains(t, log, "brew update")
	assertNotContains(t, log, "sudo apt")
	assertNotContains(t, stdout, "━━━ apt ━━━")
}

func TestIntegrationHelpExit0(t *testing.T) {
	env := newIntegrationEnv(t)
	stdout, stderr, code := env.run(t, "--help")
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstderr:\n%s", code, stderr)
	}
	if stderr != "" {
		t.Fatalf("stderr = %q, want empty", stderr)
	}
	for _, want := range []string{"list", "run", "add", "remove", "init", "validate", "version", "help", "Exit codes", "XDG_CONFIG_HOME", "Examples:", "update-all --version"} {
		assertContains(t, stdout, want)
	}
	assertNotContains(t, stdout, `"type":"section_start"`)

	stdout, stderr, code = env.run(t, "help")
	if code != 0 || stderr != "" {
		t.Fatalf("help: exit code = %d, stderr = %q", code, stderr)
	}
	assertContains(t, stdout, "Usage:")

	stdout, stderr, code = env.run(t, "list", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("list --help: exit code = %d, stderr = %q", code, stderr)
	}
	assertContains(t, stdout, "Usage: update-all list")
	assertContains(t, stdout, "--all")
	assertContains(t, stdout, `"status"`)
	assertContains(t, stdout, `"version"`)

	stdout, stderr, code = env.run(t, "validate", "--help")
	if code != 0 || stderr != "" {
		t.Fatalf("validate --help: exit code = %d, stderr = %q", code, stderr)
	}
	assertContains(t, stdout, "Usage: update-all validate")
	assertContains(t, stdout, `"exists"`)

	for _, flag := range []string{"--help", "-h"} {
		stdout, stderr, code = env.run(t, "run", flag)
		if code != 0 || stderr != "" {
			t.Fatalf("run %s: exit code = %d, stderr = %q", flag, code, stderr)
		}
		assertContains(t, stdout, "Usage: update-all run")
		assertContains(t, stdout, "--json")
		assertContains(t, stdout, `"type":"section_result"`)
	}
}

func TestIntegrationUnknownCommandExit2(t *testing.T) {
	env := newIntegrationEnv(t)
	stdout, stderr, code := env.run(t, "frobnicate")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
	}
	assertContains(t, stderr, "unknown command")
	assertContains(t, stderr, "Run 'update-all help' for usage.")

	stdout, stderr, code = env.run(t, "list", "--bogus")
	if code != 2 || stdout != "" {
		t.Fatalf("list --bogus: exit code = %d, stdout = %q", code, stdout)
	}
	assertContains(t, stderr, "unknown flag: --bogus")
	assertContains(t, stderr, "Run 'update-all help' for usage.")
}

func TestIntegrationInvalidConfigExit2(t *testing.T) {
	env := newIntegrationEnv(t)
	env.writeConfig(t, "version: 2\n")
	wantErr := fmt.Sprintf("update-all: config %s: version must be 1\n", env.configPath())

	stdout, stderr, code := env.run(t)
	if code != 2 || stdout != "" || stderr != wantErr {
		t.Fatalf("bare invalid config: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantErr)
	}

	stdout, stderr, code = env.run(t, "list")
	if code != 2 || stdout != "" || stderr != wantErr {
		t.Fatalf("list invalid config: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantErr)
	}

	stdout, stderr, code = env.run(t, "list", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("list --json invalid config: code = %d, stdout = %q", code, stdout)
	}
	if strings.Count(stderr, "\n") != 1 {
		t.Fatalf("list --json error must be one line: %q", stderr)
	}
	var jsonErr struct {
		Type    string `json:"type"`
		Code    string `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal([]byte(stderr), &jsonErr); err != nil {
		t.Fatalf("list --json error invalid: %v\n%s", err, stderr)
	}
	if jsonErr.Type != "error" || jsonErr.Code != "config" ||
		!strings.Contains(jsonErr.Message, "version must be 1") ||
		!strings.Contains(jsonErr.Message, env.configPath()) {
		t.Fatalf("list --json error = %+v", jsonErr)
	}

	stdout, stderr, code = env.run(t, "validate", "--json")
	if code != 2 || stdout != "" {
		t.Fatalf("validate --json invalid config: code = %d, stdout = %q", code, stdout)
	}
	if !strings.Contains(stderr, `"code":"config"`) {
		t.Fatalf("validate --json stderr = %q, want config error", stderr)
	}

	if log := env.log(t); log != "" {
		t.Fatalf("nothing must run on invalid config, stub log:\n%s", log)
	}
}

func TestIntegrationListJSONAndAll(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "mytool", "")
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

	stdout, stderr, code := env.run(t, "list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json: code = %d, stderr = %q", code, stderr)
	}
	if strings.Contains(stdout, `"steps":null`) {
		t.Fatalf("list --json steps must be arrays, never null:\n%s", stdout)
	}
	list := parseListJSON(t, stdout)
	if list.Config != env.configPath() {
		t.Fatalf("config = %q, want %q", list.Config, env.configPath())
	}
	if list.Version != "v9.9.9" {
		t.Fatalf("version = %q, want v9.9.9", list.Version)
	}
	mine := sectionByID(t, list, "my-tool")
	if mine.Label != "My Tool" || mine.Source != "custom" || mine.Require != "mytool" ||
		!mine.Available || mine.Status != "available" || mine.Reason != "" || !mine.DefaultSelected || mine.Disabled ||
		len(mine.Steps) != 2 || mine.Steps[0] != "mytool update" || mine.Steps[1] != "mytool extra" {
		t.Fatalf("my-tool JSON = %+v", mine)
	}
	absent := sectionByID(t, list, "absent-tool")
	if absent.Available || absent.Status != "unavailable" || absent.Reason != "missing command: absent-cmd" {
		t.Fatalf("absent-tool JSON = %+v", absent)
	}
	assertNoSection(t, list, "mas")
	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		assertNoSection(t, list, otherID)
	}

	stdout, stderr, code = env.run(t, "list")
	if code != 0 || stderr != "" {
		t.Fatalf("list: code = %d, stderr = %q", code, stderr)
	}
	assertContains(t, stdout, "brew\tavailable\tbuiltin\n")
	assertContains(t, stdout, "my-tool\tavailable\tcustom\n")
	assertContains(t, stdout, "absent-tool\tunavailable\tcustom (missing command: absent-cmd)\n")
	assertNotContains(t, stdout, "mas\t")
	assertNotContains(t, stdout, "STATUS")
	assertNotContains(t, stdout, "sections ·")

	stdout, stderr, code = env.run(t, "list", "--all", "--json")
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

	stdout, stderr, code = env.run(t, "list", "--all")
	if code != 0 || stderr != "" {
		t.Fatalf("list --all: code = %d, stderr = %q", code, stderr)
	}
	assertContains(t, stdout, "mas\tdisabled\tbuiltin (disabled)\n")
	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		wantLine := fmt.Sprintf("%s\tother-platform\tbuiltin (platform [%s] does not include %s)\n",
			otherID, otherPlatformName(runtime.GOOS), runtime.GOOS)
		assertContains(t, stdout, wantLine)
	}

	stdout, stderr, code = env.run(t, "validate")
	if code != 0 || stderr != "" || stdout != "config ok: "+env.configPath()+"\n" {
		t.Fatalf("validate: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	stdout, stderr, code = env.run(t, "validate", "--json")
	wantJSON := fmt.Sprintf("{\"ok\":true,\"config\":%q,\"exists\":true}\n", env.configPath())
	if code != 0 || stderr != "" || stdout != wantJSON {
		t.Fatalf("validate --json: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantJSON)
	}
}

func TestIntegrationAddRemoveRoundTrip(t *testing.T) {
	env := newIntegrationEnv(t)

	stdout, stderr, code := env.run(t, "add", "my-tool", "--run", "mytool update", "--label", "My Tool")
	if code != 0 || stderr != requireWarning("my-tool", "my-tool") || stdout != "added my-tool\n" {
		t.Fatalf("add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if _, err := os.Stat(env.configPath()); err != nil {
		t.Fatalf("config file not created: %v", err)
	}

	stdout, stderr, code = env.run(t, "validate")
	if code != 0 || stderr != "" || stdout != "config ok: "+env.configPath()+"\n" {
		t.Fatalf("validate after add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "add", "my-tool", "--run", "other")
	if code != 2 || stdout != "" {
		t.Fatalf("duplicate add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContains(t, stderr, "already exists; use --force to replace")

	stdout, stderr, code = env.run(t, "add", "my-tool", "--force", "--run", "new command", "--label", "New")
	if code != 0 || stderr != requireWarning("my-tool", "my-tool") || stdout != "replaced my-tool\n" {
		t.Fatalf("force add: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "add", "dash-tool", "--run", "-x", "--label", "Dash", "--no-require")
	if code != 0 || stderr != "" || stdout != "added dash-tool\n" {
		t.Fatalf("add dash-tool: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json after add: code = %d, stderr = %q", code, stderr)
	}
	list := parseListJSON(t, stdout)
	mine := sectionByID(t, list, "my-tool")
	if mine.Label != "New" || mine.Require != "my-tool" || len(mine.Steps) != 1 || mine.Steps[0] != "new command" {
		t.Fatalf("my-tool after replace = %+v", mine)
	}
	dash := sectionByID(t, list, "dash-tool")
	if dash.Label != "Dash" || dash.Require != "" || !dash.Available || len(dash.Steps) != 1 || dash.Steps[0] != "-x" {
		t.Fatalf("dash-tool = %+v", dash)
	}

	stdout, stderr, code = env.run(t, "remove", "my-tool")
	if code != 0 || stderr != "" || stdout != "removed my-tool\n" {
		t.Fatalf("remove: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	stdout, stderr, code = env.run(t, "list", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("list --json after remove: code = %d, stderr = %q", code, stderr)
	}
	assertNoSection(t, parseListJSON(t, stdout), "my-tool")

	stdout, stderr, code = env.run(t, "add", "brew", "--run", "x", "--force")
	if code != 2 || stdout != "" {
		t.Fatalf("add builtin: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContains(t, stderr, "built-in")
	assertContains(t, stderr, "edit built-ins in YAML")
	assertContains(t, stderr, "update-all init")

	stdout, stderr, code = env.run(t, "remove", "brew")
	if code != 2 || stdout != "" {
		t.Fatalf("remove builtin: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	assertContains(t, stderr, "built-in")
	assertContains(t, stderr, "cannot be removed")
	assertContains(t, stderr, "enabled: false")
	assertContains(t, stderr, "YAML")
}

func TestIntegrationInit(t *testing.T) {
	env := newIntegrationEnv(t)

	stdout, stderr, code := env.run(t, "init")
	if code != 0 || stderr != "" || stdout != "initialized "+env.configPath()+"\n" {
		t.Fatalf("init new: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	raw, err := os.ReadFile(env.configPath())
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

	stdout, stderr, code = env.run(t, "validate")
	if code != 0 || stderr != "" || stdout != "config ok: "+env.configPath()+"\n" {
		t.Fatalf("validate after init: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "init")
	if code != 0 || stderr != "" || stdout != "updated "+env.configPath()+"\n" {
		t.Fatalf("second init: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	for _, args := range [][]string{{"help", "init"}, {"init", "--help"}, {"init", "-h"}} {
		stdout, stderr, code = env.run(t, args...)
		if code != 0 || stderr != "" {
			t.Fatalf("%v: code = %d, stderr = %q", args, code, stderr)
		}
		assertContains(t, stdout, "Usage: update-all init")
	}
}

func TestIntegrationInitExistingConfig(t *testing.T) {
	env := newIntegrationEnv(t)
	env.writeConfig(t, `version: 1
disabled: [mas, brew]
sections:
  - id: my-tool
    steps:
      - run: my-tool update
`)

	stdout, stderr, code := env.run(t, "init")
	if code != 0 || stderr != "" {
		t.Fatalf("init existing: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	if !strings.HasPrefix(stdout, "updated "+env.configPath()+" (added: brew, ") ||
		!strings.HasSuffix(stdout, ", mas)\n") {
		t.Fatalf("init existing stdout = %q, want updated with added list", stdout)
	}
	assertNotContains(t, stdout, "my-tool")
	raw, err := os.ReadFile(env.configPath())
	if err != nil {
		t.Fatalf("read merged config: %v", err)
	}
	assertNotContains(t, string(raw), "disabled:")
	assertContains(t, string(raw), "id: my-tool")
	assertContains(t, string(raw), "run: my-tool update")

	stdout, stderr, code = env.run(t, "list", "--all", "--json")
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

	env.writeConfig(t, "version: 2\n")
	before, err := os.ReadFile(env.configPath())
	if err != nil {
		t.Fatalf("read invalid config: %v", err)
	}
	stdout, stderr, code = env.run(t, "init")
	if code != 2 || stdout != "" || !strings.Contains(stderr, "version must be 1") {
		t.Fatalf("init invalid config: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
	after, err := os.ReadFile(env.configPath())
	if err != nil {
		t.Fatalf("read invalid config after: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("failed init changed invalid config")
	}
}

func TestIntegrationRunJSONAndFlagsAfterPositional(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "npm", "")

	stdout, stderr, code := env.run(t, "run", "--json", "brew")
	if code != 0 || stderr != "" {
		t.Fatalf("run --json brew: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
	}
	events := parseRunEvents(t, stdout)
	if events[0].Type != "section_start" || events[0].ID != "brew" || events[0].Label != "brew" {
		t.Fatalf("first event = %+v, want section_start brew", events[0])
	}
	results := eventsByType(events, "section_result")
	if len(results) != 1 || results[0].ID != "brew" || results[0].Status != "ok" {
		t.Fatalf("section results = %+v, want brew ok", results)
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || !*summary.OK {
		t.Fatalf("summary ok = %v, want true", summary.OK)
	}
	assertJSONStrings(t, summary, "failed", []string{})
	assertJSONStrings(t, summary, "skipped", []string{})
	assertSummaryMetadata(t, summary, "v9.9.9", 1, false)

	stdout, stderr, code = env.run(t, "run", "brew", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("run brew --json: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
	}
	events = parseRunEvents(t, stdout)
	if events[0].Type != "section_start" || events[0].ID != "brew" {
		t.Fatalf("run brew --json first event = %+v, want section_start brew", events[0])
	}
	assertNotContains(t, stdout, "━━━")
}

func TestIntegrationRunFailureDiagnosticsTextAndJSON(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "failtool", "exit 3")
	env.writeConfig(t, `version: 1
sections:
  - id: failing
    require: failtool
    steps:
      - run: failtool first
      - run: failtool second
`)

	stdout, stderr, code := env.run(t, "run", "failing")
	if code != 1 || stderr != "" {
		t.Fatalf("run failing: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
	}
	assertContains(t, stdout, "update-all v9.9.9\n")
	assertContains(t, stdout, `✗ failing failed at step 1 "failtool first" (exit 3)`)
	assertNotContains(t, stdout, "exit status 3")
	assertContains(t, stdout, "ok 0  current 0  skipped 0  failed 1  elapsed ")
	assertContains(t, stdout, "Failed sections: failing")
	assertNotContains(t, stdout, "All sections passed")

	stdout, stderr, code = env.run(t, "run", "--json", "failing")
	if code != 1 || stderr != "" {
		t.Fatalf("run --json failing: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
	}
	events := parseRunEvents(t, stdout)
	results := eventsByType(events, "section_result")
	if len(results) != 1 || results[0].Status != "failed" {
		t.Fatalf("section results = %+v, want one failed result", results)
	}
	if results[0].ExitCode == nil || *results[0].ExitCode != 3 {
		t.Fatalf("section result exit_code = %v, want 3", results[0].ExitCode)
	}
	if results[0].FailedStep == nil || results[0].FailedStep.Index != 0 || results[0].FailedStep.Command != "failtool first" {
		t.Fatalf("section result failed_step = %+v, want index 0 failtool first", results[0].FailedStep)
	}
	summary := lastEvent(t, events, "summary")
	if summary.OK == nil || *summary.OK {
		t.Fatalf("summary ok = %v, want false", summary.OK)
	}
	assertJSONStrings(t, summary, "failed", []string{"failing"})
	assertJSONStrings(t, summary, "skipped", []string{})
	assertSummaryMetadata(t, summary, "v9.9.9", 1, false)
}

func TestIntegrationRunSelectionErrors(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")

	stdout, stderr, code := env.run(t, "run", "--json", "nope")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json nope: code = %d, stdout = %q", code, stdout)
	}
	got := parseCLIErrorJSON(t, stderr)
	if got.Code != "invalid_selection" || !strings.Contains(got.Message, "nope") {
		t.Fatalf("error = %+v, want invalid_selection mentioning nope", got)
	}
	if len(got.Details) != 1 || got.Details[0].ID != "nope" || got.Details[0].Code != "unknown_section" || got.Details[0].Message == "" {
		t.Fatalf("error details = %+v, want one unknown_section for nope", got.Details)
	}

	stdout, stderr, code = env.run(t, "run", "nope")
	if code != 2 || stdout != "" {
		t.Fatalf("run nope: code = %d, stdout = %q", code, stdout)
	}
	if want := "update-all: invalid section selection: nope: unknown section \"nope\"\n"; stderr != want {
		t.Fatalf("run nope stderr = %q, want %q", stderr, want)
	}
	if log := env.log(t); log != "" {
		t.Fatalf("selection error must run nothing, stub log:\n%s", log)
	}
}

func TestIntegrationRunSelectionErrorDetails(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.writeConfig(t, `version: 1
disabled:
  - mas
sections:
  - id: absent-tool
    require: absent-cmd
    steps:
      - run: absent-cmd update
`)

	stdout, stderr, code := env.run(t, "run", "--json", "absent-tool")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json absent-tool: code = %d, stdout = %q", code, stdout)
	}
	got := parseCLIErrorJSON(t, stderr)
	if got.Code != "invalid_selection" || len(got.Details) != 1 ||
		got.Details[0].ID != "absent-tool" || got.Details[0].Code != "unavailable_section" ||
		!strings.Contains(got.Details[0].Message, "missing command: absent-cmd") {
		t.Fatalf("unavailable error = %+v", got)
	}

	stdout, stderr, code = env.run(t, "run", "--json", "mas")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json mas: code = %d, stdout = %q", code, stdout)
	}
	got = parseCLIErrorJSON(t, stderr)
	if got.Code != "invalid_selection" || len(got.Details) != 1 ||
		got.Details[0].ID != "mas" || got.Details[0].Code != "disabled_section" {
		t.Fatalf("disabled error = %+v", got)
	}

	if otherID := otherPlatformSectionID(runtime.GOOS); otherID != "" {
		stdout, stderr, code = env.run(t, "run", "--json", otherID)
		if code != 2 || stdout != "" {
			t.Fatalf("run --json %s: code = %d, stdout = %q", otherID, code, stdout)
		}
		got = parseCLIErrorJSON(t, stderr)
		if got.Code != "invalid_selection" || len(got.Details) != 1 ||
			got.Details[0].ID != otherID || got.Details[0].Code != "platform_mismatch" ||
			!strings.Contains(got.Details[0].Message, otherPlatformName(runtime.GOOS)) ||
			!strings.Contains(got.Details[0].Message, runtime.GOOS) {
			t.Fatalf("platform error for %s = %+v", otherID, got)
		}
	}

	stdout, stderr, code = env.run(t, "run", "--json", "nope", "mas", "absent-tool", "brew")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json multiple errors: code = %d, stdout = %q", code, stdout)
	}
	got = parseCLIErrorJSON(t, stderr)
	wantIDs := []string{"nope", "mas", "absent-tool"}
	wantCodes := []string{"unknown_section", "disabled_section", "unavailable_section"}
	if got.Code != "invalid_selection" || len(got.Details) != len(wantIDs) {
		t.Fatalf("multiple errors = %+v, want %d details", got, len(wantIDs))
	}
	for i, detail := range got.Details {
		if detail.ID != wantIDs[i] || detail.Code != wantCodes[i] || detail.Message == "" {
			t.Fatalf("detail[%d] = %+v, want id=%q code=%q", i, detail, wantIDs[i], wantCodes[i])
		}
	}
	if log := env.log(t); log != "" {
		t.Fatalf("selection errors must run nothing, stub log:\n%s", log)
	}
}

func TestIntegrationRunInteractiveSectionError(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the linux release-upgrade section; skipped on non-linux platforms (e.g. darwin)")
	}
	env := newIntegrationEnv(t)
	env.installStub(t, "do-release-upgrade", "")

	stdout, stderr, code := env.run(t, "run", "release-upgrade")
	if code != 2 || stdout != "" {
		t.Fatalf("run release-upgrade: code = %d, stdout = %q", code, stdout)
	}
	assertContains(t, stderr, `section "release-upgrade" is interactive`)
	assertContains(t, stderr, "TUI")

	stdout, stderr, code = env.run(t, "run", "--json", "release-upgrade")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json release-upgrade: code = %d, stdout = %q", code, stdout)
	}
	got := parseCLIErrorJSON(t, stderr)
	if got.Code != "invalid_selection" || len(got.Details) != 1 ||
		got.Details[0].ID != "release-upgrade" || got.Details[0].Code != "interactive_section" {
		t.Fatalf("interactive error = %+v", got)
	}
	if log := env.log(t); log != "" {
		t.Fatalf("interactive section must not run, stub log:\n%s", log)
	}
}

func TestIntegrationRunSudoSkipText(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("requires the linux apt section; skipped on non-linux platforms (e.g. darwin)")
	}
	env := newIntegrationEnv(t)
	env.installStub(t, "apt", "")
	env.installSudoStub(t, 1)

	stdout, stderr, code := env.run(t, "run", "apt")
	if code != 0 || stderr != "" {
		t.Fatalf("run apt: code = %d, stderr = %q\nstdout:\n%s", code, stderr, stdout)
	}
	assertContains(t, stdout, "update-all v9.9.9\n")
	assertContains(t, stdout, "– apt skipped: needs sudo (no terminal)")
	assertContains(t, stdout, "ok 0  current 0  skipped 1  failed 0  elapsed ")
	assertContains(t, stdout, "No sections ran.")
	assertNotContains(t, stdout, "All sections passed")
	assertNotContains(t, stdout, "━━━ apt ━━━")
	log := env.log(t)
	assertContains(t, log, "sudo -n -v")
	assertNotContains(t, log, "sudo apt")
}

func TestIntegrationRunBadConfigJSON(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.writeConfig(t, "version: 2\n")

	stdout, stderr, code := env.run(t, "run", "--json", "brew")
	if code != 2 || stdout != "" {
		t.Fatalf("run --json bad config: code = %d, stdout = %q", code, stdout)
	}
	got := parseCLIErrorJSON(t, stderr)
	if got.Code != "config" || !strings.Contains(got.Message, "version must be 1") || !strings.Contains(got.Message, env.configPath()) {
		t.Fatalf("bad config error = %+v", got)
	}

	stdout, stderr, code = env.run(t, "run", "brew")
	wantErr := fmt.Sprintf("update-all: config %s: version must be 1\n", env.configPath())
	if code != 2 || stdout != "" || stderr != wantErr {
		t.Fatalf("run text bad config: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantErr)
	}
	if log := env.log(t); log != "" {
		t.Fatalf("bad config must run nothing, stub log:\n%s", log)
	}
}

func TestIntegrationPlainOmitsInteractive(t *testing.T) {
	env := newIntegrationEnv(t)
	env.installStub(t, "brew", "")
	env.installStub(t, "do-release-upgrade", "")
	env.installSudoStub(t, 0)

	stdout, _, code := env.run(t)
	if code != 0 {
		t.Fatalf("exit code = %d, want 0\nstdout:\n%s", code, stdout)
	}
	assertNotContains(t, stdout, "release-upgrade")
	if log := env.log(t); strings.Contains(log, "do-release-upgrade") {
		t.Fatalf("interactive section invoked in plain mode; log:\n%s", log)
	}
}

func TestIntegrationVersionCommands(t *testing.T) {
	env := newIntegrationEnv(t)
	for _, args := range [][]string{{"--version"}, {"-v"}, {"version"}} {
		stdout, stderr, code := env.run(t, args...)
		if code != 0 || stderr != "" || stdout != "update-all v9.9.9\n" {
			t.Fatalf("%v: code = %d, stdout = %q, stderr = %q", args, code, stdout, stderr)
		}
	}
}

func TestIntegrationValidateMissingAndExisting(t *testing.T) {
	env := newIntegrationEnv(t)

	stdout, stderr, code := env.run(t, "validate")
	wantText := "config ok: " + env.configPath() + " (no file; using built-in defaults)\n"
	if code != 0 || stderr != "" || stdout != wantText {
		t.Fatalf("validate missing: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantText)
	}
	stdout, stderr, code = env.run(t, "validate", "--json")
	wantJSON := fmt.Sprintf("{\"ok\":true,\"config\":%q,\"exists\":false}\n", env.configPath())
	if code != 0 || stderr != "" || stdout != wantJSON {
		t.Fatalf("validate --json missing: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantJSON)
	}

	env.writeConfig(t, "version: 1\n")
	stdout, stderr, code = env.run(t, "validate")
	wantText = "config ok: " + env.configPath() + "\n"
	if code != 0 || stderr != "" || stdout != wantText {
		t.Fatalf("validate existing: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantText)
	}
	stdout, stderr, code = env.run(t, "validate", "--json")
	wantJSON = fmt.Sprintf("{\"ok\":true,\"config\":%q,\"exists\":true}\n", env.configPath())
	if code != 0 || stderr != "" || stdout != wantJSON {
		t.Fatalf("validate --json existing: code = %d, stdout = %q, stderr = %q, want %q", code, stdout, stderr, wantJSON)
	}
}

func TestIntegrationAddUnavailableWarning(t *testing.T) {
	env := newIntegrationEnv(t)

	stdout, stderr, code := env.run(t, "add", "mytool", "--run", "mytool update")
	if code != 0 || stdout != "added mytool\n" || stderr != requireWarning("mytool", "mytool") {
		t.Fatalf("add missing require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	env.installStub(t, "mytool", "")
	stdout, stderr, code = env.run(t, "add", "found-tool", "--run", "found update", "--require", "mytool")
	if code != 0 || stdout != "added found-tool\n" || stderr != "" {
		t.Fatalf("add found require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "add", "no-req-tool", "--run", "no-req update", "--no-require")
	if code != 0 || stdout != "added no-req-tool\n" || stderr != "" {
		t.Fatalf("add --no-require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}

	stdout, stderr, code = env.run(t, "add", "no-req-tool", "--force", "--run", "no-req update", "--require", "missing-cmd")
	if code != 0 || stdout != "replaced no-req-tool\n" || stderr != requireWarning("missing-cmd", "no-req-tool") {
		t.Fatalf("replace with missing require: code = %d, stdout = %q, stderr = %q", code, stdout, stderr)
	}
}
