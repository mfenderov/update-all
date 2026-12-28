package updater

import (
	"context"
	"slices"
	"testing"
)

var nonOSSectionIDs = []string{
	"brew", "oh-my-zsh", "npm", "pnpm", "bun", "rustup", "opencode",
	"opencode-service", "claude", "pi", "copilot", "crush-providers",
	"codex", "cursor-agent", "antigravity-cli", "hermes-agent", "uv",
	"gh-extensions", "pipx", "cloudflared", "rclone", "arduino", "sdkman",
	"cargo-packages", "go-tools",
}

func TestCanonicalOrderLinux(t *testing.T) {
	want := append(slices.Clone(nonOSSectionIDs), "apt", "release-upgrade")
	assertSectionIDs(t, "linux", want)
}

func TestCanonicalOrderDarwin(t *testing.T) {
	want := append(slices.Clone(nonOSSectionIDs), "softwareupdate", "mas")
	assertSectionIDs(t, "darwin", want)
}

func TestOtherOSHasNoOSSections(t *testing.T) {
	assertSectionIDs(t, "windows", slices.Clone(nonOSSectionIDs))
}

func assertSectionIDs(t *testing.T, goos string, want []string) {
	t.Helper()
	got := make([]string, 0, len(want))
	for _, sec := range allFor(goos) {
		got = append(got, sec.ID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("allFor(%q) IDs = %q, want %q", goos, got, want)
	}
}

func TestOSSectionsUnavailableWithoutStubs(t *testing.T) {
	tests := []struct {
		goos string
		id   string
	}{
		{goos: "linux", id: "apt"},
		{goos: "linux", id: "release-upgrade"},
		{goos: "darwin", id: "softwareupdate"},
		{goos: "darwin", id: "mas"},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			newStubEnv(t)
			sec := sectionByID(t, allFor(tt.goos), tt.id)
			if sec.Label != tt.id {
				t.Fatalf("Label = %q, want %q", sec.Label, tt.id)
			}
			if ok, reason := sec.Available(); ok || reason != "" {
				t.Fatalf("Available() without stub = (%v, %q), want (false, %q)", ok, reason, "")
			}
		})
	}
}

func TestAptRunsAllSteps(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "sudo", "")
	env.installStub(t, "apt", "")
	sec := sectionByID(t, allFor("linux"), "apt")

	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with apt = (%v, %q), want (true, %q)", ok, reason, "")
	}
	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath,
		"sudo apt update",
		"sudo apt full-upgrade -y",
		"sudo apt autoremove -y",
	)
}

func TestAptPartialFailureStillAttemptsAllSteps(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "sudo", `if [ "$1 $2" = "apt update" ]; then exit 1; fi`)
	env.installStub(t, "apt", "")
	sec := sectionByID(t, allFor("linux"), "apt")

	res := sec.Run(context.Background(), func(string) {})
	if res.Status != StatusFailed || res.Note != "exit status 1" {
		t.Fatalf("Run() = %+v, want Failed with exit status 1", res)
	}
	if res.Failure == nil || res.Failure.StepIndex != 0 || res.Failure.Command != "sudo apt update" {
		t.Fatalf("Failure = %+v, want step 0 sudo apt update", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
		t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
	}
	assertLog(t, env.logPath,
		"sudo apt update",
		"sudo apt full-upgrade -y",
		"sudo apt autoremove -y",
	)
}

func TestSoftwareUpdateAndMas(t *testing.T) {
	t.Run("softwareupdate", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "")
		env.installStub(t, "softwareupdate", "")
		sec := sectionByID(t, allFor("darwin"), "softwareupdate")

		if ok, reason := sec.Available(); !ok || reason != "" {
			t.Fatalf("Available() with softwareupdate = (%v, %q), want (true, %q)", ok, reason, "")
		}
		res := sec.Run(context.Background(), func(string) {})
		if res != (Result{Status: StatusOK}) {
			t.Fatalf("Run() = %+v, want OK", res)
		}
		assertLog(t, env.logPath, "sudo softwareupdate -i -a")
	})

	t.Run("mas", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "mas", "")
		sec := sectionByID(t, allFor("darwin"), "mas")

		if ok, reason := sec.Available(); !ok || reason != "" {
			t.Fatalf("Available() with mas = (%v, %q), want (true, %q)", ok, reason, "")
		}
		res := sec.Run(context.Background(), func(string) {})
		if res != (Result{Status: StatusOK}) {
			t.Fatalf("Run() = %+v, want OK", res)
		}
		assertLog(t, env.logPath, "mas upgrade")
	})
}

