package updater

import (
	"context"
	"slices"
	"testing"
)

var builtinYAMLNonOSIDs = []string{
	"brew", "oh-my-zsh", "npm", "pnpm", "bun", "rustup", "opencode",
	"opencode-service", "claude", "pi", "copilot", "crush-providers",
	"codex", "cursor-agent", "antigravity-cli", "hermes-agent", "uv",
	"gh-extensions", "pipx", "cloudflared", "rclone", "arduino", "sdkman",
	"cargo-packages", "go-tools",
}

func ids(sections []Section) []string {
	got := make([]string, 0, len(sections))
	for _, sec := range sections {
		got = append(got, sec.ID)
	}
	return got
}

func TestBuiltinYAMLCanonicalOrder(t *testing.T) {
	tests := []struct {
		goos  string
		osIDs []string
	}{
		{goos: "linux", osIDs: []string{"apt", "release-upgrade"}},
		{goos: "darwin", osIDs: []string{"softwareupdate", "mas"}},
		{goos: "windows"},
	}

	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			want := append(slices.Clone(builtinYAMLNonOSIDs), tt.osIDs...)
			got := ids(allFor(tt.goos))
			if !slices.Equal(got, want) {
				t.Fatalf("allFor(%q) IDs = %q, want %q", tt.goos, got, want)
			}
		})
	}
}

func TestBuiltinYAMLOSFlag(t *testing.T) {
	doc := decodeBuiltinDoc()
	var got []string
	for _, spec := range doc.Sections {
		if spec.OS {
			got = append(got, spec.ID)
		}
	}
	want := []string{"apt", "release-upgrade", "softwareupdate", "mas"}
	if !slices.Equal(got, want) {
		t.Fatalf("OS-flagged builtin IDs = %q, want %q", got, want)
	}
}

func TestBuiltinOSSectionsByPlatform(t *testing.T) {
	newStubEnv(t)
	tests := []struct {
		goos string
		want []string
	}{
		{goos: "linux", want: []string{"apt", "release-upgrade"}},
		{goos: "darwin", want: []string{"softwareupdate", "mas"}},
		{goos: "windows"},
	}

	for _, tt := range tests {
		t.Run(tt.goos, func(t *testing.T) {
			got := ids(builtinOSSections(tt.goos))
			if !slices.Equal(got, tt.want) {
				t.Fatalf("builtinOSSections(%q) IDs = %q, want %q", tt.goos, got, tt.want)
			}
		})
	}
}

func TestBuiltinOSSectionsMetadata(t *testing.T) {
	newStubEnv(t)
	tests := []struct {
		goos        string
		id          string
		require     string
		sudo        bool
		interactive bool
	}{
		{goos: "linux", id: "apt", require: "apt", sudo: true},
		{goos: "linux", id: "release-upgrade", require: "do-release-upgrade", interactive: true},
		{goos: "darwin", id: "softwareupdate", require: "softwareupdate", sudo: true},
		{goos: "darwin", id: "mas", require: "mas"},
	}

	for _, tt := range tests {
		t.Run(tt.id, func(t *testing.T) {
			sec := sectionByID(t, builtinOSSections(tt.goos), tt.id)
			if sec.Label != tt.id {
				t.Fatalf("Label = %q, want %q", sec.Label, tt.id)
			}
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
			if (sec.Interactive != nil) != tt.interactive {
				t.Fatalf("Interactive != nil = %v, want %v", sec.Interactive != nil, tt.interactive)
			}
			if (sec.Run != nil) == tt.interactive {
				t.Fatalf("Run != nil = %v, want %v", sec.Run != nil, !tt.interactive)
			}
		})
	}
}

