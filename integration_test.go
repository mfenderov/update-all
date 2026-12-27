package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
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
// dir, HOME is a temp dir, TERM=dumb (plain mode). Ambient SDKMAN_DIR, ZSH,
// and OPENCODE_TERMINAL are cleared by omission from the child env.
type integrationEnv struct {
	binDir  string
	homeDir string
	logPath string
}

func newIntegrationEnv(t *testing.T) *integrationEnv {
	t.Helper()
	root := t.TempDir()
	env := &integrationEnv{
		binDir:  filepath.Join(root, "bin"),
		homeDir: filepath.Join(root, "home"),
		logPath: filepath.Join(root, "stub.log"),
	}
	for _, dir := range []string{env.binDir, env.homeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	if err := os.WriteFile(env.logPath, nil, 0o644); err != nil {
		t.Fatalf("create stub log: %v", err)
	}
	return env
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
	assertContains(t, log, "brew update")
	assertNotContains(t, log, "sudo apt")
	assertNotContains(t, stdout, "━━━ apt ━━━")
}

func TestIntegrationArgsRejected(t *testing.T) {
	env := newIntegrationEnv(t)
	stdout, stderr, code := env.run(t, "--help")
	if code != 2 {
		t.Fatalf("exit code = %d, want 2", code)
	}
	if stderr != "update-all takes no arguments\n" {
		t.Fatalf("stderr = %q, want %q", stderr, "update-all takes no arguments\n")
	}
	if stdout != "" {
		t.Fatalf("stdout = %q, want empty", stdout)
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
