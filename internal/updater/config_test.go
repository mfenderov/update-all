package updater

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func writeConfigFile(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config %s: %v", path, err)
	}
	return path
}

func TestConfigPathXDGAndHomeFallback(t *testing.T) {
	tests := []struct {
		name    string
		xdg     string
		home    string
		want    string
		wantErr bool
	}{
		{
			name: "absolute XDG wins",
			xdg:  "/tmp/xdg-root",
			home: "/home/user",
			want: filepath.Join("/tmp/xdg-root", "update-all", "config.yaml"),
		},
		{
			name: "relative XDG falls back to HOME",
			xdg:  "relative/xdg",
			home: "/home/user",
			want: filepath.Join("/home/user", ".config", "update-all", "config.yaml"),
		},
		{
			name: "empty XDG falls back to HOME",
			xdg:  "",
			home: "/home/user",
			want: filepath.Join("/home/user", ".config", "update-all", "config.yaml"),
		},
		{
			name: "absolute XDG works without HOME",
			xdg:  "/var/config",
			home: "",
			want: filepath.Join("/var/config", "update-all", "config.yaml"),
		},
		{
			name:    "missing both errors",
			xdg:     "",
			home:    "",
			wantErr: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("XDG_CONFIG_HOME", tt.xdg)
			t.Setenv("HOME", tt.home)

			got, err := ConfigPath()
			if tt.wantErr {
				if err == nil {
					t.Fatalf("ConfigPath() = %q, nil; want error", got)
				}
				for _, env := range []string{"XDG_CONFIG_HOME", "HOME"} {
					if !strings.Contains(err.Error(), env) {
						t.Fatalf("ConfigPath() error = %q, want mention of %s", err, env)
					}
				}
				return
			}
			if err != nil {
				t.Fatalf("ConfigPath() error = %v", err)
			}
			if got != tt.want {
				t.Fatalf("ConfigPath() = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestOpenStoreResolvesConfigPath(t *testing.T) {
	xdg := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", xdg)
	t.Setenv("HOME", t.TempDir())

	store, err := OpenStore()
	if err != nil {
		t.Fatalf("OpenStore() error = %v", err)
	}
	want := filepath.Join(xdg, "update-all", "config.yaml")
	if store.Path() != want {
		t.Fatalf("store.Path() = %q, want %q", store.Path(), want)
	}

	custom := filepath.Join(t.TempDir(), "custom.yaml")
	if got := NewStore(custom).Path(); got != custom {
		t.Fatalf("NewStore().Path() = %q, want %q", got, custom)
	}

	t.Setenv("XDG_CONFIG_HOME", "")
	t.Setenv("HOME", "")
	if _, err := OpenStore(); err == nil {
		t.Fatal("OpenStore() error = nil with no config home, want error")
	}
}

func TestLoadUserDocStrictErrors(t *testing.T) {
	tests := []struct {
		name       string
		yaml       string
		wantErr    bool
		substrings []string
	}{
		{
			name:    "minimal valid",
			yaml:    "version: 1\n",
			wantErr: false,
		},
		{
			name:    "unknown top-level field",
			yaml:    "version: 1\nbogus: true\n",
			wantErr: true,
			substrings: []string{
				"bogus",
				"line 2",
			},
		},
		{
			name: "unknown section field",
			yaml: `version: 1
sections:
  - id: my-tool
    bogus: true
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"bogus"},
		},
		{
			name: "unknown step field",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        bogus: true
`,
			wantErr:    true,
			substrings: []string{"bogus"},
		},
		{
			name:       "multiple documents",
			yaml:       "version: 1\n---\nversion: 1\n",
			wantErr:    true,
			substrings: []string{"multiple"},
		},
		{
			name:       "empty file",
			yaml:       "",
			wantErr:    true,
			substrings: []string{"version must be 1"},
		},
		{
			name:       "missing version",
			yaml:       "sections: []\n",
			wantErr:    true,
			substrings: []string{"version must be 1"},
		},
		{
			name:       "wrong version",
			yaml:       "version: 2\n",
			wantErr:    true,
			substrings: []string{"version must be 1"},
		},
		{
			name:       "wrong version type",
			yaml:       "version: \"1\"\n",
			wantErr:    true,
			substrings: []string{"cannot unmarshal"},
		},
		{
			name:       "malformed yaml",
			yaml:       "version: [1\n",
			wantErr:    true,
			substrings: []string{"line 1"},
		},
		{
			name: "duplicate custom ID",
			yaml: `version: 1
sections:
  - id: dup
    steps:
      - run: dup update
  - id: dup
    steps:
      - run: dup update
`,
			wantErr:    true,
			substrings: []string{"duplicate", "dup"},
		},
		{
			name: "builtin full override mas",
			yaml: `version: 1
sections:
  - id: mas
    steps:
      - run: mas upgrade
`,
			wantErr: false,
		},
		{
			name: "builtin full override apt",
			yaml: `version: 1
sections:
  - id: apt
    platform: [linux]
    require: apt
    sudo: true
    steps:
      - run: sudo apt update
`,
			wantErr: false,
		},
		{
			name:       "disabled unknown ID",
			yaml:       "version: 1\ndisabled: [nope]\n",
			wantErr:    true,
			substrings: []string{"disabled", "nope"},
		},
		{
			name:       "disabled duplicate",
			yaml:       "version: 1\ndisabled: [brew, brew]\n",
			wantErr:    true,
			substrings: []string{"duplicate", "brew"},
		},
		{
			name: "disabled custom ID",
			yaml: `version: 1
disabled: [custom-tool]
sections:
  - id: custom-tool
    steps:
      - run: custom-tool update
`,
			wantErr:    true,
			substrings: []string{"disabled", "custom", "custom-tool"},
		},
		{
			name:    "disabled other-platform builtin accepted",
			yaml:    "version: 1\ndisabled: [mas]\n",
			wantErr: false,
		},
		{
			name: "bad ID",
			yaml: `version: 1
sections:
  - id: Bad_Tool
    steps:
      - run: Bad_Tool update
`,
			wantErr:    true,
			substrings: []string{"id", "Bad_Tool"},
		},
		{
			name: "empty platform list",
			yaml: `version: 1
sections:
  - id: my-tool
    platform: []
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"platform"},
		},
		{
			name: "bad platform",
			yaml: `version: 1
sections:
  - id: my-tool
    platform: [windows]
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"platform", "windows"},
		},
		{
			name: "require whitespace",
			yaml: `version: 1
sections:
  - id: my-tool
    require: "my tool"
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"require", "whitespace"},
		},
		{
			name: "interactive zero steps",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
`,
			wantErr:    true,
			substrings: []string{"interactive", "one step"},
		},
		{
			name: "interactive multiple steps",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
      - run: my-tool clean
`,
			wantErr:    true,
			substrings: []string{"interactive", "one step"},
		},
		{
			name: "interactive with best_effort",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
        best_effort: true
`,
			wantErr:    true,
			substrings: []string{"best_effort"},
		},
		{
			name: "interactive with ok_codes",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
        ok_codes: [1]
`,
			wantErr:    true,
			substrings: []string{"ok_codes"},
		},
		{
			name: "interactive with ok_patterns",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
        ok_patterns: ["done"]
`,
			wantErr:    true,
			substrings: []string{"ok_patterns"},
		},
		{
			name: "interactive with sudo",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    sudo: true
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"interactive", "sudo"},
		},
		{
			name: "interactive with env allowed",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
        env:
          MODE: "1"
`,
			wantErr: false,
		},
		{
			name: "empty steps non-interactive",
			yaml: `version: 1
sections:
  - id: my-tool
    steps: []
`,
			wantErr:    true,
			substrings: []string{"steps"},
		},
		{
			name: "empty run",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: "   "
`,
			wantErr:    true,
			substrings: []string{"run"},
		},
		{
			name: "ok code 300",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        ok_codes: [300]
`,
			wantErr:    true,
			substrings: []string{"ok_codes", "300"},
		},
		{
			name: "ok code negative",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        ok_codes: [-1]
`,
			wantErr:    true,
			substrings: []string{"ok_codes"},
		},
		{
			name: "empty pattern",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        ok_patterns: [""]
`,
			wantErr:    true,
			substrings: []string{"ok_patterns"},
		},
		{
			name: "env empty key",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        env:
          "": "v"
`,
			wantErr:    true,
			substrings: []string{"env"},
		},
		{
			name: "env key with equals",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        env:
          "A=B": "v"
`,
			wantErr:    true,
			substrings: []string{"env", "="},
		},
		{
			name: "special in user config",
			yaml: `version: 1
sections:
  - id: my-tool
    special: oh-my-zsh
`,
			wantErr:    true,
			substrings: []string{"special", "not allowed"},
		},
		{
			name: "custom os true rejected",
			yaml: `version: 1
sections:
  - id: my-tool
    os: true
    steps:
      - run: my-tool update
`,
			wantErr:    true,
			substrings: []string{"os", "not allowed"},
		},
		{
			name: "builtin os true rejected",
			yaml: `version: 1
sections:
  - id: mas
    os: true
    steps:
      - run: mas upgrade
`,
			wantErr:    true,
			substrings: []string{"os", "not allowed"},
		},
		{
			name: "builtin toggle-only disabled",
			yaml: `version: 1
sections:
  - id: mas
    enabled: false
`,
			wantErr: false,
		},
		{
			name: "builtin toggle-only enabled",
			yaml: `version: 1
sections:
  - id: brew
    enabled: true
`,
			wantErr: false,
		},
		{
			name: "builtin full override with enabled",
			yaml: `version: 1
sections:
  - id: brew
    enabled: false
    require: brew
    steps:
      - run: brew update
`,
			wantErr: false,
		},
		{
			name: "builtin full override interactive",
			yaml: `version: 1
sections:
  - id: release-upgrade
    interactive: true
    steps:
      - run: do-release-upgrade
`,
			wantErr: false,
		},
		{
			name: "builtin full override interactive multiple steps",
			yaml: `version: 1
sections:
  - id: release-upgrade
    interactive: true
    steps:
      - run: one
      - run: two
`,
			wantErr:    true,
			substrings: []string{"interactive", "one step"},
		},
		{
			name: "builtin full override bad platform",
			yaml: `version: 1
sections:
  - id: mas
    platform: [windows]
    steps:
      - run: mas upgrade
`,
			wantErr:    true,
			substrings: []string{"platform", "windows"},
		},
		{
			name: "builtin full override require whitespace",
			yaml: `version: 1
sections:
  - id: mas
    require: "mas tool"
    steps:
      - run: mas upgrade
`,
			wantErr:    true,
			substrings: []string{"require", "whitespace"},
		},
		{
			name: "builtin full override empty run",
			yaml: `version: 1
sections:
  - id: mas
    steps:
      - run: "  "
`,
			wantErr:    true,
			substrings: []string{"run must not be empty"},
		},
		{
			name: "builtin partial label only",
			yaml: `version: 1
sections:
  - id: mas
    label: Mac App Store
`,
			wantErr:    true,
			substrings: []string{"built-in override", "steps"},
		},
		{
			name: "builtin partial require only",
			yaml: `version: 1
sections:
  - id: mas
    require: mas
`,
			wantErr:    true,
			substrings: []string{"built-in override", "steps"},
		},
		{
			name: "builtin partial platform only",
			yaml: `version: 1
sections:
  - id: apt
    platform: [linux]
`,
			wantErr:    true,
			substrings: []string{"built-in override"},
		},
		{
			name: "builtin partial sudo only",
			yaml: `version: 1
sections:
  - id: apt
    sudo: true
`,
			wantErr:    true,
			substrings: []string{"built-in override"},
		},
		{
			name: "builtin explicit empty platform list",
			yaml: `version: 1
sections:
  - id: apt
    platform: []
`,
			wantErr:    true,
			substrings: []string{"platform must not be empty"},
		},
		{
			name: "builtin explicit empty steps list",
			yaml: `version: 1
sections:
  - id: apt
    steps: []
`,
			wantErr:    true,
			substrings: []string{"steps must not be empty"},
		},
		{
			name: "builtin special reference valid",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    enabled: true
`,
			wantErr: false,
		},
		{
			name: "builtin special reference valid no enabled",
			yaml: `version: 1
sections:
  - id: oh-my-zsh
    special: oh-my-zsh
`,
			wantErr: false,
		},
		{
			name: "builtin special reference mismatch",
			yaml: `version: 1
sections:
  - id: claude
    special: oh-my-zsh
`,
			wantErr:    true,
			substrings: []string{"special", "oh-my-zsh", "must match id"},
		},
		{
			name: "builtin special reference unknown",
			yaml: `version: 1
sections:
  - id: brew
    special: brew
`,
			wantErr:    true,
			substrings: []string{"unknown special", "brew"},
		},
		{
			name: "builtin special reference with steps",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    steps:
      - run: claude update
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with require",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    require: claude
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with label",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    label: Claude
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with platform",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    platform: [linux]
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with sudo",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    sudo: true
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with interactive",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    interactive: true
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with empty platform list",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    platform: []
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "builtin special reference with empty steps list",
			yaml: `version: 1
sections:
  - id: claude
    special: claude
    steps: []
`,
			wantErr:    true,
			substrings: []string{"special reference", "only"},
		},
		{
			name: "duplicate builtin ids",
			yaml: `version: 1
sections:
  - id: mas
    enabled: false
  - id: mas
    enabled: true
`,
			wantErr:    true,
			substrings: []string{"duplicate", "mas"},
		},
		{
			name: "custom enabled false with steps",
			yaml: `version: 1
sections:
  - id: my-tool
    enabled: false
    steps:
      - run: my-tool update
`,
			wantErr: false,
		},
		{
			name: "disabled with override enabled true",
			yaml: `version: 1
disabled: [mas]
sections:
  - id: mas
    enabled: true
`,
			wantErr: false,
		},
		{
			name: "full valid document",
			yaml: `version: 1
disabled: [mas]
sections:
  - id: my-tool
    label: My Tool
    platform: [linux, darwin]
    require: my-tool
    sudo: true
    steps:
      - run: my-tool update
        best_effort: true
        ok_codes: [11]
        ok_patterns: ["already up to date"]
        env:
          MY_TOOL_NO_PROMPT: "1"
      - run: my-tool clean
`,
			wantErr: false,
		},
		{
			name: "empty label and require treated as omitted",
			yaml: `version: 1
sections:
  - id: my-tool
    label: ""
    require: ""
    steps:
      - run: my-tool update
`,
			wantErr: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.yaml)
			doc, err := loadUserDoc(path)
			if !tt.wantErr {
				if err != nil {
					t.Fatalf("loadUserDoc() error = %v", err)
				}
				if doc.Version != ConfigVersion {
					t.Fatalf("doc.Version = %d, want %d", doc.Version, ConfigVersion)
				}
				return
			}
			if err == nil {
				t.Fatal("loadUserDoc() error = nil, want error")
			}
			prefix := "config " + path + ": "
			if !strings.HasPrefix(err.Error(), prefix) {
				t.Fatalf("error = %q, want prefix %q", err, prefix)
			}
			for _, want := range tt.substrings {
				if !strings.Contains(err.Error(), want) {
					t.Fatalf("error = %q, want substring %q", err, want)
				}
			}
		})
	}
}

