package updater

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func writeStoreConfig(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write config %s: %v", path, err)
	}
}

func specIDs(specs []SectionSpec) []string {
	ids := make([]string, len(specs))
	for i, spec := range specs {
		ids[i] = spec.ID
	}
	return ids
}

func otherPlatform() string {
	if runtime.GOOS == "darwin" {
		return "linux"
	}
	return "darwin"
}

func TestStoreAddRemoveUpdateRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "update-all", "config.yaml")
	s := NewStore(path)

	sections, err := s.Add(AddInput{
		ID:      "my-tool",
		Label:   "My Tool",
		Require: "my-tool",
		Steps:   []string{"my-tool update"},
	}, false)
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	sec := sectionByID(t, sections, "my-tool")
	if sec.Label != "My Tool" || sec.Require != "my-tool" || sec.Source != SourceCustom {
		t.Fatalf("Add() section = Label %q Require %q Source %q",
			sec.Label, sec.Require, sec.Source)
	}
	if !slices.Equal(sec.Steps, []string{"my-tool update"}) {
		t.Fatalf("Add() Steps = %q", sec.Steps)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if doc.Version != ConfigVersion || len(doc.Sections) != 1 {
		t.Fatalf("doc = Version %d Sections %d, want version 1 with 1 section",
			doc.Version, len(doc.Sections))
	}
	spec := doc.Sections[0]
	if spec.ID != "my-tool" || spec.Label != "My Tool" || spec.Require != "my-tool" {
		t.Fatalf("stored spec = %+v", spec)
	}
	if len(spec.Steps) != 1 || spec.Steps[0].Run != "my-tool update" {
		t.Fatalf("stored steps = %+v", spec.Steps)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(raw)
	if !strings.HasPrefix(text, "version: 1\n") {
		t.Fatalf("config does not start with version: 1\n: %q", text)
	}
	if !strings.HasSuffix(text, "\n") {
		t.Fatalf("config does not end with newline: %q", text)
	}
	for _, want := range []string{"My Tool", "my-tool", "my-tool update"} {
		if !strings.Contains(text, want) {
			t.Fatalf("config missing %q: %s", want, text)
		}
	}

	sections, err = s.UpdateSimple("my-tool", "", "my-tool upgrade")
	if err != nil {
		t.Fatalf("UpdateSimple() error = %v", err)
	}
	sec = sectionByID(t, sections, "my-tool")
	if sec.Label != "my-tool" {
		t.Fatalf("UpdateSimple() Label = %q, want id", sec.Label)
	}
	if sec.Require != "my-tool" {
		t.Fatalf("UpdateSimple() Require = %q, want my-tool preserved", sec.Require)
	}
	if !slices.Equal(sec.Steps, []string{"my-tool upgrade"}) {
		t.Fatalf("UpdateSimple() Steps = %q", sec.Steps)
	}
	doc, err = loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() after update error = %v", err)
	}
	if len(doc.Sections) != 1 || doc.Sections[0].Label != "" || doc.Sections[0].Require != "my-tool" {
		t.Fatalf("stored spec after update = %+v", doc.Sections)
	}
	if len(doc.Sections[0].Steps) != 1 || doc.Sections[0].Steps[0].Run != "my-tool upgrade" {
		t.Fatalf("stored steps after update = %+v", doc.Sections[0].Steps)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after update: %v", err)
	}
	if strings.Contains(string(raw), "label:") {
		t.Fatalf("label equal to id must be omitted: %s", raw)
	}

	sections, err = s.Remove("my-tool")
	if err != nil {
		t.Fatalf("Remove() error = %v", err)
	}
	if slices.Contains(ids(sections), "my-tool") {
		t.Fatalf("Remove() sections still contain my-tool")
	}
	doc, err = loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() after remove error = %v", err)
	}
	if len(doc.Sections) != 0 {
		t.Fatalf("stored sections after remove = %+v, want empty", doc.Sections)
	}
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after remove: %v", err)
	}
	if !strings.Contains(string(raw), "version: 1") || !strings.HasSuffix(string(raw), "\n") {
		t.Fatalf("config after remove = %q", raw)
	}
}

