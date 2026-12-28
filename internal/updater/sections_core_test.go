package updater

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCoreSimpleSections(t *testing.T) {
	tests := []struct {
		id       string
		commands []string
	}{
		{
			id:       "brew",
			commands: []string{"brew update", "brew upgrade", "brew cleanup"},
		},
		{
			id:       "npm",
			commands: []string{"npm install -g npm", "npm update -g"},
		},
		{
			id:       "pnpm",
			commands: []string{"pnpm self-update", "pnpm update -g"},
		},
		{
			id:       "bun",
			commands: []string{"bun upgrade", "bun update -g"},
		},
		{
			id:       "rustup",
			commands: []string{"rustup update"},
		},
		{
			id:       "opencode",
			commands: []string{"opencode update", "opencode plugin update"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			env := newStubEnv(t)
			sec := sectionByID(t, allFor("linux"), tt.id)
			if sec.Label != tt.id {
				t.Fatalf("Label = %q, want %q", sec.Label, tt.id)
			}

			if ok, reason := sec.Available(); ok || reason != "" {
				t.Fatalf("Available() without stub = (%v, %q), want (false, %q)", ok, reason, "")
			}

			env.installStub(t, tt.id, "")
			if ok, reason := sec.Available(); !ok || reason != "" {
				t.Fatalf("Available() with stub = (%v, %q), want (true, %q)", ok, reason, "")
			}

			var lines []string
			res := sec.Run(context.Background(), func(line string) {
				lines = append(lines, line)
			})
			if res != (Result{Status: StatusOK}) {
				t.Fatalf("Run() = %+v, want OK with empty note", res)
			}
			if len(lines) != 0 {
				t.Fatalf("emitted lines = %q, want none", lines)
			}
			assertLog(t, env.logPath, tt.commands...)
		})
	}
}

func TestBunUpgradeFailureOnlyWarns(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "bun", `if [ "$1" = upgrade ]; then exit 1; fi`)
	sec := sectionByID(t, allFor("linux"), "bun")

	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK with empty note", res)
	}
	if !slices.Contains(lines, "warning: bun: exit status 1") {
		t.Fatalf("emitted lines = %q, want bun upgrade warning", lines)
	}
	assertLog(t, env.logPath, "bun upgrade", "bun update -g")
}

func TestBunGlobalUpdateFailureFailsSection(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "bun", `if [ "$1" = update ]; then exit 1; fi`)
	sec := sectionByID(t, allFor("linux"), "bun")

	res := sec.Run(context.Background(), func(string) {})
	if res.Status != StatusFailed || res.Note != "exit status 1" {
		t.Fatalf("Run() = %+v, want Failed with exit status 1", res)
	}
	if res.Failure == nil || res.Failure.StepIndex != 1 || res.Failure.Command != "bun update -g" {
		t.Fatalf("Failure = %+v, want step 1 bun update -g", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
		t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
	}
	assertLog(t, env.logPath, "bun upgrade", "bun update -g")
}

func TestOhMyZshAvailability(t *testing.T) {
	t.Setenv("ZSH", "")
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "oh-my-zsh")

	if ok, reason := sec.Available(); ok || reason != "" {
		t.Fatalf("Available() without script = (%v, %q), want (false, %q)", ok, reason, "")
	}

	mustWriteOhMyZshScript(t, filepath.Join(env.homeDir, ".oh-my-zsh"), "echo home-marker\n")
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with HOME script = (%v, %q), want (true, %q)", ok, reason, "")
	}

	custom := filepath.Join(t.TempDir(), "custom-omz")
	t.Setenv("ZSH", custom)
	if ok, _ := sec.Available(); ok {
		t.Fatal("Available() with ZSH override = true, want false")
	}
	mustWriteOhMyZshScript(t, custom, "echo custom-marker\n")
	if ok, _ := sec.Available(); !ok {
		t.Fatal("Available() with ZSH override script = false, want true")
	}
}

func TestOhMyZshRunsUpgradeAndGitPlugins(t *testing.T) {
	t.Setenv("ZSH", "")
	env := newStubEnv(t)
	root := filepath.Join(env.homeDir, ".oh-my-zsh")
	mustWriteOhMyZshScript(t, root, "echo upgrade-marker\n")
	plugins := filepath.Join(root, "custom", "plugins")
	gitPlugin := filepath.Join(plugins, "zeta")
	mustMkdirAll(t, filepath.Join(gitPlugin, ".git"))
	mustMkdirAll(t, filepath.Join(plugins, "alpha"))
	env.installStub(t, "zsh", `/bin/sh "$1"`)
	env.installStub(t, "git", "")

	sec := sectionByID(t, allFor("linux"), "oh-my-zsh")
	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	if !slices.Contains(lines, "upgrade-marker") {
		t.Fatalf("emitted lines = %q, want upgrade-marker from upgrade.sh", lines)
	}
	assertLog(t, env.logPath,
		"zsh "+filepath.Join(root, "tools", "upgrade.sh"),
		"git -C "+gitPlugin+" pull --ff-only",
	)
}