func TestBuiltinSpecialPlaceholdersResolve(t *testing.T) {
	newStubEnv(t)
	sections := allFor("linux")
	specials := []string{
		"oh-my-zsh", "opencode-service", "claude", "codex", "sdkman",
		"cargo-packages", "pnpm",
	}
	if len(specialSections) != len(specials) {
		t.Fatalf("len(specialSections) = %d, want %d", len(specialSections), len(specials))
	}
	for _, id := range specials {
		sec := sectionByID(t, sections, id)
		if sec.Run == nil {
			t.Fatalf("%s Run == nil", id)
		}
		if sec.Source != SourceBuiltin {
			t.Fatalf("%s Source = %q, want %q", id, sec.Source, SourceBuiltin)
		}
		if !slices.Equal(sec.Platform, []string{"linux", "darwin"}) {
			t.Fatalf("%s Platform = %q, want [linux darwin]", id, sec.Platform)
		}
		if sec.Sudo || sec.Editable || sec.EditBlock != "" {
			t.Fatalf("%s metadata Sudo=%v Editable=%v EditBlock=%q, want false/false/empty",
				id, sec.Sudo, sec.Editable, sec.EditBlock)
		}
		if id == "pnpm" {
			wantSteps := []string{"pnpm self-update", "pnpm update -g"}
			if sec.Require != "pnpm" || !slices.Equal(sec.Steps, wantSteps) {
				t.Fatalf("pnpm Steps=%q Require=%q, want %q and pnpm", sec.Steps, sec.Require, wantSteps)
			}
			continue
		}
		if len(sec.Steps) != 0 || sec.Require != "" {
			t.Fatalf("%s Steps=%q Require=%q, want empty", id, sec.Steps, sec.Require)
		}
	}
}

func TestBuiltinMetadata(t *testing.T) {
	newStubEnv(t)
	sections := allFor("linux")

	brew := sectionByID(t, sections, "brew")
	if brew.Source != SourceBuiltin || brew.Require != "brew" || brew.Label != "brew" {
		t.Fatalf("brew metadata = Source %q Require %q Label %q", brew.Source, brew.Require, brew.Label)
	}
	wantSteps := []string{"brew update", "brew upgrade", "brew cleanup"}
	if !slices.Equal(brew.Steps, wantSteps) {
		t.Fatalf("brew.Steps = %q, want %q", brew.Steps, wantSteps)
	}
	if brew.Sudo || brew.Editable || brew.EditBlock != "" {
		t.Fatalf("brew metadata Sudo=%v Editable=%v EditBlock=%q", brew.Sudo, brew.Editable, brew.EditBlock)
	}
	if brew.Available == nil {
		t.Fatal("brew.Available == nil")
	}
	if ok, reason := brew.Available(); ok || reason != "" {
		t.Fatalf("brew Available without stub = (%v, %q), want (false, \"\")", ok, reason)
	}

	apt := sectionByID(t, sections, "apt")
	if !apt.Sudo || !slices.Equal(apt.Platform, []string{"linux"}) {
		t.Fatalf("apt Sudo=%v Platform=%q, want true [linux]", apt.Sudo, apt.Platform)
	}

	allIDs := builtinAllIDs()
	for _, id := range builtinYAMLNonOSIDs {
		if _, ok := allIDs[id]; !ok {
			t.Fatalf("builtinAllIDs missing %q", id)
		}
	}
	for _, id := range []string{"apt", "release-upgrade", "softwareupdate", "mas"} {
		if _, ok := allIDs[id]; !ok {
			t.Fatalf("builtinAllIDs missing %q", id)
		}
	}
	if len(allIDs) != len(builtinYAMLNonOSIDs)+4 {
		t.Fatalf("len(builtinAllIDs) = %d, want %d", len(allIDs), len(builtinYAMLNonOSIDs)+4)
	}
	if _, ok := allIDs["not-a-builtin"]; ok {
		t.Fatal("builtinAllIDs contains not-a-builtin")
	}
}

func TestBuiltinSectionsMetadata(t *testing.T) {
	newStubEnv(t)
	sections := builtinSections()
	if len(sections) != len(builtinYAMLNonOSIDs) {
		t.Fatalf("len(builtinSections) = %d, want %d", len(sections), len(builtinYAMLNonOSIDs))
	}
	for _, sec := range sections {
		if sec.Source != SourceBuiltin {
			t.Fatalf("%s Source = %q, want %q", sec.ID, sec.Source, SourceBuiltin)
		}
		if sec.Editable || sec.EditBlock != "" {
			t.Fatalf("%s Editable=%v EditBlock=%q, want false/empty", sec.ID, sec.Editable, sec.EditBlock)
		}
		if !slices.Equal(sec.Platform, []string{"linux", "darwin"}) {
			t.Fatalf("%s Platform = %q, want [linux darwin]", sec.ID, sec.Platform)
		}
		if sec.Sudo {
			t.Fatalf("%s Sudo = true, want false", sec.ID)
		}
		if sec.Label != sec.ID {
			t.Fatalf("%s Label = %q, want %q", sec.ID, sec.Label, sec.ID)
		}
	}
}