func TestStoreAddDefaultsRequireEmpty(t *testing.T) {
	newStubEnv(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	s := NewStore(path)

	sections, err := s.Add(AddInput{ID: "mytool", Steps: []string{"mytool update"}}, false)
	if err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	if sec := sectionByID(t, sections, "mytool"); sec.Require != "" || sec.Label != "mytool" {
		t.Fatalf("section Require %q Label %q, want empty require and id label", sec.Require, sec.Label)
	}
	entries, err := s.Catalog()
	if err != nil {
		t.Fatalf("Catalog() error = %v", err)
	}
	entry := entryByID(t, entries, "mytool")
	if !entry.Available || entry.Reason != "" {
		t.Fatalf("entry Available=%v Reason=%q, want available with empty reason",
			entry.Available, entry.Reason)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Contains(string(raw), "label:") || strings.Contains(string(raw), "require:") {
		t.Fatalf("empty label/require must be omitted: %s", raw)
	}
}

func TestStoreAddRejectsDuplicateAndBuiltin(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `version: 1
disabled: [mas]
sections:
  - id: first
    steps:
      - run: first update
  - id: my-tool
    label: Old Label
    platform: [darwin]
    require: old-req
    sudo: true
    steps:
      - run: old-run
        best_effort: true
        ok_codes: [11]
        ok_patterns: ["current"]
        env:
          OLD_MODE: "1"
  - id: last
    steps:
      - run: last update
`)
	s := NewStore(path)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}

	_, err = s.Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false)
	if err == nil || err.Error() != "section my-tool already exists; use --force to replace" {
		t.Fatalf("Add() duplicate error = %v, want exact duplicate message", err)
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after duplicate: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("failed duplicate Add changed file contents")
	}

	sections, err := s.Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, true)
	if err != nil {
		t.Fatalf("Add(force) error = %v", err)
	}
	sec := sectionByID(t, sections, "my-tool")
	if sec.Label != "my-tool" || sec.Require != "" || sec.Sudo {
		t.Fatalf("force section = Label %q Require %q Sudo %v, want reset",
			sec.Label, sec.Require, sec.Sudo)
	}
	if !slices.Equal(sec.Steps, []string{"my-tool update"}) {
		t.Fatalf("force section Steps = %q", sec.Steps)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, []string{"first", "my-tool", "last"}) {
		t.Fatalf("section order = %q, want replaced in place", got)
	}
	if !slices.Equal(doc.Disabled, []string{"mas"}) {
		t.Fatalf("disabled = %q, want [mas] preserved", doc.Disabled)
	}
	spec := doc.Sections[1]
	if spec.Label != "" || spec.Platform != nil || spec.Require != "" ||
		spec.Sudo || spec.Interactive || spec.Special != "" {
		t.Fatalf("force did not reset section fields: %+v", spec)
	}
	if len(spec.Steps) != 1 || spec.Steps[0].BestEffort || len(spec.Steps[0].OKCodes) != 0 ||
		len(spec.Steps[0].OKPatterns) != 0 || len(spec.Steps[0].Env) != 0 ||
		spec.Steps[0].Run != "my-tool update" {
		t.Fatalf("force did not reset step fields: %+v", spec.Steps)
	}

	before, err = os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before builtin: %v", err)
	}
	for _, id := range []string{"brew", "apt", "mas"} {
		_, err := s.Add(AddInput{ID: id, Steps: []string{id + " update"}}, true)
		want := fmt.Sprintf("section id %q is a built-in; edit built-ins in YAML or run update-all init", id)
		if err == nil || err.Error() != want {
			t.Fatalf("Add(%q, force) error = %v, want %q", id, err, want)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read after builtin %s: %v", id, err)
		}
		if string(after) != string(before) {
			t.Fatalf("rejected builtin Add %q changed file contents", id)
		}
	}
}

func TestStoreRemoveBuiltinAndMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	s := NewStore(path)

	for _, id := range []string{"brew", "apt", "mas"} {
		_, err := s.Remove(id)
		want := fmt.Sprintf("section %q is a built-in; built-ins cannot be removed; set enabled: false or remove its override in YAML", id)
		if err == nil || err.Error() != want {
			t.Fatalf("Remove(%q) error = %v, want %q", id, err, want)
		}
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("failed Remove created config file: %v", err)
	}

	_, err := s.Remove("nope")
	if err == nil || !strings.Contains(err.Error(), "not found") || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("Remove(nope) error = %v, want missing section error", err)
	}
}

func TestStoreUpdateSimpleRejectsComplex(t *testing.T) {
	tests := []struct {
		name       string
		yaml       string
		wantReason string
	}{
		{
			name: "multiple steps",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
      - run: my-tool clean
`,
			wantReason: "multiple steps",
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
			wantReason: "env",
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
			wantReason: "sudo",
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
			wantReason: "interactive",
		},
		{
			name: "multiline command",
			yaml: `version: 1
sections:
  - id: my-tool
    steps:
      - run: |-
          echo one
          echo two
`,
			wantReason: "multiline command",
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
			wantReason: "ok_codes",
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
			wantReason: "ok_patterns",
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
			wantReason: "best_effort",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			writeStoreConfig(t, path, tt.yaml)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read before: %v", err)
			}
			_, err = NewStore(path).UpdateSimple("my-tool", "New", "my-tool upgrade")
			if err == nil || !strings.Contains(err.Error(), tt.wantReason) {
				t.Fatalf("UpdateSimple() error = %v, want reason %q", err, tt.wantReason)
			}
			after, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read after: %v", err)
			}
			if string(after) != string(before) {
				t.Fatal("failed UpdateSimple changed file contents")
			}
		})
	}
}

func TestStoreUpdateSimpleValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `version: 1
sections:
  - id: first
    steps:
      - run: first update
  - id: my-tool
    label: Old Label
    platform: [`+runtime.GOOS+`]
    require: foo
    steps:
      - run: old command
  - id: last
    steps:
      - run: last update
`)
	s := NewStore(path)

	for _, run := range []string{"", "   ", "\t", "one\ntwo", "one\rtwo", "two\n"} {
		_, err := s.UpdateSimple("my-tool", "New", run)
		if err == nil {
			t.Fatalf("UpdateSimple(run=%q) error = nil, want error", run)
		}
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read before: %v", err)
	}
	if _, err := s.UpdateSimple("my-tool", "New", ""); err == nil {
		t.Fatal("empty run accepted")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read after: %v", err)
	}
	if string(after) != string(before) {
		t.Fatal("failed UpdateSimple changed file contents")
	}

	sections, err := s.UpdateSimple("my-tool", "  New Label  ", "  my-tool upgrade  ")
	if err != nil {
		t.Fatalf("UpdateSimple() error = %v", err)
	}
	sec := sectionByID(t, sections, "my-tool")
	if sec.Label != "New Label" || sec.Require != "foo" {
		t.Fatalf("UpdateSimple() Label %q Require %q", sec.Label, sec.Require)
	}
	if !slices.Equal(sec.Steps, []string{"my-tool upgrade"}) {
		t.Fatalf("UpdateSimple() Steps = %q", sec.Steps)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, []string{"first", "my-tool", "last"}) {
		t.Fatalf("section order = %q, want position preserved", got)
	}
	spec := doc.Sections[1]
	if spec.Label != "New Label" || !slices.Equal(spec.Platform, []string{runtime.GOOS}) ||
		spec.Require != "foo" {
		t.Fatalf("updated spec = %+v, want label/platform/require preserved", spec)
	}
	if len(spec.Steps) != 1 || spec.Steps[0].Run != "my-tool upgrade" {
		t.Fatalf("updated steps = %+v", spec.Steps)
	}

	if _, err := s.UpdateSimple("my-tool", "  my-tool  ", "my-tool upgrade"); err != nil {
		t.Fatalf("UpdateSimple(label=id) error = %v", err)
	}
	doc, err = loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if doc.Sections[1].Label != "" {
		t.Fatalf("label equal to id stored as %q, want omitted", doc.Sections[1].Label)
	}

	if _, err := s.UpdateSimple("my-tool", "   ", "my-tool upgrade"); err != nil {
		t.Fatalf("UpdateSimple(blank label) error = %v", err)
	}
	doc, err = loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if doc.Sections[1].Label != "" {
		t.Fatalf("blank label stored as %q, want omitted", doc.Sections[1].Label)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	if strings.Contains(string(raw), "label:") {
		t.Fatalf("label equal to id/blank must be omitted: %s", raw)
	}

	_, err = s.UpdateSimple("nope", "N", "nope update")
	if err == nil || !strings.Contains(err.Error(), "not found") {
		t.Fatalf("UpdateSimple(missing) error = %v, want not found", err)
	}
	_, err = s.UpdateSimple("brew", "B", "brew update")
	wantBuiltin := `section "brew" is a built-in; edit built-ins in YAML or run update-all init`
	if err == nil || err.Error() != wantBuiltin {
		t.Fatalf("UpdateSimple(builtin) error = %v, want %q", err, wantBuiltin)
	}
}

func TestStorePreservesDisabledAndOtherSections(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `version: 1
disabled:
  - mas
sections:
  - id: alpha
    require: alpha-bin
    steps:
      - run: alpha update
        env:
          ALPHA_MODE: "1"
  - id: beta
    platform: [`+otherPlatform()+`]
    steps:
      - run: beta update
`)
	s := NewStore(path)

	if _, err := s.Add(AddInput{ID: "gamma", Steps: []string{"gamma update"}}, false); err != nil {
		t.Fatalf("Add(gamma) error = %v", err)
	}
	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() error = %v", err)
	}
	if !slices.Equal(doc.Disabled, []string{"mas"}) {
		t.Fatalf("disabled = %q, want [mas] preserved", doc.Disabled)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, []string{"alpha", "beta", "gamma"}) {
		t.Fatalf("section order = %q, want existing then appended", got)
	}
	alpha := doc.Sections[0]
	if alpha.Require != "alpha-bin" || len(alpha.Steps) != 1 ||
		alpha.Steps[0].Run != "alpha update" || alpha.Steps[0].Env["ALPHA_MODE"] != "1" {
		t.Fatalf("alpha spec not preserved: %+v", alpha)
	}
	beta := doc.Sections[1]
	if !slices.Equal(beta.Platform, []string{otherPlatform()}) ||
		len(beta.Steps) != 1 || beta.Steps[0].Run != "beta update" {
		t.Fatalf("beta spec not preserved: %+v", beta)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(raw)
	versionIdx := strings.Index(text, "version:")
	disabledIdx := strings.Index(text, "disabled:")
	sectionsIdx := strings.Index(text, "sections:")
	if versionIdx != 0 || disabledIdx <= versionIdx || sectionsIdx <= disabledIdx {
		t.Fatalf("top-level field order not canonical: %q", text)
	}
	if !strings.Contains(text, `ALPHA_MODE: "1"`) {
		t.Fatalf("env string lost quoting: %s", text)
	}

	if _, err := s.Remove("beta"); err != nil {
		t.Fatalf("Remove(platform-excluded beta) error = %v", err)
	}
	if _, err := s.Remove("alpha"); err != nil {
		t.Fatalf("Remove(alpha) error = %v", err)
	}
	doc, err = loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() after removes error = %v", err)
	}
	if !slices.Equal(doc.Disabled, []string{"mas"}) {
		t.Fatalf("disabled after removes = %q, want [mas]", doc.Disabled)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, []string{"gamma"}) {
		t.Fatalf("sections after removes = %q, want [gamma]", got)
	}
}

func TestCanonicalRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `# manual config comment
version: 1 # schema version
disabled:
  - mas
sections:
  # first custom
  - id: my-tool
    label: "123"
    platform: [linux, darwin]
    require: my-tool
    sudo: true
    steps:
      - run: |-
          echo one
          echo two
        best_effort: true
        ok_codes: [11]
        ok_patterns: ["already up to date"]
        env:
          MY_TOOL_MODE: "1"
          MY_TOOL_NUM: "007"
          MY_TOOL_BOOL: "true"
`)
	s := NewStore(path)
	if _, err := s.Add(AddInput{ID: "other", Steps: []string{"other update"}}, false); err != nil {
		t.Fatalf("Add(other) error = %v", err)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc() after rewrite error = %v", err)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, []string{"my-tool", "other"}) {
		t.Fatalf("sections = %q", got)
	}
	spec := doc.Sections[0]
	if spec.ID != "my-tool" || spec.Label != "123" || spec.Require != "my-tool" || !spec.Sudo {
		t.Fatalf("rewritten spec = %+v", spec)
	}
	if !slices.Equal(spec.Platform, []string{"linux", "darwin"}) {
		t.Fatalf("platform = %q", spec.Platform)
	}
	if len(spec.Steps) != 1 {
		t.Fatalf("steps len = %d, want 1", len(spec.Steps))
	}
	step := spec.Steps[0]
	if step.Run != "echo one\necho two" {
		t.Fatalf("multiline run = %q, want semantically equal text", step.Run)
	}
	if !step.BestEffort || !slices.Equal(step.OKCodes, []int{11}) ||
		!slices.Equal(step.OKPatterns, []string{"already up to date"}) {
		t.Fatalf("step flags lost: %+v", step)
	}
	wantEnv := map[string]string{"MY_TOOL_MODE": "1", "MY_TOOL_NUM": "007", "MY_TOOL_BOOL": "true"}
	if !maps.Equal(step.Env, wantEnv) {
		t.Fatalf("env = %#v, want %#v", step.Env, wantEnv)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config: %v", err)
	}
	text := string(raw)
	if strings.Contains(text, "#") {
		t.Fatalf("comments should be dropped on rewrite: %s", text)
	}
	if !strings.HasPrefix(text, "version: 1\n") || !strings.HasSuffix(text, "\n") {
		t.Fatalf("config framing = %q", text)
	}
	for _, want := range []string{
		`MY_TOOL_MODE: "1"`,
		`MY_TOOL_NUM: "007"`,
		`MY_TOOL_BOOL: "true"`,
		`label: "123"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("config missing quoted scalar %s: %s", want, text)
		}
	}

	order := []string{"version:", "disabled:", "sections:", "id: my-tool", "label:", "platform:", "require:", "sudo:", "steps:", "run:", "best_effort:", "ok_codes:", "ok_patterns:", "env:"}
	last := -1
	for _, key := range order {
		idx := strings.Index(text, key)
		if idx <= last {
			t.Fatalf("field %q out of canonical order in:\n%s", key, text)
		}
		last = idx
	}
}

