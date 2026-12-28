package updater

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestIsCorepackPnpmPath(t *testing.T) {
	tests := []struct {
		path string
		want bool
	}{
		{path: "/home/user/.cache/node/corepack/v1/pnpm/9.0.0/bin/pnpm", want: true},
		{path: "/usr/local/CorePack/shims/pnpm", want: true},
		{path: "/usr/local/bin/pnpm", want: false},
		{path: "/usr/bin/pnpm", want: false},
		{path: "", want: false},
	}
	for _, tt := range tests {
		if got := isCorepackPnpmPath(tt.path); got != tt.want {
			t.Errorf("isCorepackPnpmPath(%q) = %v, want %v", tt.path, got, tt.want)
		}
	}
}

func TestPnpmStandaloneRunsBothSteps(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "pnpm", "")
	sec := sectionByID(t, allFor("linux"), "pnpm")

	wantSteps := []string{"pnpm self-update", "pnpm update -g"}
	if sec.Source != SourceBuiltin || sec.Require != "pnpm" || sec.Label != "pnpm" {
		t.Fatalf("pnpm metadata = Source %q Require %q Label %q", sec.Source, sec.Require, sec.Label)
	}
	if !slices.Equal(sec.Steps, wantSteps) {
		t.Fatalf("pnpm.Steps = %q, want %q", sec.Steps, wantSteps)
	}
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with stub = (%v, %q), want (true, %q)", ok, reason, "")
	}

	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, wantSteps...)

	entries, err := catalogFor("linux", filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	entry := entryByID(t, entries, "pnpm")
	if !entry.Available || !slices.Equal(entry.Section.Steps, wantSteps) {
		t.Fatalf("catalog pnpm entry = Available %v Steps %q, want true %q",
			entry.Available, entry.Section.Steps, wantSteps)
	}
}

func TestPnpmCorepackSymlinkSkipsSelfUpdate(t *testing.T) {
	env := newStubEnv(t)
	corepackDir := filepath.Join(env.homeDir, "CorePack", "v1", "pnpm")
	mustMkdirAll(t, corepackDir)
	target := installStubInDir(t, corepackDir, "pnpm", "")
	if err := os.Symlink(target, filepath.Join(env.binDir, "pnpm")); err != nil {
		t.Fatalf("symlink pnpm: %v", err)
	}
	sec := sectionByID(t, allFor("linux"), "pnpm")

	wantSteps := []string{"pnpm update -g"}
	if !slices.Equal(sec.Steps, wantSteps) {
		t.Fatalf("pnpm.Steps = %q, want %q", sec.Steps, wantSteps)
	}
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with corepack symlink = (%v, %q), want (true, %q)", ok, reason, "")
	}

	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "pnpm update -g")

	entries, err := catalogFor("linux", filepath.Join(t.TempDir(), "config.yaml"))
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	entry := entryByID(t, entries, "pnpm")
	if !entry.Available || !slices.Equal(entry.Section.Steps, wantSteps) {
		t.Fatalf("catalog pnpm entry = Available %v Steps %q, want true %q",
			entry.Available, entry.Section.Steps, wantSteps)
	}
}

func TestPnpmCorepackRawPathSkipsSelfUpdate(t *testing.T) {
	env := newStubEnv(t)
	corepackBin := filepath.Join(t.TempDir(), "CoRePack-bin")
	mustMkdirAll(t, corepackBin)
	installStubInDir(t, corepackBin, "pnpm", "")
	t.Setenv("PATH", corepackBin)
	sec := sectionByID(t, allFor("linux"), "pnpm")

	wantSteps := []string{"pnpm update -g"}
	if !slices.Equal(sec.Steps, wantSteps) {
		t.Fatalf("pnpm.Steps = %q, want %q", sec.Steps, wantSteps)
	}
	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "pnpm update -g")
}