func TestReleaseUpgradeIsInteractive(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "do-release-upgrade", "")
	sec := sectionByID(t, allFor("linux"), "release-upgrade")

	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with stub = (%v, %q), want (true, %q)", ok, reason, "")
	}
	if sec.Run != nil {
		t.Fatal("Run != nil, want nil for release-upgrade")
	}
	if sec.Interactive == nil {
		t.Fatal("Interactive == nil, want command")
	}
	cmd := sec.Interactive()
	if cmd == nil {
		t.Fatal("Interactive() = nil, want command")
	}
	wantArgs := []string{"/bin/sh", "-c", "do-release-upgrade"}
	if !slices.Equal(cmd.Args, wantArgs) {
		t.Fatalf("Interactive() args = %q, want %q", cmd.Args, wantArgs)
	}
	if DefaultSelected(sec) {
		t.Fatal("DefaultSelected(release-upgrade) = true, want false")
	}
}

func TestOSSectionsMetadata(t *testing.T) {
	tests := []struct {
		goos    string
		id      string
		require string
		sudo    bool
	}{
		{goos: "linux", id: "apt", require: "apt", sudo: true},
		{goos: "linux", id: "release-upgrade", require: "do-release-upgrade", sudo: false},
		{goos: "darwin", id: "softwareupdate", require: "softwareupdate", sudo: true},
		{goos: "darwin", id: "mas", require: "mas", sudo: false},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			sec := sectionByID(t, allFor(tt.goos), tt.id)
			if sec.Source != SourceBuiltin {
				t.Fatalf("Source = %q, want %q", sec.Source, SourceBuiltin)
			}
			if !slices.Equal(sec.Platform, []string{tt.goos}) {
				t.Fatalf("Platform = %q, want [%q]", sec.Platform, tt.goos)
			}
			if sec.Require != tt.require {
				t.Fatalf("Require = %q, want %q", sec.Require, tt.require)
			}
			if sec.Sudo != tt.sudo {
				t.Fatalf("Sudo = %v, want %v", sec.Sudo, tt.sudo)
			}
			if sec.Editable {
				t.Fatal("Editable = true, want false")
			}
		})
	}
}

func TestRequiresSudo(t *testing.T) {
	apt := sectionByID(t, allFor("linux"), "apt")
	releaseUpgrade := sectionByID(t, allFor("linux"), "release-upgrade")
	softwareUpdate := sectionByID(t, allFor("darwin"), "softwareupdate")
	mas := sectionByID(t, allFor("darwin"), "mas")
	brew := sectionByID(t, allFor("linux"), "brew")
	fakeAptNoSudo := Section{ID: "apt", Sudo: false}
	customSudo := Section{ID: "custom", Sudo: true}

	tests := []struct {
		name     string
		sections []Section
		want     bool
	}{
		{name: "apt", sections: []Section{apt}, want: true},
		{name: "softwareupdate", sections: []Section{softwareUpdate}, want: true},
		{name: "mas and brew", sections: []Section{mas, brew}, want: false},
		{name: "release-upgrade", sections: []Section{releaseUpgrade}, want: false},
		{name: "fake apt without sudo", sections: []Section{fakeAptNoSudo}, want: false},
		{name: "custom with sudo", sections: []Section{customSudo}, want: true},
		{name: "none", sections: nil, want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := RequiresSudo(tt.sections); got != tt.want {
				t.Fatalf("RequiresSudo() = %v, want %v", got, tt.want)
			}
		})
	}
}