func TestWriteSymlinkTarget(t *testing.T) {
	t.Run("absolute symlink writes target and keeps link", func(t *testing.T) {
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "dotfiles")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatalf("mkdir target dir: %v", err)
		}
		target := filepath.Join(targetDir, "update-all.yaml")
		if err := os.WriteFile(target, []byte("version: 1\n"), 0o600); err != nil {
			t.Fatalf("write target: %v", err)
		}
		link := filepath.Join(dir, "config.yaml")
		if err := os.Symlink(target, link); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		sections, err := NewStore(link).Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false)
		if err != nil {
			t.Fatalf("Add() via symlink error = %v", err)
		}
		if !slices.Contains(ids(sections), "my-tool") {
			t.Fatal("Add() via symlink did not return my-tool")
		}
		info, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("link mode = %v, want symlink intact", info.Mode())
		}
		resolved, err := filepath.EvalSymlinks(link)
		if err != nil {
			t.Fatalf("eval link: %v", err)
		}
		wantResolved, err := filepath.EvalSymlinks(target)
		if err != nil {
			t.Fatalf("eval target: %v", err)
		}
		if resolved != wantResolved {
			t.Fatalf("link resolved to %q, want %q", resolved, wantResolved)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if !strings.Contains(string(data), "my-tool") {
			t.Fatalf("target not updated: %s", data)
		}
		info, err = os.Stat(target)
		if err != nil {
			t.Fatalf("stat target: %v", err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("target mode = %o, want 0644", info.Mode().Perm())
		}
		entries, err := os.ReadDir(targetDir)
		if err != nil {
			t.Fatalf("read target dir: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("target dir entries = %d, want only target file", len(entries))
		}
	})

	t.Run("relative symlink", func(t *testing.T) {
		dir := t.TempDir()
		targetDir := filepath.Join(dir, "dotfiles")
		if err := os.MkdirAll(targetDir, 0o755); err != nil {
			t.Fatalf("mkdir target dir: %v", err)
		}
		target := filepath.Join(targetDir, "update-all.yaml")
		if err := os.WriteFile(target, []byte("version: 1\n"), 0o644); err != nil {
			t.Fatalf("write target: %v", err)
		}
		linkDir := filepath.Join(dir, "config")
		if err := os.MkdirAll(linkDir, 0o755); err != nil {
			t.Fatalf("mkdir link dir: %v", err)
		}
		link := filepath.Join(linkDir, "config.yaml")
		if err := os.Symlink(filepath.Join("..", "dotfiles", "update-all.yaml"), link); err != nil {
			t.Fatalf("symlink: %v", err)
		}

		if _, err := NewStore(link).Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false); err != nil {
			t.Fatalf("Add() via relative symlink error = %v", err)
		}
		info, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("link mode = %v, want symlink intact", info.Mode())
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatalf("read target: %v", err)
		}
		if !strings.Contains(string(data), "my-tool") {
			t.Fatalf("target not updated: %s", data)
		}
	})

	t.Run("dangling symlink errors", func(t *testing.T) {
		dir := t.TempDir()
		link := filepath.Join(dir, "config.yaml")
		missing := filepath.Join(dir, "missing.yaml")
		if err := os.Symlink(missing, link); err != nil {
			t.Fatalf("symlink: %v", err)
		}
		_, err := NewStore(link).Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false)
		if err == nil || !strings.Contains(err.Error(), "dangling symlink") {
			t.Fatalf("Add() dangling symlink error = %v, want dangling symlink", err)
		}
		info, err := os.Lstat(link)
		if err != nil {
			t.Fatalf("lstat link: %v", err)
		}
		if info.Mode()&os.ModeSymlink == 0 {
			t.Fatalf("link mode = %v, want symlink intact", info.Mode())
		}
		if _, err := os.Stat(missing); !os.IsNotExist(err) {
			t.Fatalf("dangling target was created: %v", err)
		}

		doc := ConfigDoc{Version: ConfigVersion, Sections: []SectionSpec{
			{ID: "my-tool", Steps: []StepSpec{{Run: "my-tool update"}}},
		}}
		if err := saveUserDoc(link, doc); err == nil || !strings.Contains(err.Error(), "dangling symlink") {
			t.Fatalf("saveUserDoc() dangling symlink error = %v, want dangling symlink", err)
		}
	})
}

