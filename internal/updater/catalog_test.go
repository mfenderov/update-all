package updater

import (
	"context"
	"slices"
	"testing"
)

func entryByID(t *testing.T, entries []ListEntry, id string) ListEntry {
	t.Helper()
	for _, entry := range entries {
		if entry.Section.ID == id {
			return entry
		}
	}
	t.Fatalf("list entry %q not found", id)
	return ListEntry{}
}

func idsWithout(ids []string, remove string) []string {
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != remove {
			out = append(out, id)
		}
	}
	return out
}

func TestCatalogOrderAndStatuses(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	for _, name := range []string{"brew", "apt", "zeta-cmd", "softwareupdate", "mas"} {
		env.installStub(t, name, "")
	}

	path := writeConfigFile(t, `version: 1
disabled: [mas, brew]
sections:
  - id: zeta
    platform: [linux, darwin]
    require: zeta-cmd
    steps:
      - run: zeta update
  - id: darwin-only
    platform: [darwin]
    require: darwin-cmd
    steps:
      - run: darwin-only update
`)

	t.Run("linux catalog", func(t *testing.T) {
		entries, err := catalogFor("linux", path)
		if err != nil {
			t.Fatalf("catalogFor() error = %v", err)
		}
		wantIDs := append(slices.Clone(builtinYAMLNonOSIDs),
			"zeta", "darwin-only", "apt", "release-upgrade", "softwareupdate", "mas")
		gotIDs := make([]string, 0, len(entries))
		for _, entry := range entries {
			gotIDs = append(gotIDs, entry.Section.ID)
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("catalog IDs = %q, want %q", gotIDs, wantIDs)
		}

		brew := entryByID(t, entries, "brew")
		if !brew.Disabled || brew.OtherPlatform || brew.Available || brew.Reason != "disabled" {
			t.Fatalf("brew entry = %+v, want disabled with reason disabled", brew)
		}

		zeta := entryByID(t, entries, "zeta")
		if zeta.Disabled || zeta.OtherPlatform || !zeta.Available || zeta.Reason != "" {
			t.Fatalf("zeta entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				zeta.Disabled, zeta.OtherPlatform, zeta.Available, zeta.Reason)
		}
		if zeta.Section.Source != SourceCustom || zeta.Section.Require != "zeta-cmd" ||
			!slices.Equal(zeta.Section.Steps, []string{"zeta update"}) {
			t.Fatalf("zeta Section metadata = Source %q Require %q Steps %q",
				zeta.Section.Source, zeta.Section.Require, zeta.Section.Steps)
		}

		darwinOnly := entryByID(t, entries, "darwin-only")
		if darwinOnly.Disabled || !darwinOnly.OtherPlatform || darwinOnly.Available ||
			darwinOnly.Reason != "platform [darwin] does not include linux" {
			t.Fatalf("darwin-only entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				darwinOnly.Disabled, darwinOnly.OtherPlatform, darwinOnly.Available, darwinOnly.Reason)
		}

		apt := entryByID(t, entries, "apt")
		if apt.Disabled || apt.OtherPlatform || !apt.Available || apt.Reason != "" {
			t.Fatalf("apt entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				apt.Disabled, apt.OtherPlatform, apt.Available, apt.Reason)
		}

		softwareupdate := entryByID(t, entries, "softwareupdate")
		if softwareupdate.Disabled || !softwareupdate.OtherPlatform || softwareupdate.Available ||
			softwareupdate.Reason != "platform [darwin] does not include linux" {
			t.Fatalf("softwareupdate entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				softwareupdate.Disabled, softwareupdate.OtherPlatform,
				softwareupdate.Available, softwareupdate.Reason)
		}

		mas := entryByID(t, entries, "mas")
		if !mas.Disabled || !mas.OtherPlatform || mas.Available || mas.Reason != "disabled" {
			t.Fatalf("mas entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				mas.Disabled, mas.OtherPlatform, mas.Available, mas.Reason)
		}

		releaseUpgrade := entryByID(t, entries, "release-upgrade")
		if releaseUpgrade.Disabled || releaseUpgrade.OtherPlatform ||
			releaseUpgrade.Available || releaseUpgrade.Reason != "" {
			t.Fatalf("release-upgrade entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				releaseUpgrade.Disabled, releaseUpgrade.OtherPlatform,
				releaseUpgrade.Available, releaseUpgrade.Reason)
		}
	})

	t.Run("linux effective load excludes disabled and other-platform", func(t *testing.T) {
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		wantIDs := append(idsWithout(builtinYAMLNonOSIDs, "brew"), "zeta", "apt", "release-upgrade")
		if got := ids(sections); !slices.Equal(got, wantIDs) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q", got, wantIDs)
		}
	})

	t.Run("darwin catalog and load", func(t *testing.T) {
		entries, err := catalogFor("darwin", path)
		if err != nil {
			t.Fatalf("catalogFor() error = %v", err)
		}
		wantIDs := append(slices.Clone(builtinYAMLNonOSIDs),
			"zeta", "darwin-only", "softwareupdate", "mas", "apt", "release-upgrade")
		gotIDs := make([]string, 0, len(entries))
		for _, entry := range entries {
			gotIDs = append(gotIDs, entry.Section.ID)
		}
		if !slices.Equal(gotIDs, wantIDs) {
			t.Fatalf("catalog IDs = %q, want %q", gotIDs, wantIDs)
		}

		darwinOnly := entryByID(t, entries, "darwin-only")
		if darwinOnly.Disabled || darwinOnly.OtherPlatform || darwinOnly.Available ||
			darwinOnly.Reason != "missing command: darwin-cmd" {
			t.Fatalf("darwin-only entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				darwinOnly.Disabled, darwinOnly.OtherPlatform, darwinOnly.Available, darwinOnly.Reason)
		}

		softwareupdate := entryByID(t, entries, "softwareupdate")
		if softwareupdate.Disabled || softwareupdate.OtherPlatform ||
			!softwareupdate.Available || softwareupdate.Reason != "" {
			t.Fatalf("softwareupdate entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				softwareupdate.Disabled, softwareupdate.OtherPlatform,
				softwareupdate.Available, softwareupdate.Reason)
		}

		mas := entryByID(t, entries, "mas")
		if !mas.Disabled || mas.OtherPlatform || mas.Available || mas.Reason != "disabled" {
			t.Fatalf("mas entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				mas.Disabled, mas.OtherPlatform, mas.Available, mas.Reason)
		}

		apt := entryByID(t, entries, "apt")
		if apt.Disabled || !apt.OtherPlatform || apt.Available ||
			apt.Reason != "platform [linux] does not include darwin" {
			t.Fatalf("apt entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				apt.Disabled, apt.OtherPlatform, apt.Available, apt.Reason)
		}

		sections, err := loadFor("darwin", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		wantLoadIDs := append(idsWithout(builtinYAMLNonOSIDs, "brew"), "zeta", "darwin-only", "softwareupdate")
		if got := ids(sections); !slices.Equal(got, wantLoadIDs) {
			t.Fatalf("loadFor(darwin) IDs = %q, want %q", got, wantLoadIDs)
		}
	})
}

func TestSectionDisabledPrecedence(t *testing.T) {
	enabled := true
	disabled := false
	tests := []struct {
		name   string
		spec   *SectionSpec
		legacy map[string]bool
		want   bool
	}{
		{name: "no spec, not legacy", legacy: map[string]bool{}, want: false},
		{name: "no spec, legacy disabled", legacy: map[string]bool{"brew": true}, want: true},
		{name: "omitted enabled, legacy disabled", spec: &SectionSpec{ID: "brew"}, legacy: map[string]bool{"brew": true}, want: true},
		{name: "explicit true beats legacy", spec: &SectionSpec{ID: "brew", Enabled: &enabled}, legacy: map[string]bool{"brew": true}, want: false},
		{name: "explicit false without legacy", spec: &SectionSpec{ID: "brew", Enabled: &disabled}, legacy: map[string]bool{}, want: true},
		{name: "explicit false wins", spec: &SectionSpec{ID: "brew", Enabled: &disabled}, legacy: map[string]bool{"brew": true}, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := sectionDisabled("brew", tt.spec, tt.legacy); got != tt.want {
				t.Fatalf("sectionDisabled() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoadForBrewFullOverride(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: brew
    label: Homebrew User
    require: brew
    steps:
      - run: brew update --user
      - run: brew upgrade --user
`)
	sections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	wantIDs := append(slices.Clone(builtinYAMLNonOSIDs), "apt", "release-upgrade")
	if got := ids(sections); !slices.Equal(got, wantIDs) {
		t.Fatalf("loadFor(linux) IDs = %q, want %q", got, wantIDs)
	}
	brew := sectionByID(t, sections, "brew")
	if brew.Label != "Homebrew User" || brew.Require != "brew" ||
		!slices.Equal(brew.Steps, []string{"brew update --user", "brew upgrade --user"}) ||
		brew.Source != SourceBuiltin || brew.Editable || brew.EditBlock != "" ||
		brew.Sudo || brew.Interactive != nil {
		t.Fatalf("brew override = Label %q Require %q Steps %q Source %q Editable %v EditBlock %q Sudo %v Interactive %v",
			brew.Label, brew.Require, brew.Steps, brew.Source, brew.Editable, brew.EditBlock, brew.Sudo, brew.Interactive != nil)
	}

	env.installStub(t, "brew", "")
	res := brew.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("brew override Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "brew update --user", "brew upgrade --user")

	entries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	entry := entryByID(t, entries, "brew")
	if entry.Disabled || entry.OtherPlatform || entry.Reason != "" ||
		entry.Section.Label != "Homebrew User" ||
		!slices.Equal(entry.Section.Steps, []string{"brew update --user", "brew upgrade --user"}) ||
		entry.Section.Source != SourceBuiltin {
		t.Fatalf("brew catalog entry = Disabled %v OtherPlatform %v Reason %q Label %q Steps %q Source %q",
			entry.Disabled, entry.OtherPlatform, entry.Reason, entry.Section.Label,
			entry.Section.Steps, entry.Section.Source)
	}
}

func TestToggleOnlyBuiltinMasDisabled(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: mas
    enabled: false
`)
	sections, err := loadFor("darwin", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	wantIDs := append(slices.Clone(builtinYAMLNonOSIDs), "softwareupdate")
	if got := ids(sections); !slices.Equal(got, wantIDs) {
		t.Fatalf("loadFor(darwin) IDs = %q, want %q", got, wantIDs)
	}

	entries, err := catalogFor("darwin", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	mas := entryByID(t, entries, "mas")
	if !mas.Disabled || mas.OtherPlatform || mas.Available || mas.Reason != "disabled" {
		t.Fatalf("darwin mas entry = Disabled %v OtherPlatform %v Available %v Reason %q",
			mas.Disabled, mas.OtherPlatform, mas.Available, mas.Reason)
	}
	if mas.Section.Source != SourceBuiltin || mas.Section.Require != "mas" ||
		!slices.Equal(mas.Section.Platform, []string{"darwin"}) ||
		!slices.Equal(mas.Section.Steps, []string{"mas upgrade"}) {
		t.Fatalf("darwin mas section = Source %q Require %q Platform %q Steps %q",
			mas.Section.Source, mas.Section.Require, mas.Section.Platform, mas.Section.Steps)
	}

	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	linuxMas := entryByID(t, linuxEntries, "mas")
	if !linuxMas.Disabled || !linuxMas.OtherPlatform || linuxMas.Available || linuxMas.Reason != "disabled" {
		t.Fatalf("linux mas entry = Disabled %v OtherPlatform %v Available %v Reason %q, want disabled precedence over other-platform",
			linuxMas.Disabled, linuxMas.OtherPlatform, linuxMas.Available, linuxMas.Reason)
	}
}

func TestSpecialReferenceClaude(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	t.Run("enabled", func(t *testing.T) {
		path := writeConfigFile(t, `version: 1
sections:
  - id: claude
    special: claude
    enabled: true
`)
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		wantIDs := append(slices.Clone(builtinYAMLNonOSIDs), "apt", "release-upgrade")
		if got := ids(sections); !slices.Equal(got, wantIDs) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q", got, wantIDs)
		}
		claude := sectionByID(t, sections, "claude")
		if claude.Source != SourceBuiltin || claude.Run == nil || claude.Interactive != nil ||
			!slices.Equal(claude.Platform, []string{"linux", "darwin"}) ||
			len(claude.Steps) != 0 || claude.Require != "" || claude.Sudo ||
			claude.Editable || claude.EditBlock != "" {
			t.Fatalf("claude special section = Source %q Run nil %v Interactive %v Platform %q Steps %q Require %q Sudo %v Editable %v EditBlock %q",
				claude.Source, claude.Run == nil, claude.Interactive != nil, claude.Platform,
				claude.Steps, claude.Require, claude.Sudo, claude.Editable, claude.EditBlock)
		}
	})

	t.Run("disabled", func(t *testing.T) {
		path := writeConfigFile(t, `version: 1
sections:
  - id: claude
    special: claude
    enabled: false
`)
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		if slices.Contains(ids(sections), "claude") {
			t.Fatalf("loadFor(linux) includes disabled claude: %q", ids(sections))
		}
		entries, err := catalogFor("linux", path)
		if err != nil {
			t.Fatalf("catalogFor() error = %v", err)
		}
		claude := entryByID(t, entries, "claude")
		if !claude.Disabled || claude.OtherPlatform || claude.Available || claude.Reason != "disabled" {
			t.Fatalf("claude entry = Disabled %v OtherPlatform %v Available %v Reason %q",
				claude.Disabled, claude.OtherPlatform, claude.Available, claude.Reason)
		}
		if claude.Section.Run == nil || len(claude.Section.Steps) != 0 || claude.Section.Source != SourceBuiltin {
			t.Fatalf("disabled claude section = Run nil %v Steps %q Source %q, want special metadata",
				claude.Section.Run == nil, claude.Section.Steps, claude.Section.Source)
		}
	})

	t.Run("toggle-only keeps Go constructor", func(t *testing.T) {
		path := writeConfigFile(t, `version: 1
sections:
  - id: claude
    enabled: true
`)
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		claude := sectionByID(t, sections, "claude")
		if claude.Run == nil || len(claude.Steps) != 0 || claude.Source != SourceBuiltin ||
			!slices.Equal(claude.Platform, []string{"linux", "darwin"}) {
			t.Fatalf("toggle-only claude = Run nil %v Steps %q Source %q Platform %q, want special section",
				claude.Run == nil, claude.Steps, claude.Source, claude.Platform)
		}
	})
}

func TestDeclarativeOverrideReplacesSpecialClaude(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: claude
    require: claude-custom
    steps:
      - run: claude-custom update
`)
	sections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	claude := sectionByID(t, sections, "claude")
	if claude.Source != SourceBuiltin || claude.Require != "claude-custom" ||
		!slices.Equal(claude.Steps, []string{"claude-custom update"}) ||
		claude.Interactive != nil || claude.Editable || claude.EditBlock != "" ||
		!slices.Equal(claude.Platform, []string{"linux", "darwin"}) {
		t.Fatalf("claude override = Source %q Require %q Steps %q Interactive %v Editable %v EditBlock %q Platform %q",
			claude.Source, claude.Require, claude.Steps, claude.Interactive != nil,
			claude.Editable, claude.EditBlock, claude.Platform)
	}

	env.installStub(t, "claude-custom", "")
	res := claude.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("claude override Run() = %+v, want OK", res)
	}
	assertLog(t, env.logPath, "claude-custom update")

	entries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	entry := entryByID(t, entries, "claude")
	if entry.Disabled || entry.OtherPlatform || !entry.Available || entry.Reason != "" ||
		entry.Section.Require != "claude-custom" ||
		!slices.Equal(entry.Section.Steps, []string{"claude-custom update"}) ||
		entry.Section.Source != SourceBuiltin {
		t.Fatalf("claude entry = Disabled %v OtherPlatform %v Available %v Reason %q Require %q Steps %q Source %q",
			entry.Disabled, entry.OtherPlatform, entry.Available, entry.Reason,
			entry.Section.Require, entry.Section.Steps, entry.Section.Source)
	}
}

func TestLoadForCustomOrderAndOSOverrideLast(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	env.installStub(t, "apt", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: zeta
    platform: [linux, darwin]
    steps:
      - run: zeta update
  - id: apt
    enabled: true
    platform: [linux]
    require: apt
    sudo: true
    steps:
      - run: sudo apt update --user
  - id: alpha
    platform: [linux, darwin]
    steps:
      - run: alpha update
`)
	sections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	wantIDs := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "alpha", "apt", "release-upgrade")
	if got := ids(sections); !slices.Equal(got, wantIDs) {
		t.Fatalf("loadFor(linux) IDs = %q, want %q", got, wantIDs)
	}
	apt := sectionByID(t, sections, "apt")
	if apt.Source != SourceBuiltin || !apt.Sudo || apt.Require != "apt" ||
		!slices.Equal(apt.Platform, []string{"linux"}) ||
		!slices.Equal(apt.Steps, []string{"sudo apt update --user"}) ||
		apt.Label != "apt" || apt.Editable || apt.EditBlock != "" {
		t.Fatalf("apt override = Source %q Sudo %v Require %q Platform %q Steps %q Label %q Editable %v EditBlock %q",
			apt.Source, apt.Sudo, apt.Require, apt.Platform, apt.Steps, apt.Label, apt.Editable, apt.EditBlock)
	}

	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	wantCatalogIDs := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "alpha", "apt", "release-upgrade", "softwareupdate", "mas")
	gotCatalogIDs := make([]string, 0, len(linuxEntries))
	for _, entry := range linuxEntries {
		gotCatalogIDs = append(gotCatalogIDs, entry.Section.ID)
	}
	if !slices.Equal(gotCatalogIDs, wantCatalogIDs) {
		t.Fatalf("catalogFor(linux) IDs = %q, want %q", gotCatalogIDs, wantCatalogIDs)
	}
	linuxApt := entryByID(t, linuxEntries, "apt")
	if linuxApt.Disabled || linuxApt.OtherPlatform || !linuxApt.Available || linuxApt.Reason != "" ||
		!slices.Equal(linuxApt.Section.Steps, []string{"sudo apt update --user"}) {
		t.Fatalf("linux apt entry = Disabled %v OtherPlatform %v Available %v Reason %q Steps %q",
			linuxApt.Disabled, linuxApt.OtherPlatform, linuxApt.Available, linuxApt.Reason, linuxApt.Section.Steps)
	}

	darwinEntries, err := catalogFor("darwin", path)
	if err != nil {
		t.Fatalf("catalogFor(darwin) error = %v", err)
	}
	darwinApt := entryByID(t, darwinEntries, "apt")
	if darwinApt.Disabled || !darwinApt.OtherPlatform || darwinApt.Available ||
		darwinApt.Reason != "platform [linux] does not include darwin" ||
		!slices.Equal(darwinApt.Section.Steps, []string{"sudo apt update --user"}) {
		t.Fatalf("darwin apt entry = Disabled %v OtherPlatform %v Available %v Reason %q Steps %q",
			darwinApt.Disabled, darwinApt.OtherPlatform, darwinApt.Available, darwinApt.Reason, darwinApt.Section.Steps)
	}
}

func TestLegacyDisabledEnabledPrecedence(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
disabled: [brew, mas, npm, pnpm, uv]
sections:
  - id: brew
    enabled: true
    require: brew
    steps:
      - run: brew update
  - id: mas
    enabled: false
    require: mas
    steps:
      - run: mas upgrade
  - id: npm
    require: npm
    steps:
      - run: npm install -g npm
  - id: pnpm
    enabled: true
`)
	linuxSections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor(linux) error = %v", err)
	}
	linuxIDs := ids(linuxSections)
	for _, want := range []string{"brew", "pnpm"} {
		if !slices.Contains(linuxIDs, want) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q enabled", linuxIDs, want)
		}
	}
	for _, hidden := range []string{"npm", "uv"} {
		if slices.Contains(linuxIDs, hidden) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q hidden", linuxIDs, hidden)
		}
	}

	darwinSections, err := loadFor("darwin", path)
	if err != nil {
		t.Fatalf("loadFor(darwin) error = %v", err)
	}
	darwinIDs := ids(darwinSections)
	if slices.Contains(darwinIDs, "mas") {
		t.Fatalf("loadFor(darwin) IDs = %q, want mas hidden", darwinIDs)
	}
	if !slices.Contains(darwinIDs, "softwareupdate") {
		t.Fatalf("loadFor(darwin) IDs = %q, want softwareupdate", darwinIDs)
	}

	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	brew := entryByID(t, linuxEntries, "brew")
	if brew.Disabled || brew.OtherPlatform || !slices.Equal(brew.Section.Steps, []string{"brew update"}) {
		t.Fatalf("brew entry = Disabled %v OtherPlatform %v Steps %q, want explicit enabled true to win over legacy",
			brew.Disabled, brew.OtherPlatform, brew.Section.Steps)
	}
	npm := entryByID(t, linuxEntries, "npm")
	if !npm.Disabled || npm.OtherPlatform || !slices.Equal(npm.Section.Steps, []string{"npm install -g npm"}) {
		t.Fatalf("npm entry = Disabled %v OtherPlatform %v Steps %q, want legacy disabled fallback",
			npm.Disabled, npm.OtherPlatform, npm.Section.Steps)
	}
	pnpm := entryByID(t, linuxEntries, "pnpm")
	if pnpm.Disabled || pnpm.OtherPlatform || !slices.Equal(pnpm.Section.Steps, []string{"pnpm self-update", "pnpm update -g"}) {
		t.Fatalf("pnpm entry = Disabled %v OtherPlatform %v Steps %q, want explicit enabled true toggle override",
			pnpm.Disabled, pnpm.OtherPlatform, pnpm.Section.Steps)
	}
	uv := entryByID(t, linuxEntries, "uv")
	if !uv.Disabled || uv.OtherPlatform || uv.Reason != "disabled" || !slices.Equal(uv.Section.Steps, []string{"uv self update", "uv tool upgrade --all"}) {
		t.Fatalf("uv entry = Disabled %v OtherPlatform %v Reason %q Steps %q, want legacy disabled without override",
			uv.Disabled, uv.OtherPlatform, uv.Reason, uv.Section.Steps)
	}

	darwinEntries, err := catalogFor("darwin", path)
	if err != nil {
		t.Fatalf("catalogFor(darwin) error = %v", err)
	}
	mas := entryByID(t, darwinEntries, "mas")
	if !mas.Disabled || mas.OtherPlatform || mas.Reason != "disabled" || !slices.Equal(mas.Section.Steps, []string{"mas upgrade"}) {
		t.Fatalf("mas entry = Disabled %v OtherPlatform %v Reason %q Steps %q, want explicit disabled false to win",
			mas.Disabled, mas.OtherPlatform, mas.Reason, mas.Section.Steps)
	}
}

func TestCustomEnabledFalse(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: disabled-custom
    enabled: false
    require: disabled-custom-cmd
    steps:
      - run: disabled-custom-cmd update
  - id: disabled-darwin
    enabled: false
    platform: [darwin]
    steps:
      - run: disabled-darwin update
  - id: enabled-custom
    enabled: true
    steps:
      - run: enabled-custom-cmd update
  - id: default-custom
    steps:
      - run: default-custom-cmd update
`)
	sections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	gotIDs := ids(sections)
	if slices.Contains(gotIDs, "disabled-custom") {
		t.Fatalf("loadFor() IDs = %q, want disabled-custom hidden", gotIDs)
	}
	for _, want := range []string{"enabled-custom", "default-custom"} {
		if !slices.Contains(gotIDs, want) {
			t.Fatalf("loadFor() IDs = %q, want %q", gotIDs, want)
		}
	}

	entries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	disabled := entryByID(t, entries, "disabled-custom")
	if !disabled.Disabled || disabled.OtherPlatform || disabled.Available || disabled.Reason != "disabled" {
		t.Fatalf("disabled-custom entry = Disabled %v OtherPlatform %v Available %v Reason %q",
			disabled.Disabled, disabled.OtherPlatform, disabled.Available, disabled.Reason)
	}
	if disabled.Section.Source != SourceCustom || disabled.Section.Require != "disabled-custom-cmd" {
		t.Fatalf("disabled-custom section = Source %q Require %q",
			disabled.Section.Source, disabled.Section.Require)
	}
	disabledDarwin := entryByID(t, entries, "disabled-darwin")
	if !disabledDarwin.Disabled || !disabledDarwin.OtherPlatform || disabledDarwin.Available || disabledDarwin.Reason != "disabled" {
		t.Fatalf("disabled-darwin entry = Disabled %v OtherPlatform %v Available %v Reason %q, want disabled precedence",
			disabledDarwin.Disabled, disabledDarwin.OtherPlatform, disabledDarwin.Available, disabledDarwin.Reason)
	}
	enabled := entryByID(t, entries, "enabled-custom")
	if enabled.Disabled || enabled.OtherPlatform {
		t.Fatalf("enabled-custom entry = Disabled %v OtherPlatform %v, want enabled", enabled.Disabled, enabled.OtherPlatform)
	}
	defaultCustom := entryByID(t, entries, "default-custom")
	if defaultCustom.Disabled || defaultCustom.OtherPlatform {
		t.Fatalf("default-custom entry = Disabled %v OtherPlatform %v, want enabled", defaultCustom.Disabled, defaultCustom.OtherPlatform)
	}
}

func TestFullOverridePlatformFiltering(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: brew
    platform: [darwin]
    require: brew
    steps:
      - run: brew update
`)
	linuxSections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor(linux) error = %v", err)
	}
	if slices.Contains(ids(linuxSections), "brew") {
		t.Fatalf("loadFor(linux) IDs = %q, want darwin-only brew excluded", ids(linuxSections))
	}

	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	brew := entryByID(t, linuxEntries, "brew")
	if brew.Disabled || !brew.OtherPlatform || brew.Available ||
		brew.Reason != "platform [darwin] does not include linux" ||
		!slices.Equal(brew.Section.Platform, []string{"darwin"}) {
		t.Fatalf("linux brew entry = Disabled %v OtherPlatform %v Available %v Reason %q Platform %q",
			brew.Disabled, brew.OtherPlatform, brew.Available, brew.Reason, brew.Section.Platform)
	}

	darwinSections, err := loadFor("darwin", path)
	if err != nil {
		t.Fatalf("loadFor(darwin) error = %v", err)
	}
	if !slices.Contains(ids(darwinSections), "brew") {
		t.Fatalf("loadFor(darwin) IDs = %q, want brew included", ids(darwinSections))
	}

	windowsSections, err := loadFor("windows", path)
	if err != nil {
		t.Fatalf("loadFor(windows) error = %v", err)
	}
	if !slices.Contains(ids(windowsSections), "brew") {
		t.Fatalf("loadFor(windows) IDs = %q, want non-OS override windows parity", ids(windowsSections))
	}
	windowsEntries, err := catalogFor("windows", path)
	if err != nil {
		t.Fatalf("catalogFor(windows) error = %v", err)
	}
	windowsBrew := entryByID(t, windowsEntries, "brew")
	if windowsBrew.Disabled || windowsBrew.OtherPlatform {
		t.Fatalf("windows brew entry = Disabled %v OtherPlatform %v, want windows parity",
			windowsBrew.Disabled, windowsBrew.OtherPlatform)
	}
}

func TestCatalogOverriddenMetadata(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	env.installStub(t, "brew-custom", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: brew
    label: Brew Custom
    platform: [linux, darwin]
    require: brew-custom
    sudo: true
    steps:
      - run: brew-custom update
  - id: release-upgrade
    interactive: true
    steps:
      - run: custom-upgrade
`)
	entries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}
	brew := entryByID(t, entries, "brew")
	if brew.Disabled || brew.OtherPlatform || !brew.Available ||
		brew.Section.Label != "Brew Custom" || brew.Section.Require != "brew-custom" ||
		!brew.Section.Sudo || !slices.Equal(brew.Section.Platform, []string{"linux", "darwin"}) ||
		!slices.Equal(brew.Section.Steps, []string{"brew-custom update"}) ||
		brew.Section.Source != SourceBuiltin || brew.Section.Editable || brew.Section.EditBlock != "" ||
		brew.Section.Interactive != nil {
		t.Fatalf("brew entry = %+v", brew)
	}
	release := entryByID(t, entries, "release-upgrade")
	if release.Disabled || release.OtherPlatform || !release.Available ||
		release.Section.Interactive == nil || release.Section.Run != nil ||
		!slices.Equal(release.Section.Steps, []string{"custom-upgrade"}) ||
		release.Section.Require != "" || release.Section.Sudo ||
		!slices.Equal(release.Section.Platform, []string{"linux"}) ||
		release.Section.Source != SourceBuiltin || release.Section.Editable || release.Section.EditBlock != "" {
		t.Fatalf("release-upgrade entry = %+v", release)
	}
}

func TestOSOverridePlatformInheritance(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: release-upgrade
    steps:
      - run: custom-upgrade
`)
	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	linuxRelease := entryByID(t, linuxEntries, "release-upgrade")
	if linuxRelease.Disabled || linuxRelease.OtherPlatform || !linuxRelease.Available || linuxRelease.Reason != "" ||
		!slices.Equal(linuxRelease.Section.Platform, []string{"linux"}) ||
		!slices.Equal(linuxRelease.Section.Steps, []string{"custom-upgrade"}) {
		t.Fatalf("linux release-upgrade entry = Disabled %v OtherPlatform %v Available %v Reason %q Platform %q Steps %q",
			linuxRelease.Disabled, linuxRelease.OtherPlatform, linuxRelease.Available, linuxRelease.Reason,
			linuxRelease.Section.Platform, linuxRelease.Section.Steps)
	}

	darwinEntries, err := catalogFor("darwin", path)
	if err != nil {
		t.Fatalf("catalogFor(darwin) error = %v", err)
	}
	darwinRelease := entryByID(t, darwinEntries, "release-upgrade")
	if darwinRelease.Disabled || !darwinRelease.OtherPlatform || darwinRelease.Available ||
		darwinRelease.Reason != "platform [linux] does not include darwin" ||
		!slices.Equal(darwinRelease.Section.Platform, []string{"linux"}) ||
		!slices.Equal(darwinRelease.Section.Steps, []string{"custom-upgrade"}) ||
		darwinRelease.Section.Source != SourceBuiltin {
		t.Fatalf("darwin release-upgrade entry = Disabled %v OtherPlatform %v Available %v Reason %q Platform %q Steps %q Source %q",
			darwinRelease.Disabled, darwinRelease.OtherPlatform, darwinRelease.Available, darwinRelease.Reason,
			darwinRelease.Section.Platform, darwinRelease.Section.Steps, darwinRelease.Section.Source)
	}

	linuxSections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor(linux) error = %v", err)
	}
	if !slices.Contains(ids(linuxSections), "release-upgrade") {
		t.Fatalf("loadFor(linux) IDs = %q, want release-upgrade included", ids(linuxSections))
	}
	darwinSections, err := loadFor("darwin", path)
	if err != nil {
		t.Fatalf("loadFor(darwin) error = %v", err)
	}
	if slices.Contains(ids(darwinSections), "release-upgrade") {
		t.Fatalf("loadFor(darwin) IDs = %q, want release-upgrade excluded", ids(darwinSections))
	}
}

func TestOSOverrideExplicitPlatform(t *testing.T) {
	env := newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")
	env.installStub(t, "apt", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: apt
    platform: [darwin]
    require: apt
    sudo: true
    steps:
      - run: sudo apt update --custom
  - id: zeta
    steps:
      - run: zeta update
`)
	linuxSections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor(linux) error = %v", err)
	}
	wantLinuxLoad := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "release-upgrade")
	if got := ids(linuxSections); !slices.Equal(got, wantLinuxLoad) {
		t.Fatalf("loadFor(linux) IDs = %q, want %q", got, wantLinuxLoad)
	}
	if slices.Contains(ids(linuxSections), "apt") {
		t.Fatalf("loadFor(linux) IDs = %q, want apt excluded by override platform", ids(linuxSections))
	}

	linuxEntries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor(linux) error = %v", err)
	}
	wantLinuxCatalog := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "release-upgrade", "apt", "softwareupdate", "mas")
	gotLinuxCatalog := make([]string, 0, len(linuxEntries))
	for _, entry := range linuxEntries {
		gotLinuxCatalog = append(gotLinuxCatalog, entry.Section.ID)
	}
	if !slices.Equal(gotLinuxCatalog, wantLinuxCatalog) {
		t.Fatalf("catalogFor(linux) IDs = %q, want %q", gotLinuxCatalog, wantLinuxCatalog)
	}
	linuxApt := entryByID(t, linuxEntries, "apt")
	if linuxApt.Disabled || !linuxApt.OtherPlatform || linuxApt.Available ||
		linuxApt.Reason != "platform [darwin] does not include linux" ||
		!slices.Equal(linuxApt.Section.Platform, []string{"darwin"}) ||
		!slices.Equal(linuxApt.Section.Steps, []string{"sudo apt update --custom"}) {
		t.Fatalf("linux apt entry = Disabled %v OtherPlatform %v Available %v Reason %q Platform %q Steps %q",
			linuxApt.Disabled, linuxApt.OtherPlatform, linuxApt.Available, linuxApt.Reason,
			linuxApt.Section.Platform, linuxApt.Section.Steps)
	}

	darwinSections, err := loadFor("darwin", path)
	if err != nil {
		t.Fatalf("loadFor(darwin) error = %v", err)
	}
	wantDarwinLoad := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "apt", "softwareupdate", "mas")
	if got := ids(darwinSections); !slices.Equal(got, wantDarwinLoad) {
		t.Fatalf("loadFor(darwin) IDs = %q, want %q", got, wantDarwinLoad)
	}
	aptSec := sectionByID(t, darwinSections, "apt")
	if aptSec.Source != SourceBuiltin || !aptSec.Sudo || aptSec.Require != "apt" ||
		!slices.Equal(aptSec.Platform, []string{"darwin"}) ||
		!slices.Equal(aptSec.Steps, []string{"sudo apt update --custom"}) {
		t.Fatalf("darwin apt section = Source %q Sudo %v Require %q Platform %q Steps %q",
			aptSec.Source, aptSec.Sudo, aptSec.Require, aptSec.Platform, aptSec.Steps)
	}

	darwinEntries, err := catalogFor("darwin", path)
	if err != nil {
		t.Fatalf("catalogFor(darwin) error = %v", err)
	}
	wantDarwinCatalog := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "apt", "softwareupdate", "mas", "release-upgrade")
	gotDarwinCatalog := make([]string, 0, len(darwinEntries))
	for _, entry := range darwinEntries {
		gotDarwinCatalog = append(gotDarwinCatalog, entry.Section.ID)
	}
	if !slices.Equal(gotDarwinCatalog, wantDarwinCatalog) {
		t.Fatalf("catalogFor(darwin) IDs = %q, want %q", gotDarwinCatalog, wantDarwinCatalog)
	}
	darwinApt := entryByID(t, darwinEntries, "apt")
	if darwinApt.Disabled || darwinApt.OtherPlatform || !darwinApt.Available || darwinApt.Reason != "" ||
		!slices.Equal(darwinApt.Section.Steps, []string{"sudo apt update --custom"}) {
		t.Fatalf("darwin apt entry = Disabled %v OtherPlatform %v Available %v Reason %q Steps %q",
			darwinApt.Disabled, darwinApt.OtherPlatform, darwinApt.Available, darwinApt.Reason, darwinApt.Section.Steps)
	}
}
