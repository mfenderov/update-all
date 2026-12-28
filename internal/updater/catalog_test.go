package updater

import (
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