func TestWriteRefusesInvalidExistingConfig(t *testing.T) {
	corrupt := []struct {
		name string
		yaml string
	}{
		{name: "wrong version", yaml: "version: 2\n"},
		{name: "unknown field", yaml: "version: 1\nbogus: true\n"},
		{name: "malformed", yaml: "version: 1\nsections: [\n"},
	}
	mutations := []struct {
		name string
		run  func(s *Store) ([]Section, error)
	}{
		{
			name: "Add",
			run: func(s *Store) ([]Section, error) {
				return s.Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false)
			},
		},
		{
			name: "Remove",
			run: func(s *Store) ([]Section, error) {
				return s.Remove("my-tool")
			},
		},
		{
			name: "UpdateSimple",
			run: func(s *Store) ([]Section, error) {
				return s.UpdateSimple("my-tool", "", "my-tool update")
			},
		},
	}

	for _, c := range corrupt {
		for _, m := range mutations {
			t.Run(c.name+"/"+m.name, func(t *testing.T) {
				path := filepath.Join(t.TempDir(), "config.yaml")
				writeStoreConfig(t, path, c.yaml)
				before, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read before: %v", err)
				}
				_, err = m.run(NewStore(path))
				if err == nil {
					t.Fatal("mutation error = nil, want invalid config error")
				}
				if !strings.Contains(err.Error(), path) {
					t.Fatalf("error = %v, want config path", err)
				}
				after, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("read after: %v", err)
				}
				if string(after) != string(before) {
					t.Fatalf("invalid config was modified: got %q, want %q", after, before)
				}
			})
		}
	}
}