func TestSectionEnabledDecoding(t *testing.T) {
	tests := []struct {
		name    string
		yaml    string
		wantNil bool
		want    bool
	}{
		{
			name: "omitted is nil",
			yaml: `version: 1
sections:
  - id: mas
`,
			wantNil: true,
		},
		{
			name: "explicit true",
			yaml: `version: 1
sections:
  - id: brew
    enabled: true
`,
			want: true,
		},
		{
			name: "explicit false",
			yaml: `version: 1
sections:
  - id: mas
    enabled: false
`,
			want: false,
		},
		{
			name: "custom explicit false",
			yaml: `version: 1
sections:
  - id: my-tool
    enabled: false
    steps:
      - run: my-tool update
`,
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.yaml)
			doc, err := loadUserDoc(path)
			if err != nil {
				t.Fatalf("loadUserDoc() error = %v", err)
			}
			if len(doc.Sections) != 1 {
				t.Fatalf("sections = %d, want 1", len(doc.Sections))
			}
			got := doc.Sections[0].Enabled
			if tt.wantNil {
				if got != nil {
					t.Fatalf("Enabled = %v, want nil", *got)
				}
				return
			}
			if got == nil || *got != tt.want {
				t.Fatalf("Enabled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLoadForMergesOrderAndDisabled(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	baseConfig := `version: 1
disabled: [mas]
sections:
  - id: zeta
    platform: [linux, darwin]
    steps:
      - run: zeta update
  - id: darwin-only
    platform: [darwin]
    steps:
      - run: darwin-only update
`

	t.Run("linux order and filtering", func(t *testing.T) {
		path := writeConfigFile(t, baseConfig)
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		want := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "apt", "release-upgrade")
		if got := ids(sections); !slices.Equal(got, want) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q", got, want)
		}

		zeta := sectionByID(t, sections, "zeta")
		if zeta.Source != SourceCustom || !zeta.Editable || zeta.EditBlock != "" {
			t.Fatalf("zeta metadata = Source %q Editable %v EditBlock %q", zeta.Source, zeta.Editable, zeta.EditBlock)
		}
		if zeta.Label != "zeta" || zeta.Require != "" || zeta.Available != nil {
			t.Fatalf("zeta defaults = Label %q Require %q Available %v", zeta.Label, zeta.Require, zeta.Available != nil)
		}
		if !slices.Equal(zeta.Steps, []string{"zeta update"}) {
			t.Fatalf("zeta.Steps = %q, want [zeta update]", zeta.Steps)
		}
		if !slices.Equal(zeta.Platform, []string{"linux", "darwin"}) {
			t.Fatalf("zeta.Platform = %q, want [linux darwin]", zeta.Platform)
		}
	})

	t.Run("linux disabled apt", func(t *testing.T) {
		path := writeConfigFile(t, `version: 1
disabled: [apt]
sections:
  - id: zeta
    steps:
      - run: zeta update
`)
		sections, err := loadFor("linux", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		want := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "release-upgrade")
		if got := ids(sections); !slices.Equal(got, want) {
			t.Fatalf("loadFor(linux) IDs = %q, want %q", got, want)
		}
	})

	t.Run("darwin order and filtering", func(t *testing.T) {
		path := writeConfigFile(t, baseConfig)
		sections, err := loadFor("darwin", path)
		if err != nil {
			t.Fatalf("loadFor() error = %v", err)
		}
		want := append(slices.Clone(builtinYAMLNonOSIDs), "zeta", "darwin-only", "softwareupdate")
		if got := ids(sections); !slices.Equal(got, want) {
			t.Fatalf("loadFor(darwin) IDs = %q, want %q", got, want)
		}
	})
}

func TestCustomAvailabilityReason(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: nope-section
    require: nope
    steps:
      - run: nope update
  - id: always
    steps:
      - run: always update
`)
	entries, err := catalogFor("linux", path)
	if err != nil {
		t.Fatalf("catalogFor() error = %v", err)
	}

	nope := entryByID(t, entries, "nope-section")
	if nope.Available || nope.Reason != "missing command: nope" {
		t.Fatalf("nope entry Available=%v Reason=%q, want false/%q",
			nope.Available, nope.Reason, "missing command: nope")
	}
	always := entryByID(t, entries, "always")
	if !always.Available || always.Reason != "" {
		t.Fatalf("always entry Available=%v Reason=%q, want true/empty",
			always.Available, always.Reason)
	}
	brew := entryByID(t, entries, "brew")
	if brew.Available || brew.Reason != "" {
		t.Fatalf("brew entry Available=%v Reason=%q, want false/empty",
			brew.Available, brew.Reason)
	}
}

func TestLoadUserDocMissingFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing.yaml")
	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if doc.Version != ConfigVersion || len(doc.Disabled) != 0 || len(doc.Sections) != 0 {
		t.Fatalf("doc = %+v, want empty version %d document", doc, ConfigVersion)
	}
}

func TestCustomEmptyLabelAndRequireOmitted(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	path := writeConfigFile(t, `version: 1
sections:
  - id: my-tool
    label: ""
    require: ""
    steps:
      - run: my-tool update
`)
	sections, err := loadFor("linux", path)
	if err != nil {
		t.Fatalf("loadFor() error = %v", err)
	}
	sec := sectionByID(t, sections, "my-tool")
	if sec.Label != "my-tool" {
		t.Fatalf("Label = %q, want my-tool", sec.Label)
	}
	if sec.Require != "" || sec.Available != nil {
		t.Fatalf("Require = %q Available = %v, want empty/nil", sec.Require, sec.Available != nil)
	}
}

func TestCustomEditableFlag(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	tests := []struct {
		name     string
		yaml     string
		editable bool
		block    string
	}{
		{
			name: "simple",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
`,
			editable: true,
		},
		{
			name: "multiline command",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: "my-tool update\nmy-tool clean"
`,
			block: "multiline command",
		},
		{
			name: "env",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        env:
          A: "1"
`,
			block: "env",
		},
		{
			name: "best_effort",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        best_effort: true
`,
			block: "best_effort",
		},
		{
			name: "ok_codes",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        ok_codes: [11]
`,
			block: "ok_codes",
		},
		{
			name: "ok_patterns",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
        ok_patterns: ["current"]
`,
			block: "ok_patterns",
		},
		{
			name: "sudo",
			yaml: `version: 1
sections:
  - id: my-tool
    sudo: true
    steps:
      - run: my-tool update
`,
			block: "sudo",
		},
		{
			name: "interactive",
			yaml: `version: 1
sections:
  - id: my-tool
    interactive: true
    steps:
      - run: my-tool update
`,
			block: "interactive",
		},
		{
			name: "multiple steps",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
      - run: my-tool clean
`,
			block: "multiple steps",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := writeConfigFile(t, tt.yaml)
			sections, err := loadFor("linux", path)
			if err != nil {
				t.Fatalf("loadFor() error = %v", err)
			}
			sec := sectionByID(t, sections, "my-tool")
			if sec.Editable != tt.editable || sec.EditBlock != tt.block {
				t.Fatalf("Editable=%v EditBlock=%q, want %v/%q",
					sec.Editable, sec.EditBlock, tt.editable, tt.block)
			}
		})
	}
}

func TestDanglingSymlinkReadError(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "config.yaml")
	target := filepath.Join(dir, "missing.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	_, err := loadUserDoc(link)
	if err == nil {
		t.Fatal("loadUserDoc() error = nil, want dangling symlink error")
	}
	if !strings.HasPrefix(err.Error(), "config "+link+": ") {
		t.Fatalf("error = %q, want config path prefix", err)
	}
	if !strings.Contains(err.Error(), "dangling symlink") {
		t.Fatalf("error = %q, want dangling symlink mention", err)
	}

	if err := NewStore(link).Validate(); err == nil {
		t.Fatal("Store.Validate() error = nil, want dangling symlink error")
	}
}

func TestStoreValidateLoadCatalog(t *testing.T) {
	newStubEnv(t)
	t.Setenv("XDG_CONFIG_HOME", "")

	t.Run("valid config", func(t *testing.T) {
		path := writeConfigFile(t, `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
`)
		store := NewStore(path)
		if store.Path() != path {
			t.Fatalf("Path() = %q, want %q", store.Path(), path)
		}
		if err := store.Validate(); err != nil {
			t.Fatalf("Validate() error = %v", err)
		}
		sections, err := store.Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		if got := ids(sections); !slices.Contains(got, "my-tool") {
			t.Fatalf("Load() IDs = %q, want my-tool", got)
		}
		entries, err := store.Catalog()
		if err != nil {
			t.Fatalf("Catalog() error = %v", err)
		}
		entry := entryByID(t, entries, "my-tool")
		if entry.Section.Source != SourceCustom || entry.Disabled || entry.OtherPlatform {
			t.Fatalf("my-tool entry = Source %q Disabled %v OtherPlatform %v",
				entry.Section.Source, entry.Disabled, entry.OtherPlatform)
		}
	})

	t.Run("invalid config", func(t *testing.T) {
		path := writeConfigFile(t, "version: 2\n")
		store := NewStore(path)
		if err := store.Validate(); err == nil || !strings.Contains(err.Error(), "version must be 1") {
			t.Fatalf("Validate() error = %v, want version error", err)
		}
		if _, err := store.Load(); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("Load() error = %v, want path error", err)
		}
		if _, err := store.Catalog(); err == nil || !strings.Contains(err.Error(), path) {
			t.Fatalf("Catalog() error = %v, want path error", err)
		}
	})

	t.Run("missing file", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "missing.yaml")
		store := NewStore(path)
		if err := store.Validate(); err != nil {
			t.Fatalf("Validate() error = %v, want nil", err)
		}
		sections, err := store.Load()
		if err != nil {
			t.Fatalf("Load() error = %v", err)
		}
		wantIDs := ids(allFor(runtime.GOOS))
		if got := ids(sections); !slices.Equal(got, wantIDs) {
			t.Fatalf("Load() IDs = %q, want %q", got, wantIDs)
		}
		entries, err := store.Catalog()
		if err != nil {
			t.Fatalf("Catalog() error = %v", err)
		}
		if len(entries) == 0 {
			t.Fatal("Catalog() = empty, want built-in entries")
		}
	})
}

func TestIsBuiltinID(t *testing.T) {
	for _, id := range []string{"brew", "apt", "mas", "codex", "release-upgrade"} {
		if !IsBuiltinID(id) {
			t.Fatalf("IsBuiltinID(%q) = false, want true", id)
		}
	}
	for _, id := range []string{"", "my-tool", "Mas", "not-a-builtin"} {
		if IsBuiltinID(id) {
			t.Fatalf("IsBuiltinID(%q) = true, want false", id)
		}
	}
}
