package updater

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
)

func allEmbeddedIDs() []string {
	doc := decodeBuiltinDoc()
	ids := make([]string, 0, len(doc.Sections))
	for _, spec := range doc.Sections {
		ids = append(ids, spec.ID)
	}
	return ids
}

func enabledValue(spec SectionSpec) (bool, bool) {
	if spec.Enabled == nil {
		return false, false
	}
	return *spec.Enabled, true
}

func assertSpecialDefault(t *testing.T, spec, embedded SectionSpec) {
	t.Helper()
	if spec.Special != embedded.Special {
		t.Fatalf("section %q Special = %q, want %q", spec.ID, spec.Special, embedded.Special)
	}
	if spec.Label != "" || spec.Platform != nil || spec.Require != "" ||
		spec.Sudo || spec.Interactive || spec.Steps != nil {
		t.Fatalf("special default %q has extra fields: %+v", spec.ID, spec)
	}
}

func assertDeclarativeDefault(t *testing.T, spec, embedded SectionSpec) {
	t.Helper()
	if spec.Label != embedded.Label || spec.Require != embedded.Require ||
		spec.Sudo != embedded.Sudo || spec.Interactive != embedded.Interactive {
		t.Fatalf("section %q fields = %+v, want embedded %+v", spec.ID, spec, embedded)
	}
	if !slices.Equal(spec.Platform, embedded.Platform) {
		t.Fatalf("section %q Platform = %q, want %q", spec.ID, spec.Platform, embedded.Platform)
	}
	if !reflect.DeepEqual(spec.Steps, embedded.Steps) {
		t.Fatalf("section %q Steps = %+v, want %+v", spec.ID, spec.Steps, embedded.Steps)
	}
}

func assertSameSections(t *testing.T, got, want []Section) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("sections len = %d, want %d\ngot:  %q\nwant: %q",
			len(got), len(want), ids(got), ids(want))
	}
	for i := range want {
		g, w := got[i], want[i]
		if g.ID != w.ID || g.Label != w.Label || g.Require != w.Require ||
			g.Source != w.Source || g.Sudo != w.Sudo ||
			g.Editable != w.Editable || g.EditBlock != w.EditBlock ||
			!slices.Equal(g.Platform, w.Platform) || !slices.Equal(g.Steps, w.Steps) ||
			(g.Interactive != nil) != (w.Interactive != nil) ||
			(g.Run != nil) != (w.Run != nil) ||
			(g.Available != nil) != (w.Available != nil) {
			t.Fatalf("section %d = %+v, want %+v", i, g, w)
		}
	}
}

func assertSpecEnabled(t *testing.T, doc ConfigDoc, id string, want, wantSet bool) {
	t.Helper()
	idx := sectionSpecIndex(doc.Sections, id)
	if idx < 0 {
		t.Fatalf("section %q not found", id)
	}
	enabled, set := enabledValue(doc.Sections[idx])
	if set != wantSet || (wantSet && enabled != want) {
		t.Fatalf("section %q Enabled = %v (set=%v), want %v (set=%v)",
			id, enabled, set, want, wantSet)
	}
}