func TestWriteRefusesInvalidDoc(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := saveUserDoc(path, ConfigDoc{Version: 2}); err == nil {
		t.Fatal("saveUserDoc(version 2) error = nil, want validation error")
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("invalid doc was written: %v", err)
	}
}

func TestStoreAddValidation(t *testing.T) {
	invalid := []struct {
		name       string
		in         AddInput
		wantSubstr string
	}{
		{name: "empty id", in: AddInput{Steps: []string{"x"}}, wantSubstr: "must match"},
		{name: "uppercase id", in: AddInput{ID: "My-Tool", Steps: []string{"x"}}, wantSubstr: "must match"},
		{name: "leading space id", in: AddInput{ID: " my-tool", Steps: []string{"x"}}, wantSubstr: "must match"},
		{name: "trailing space id", in: AddInput{ID: "my-tool ", Steps: []string{"x"}}, wantSubstr: "must match"},
		{name: "slash id", in: AddInput{ID: "my/tool", Steps: []string{"x"}}, wantSubstr: "must match"},
		{name: "no steps", in: AddInput{ID: "my-tool"}, wantSubstr: "steps"},
		{name: "empty steps", in: AddInput{ID: "my-tool", Steps: []string{}}, wantSubstr: "steps"},
		{name: "empty run", in: AddInput{ID: "my-tool", Steps: []string{""}}, wantSubstr: "run"},
		{name: "whitespace run", in: AddInput{ID: "my-tool", Steps: []string{"  \t "}}, wantSubstr: "run"},
		{name: "newline-only run", in: AddInput{ID: "my-tool", Steps: []string{"\n"}}, wantSubstr: "run"},
		{name: "one blank step among steps", in: AddInput{ID: "my-tool", Steps: []string{"ok", " "}}, wantSubstr: "run"},
		{name: "require space", in: AddInput{ID: "my-tool", Require: "my tool", Steps: []string{"x"}}, wantSubstr: "require"},
		{name: "require trailing space", in: AddInput{ID: "my-tool", Require: "my-tool ", Steps: []string{"x"}}, wantSubstr: "require"},
		{name: "require leading space", in: AddInput{ID: "my-tool", Require: " my-tool", Steps: []string{"x"}}, wantSubstr: "require"},
		{name: "require tab", in: AddInput{ID: "my-tool", Require: "my\ttool", Steps: []string{"x"}}, wantSubstr: "require"},
		{name: "require newline", in: AddInput{ID: "my-tool", Require: "my\ntool", Steps: []string{"x"}}, wantSubstr: "require"},
	}
	for _, tt := range invalid {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			_, err := NewStore(path).Add(tt.in, false)
			if err == nil || !strings.Contains(err.Error(), tt.wantSubstr) {
				t.Fatalf("Add(%+v) error = %v, want substring %q", tt.in, err, tt.wantSubstr)
			}
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatalf("invalid Add created config file: %v", err)
			}
		})
	}

	t.Run("supports multiple steps", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		if _, err := NewStore(path).Add(AddInput{
			ID:    "multi",
			Steps: []string{"multi one", "multi two"},
		}, false); err != nil {
			t.Fatalf("Add(multi) error = %v", err)
		}
		doc, err := loadUserDoc(path)
		if err != nil {
			t.Fatalf("loadUserDoc() error = %v", err)
		}
		if len(doc.Sections) != 1 || len(doc.Sections[0].Steps) != 2 ||
			doc.Sections[0].Steps[0].Run != "multi one" ||
			doc.Sections[0].Steps[1].Run != "multi two" {
			t.Fatalf("multi spec = %+v", doc.Sections)
		}
	})

	t.Run("normalizes label and run", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "config.yaml")
		s := NewStore(path)

		sections, err := s.Add(AddInput{ID: "one", Label: "   ", Steps: []string{"  one update  "}}, false)
		if err != nil {
			t.Fatalf("Add(one) error = %v", err)
		}
		if sec := sectionByID(t, sections, "one"); sec.Label != "one" {
			t.Fatalf("one Label = %q, want default id", sec.Label)
		}
		if _, err := s.Add(AddInput{ID: "two", Label: "  two  ", Steps: []string{"two update"}}, false); err != nil {
			t.Fatalf("Add(two) error = %v", err)
		}
		if _, err := s.Add(AddInput{ID: "three", Label: "  Three Tool  ", Steps: []string{"three update"}}, false); err != nil {
			t.Fatalf("Add(three) error = %v", err)
		}
		doc, err := loadUserDoc(path)
		if err != nil {
			t.Fatalf("loadUserDoc() error = %v", err)
		}
		if got := specIDs(doc.Sections); !slices.Equal(got, []string{"one", "two", "three"}) {
			t.Fatalf("sections = %q", got)
		}
		if doc.Sections[0].Label != "" || doc.Sections[0].Steps[0].Run != "one update" {
			t.Fatalf("one spec = %+v, want omitted label and trimmed run", doc.Sections[0])
		}
		if doc.Sections[1].Label != "" {
			t.Fatalf("two label = %q, want omitted when equal to id", doc.Sections[1].Label)
		}
		if doc.Sections[2].Label != "Three Tool" {
			t.Fatalf("three label = %q, want trimmed Three Tool", doc.Sections[2].Label)
		}
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("read config: %v", err)
		}
		text := string(raw)
		if strings.Count(text, "label:") != 1 || !strings.Contains(text, "label: Three Tool") {
			t.Fatalf("only distinct label should be written: %s", text)
		}
	})
}