func TestBuiltinBunStepsAndBestEffort(t *testing.T) {
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "bun")
	wantSteps := []string{"bun upgrade", "bun update -g"}
	if !slices.Equal(sec.Steps, wantSteps) {
		t.Fatalf("bun.Steps = %q, want %q", sec.Steps, wantSteps)
	}

	env.installStub(t, "bun", `if [ "$1" = upgrade ]; then exit 1; fi`)
	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	if !slices.Contains(lines, "warning: bun: exit status 1") {
		t.Fatalf("emitted lines = %q, want bun upgrade warning", lines)
	}
}

func TestBuiltinCloudflaredOKCode(t *testing.T) {
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "cloudflared")
	if !slices.Equal(sec.Steps, []string{"cloudflared update"}) {
		t.Fatalf("cloudflared.Steps = %q, want [cloudflared update]", sec.Steps)
	}

	env.installStub(t, "cloudflared", "exit 11")
	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() with exit 11 = %+v, want OK", res)
	}
}

func TestBuiltinCopilotMarketplaceBestEffort(t *testing.T) {
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "copilot")
	wantSteps := []string{
		"copilot update",
		"copilot plugin marketplace update",
		"copilot plugin update --all",
	}
	if !slices.Equal(sec.Steps, wantSteps) {
		t.Fatalf("copilot.Steps = %q, want %q", sec.Steps, wantSteps)
	}

	env.installStub(t, "copilot", `if [ "$1 $2" = "plugin marketplace" ]; then exit 1; fi`)
	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	if !slices.Contains(lines, "warning: copilot: exit status 1") {
		t.Fatalf("emitted lines = %q, want copilot marketplace warning", lines)
	}
}

func TestBuiltinCodexSpecialAvailability(t *testing.T) {
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "codex")
	if ok, reason := sec.Available(); ok || reason != "" {
		t.Fatalf("Available() without codex = (%v, %q), want (false, \"\")", ok, reason)
	}

	env.installStub(t, "codex", "")
	if ok, reason := sec.Available(); ok || reason != "package-manager install" {
		t.Fatalf("Available() with package-manager codex = (%v, %q), want (false, %q)",
			ok, reason, "package-manager install")
	}
}

func baseCustomSpec() SectionSpec {
	return SectionSpec{
		ID:      "my-tool",
		Require: "my-tool",
		Steps:   []StepSpec{{Run: "my-tool update"}},
	}
}

func TestBuildSpecSectionCustomAvailability(t *testing.T) {
	env := newStubEnv(t)
	spec := baseCustomSpec()

	custom := buildSpecSection(spec, SourceCustom, true)
	if custom.Available == nil {
		t.Fatal("custom.Available == nil")
	}
	if ok, reason := custom.Available(); ok || reason != "missing command: my-tool" {
		t.Fatalf("custom Available without stub = (%v, %q), want (false, %q)",
			ok, reason, "missing command: my-tool")
	}

	builtin := buildSpecSection(spec, SourceBuiltin, false)
	if builtin.Available == nil {
		t.Fatal("builtin.Available == nil")
	}
	if ok, reason := builtin.Available(); ok || reason != "" {
		t.Fatalf("builtin Available without stub = (%v, %q), want (false, \"\")", ok, reason)
	}

	env.installStub(t, "my-tool", "")
	if ok, reason := custom.Available(); !ok || reason != "" {
		t.Fatalf("custom Available with stub = (%v, %q), want (true, \"\")", ok, reason)
	}
	if ok, reason := builtin.Available(); !ok || reason != "" {
		t.Fatalf("builtin Available with stub = (%v, %q), want (true, \"\")", ok, reason)
	}
}

func TestBuildSpecSectionNoRequireAlwaysAvailable(t *testing.T) {
	spec := SectionSpec{ID: "always", Steps: []StepSpec{{Run: "true"}}}
	for _, source := range []Source{SourceBuiltin, SourceCustom} {
		sec := buildSpecSection(spec, source, true)
		if sec.Available != nil {
			t.Fatalf("%s Available != nil, want nil", source)
		}
	}
}