func TestInitNewFileWritesFullDefaults(t *testing.T) {
	newStubEnv(t)
	path := filepath.Join(t.TempDir(), "update-all", "config.yaml")
	store := NewStore(path)
	wantSections := allFor(runtime.GOOS)

	result, err := store.Init()
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if result.Existed {
		t.Fatal("Init().Existed = true, want false for missing file")
	}
	wantIDs := allEmbeddedIDs()
	if !slices.Equal(result.Added, wantIDs) {
		t.Fatalf("Init().Added = %q, want %q", result.Added, wantIDs)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc(init) error = %v", err)
	}
	if doc.Version != ConfigVersion {
		t.Fatalf("Version = %d, want %d", doc.Version, ConfigVersion)
	}
	if len(doc.Disabled) != 0 {
		t.Fatalf("Disabled = %q, want empty", doc.Disabled)
	}
	if got := specIDs(doc.Sections); !slices.Equal(got, wantIDs) {
		t.Fatalf("initialized section IDs = %q, want %q", got, wantIDs)
	}
	for _, spec := range doc.Sections {
		if enabled, ok := enabledValue(spec); !ok || !enabled {
			t.Fatalf("section %q Enabled = %v (set=%v), want true", spec.ID, enabled, ok)
		}
		if spec.OS {
			t.Fatalf("section %q OS = true, want omitted", spec.ID)
		}
		embedded := embeddedSpecByID(t, spec.ID)
		if embedded.Special != "" {
			assertSpecialDefault(t, spec, embedded)
			continue
		}
		if spec.Special != "" {
			t.Fatalf("section %q Special = %q, want empty", spec.ID, spec.Special)
		}
		assertDeclarativeDefault(t, spec, embedded)
	}

	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read initialized config: %v", err)
	}
	text := string(raw)
	if !strings.HasPrefix(text, "version: 1\n") || !strings.HasSuffix(text, "\n") {
		t.Fatalf("initialized config framing = %q", text)
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "os:") {
			t.Fatalf("initialized config contains internal os field:\n%s", text)
		}
	}
	if !strings.Contains(text, "enabled: true") {
		t.Fatalf("initialized config missing enabled: true:\n%s", text)
	}

	if err := store.Validate(); err != nil {
		t.Fatalf("Validate(init) error = %v", err)
	}
	gotSections, err := store.Load()
	if err != nil {
		t.Fatalf("Load(init) error = %v", err)
	}
	assertSameSections(t, gotSections, wantSections)
}

func TestInitExistingPreservesCustomAndOverrides(t *testing.T) {
	newStubEnv(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `version: 1
sections:
  - id: zeta
    label: Zeta Tool
    require: zeta
    enabled: false
    steps:
      - run: zeta update
        env:
          ZETA_MODE: "1"
  - id: brew
    label: My Brew
    require: brew
    platform: [linux, darwin]
    steps:
      - run: custom brew update
  - id: alpha
    steps:
      - run: alpha update
  - id: mas
    enabled: true
`)
	store := NewStore(path)

	result, err := store.Init()
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if !result.Existed {
		t.Fatal("Init().Existed = false, want true for existing file")
	}
	wantAdded := slices.DeleteFunc(slices.Clone(allEmbeddedIDs()), func(id string) bool {
		return id == "brew" || id == "mas"
	})
	if !slices.Equal(result.Added, wantAdded) {
		t.Fatalf("Init().Added = %q, want %q", result.Added, wantAdded)
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc(merged) error = %v", err)
	}
	if len(doc.Disabled) != 0 {
		t.Fatalf("Disabled = %q, want empty", doc.Disabled)
	}
	wantOrder := append(slices.Clone(allEmbeddedIDs()), "zeta", "alpha")
	if got := specIDs(doc.Sections); !slices.Equal(got, wantOrder) {
		t.Fatalf("merged section order = %q, want %q", got, wantOrder)
	}

	brew := doc.Sections[sectionSpecIndex(doc.Sections, "brew")]
	if brew.Label != "My Brew" || brew.Require != "brew" || brew.Enabled != nil ||
		!slices.Equal(brew.Platform, []string{"linux", "darwin"}) ||
		len(brew.Steps) != 1 || brew.Steps[0].Run != "custom brew update" {
		t.Fatalf("brew = %+v, want authored override preserved", brew)
	}
	mas := doc.Sections[sectionSpecIndex(doc.Sections, "mas")]
	if enabled, ok := enabledValue(mas); !ok || !enabled {
		t.Fatalf("mas Enabled = %v (set=%v), want explicit true", enabled, ok)
	}
	if mas.Special != "" || mas.Label != "" || mas.Require != "" || mas.Platform != nil ||
		mas.Sudo || mas.Interactive || mas.Steps != nil {
		t.Fatalf("mas = %+v, want toggle-only authored entry preserved", mas)
	}
	zeta := doc.Sections[sectionSpecIndex(doc.Sections, "zeta")]
	if zeta.Label != "Zeta Tool" || zeta.Require != "zeta" || zeta.Special != "" ||
		zeta.Enabled == nil || *zeta.Enabled || len(zeta.Steps) != 1 ||
		zeta.Steps[0].Run != "zeta update" || zeta.Steps[0].Env["ZETA_MODE"] != "1" {
		t.Fatalf("zeta = %+v, want authored custom preserved", zeta)
	}
	alpha := doc.Sections[sectionSpecIndex(doc.Sections, "alpha")]
	if alpha.Label != "" || alpha.Require != "" || alpha.Enabled != nil ||
		len(alpha.Steps) != 1 || alpha.Steps[0].Run != "alpha update" {
		t.Fatalf("alpha = %+v, want authored custom preserved", alpha)
	}
	assertSpecEnabled(t, doc, "npm", true, true)
	assertSpecEnabled(t, doc, "apt", true, true)
	assertSpecEnabled(t, doc, "claude", true, true)
	if claude := doc.Sections[sectionSpecIndex(doc.Sections, "claude")]; claude.Special != "claude" {
		t.Fatalf("claude = %+v, want special reference", claude)
	}

	rawBefore, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read merged config: %v", err)
	}
	result, err = store.Init()
	if err != nil {
		t.Fatalf("second Init() error = %v", err)
	}
	if !result.Existed || len(result.Added) != 0 {
		t.Fatalf("second Init() result = %+v, want Existed true with no Added", result)
	}
	rawAfter, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read config after second Init: %v", err)
	}
	if string(rawAfter) != string(rawBefore) {
		t.Fatalf("second Init changed config:\nbefore:\n%s\nafter:\n%s", rawBefore, rawAfter)
	}
}