func TestWriteCreatesParentDirsAndMode(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a", "b", "config.yaml")
	s := NewStore(path)

	if _, err := s.Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false); err != nil {
		t.Fatalf("Add() error = %v", err)
	}
	for _, dir := range []string{filepath.Join(root, "a"), filepath.Join(root, "a", "b")} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatalf("stat %s: %v", dir, err)
		}
		if !info.IsDir() {
			t.Fatalf("%s is not a directory", dir)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("%s mode = %o, want 0755", dir, info.Mode().Perm())
		}
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatalf("stat config: %v", err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("config mode = %o, want 0644", info.Mode().Perm())
	}
}

func TestWriteErrors(t *testing.T) {
	validDoc := ConfigDoc{Version: ConfigVersion, Sections: []SectionSpec{
		{ID: "my-tool", Steps: []StepSpec{{Run: "my-tool update"}}},
	}}

	t.Run("path under regular file", func(t *testing.T) {
		root := t.TempDir()
		blocker := filepath.Join(root, "blocker")
		if err := os.WriteFile(blocker, []byte("not a directory"), 0o644); err != nil {
			t.Fatalf("write blocker: %v", err)
		}
		path := filepath.Join(blocker, "config.yaml")
		if _, err := NewStore(path).Add(AddInput{ID: "my-tool", Steps: []string{"my-tool update"}}, false); err == nil {
			t.Fatal("Add() under regular file error = nil, want error")
		}
		if err := saveUserDoc(path, validDoc); err == nil {
			t.Fatal("saveUserDoc() under regular file error = nil, want error")
		}
		data, err := os.ReadFile(blocker)
		if err != nil {
			t.Fatalf("read blocker: %v", err)
		}
		if string(data) != "not a directory" {
			t.Fatalf("blocker modified: %q", data)
		}
	})

	t.Run("target is directory", func(t *testing.T) {
		root := t.TempDir()
		target := filepath.Join(root, "config.yaml")
		if err := os.MkdirAll(target, 0o755); err != nil {
			t.Fatalf("mkdir target: %v", err)
		}
		if err := saveUserDoc(target, validDoc); err == nil {
			t.Fatal("saveUserDoc(target directory) error = nil, want error")
		}
		info, err := os.Stat(target)
		if err != nil || !info.IsDir() {
			t.Fatalf("target directory changed: info=%v err=%v", info, err)
		}
		entries, err := os.ReadDir(root)
		if err != nil {
			t.Fatalf("read root: %v", err)
		}
		if len(entries) != 1 {
			t.Fatalf("temp file left behind: %d entries", len(entries))
		}
	})
}
