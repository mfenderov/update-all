package updater

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

func TestSimpleToolSections(t *testing.T) {
	testSimpleSections(t, []simpleSectionCase{
		{
			id:       "uv",
			tool:     "uv",
			commands: []string{"uv self update", "uv tool upgrade --all"},
		},
		{
			id:       "gh-extensions",
			tool:     "gh",
			commands: []string{"gh extension upgrade --all"},
		},
		{
			id:       "pipx",
			tool:     "pipx",
			commands: []string{"pipx upgrade-all"},
		},
		{
			id:       "rclone",
			tool:     "rclone",
			commands: []string{"rclone selfupdate"},
		},
		{
			id:       "arduino",
			tool:     "arduino-cli",
			commands: []string{"arduino-cli update", "arduino-cli upgrade --run-post-install"},
		},
		{
			id:       "go-tools",
			tool:     "gup",
			commands: []string{"gup update"},
		},
	})
}

func TestCloudflaredExitCodes(t *testing.T) {
	tests := []struct {
		name   string
		code   int
		result Result
	}{
		{
			name:   "exit 0 is ok",
			code:   0,
			result: Result{Status: StatusOK},
		},
		{
			name:   "exit 11 is ok",
			code:   11,
			result: Result{Status: StatusOK},
		},
		{
			name:   "exit 1 fails",
			code:   1,
			result: Result{Status: StatusFailed, Note: "exit status 1"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := newStubEnv(t)
			env.installStub(t, "cloudflared", "exit "+strconv.Itoa(tt.code))
			sec := sectionByID(t, allFor("linux"), "cloudflared")
			if ok, reason := sec.Available(); !ok || reason != "" {
				t.Fatalf("Available() = (%v, %q), want (true, %q)", ok, reason, "")
			}

			res := sec.Run(context.Background(), func(string) {})
			if res.Status != tt.result.Status || res.Note != tt.result.Note {
				t.Fatalf("Run() = %+v, want %+v", res, tt.result)
			}
			if tt.result.Status == StatusFailed {
				if res.Failure == nil || res.Failure.StepIndex != 0 || res.Failure.Command != "cloudflared update" {
					t.Fatalf("Failure = %+v, want step 0 cloudflared update", res.Failure)
				}
				if res.Failure.ExitCode == nil || *res.Failure.ExitCode != tt.code {
					t.Fatalf("Failure.ExitCode = %v, want %d", res.Failure.ExitCode, tt.code)
				}
			} else if res.Failure != nil {
				t.Fatalf("Failure = %+v, want nil", res.Failure)
			}
			assertLog(t, env.logPath, "cloudflared update")
		})
	}
}

func TestSdkmanAvailability(t *testing.T) {
	t.Setenv("SDKMAN_DIR", "")
	env := newStubEnv(t)
	sec := sectionByID(t, allFor("linux"), "sdkman")

	if ok, reason := sec.Available(); ok || reason != "" {
		t.Fatalf("Available() without init = (%v, %q), want (false, %q)", ok, reason, "")
	}

	root := filepath.Join(env.homeDir, ".sdkman")
	mustWriteSdkmanInit(t, root)
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with HOME init = (%v, %q), want (true, %q)", ok, reason, "")
	}

	custom := filepath.Join(t.TempDir(), "custom-sdkman")
	mustWriteSdkmanInit(t, custom)
	t.Setenv("SDKMAN_DIR", custom)
	if ok, reason := sec.Available(); !ok || reason != "" {
		t.Fatalf("Available() with SDKMAN_DIR init = (%v, %q), want (true, %q)", ok, reason, "")
	}
}

