package updater

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"testing"
)

type simpleSectionCase struct {
	id       string
	tool     string
	commands []string
}

func testSimpleSections(t *testing.T, cases []simpleSectionCase) {
	t.Helper()
	for _, tt := range cases {
		t.Run(tt.id, func(t *testing.T) {
			env := newStubEnv(t)
			sec := sectionByID(t, allFor("linux"), tt.id)
			if sec.Label != tt.id {
				t.Fatalf("Label = %q, want %q", sec.Label, tt.id)
			}

			if ok, reason := sec.Available(); ok || reason != "" {
				t.Fatalf("Available() without stub = (%v, %q), want (false, %q)", ok, reason, "")
			}

			env.installStub(t, tt.tool, "")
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

func installStubInDir(t *testing.T, dir, name, body string) string {
	t.Helper()
	script := "#!/bin/sh\n" + stubLogScript + body + "\n"
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(script), 0o755); err != nil {
		t.Fatalf("write stub %s: %v", path, err)
	}
	return path
}

func TestSimpleAgentSections(t *testing.T) {
	testSimpleSections(t, []simpleSectionCase{
		{
			id:       "pi",
			tool:     "pi",
			commands: []string{"pi update --all", "pi update --models"},
		},
		{
			id:   "copilot",
			tool: "copilot",
			commands: []string{
				"copilot update",
				"copilot plugin marketplace update",
				"copilot plugin update --all",
			},
		},
		{
			id:   "crush-providers",
			tool: "crush",
			commands: []string{
				"crush update-providers",
				"crush update-providers --source=hyper",
			},
		},
		{
			id:       "cursor-agent",
			tool:     "cursor-agent",
			commands: []string{"cursor-agent update"},
		},
		{
			id:       "antigravity-cli",
			tool:     "agy",
			commands: []string{"agy update"},
		},
		{
			id:       "hermes-agent",
			tool:     "hermes",
			commands: []string{"hermes update"},
		},
	})
}

func TestCopilotMarketplaceFailureOnlyWarns(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "copilot", `if [ "$1 $2" = "plugin marketplace" ]; then exit 1; fi`)
	sec := sectionByID(t, allFor("linux"), "copilot")

	var lines []string
	res := sec.Run(context.Background(), func(line string) {
		lines = append(lines, line)
	})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK with empty note", res)
	}
	if !slices.Contains(lines, "warning: copilot: exit status 1") {
		t.Fatalf("emitted lines = %q, want copilot marketplace warning", lines)
	}
	assertLog(t, env.logPath,
		"copilot update",
		"copilot plugin marketplace update",
		"copilot plugin update --all",
	)
}

func TestClaudePluginFiltering(t *testing.T) {
	t.Run("updates only non-builtin plugins", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "claude", `if [ "$1 $2 $3" = "plugin list --json" ]; then
	printf '%s\n' '[{"id":"keep@market"},{"id":"x@inline"},{"id":"y@skills-dir"},{"id":"z@synced"},{"id":"b@builtin"}]'
fi`)
		sec := sectionByID(t, allFor("linux"), "claude")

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
		assertLog(t, env.logPath,
			"claude update",
			"claude plugin marketplace update",
			"claude plugin list --json",
			"claude plugin update -y keep@market",
		)
	})

	t.Run("marketplace failure only warns", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "claude", `if [ "$1 $2 $3" = "plugin marketplace update" ]; then exit 1; fi
if [ "$1 $2 $3" = "plugin list --json" ]; then
	printf '%s\n' '[{"id":"keep@market"}]'
fi`)
		sec := sectionByID(t, allFor("linux"), "claude")

		var lines []string
		res := sec.Run(context.Background(), func(line string) {
			lines = append(lines, line)
		})
		if res != (Result{Status: StatusOK}) {
			t.Fatalf("Run() = %+v, want OK with empty note", res)
		}
		if !slices.Contains(lines, "warning: claude: exit status 1") {
			t.Fatalf("emitted lines = %q, want claude marketplace warning", lines)
		}
		assertLog(t, env.logPath,
			"claude update",
			"claude plugin marketplace update",
			"claude plugin list --json",
			"claude plugin update -y keep@market",
		)
	})

	t.Run("one plugin failure still updates others", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "claude", `if [ "$1 $2 $3" = "plugin list --json" ]; then
	printf '%s\n' '[{"id":"a@market"},{"id":"b@market"}]'
fi
case "$*" in
	"plugin update -y a@market") exit 1 ;;
esac`)
		sec := sectionByID(t, allFor("linux"), "claude")

		res := sec.Run(context.Background(), func(string) {})
		if res.Status != StatusFailed || res.Note != "exit status 1" {
			t.Fatalf("Run() = %+v, want Failed with exit status 1", res)
		}
		if res.Failure == nil || res.Failure.StepIndex != 0 || res.Failure.Command != "claude plugin update -y a@market" {
			t.Fatalf("Failure = %+v, want step 0 claude plugin update -y a@market", res.Failure)
		}
		if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
			t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
		}
		assertLog(t, env.logPath,
			"claude update",
			"claude plugin marketplace update",
			"claude plugin list --json",
			"claude plugin update -y a@market",
			"claude plugin update -y b@market",
		)
	})
}