func TestBuildSpecSectionMetadata(t *testing.T) {
	spec := SectionSpec{
		ID:       "my-tool",
		Label:    "My Tool",
		Platform: []string{"darwin"},
		Require:  "tool",
		Sudo:     true,
		Steps:    []StepSpec{{Run: "tool one"}, {Run: "tool two"}},
	}
	sec := buildSpecSection(spec, SourceCustom, true)
	if sec.ID != "my-tool" || sec.Label != "My Tool" {
		t.Fatalf("ID/Label = %q/%q, want my-tool/My Tool", sec.ID, sec.Label)
	}
	if sec.Source != SourceCustom || sec.Require != "tool" || !sec.Sudo {
		t.Fatalf("metadata Source=%q Require=%q Sudo=%v", sec.Source, sec.Require, sec.Sudo)
	}
	if !slices.Equal(sec.Platform, []string{"darwin"}) {
		t.Fatalf("Platform = %q, want [darwin]", sec.Platform)
	}
	if !slices.Equal(sec.Steps, []string{"tool one", "tool two"}) {
		t.Fatalf("Steps = %q, want [tool one tool two]", sec.Steps)
	}
	if sec.Editable || sec.EditBlock != "sudo" {
		t.Fatalf("Editable=%v EditBlock=%q, want false/\"sudo\"", sec.Editable, sec.EditBlock)
	}

	bare := SectionSpec{ID: "bare", Steps: []StepSpec{{Run: "bare update"}}}
	got := buildSpecSection(bare, SourceBuiltin, false)
	if got.Label != "bare" {
		t.Fatalf("default Label = %q, want bare", got.Label)
	}
	if !slices.Equal(got.Platform, []string{"linux", "darwin"}) {
		t.Fatalf("default Platform = %q, want [linux darwin]", got.Platform)
	}
	if got.Editable || got.EditBlock != "" || got.Source != SourceBuiltin {
		t.Fatalf("builtin metadata Editable=%v EditBlock=%q Source=%q",
			got.Editable, got.EditBlock, got.Source)
	}
}

func TestBuildSpecSectionBuiltinNeverEditable(t *testing.T) {
	sec := buildSpecSection(baseCustomSpec(), SourceBuiltin, true)
	if sec.Editable || sec.EditBlock != "" {
		t.Fatalf("builtin Editable=%v EditBlock=%q, want false/empty", sec.Editable, sec.EditBlock)
	}
}

func TestBuildSpecSectionCustomEditable(t *testing.T) {
	tests := []struct {
		name     string
		mutate   func(*SectionSpec)
		editable bool
		block    string
	}{
		{name: "simple", mutate: func(*SectionSpec) {}, editable: true},
		{
			name:   "interactive",
			mutate: func(s *SectionSpec) { s.Interactive = true },
			block:  "interactive",
		},
		{
			name:   "sudo",
			mutate: func(s *SectionSpec) { s.Sudo = true },
			block:  "sudo",
		},
		{
			name: "multiple steps",
			mutate: func(s *SectionSpec) {
				s.Steps = append(s.Steps, StepSpec{Run: "my-tool clean"})
			},
			block: "multiple steps",
		},
		{
			name: "multiline command",
			mutate: func(s *SectionSpec) {
				s.Steps[0].Run = "my-tool update\nmy-tool clean"
			},
			block: "multiline command",
		},
		{
			name: "env",
			mutate: func(s *SectionSpec) {
				s.Steps[0].Env = map[string]string{"A": "1"}
			},
			block: "env",
		},
		{
			name: "ok_codes",
			mutate: func(s *SectionSpec) {
				s.Steps[0].OKCodes = []int{11}
			},
			block: "ok_codes",
		},
		{
			name: "ok_patterns",
			mutate: func(s *SectionSpec) {
				s.Steps[0].OKPatterns = []string{"current"}
			},
			block: "ok_patterns",
		},
		{
			name: "best_effort",
			mutate: func(s *SectionSpec) {
				s.Steps[0].BestEffort = true
			},
			block: "best_effort",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := baseCustomSpec()
			tt.mutate(&spec)
			sec := buildSpecSection(spec, SourceCustom, true)
			if sec.Editable != tt.editable || sec.EditBlock != tt.block {
				t.Fatalf("Editable=%v EditBlock=%q, want %v/%q",
					sec.Editable, sec.EditBlock, tt.editable, tt.block)
			}
			if got := editableReason(spec); got != tt.block {
				t.Fatalf("editableReason(spec) = %q, want %q", got, tt.block)
			}
		})
	}
}

