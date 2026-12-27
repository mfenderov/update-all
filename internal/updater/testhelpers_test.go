package updater

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// stubEnv is an isolated test environment: HOME is a temp dir, PATH contains
// only binDir, and stubs append their invocations to STUB_LOG.
type stubEnv struct {
	binDir  string
	logPath string
	homeDir string
}

func newStubEnv(t *testing.T) *stubEnv {
	t.Helper()
	root := t.TempDir()
	env := &stubEnv{
		binDir:  filepath.Join(root, "bin"),
		logPath: filepath.Join(root, "stub.log"),
		homeDir: filepath.Join(root, "home"),
	}
	for _, dir := range []string{env.binDir, env.homeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", dir, err)
		}
	}
	t.Setenv("HOME", env.homeDir)
	t.Setenv("STUB_LOG", env.logPath)
	t.Setenv("PATH", env.binDir)
	return env
}

const stubLogScript = `printf '%s' "${0##*/}" >> "$STUB_LOG"
for __arg in "$@"; do
	printf ' %s' "$__arg" >> "$STUB_LOG"
done
printf '\n' >> "$STUB_LOG"
`

// installStub writes an executable shell stub named name into binDir. Every
// invocation logs "name args" to $STUB_LOG before body runs; an empty body
// exits 0.
func (e *stubEnv) installStub(t *testing.T, name, body string) {
	t.Helper()
	script := "#!/bin/sh\n" + stubLogScript
	if body != "" {
		script += body + "\n"
	}
	path := filepath.Join(e.binDir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", name, err)
	}
}

func readStubLog(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		t.Fatalf("read stub log %s: %v", path, err)
	}
	text := strings.TrimSuffix(string(data), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// assertLog asserts that the stub log at path has exactly the want lines.
func assertLog(t *testing.T, path string, want ...string) {
	t.Helper()
	got := readStubLog(t, path)
	if !slices.Equal(got, want) {
		t.Fatalf("stub log = %q, want %q", got, want)
	}
}

// sectionByID returns the section with id from sections or fails the test.
func sectionByID(t *testing.T, sections []Section, id string) Section {
	t.Helper()
	for _, sec := range sections {
		if sec.ID == id {
			return sec
		}
	}
	t.Fatalf("section %q not found", id)
	return Section{}
}