func TestClaudeUpdateFailureStillRunsLaterSteps(t *testing.T) {
	env := newStubEnv(t)
	env.installStub(t, "claude", `if [ "$*" = "update" ]; then exit 1; fi
if [ "$1 $2 $3" = "plugin list --json" ]; then
	printf '%s\n' '[{"id":"keep@market"}]'
fi`)
	sec := sectionByID(t, allFor("linux"), "claude")

	res := sec.Run(context.Background(), func(string) {})
	if res.Status != StatusFailed || res.Note != "exit status 1" {
		t.Fatalf("Run() = %+v, want Failed with exit status 1", res)
	}
	if res.Failure == nil || res.Failure.StepIndex != 0 || res.Failure.Command != "claude update" {
		t.Fatalf("Failure = %+v, want step 0 claude update", res.Failure)
	}
	if res.Failure.ExitCode == nil || *res.Failure.ExitCode != 1 {
		t.Fatalf("Failure.ExitCode = %v, want 1", res.Failure.ExitCode)
	}
	assertLog(t, env.logPath,
		"claude update",
		"claude plugin marketplace update",
		"claude plugin list --json",
		"claude plugin update -y keep@market",
	)
}

func TestCombineResultsPreservesFailure(t *testing.T) {
	exit := 2
	failed := Result{
		Status:  StatusFailed,
		Note:    "exit status 2",
		Failure: &Failure{StepIndex: 1, Command: "claude plugin update -y x@market", ExitCode: &exit},
	}

	if got := combineResults(failed, Result{Status: StatusOK}); got != failed {
		t.Fatalf("combineResults(failed, ok) = %+v, want %+v", got, failed)
	}
	if got := combineResults(Result{Status: StatusOK}, failed); got != failed {
		t.Fatalf("combineResults(ok, failed) = %+v, want %+v", got, failed)
	}
}

func TestClaudeMalformedJSONIsNotFailure(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{
			name: "invalid json",
			body: `if [ "$1 $2 $3" = "plugin list --json" ]; then printf '%s\n' 'not-json'; fi`,
		},
		{
			name: "empty list",
			body: `if [ "$1 $2 $3" = "plugin list --json" ]; then printf '%s\n' '[]'; fi`,
		},
		{
			name: "list command error",
			body: `if [ "$1 $2 $3" = "plugin list --json" ]; then exit 1; fi`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newStubEnv(t)
			env.installStub(t, "claude", tt.body)
			sec := sectionByID(t, allFor("linux"), "claude")

			res := sec.Run(context.Background(), func(string) {})
			if res != (Result{Status: StatusOK}) {
				t.Fatalf("Run() = %+v, want OK", res)
			}
			assertLog(t, env.logPath,
				"claude update",
				"claude plugin marketplace update",
				"claude plugin list --json",
			)
		})
	}
}

func TestClaudeOversizedPluginListSkipsPluginUpdates(t *testing.T) {
	env := newStubEnv(t)
	// Valid JSON followed by more than 4 MiB of spaces: an uncapped read
	// would parse this and update keep@market; a capped read must skip
	// plugin updates entirely (fail-open, not a section failure).
	env.installStub(t, "claude", `if [ "$1 $2 $3" = "plugin list --json" ]; then
	printf '%s' '[{"id":"keep@market"}]'
	printf '%4194304s' ''
fi`)
	sec := sectionByID(t, allFor("linux"), "claude")

	res := sec.Run(context.Background(), func(string) {})
	if res != (Result{Status: StatusOK}) {
		t.Fatalf("Run() = %+v, want OK (oversized plugin list is not a failure)", res)
	}
	assertLog(t, env.logPath,
		"claude update",
		"claude plugin marketplace update",
		"claude plugin list --json",
	)
}

func TestCodexAvailabilityAndRun(t *testing.T) {
	t.Run("missing", func(t *testing.T) {
		newStubEnv(t)
		sec := sectionByID(t, allFor("linux"), "codex")
		if ok, reason := sec.Available(); ok || reason != "" {
			t.Fatalf("Available() without codex = (%v, %q), want (false, %q)", ok, reason, "")
		}
	})

	t.Run("other path", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "codex", "")
		sec := sectionByID(t, allFor("linux"), "codex")
		if ok, reason := sec.Available(); ok || reason != "package-manager install" {
			t.Fatalf("Available() with non-local codex = (%v, %q), want (false, %q)",
				ok, reason, "package-manager install")
		}
	})

	t.Run("local bin", func(t *testing.T) {
		env := newStubEnv(t)
		localBin := filepath.Join(env.homeDir, ".local", "bin")
		mustMkdirAll(t, localBin)
		installStubInDir(t, localBin, "codex", "")
		t.Setenv("PATH", localBin)

		sec := sectionByID(t, allFor("linux"), "codex")
		if ok, reason := sec.Available(); !ok || reason != "" {
			t.Fatalf("Available() with local codex = (%v, %q), want (true, %q)", ok, reason, "")
		}

		res := sec.Run(context.Background(), func(string) {})
		if res != (Result{Status: StatusOK}) {
			t.Fatalf("Run() = %+v, want OK", res)
		}
		assertLog(t, env.logPath, "codex update")
	})
}

func TestAllIncludesAgentAndToolOrderPrefix(t *testing.T) {
	want := []string{
		"brew",
		"oh-my-zsh",
		"npm",
		"pnpm",
		"bun",
		"rustup",
		"opencode",
		"opencode-service",
		"claude",
		"pi",
		"copilot",
		"crush-providers",
		"codex",
		"cursor-agent",
		"antigravity-cli",
		"hermes-agent",
		"uv",
		"gh-extensions",
		"pipx",
		"cloudflared",
		"rclone",
		"arduino",
		"sdkman",
		"cargo-packages",
		"go-tools",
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