func TestOhMyZshPluginFailureStillRunsLaterPlugins(t *testing.T) {
	t.Setenv("ZSH", "")
	env := newStubEnv(t)
	root := filepath.Join(env.homeDir, ".oh-my-zsh")
	mustWriteOhMyZshScript(t, root, "echo upgrade-marker\n")
	plugins := filepath.Join(root, "custom", "plugins")
	first := filepath.Join(plugins, "alpha")
	second := filepath.Join(plugins, "beta")
	mustMkdirAll(t, filepath.Join(first, ".git"))
	mustMkdirAll(t, filepath.Join(second, ".git"))
	env.installStub(t, "zsh", `/bin/sh "$1"`)
	env.installStub(t, "git", `case "$2" in *alpha*) exit 1 ;; esac`)

	sec := sectionByID(t, allFor("linux"), "oh-my-zsh")
	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res.Status != StatusFailed || res.Note != "exit status 1" {
		t.Fatalf("Run() = %+v, want Failed with exit status 1", res)
	}
	wantCommand := "git -C " + first + " pull --ff-only"
	if res.Failure == nil || res.Failure.StepIndex != 1 || res.Failure.Command != wantCommand {
		t.Fatalf("Failure = %+v, want step 1 %q", res.Failure, wantCommand)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
		t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
	}
	if !slices.Contains(lines, "upgrade-marker") {
		t.Fatalf("emitted lines = %q, want upgrade-marker", lines)
	}
	assertLog(t, env.logPath,
		"zsh "+filepath.Join(root, "tools", "upgrade.sh"),
		"git -C "+first+" pull --ff-only",
		"git -C "+second+" pull --ff-only",
	)
}

func TestOpenCodeServiceAvailabilityAndRun(t *testing.T) {
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "opencode-service")

	t.Setenv("OPENCODE_TERMINAL", "1")
	if ok, reason := sec.Available(); ok || reason != "inside opencode terminal" {
		t.Fatalf("Available() with OPENCODE_TERMINAL=1 = (%v, %q), want (false, %q)",
			ok, reason, "inside opencode terminal")
	}

	t.Setenv("OPENCODE_TERMINAL", "")
	if ok, reason := sec.Available(); ok || reason != "" {
		t.Fatalf("Available() without opencode = (%v, %q), want (false, %q)", ok, reason, "")
	}

	env.installStub(t, "opencode", "")
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with opencode = (%v, %q), want (true, %q)", ok, reason, "")
	}

	t.Setenv("OPENCODE_TERMINAL", "1")
	if ok, reason := sec.Available(); ok || reason != "inside opencode terminal" {
		t.Fatalf("Available() with opencode and OPENCODE_TERMINAL=1 = (%v, %q), want (false, %q)",
			ok, reason, "inside opencode terminal")
	}
	t.Setenv("OPENCODE_TERMINAL", "")

	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "opencode service restart")
}

func TestAllIncludesCoreOrderPrefix(t *testing.T) {
	want := []string{
		"brew",
		"oh-my-zsh",
		"npm",
		"pnpm",
		"bun",
		"rustup",
		"opencode",
		"opencode-service",
	}
	sections := allFor("linux")
	if len(sections) < len(want) {
		t.Fatalf("allFor(\"linux\") has %d sections, want at least %d", len(sections), len(want))
	}
	for i, id := range want {
		if sections[i].ID != id {
			t.Fatalf("allFor(\"linux\")[%d].ID = %q, want %q", i, sections[i].ID, id)
		}
	}
}

func mustWriteOhMyZshScript(t *testing.T, root, body string) {
	t.Helper()
	dir := filepath.Join(root, "tools")
	mustMkdirAll(t, dir)
	path := filepath.Join(dir, "upgrade.sh")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatalf("write upgrade script %s: %v", path, err)
	}
}

func mustMkdirAll(t *testing.T, path string) {
	t.Helper()
	if err := os.MkdirAll(path, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", path, err)
	}
}