func TestEditableReasonBlockerOrder(t *testing.T) {
	spec := SectionSpec{
		ID:          "x",
		Interactive: true,
		Sudo:        true,
		Steps: []StepSpec{{
			Run:        "a\nb",
			Env:        map[string]string{"A": "1"},
			OKCodes:    []int{1},
			OKPatterns: []string{"p"},
			BestEffort: true,
		}},
	}
	assertReason := func(want string) {
		t.Helper()
		if got := editableReason(spec); got != want {
			t.Fatalf("editableReason = %q, want %q", got, want)
		}
	}
	assertReason("interactive")
	spec.Interactive = false
	assertReason("sudo")
	spec.Sudo = false
	spec.Steps = append(spec.Steps, StepSpec{Run: "b"})
	assertReason("multiple steps")
	spec.Steps = spec.Steps[:1]
	assertReason("multiline command")
	spec.Steps[0].Run = "a"
	assertReason("env")
	spec.Steps[0].Env = nil
	assertReason("ok_codes")
	spec.Steps[0].OKCodes = nil
	assertReason("ok_patterns")
	spec.Steps[0].OKPatterns = nil
	assertReason("best_effort")
	spec.Steps[0].BestEffort = false
	assertReason("")
}

func TestBuildSpecSectionShellStepsAndEnv(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "my-tool", `printf '%s %s\n' "$ALPHA" "$BETA" >> "$STUB_LOG"`)
	spec := SectionSpec{
		ID: "my-tool",
		Steps: []StepSpec{{
			Run: "my-tool run",
			Env: map[string]string{"BETA": "b", "ALPHA": "a"},
		}},
	}
	sec := buildSpecSection(spec, SourceCustom, true)
	if !slices.Equal(sec.Steps, []string{"my-tool run"}) {
		t.Fatalf("Steps = %q, want [my-tool run]", sec.Steps)
	}

	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "my-tool run", "a b")
}

func TestEnvEntriesSorted(t *testing.T) {
	got := envEntries(map[string]string{"BETA": "b", "ALPHA": "a"})
	want := []string{"ALPHA=a", "BETA=b"}
	if !slices.Equal(got, want) {
		t.Fatalf("envEntries = %q, want %q", got, want)
	}
	if envEntries(nil) != nil {
		t.Fatal("envEntries(nil) != nil, want nil")
	}
}

func TestBuildSpecSectionInteractive(t *testing.T) {
	spec := SectionSpec{
		ID:          "interactive-tool",
		Interactive: true,
		Steps: []StepSpec{{
			Run: "tool interactive",
			Env: map[string]string{"B": "2", "A": "1"},
		}},
	}
	sec := buildSpecSection(spec, SourceCustom, true)
	if sec.Run != nil {
		t.Fatal("Run != nil, want nil for interactive section")
	}
	if sec.Interactive == nil {
		t.Fatal("Interactive == nil, want command constructor")
	}
	if !slices.Equal(sec.Steps, []string{"tool interactive"}) {
		t.Fatalf("Steps = %q, want [tool interactive]", sec.Steps)
	}
	if sec.Editable || sec.EditBlock != "interactive" {
		t.Fatalf("Editable=%v EditBlock=%q, want false/\"interactive\"", sec.Editable, sec.EditBlock)
	}

	cmd := sec.Interactive()
	if cmd == nil {
		t.Fatal("Interactive() = nil, want command")
	}
	if !slices.Equal(cmd.Args, []string{"/bin/sh", "-c", "tool interactive"}) {
		t.Fatalf("Interactive() Args = %q, want [/bin/sh -c tool interactive]", cmd.Args)
	}
	if len(cmd.Env) < 2 || !slices.Equal(cmd.Env[len(cmd.Env)-2:], []string{"A=1", "B=2"}) {
		t.Fatalf("Interactive() Env tail = %q, want [A=1 B=2]", cmd.Env)
	}
}

func TestBuildSpecSectionInteractiveWithoutEnv(t *testing.T) {
	spec := SectionSpec{
		ID:          "interactive-tool",
		Interactive: true,
		Steps:       []StepSpec{{Run: "tool interactive"}},
	}
	sec := buildSpecSection(spec, SourceCustom, true)
	if sec.Interactive == nil {
		t.Fatal("Interactive == nil")
	}
	cmd := sec.Interactive()
	if cmd.Env != nil {
		t.Fatalf("Interactive() Env = %q, want nil (inherit environment)", cmd.Env)
	}
}

func embeddedSpecByID(t *testing.T, id string) SectionSpec {
	t.Helper()
	for _, spec := range decodeBuiltinDoc().Sections {
		if spec.ID == id {
			return spec
		}
	}
	t.Fatalf("embedded spec %q not found", id)
	return SectionSpec{}
}