func TestInitMigratesLegacyDisabled(t *testing.T) {
	newStubEnv(t)
	path := filepath.Join(t.TempDir(), "config.yaml")
	writeStoreConfig(t, path, `version: 1
disabled:
  - brew
  - npm
  - pnpm
  - mas
sections:
  - id: brew
    enabled: true
    steps:
      - run: custom brew update
  - id: npm
    label: Node Tool
    steps:
      - run: custom npm update
  - id: pnpm
    enabled: false
    steps:
      - run: custom pnpm update
  - id: uv
    steps:
      - run: custom uv update
`)
	store := NewStore(path)

	result, err := store.Init()
	if err != nil {
		t.Fatalf("Init() error = %v", err)
	}
	if !result.Existed {
		t.Fatal("Init().Existed = false, want true")
	}
	if !slices.Contains(result.Added, "mas") {
		t.Fatalf("Init().Added = %q, want mas added", result.Added)
	}
	for _, id := range []string{"brew", "npm", "pnpm", "uv"} {
		if slices.Contains(result.Added, id) {
			t.Fatalf("Init().Added = %q, must not contain existing %q", result.Added, id)
		}
	}

	doc, err := loadUserDoc(path)
	if err != nil {
		t.Fatalf("loadUserDoc(migrated) error = %v", err)
	}
	if len(doc.Disabled) != 0 {
		t.Fatalf("Disabled = %q, want cleared", doc.Disabled)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read migrated config: %v", err)
	}
	if strings.Contains(string(raw), "disabled:") {
		t.Fatalf("legacy disabled list still present:\n%s", raw)
	}
	assertSpecEnabled(t, doc, "brew", true, true)
	assertSpecEnabled(t, doc, "npm", false, true)
	assertSpecEnabled(t, doc, "pnpm", false, true)
	assertSpecEnabled(t, doc, "uv", false, false)
	assertSpecEnabled(t, doc, "mas", false, true)
	assertSpecEnabled(t, doc, "bun", true, true)

	npm := doc.Sections[sectionSpecIndex(doc.Sections, "npm")]
	if npm.Label != "Node Tool" || len(npm.Steps) != 1 || npm.Steps[0].Run != "custom npm update" {
		t.Fatalf("npm = %+v, want authored edit preserved", npm)
	}

	sections, err := store.Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	gotIDs := ids(sections)
	for _, id := range []string{"brew", "uv", "bun"} {
		if !slices.Contains(gotIDs, id) {
			t.Fatalf("Load() IDs = %q, missing enabled %q", gotIDs, id)
		}
	}
	for _, id := range []string{"npm", "pnpm", "mas"} {
		if slices.Contains(gotIDs, id) {
			t.Fatalf("Load() IDs = %q, must omit disabled %q", gotIDs, id)
		}
	}
	if brew := sectionByID(t, sections, "brew"); !slices.Equal(brew.Steps, []string{"custom brew update"}) {
		t.Fatalf("brew Steps = %q, want override preserved", brew.Steps)
	}
}