func TestSdkmanRunsConfiguredSteps(t *testing.T) {
	tests := []struct {
		name      string
		config    string
		hasConfig bool
		want      []string
	}{
		{
			name:      "feature enabled",
			config:    "sdkman_selfupdate_feature=true\n",
			hasConfig: true,
			want: []string{
				"sdk selfupdate auto=true",
				"sdk update auto=true",
				"sdk upgrade auto=true",
			},
		},
		{
			name:      "feature enabled with export and quotes",
			config:    "  export sdkman_selfupdate_feature=\"true\"  \n",
			hasConfig: true,
			want: []string{
				"sdk selfupdate auto=true",
				"sdk update auto=true",
				"sdk upgrade auto=true",
			},
		},
		{
			name:      "feature disabled",
			config:    "sdkman_selfupdate_feature=false\n",
			hasConfig: true,
			want: []string{
				"sdk update auto=true",
				"sdk upgrade auto=true",
			},
		},
		{
			name:      "missing config",
			hasConfig: false,
			want: []string{
				"sdk update auto=true",
				"sdk upgrade auto=true",
			},
		},
		{
			name:      "malformed config",
			config:    "sdkman_selfupdate_feature\nnot a config line\n",
			hasConfig: true,
			want: []string{
				"sdk update auto=true",
				"sdk upgrade auto=true",
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SDKMAN_DIR", "")
			env := newStubEnv(t)
			root := filepath.Join(env.homeDir, ".sdkman")
			mustWriteSdkmanInit(t, root)
			if tt.hasConfig {
				mustMkdirAll(t, filepath.Join(root, "etc"))
				configPath := filepath.Join(root, "etc", "config")
				if err := os.WriteFile(configPath, []byte(tt.config), 0o644); err != nil {
					t.Fatalf("write config %s: %v", configPath, err)
				}
			}
			linkBash(t, env.binDir)

			sec := sectionByID(t, allFor("linux"), "sdkman")
			if ok, reason := sec.Available(); !ok || reason != "" {
				t.Fatalf("Available() = (%v, %q), want (true, %q)", ok, reason, "")
			}

			res := sec.Run(context.Background(), func(string) {})
			if res != (Result{Status: StatusOK}) {
				t.Fatalf("Run() = %+v, want OK", res)
			}
			assertLog(t, env.logPath, tt.want...)
		})
	}
}

func mustWriteSdkmanInit(t *testing.T, root string) {
	t.Helper()
	mustMkdirAll(t, filepath.Join(root, "bin"))
	body := `sdk() {
	printf 'sdk %s auto=%s\n' "$*" "$sdkman_auto_answer" >> "$STUB_LOG"
}
`
	path := filepath.Join(root, "bin", "sdkman-init.sh")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatalf("write sdkman init %s: %v", path, err)
	}
}

func linkBash(t *testing.T, dir string) {
	t.Helper()
	if err := os.Symlink("/bin/bash", filepath.Join(dir, "bash")); err != nil {
		t.Fatalf("symlink bash: %v", err)
	}
}

func TestCargoPackages(t *testing.T) {
	t.Run("cargo-install-update present", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "cargo", "")
		env.installStub(t, "cargo-install-update", "")
		sec := sectionByID(t, allFor("linux"), "cargo-packages")

		if ok, reason := sec.Available(); !ok || reason != "" {
			t.Fatalf("Available() = (%v, %q), want (true, %q)", ok, reason, "")
		}
		res := sec.Run(context.Background(), func(string) {})
		if res != (Result{Status: StatusOK}) {
			t.Fatalf("Run() = %+v, want OK", res)
		}
		assertLog(t, env.logPath, "cargo install-update -a")
	})

	t.Run("cargo only", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "cargo", "")
		sec := sectionByID(t, allFor("linux"), "cargo-packages")

		if ok, reason := sec.Available(); ok || reason != "install cargo-update" {
			t.Fatalf("Available() = (%v, %q), want (false, %q)", ok, reason, "install cargo-update")
		}
	})

	t.Run("neither installed", func(t *testing.T) {
		newStubEnv(t)
		sec := sectionByID(t, allFor("linux"), "cargo-packages")

		if ok, reason := sec.Available(); ok || reason != "" {
			t.Fatalf("Available() = (%v, %q), want (false, %q)", ok, reason, "")
		}
	})
}