func TestEffectiveBuiltinSection(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	t.Run("no override uses embedded spec", func(t *testing.T) {
		embedded := embeddedSpecByID(t, "brew")
		sec := effectiveBuiltinSection(embedded, nil)
		if sec.Source != SourceBuiltin || sec.Editable || sec.EditBlock != "" ||
			sec.Require != "brew" ||
			!slices.Equal(sec.Steps, []string{"brew update", "brew upgrade", "brew cleanup"}) {
			t.Fatalf("brew section = Source %q Editable %v EditBlock %q Require %q Steps %q",
				sec.Source, sec.Editable, sec.EditBlock, sec.Require, sec.Steps)
		}
	})

	t.Run("toggle-only uses embedded spec", func(t *testing.T) {
		disabled := false
		embedded := embeddedSpecByID(t, "brew")
		override := SectionSpec{ID: "brew", Enabled: &disabled}
		sec := effectiveBuiltinSection(embedded, &override)
		if sec.Source != SourceBuiltin || sec.Editable || sec.EditBlock != "" ||
			sec.Require != "brew" ||
			!slices.Equal(sec.Steps, []string{"brew update", "brew upgrade", "brew cleanup"}) {
			t.Fatalf("brew toggle section = Source %q Editable %v EditBlock %q Require %q Steps %q",
				sec.Source, sec.Editable, sec.EditBlock, sec.Require, sec.Steps)
		}
	})

	t.Run("special reference resolves Go constructor", func(t *testing.T) {
		enabled := true
		embedded := embeddedSpecByID(t, "claude")
		override := SectionSpec{ID: "claude", Special: "claude", Enabled: &enabled}
		sec := effectiveBuiltinSection(embedded, &override)
		if sec.Source != SourceBuiltin || sec.Run == nil || sec.Interactive != nil ||
			!slices.Equal(sec.Platform, []string{"linux", "darwin"}) ||
			len(sec.Steps) != 0 || sec.Require != "" || sec.Sudo ||
			sec.Editable || sec.EditBlock != "" {
			t.Fatalf("claude special section = Source %q Run nil %v Interactive %v Platform %q Steps %q Require %q Sudo %v Editable %v EditBlock %q",
				sec.Source, sec.Run == nil, sec.Interactive != nil, sec.Platform,
				sec.Steps, sec.Require, sec.Sudo, sec.Editable, sec.EditBlock)
		}
	})

	t.Run("declarative override replaces special", func(t *testing.T) {
		embedded := embeddedSpecByID(t, "claude")
		override := SectionSpec{
			ID:      "claude",
			Require: "claude",
			Steps:   []StepSpec{{Run: "claude custom update"}},
		}
		sec := effectiveBuiltinSection(embedded, &override)
		if sec.Source != SourceBuiltin || sec.Run == nil || sec.Interactive != nil ||
			sec.Require != "claude" || sec.Label != "claude" ||
			!slices.Equal(sec.Steps, []string{"claude custom update"}) ||
			!slices.Equal(sec.Platform, []string{"linux", "darwin"}) ||
			sec.Sudo || sec.Editable || sec.EditBlock != "" {
			t.Fatalf("claude override = Source %q Run nil %v Interactive %v Require %q Label %q Steps %q Platform %q Sudo %v Editable %v EditBlock %q",
				sec.Source, sec.Run == nil, sec.Interactive != nil, sec.Require, sec.Label,
				sec.Steps, sec.Platform, sec.Sudo, sec.Editable, sec.EditBlock)
		}
	})

	t.Run("declarative override inherits OS embedded platform", func(t *testing.T) {
		embedded := embeddedSpecByID(t, "mas")
		override := SectionSpec{ID: "mas", Steps: []StepSpec{{Run: "mas custom"}}}
		sec := effectiveBuiltinSection(embedded, &override)
		if !slices.Equal(sec.Platform, []string{"darwin"}) {
			t.Fatalf("mas override Platform = %q, want [darwin]", sec.Platform)
		}
	})

	t.Run("declarative override explicit platform wins", func(t *testing.T) {
		embedded := embeddedSpecByID(t, "apt")
		override := SectionSpec{
			ID:       "apt",
			Platform: []string{"darwin"},
			Steps:    []StepSpec{{Run: "apt custom"}},
		}
		sec := effectiveBuiltinSection(embedded, &override)
		if !slices.Equal(sec.Platform, []string{"darwin"}) {
			t.Fatalf("apt override Platform = %q, want [darwin]", sec.Platform)
		}
	})
}