func TestInitInvalidExistingConfigUntouched(t *testing.T) {
	corrupt := []struct {
		name string
		yaml string
	}{
		{name: "wrong version", yaml: "version: 2\n"},
		{name: "unknown field", yaml: "version: 1\nbogus: true\n"},
		{name: "malformed", yaml: "version: 1\nsections: [\n"},
		{name: "invalid section", yaml: "version: 1\nsections:\n  - id: brew\n    label: only-label\n"},
	}
	for _, tc := range corrupt {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			writeStoreConfig(t, path, tc.yaml)
			before, err := os.ReadFile(path)
			if err != nil {
				t.Fatalf("read before: %v", err)
			}
			result, err := NewStore(path).Init()
			if err == nil {
				t.Fatal("Init() error = nil, want invalid config error")
			}
			if !strings.Contains(err.Error(), path) {
				t.Fatalf("Init() error = %v, want config path", err)
			}
			if result.Existed || len(result.Added) != 0 {
				t.Fatalf("Init() result = %+v, want zero on error", result)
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

func TestInitSymlinkWritesTarget(t *testing.T) {
	newStubEnv(t)
	dir := t.TempDir()
	targetDir := filepath.Join(dir, "dotfiles")
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		t.Fatalf("mkdir target dir: %v", err)
	}
	target := filepath.Join(targetDir, "update-all.yaml")
	if err := os.WriteFile(target, []byte(`version: 1
sections:
  - id: my-tool
    steps:
      - run: my-tool update
`), 0o600); err != nil {
		t.Fatalf("write target: %v", err)
	}
	link := filepath.Join(dir, "config.yaml")
	if err := os.Symlink(target, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}

	result, err := NewStore(link).Init()
	if err != nil {
		t.Fatalf("Init() via symlink error = %v", err)
	}
	if !result.Existed {
		t.Fatal("Init() via symlink Existed = false, want true")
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
	text := string(data)
	for _, want := range []string{"id: brew", "id: mas", "id: my-tool", "run: my-tool update"} {
		if !strings.Contains(text, want) {
			t.Fatalf("target missing %q:\n%s", want, text)
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "os:") {
			t.Fatalf("target contains internal os field:\n%s", text)
		}
	}
	entries, err := os.ReadDir(targetDir)
	if err != nil {
		t.Fatalf("read target dir: %v", err)
	}
	if len(entries) != 1 {
		t.Fatalf("target dir entries = %d, want only target file", len(entries))
	}
}

func TestInitDanglingSymlinkErrors(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(dir, "config.yaml")
	missing := filepath.Join(dir, "missing.yaml")
	if err := os.Symlink(missing, link); err != nil {
		t.Fatalf("symlink: %v", err)
	}
	_, err := NewStore(link).Init()
	if err == nil || !strings.Contains(err.Error(), "dangling symlink") {
		t.Fatalf("Init() dangling symlink error = %v, want dangling symlink", err)
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatalf("dangling target was created: %v", err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatalf("lstat link: %v", err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("link mode = %v, want symlink intact", info.Mode())
	}
}
