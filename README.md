# update-all

One command to update development tools on macOS and Linux. `update-all` is a
Go program with a terminal UI and a scriptable CLI.

## Install

With npm:

```sh
npm install -g @mfenderov/update-all
```

With bun:

```sh
bun install -g @mfenderov/update-all
```

The npm package downloads the binary for your platform from the GitHub
Release during install. If install scripts are disabled (for example by pnpm,
`--ignore-scripts`, or `--strict-allow-scripts`), the binary is downloaded on
the first run instead. The download needs network access to GitHub and can use
`HTTPS_PROXY`, `HTTP_PROXY`, and `NO_PROXY`.

With Go:

```sh
go install github.com/mfenderov/update-all/v2@latest
```

From a GitHub Release, download the file for your platform, make it
executable, and put it on your `PATH`:

| Platform | File |
| --- | --- |
| Linux x86_64 | `update-all-linux-amd64` |
| Linux ARM64 | `update-all-linux-arm64` |
| macOS x86_64 | `update-all-darwin-amd64` |
| macOS ARM64 | `update-all-darwin-arm64` |

For example, on Linux x86_64:

```sh
curl -fsSL https://github.com/mfenderov/update-all/releases/latest/download/update-all-linux-amd64 -o ~/.local/bin/update-all
chmod +x ~/.local/bin/update-all
```

If an old shell-script copy is at `~/.local/bin/update-all`, remove it first.
It can hide the new binary.

## Usage

Run it with no arguments:

```sh
update-all
```

Bare `update-all` has no flags. It reads the config file if one exists. On a
terminal, `update-all` shows a checklist. When standard input or standard
output is not a terminal, or `TERM` is empty or `dumb`, it runs in plain mode.
Plain mode runs the available sections that are selected by default, in order,
and prints progress as text. It never runs interactive sections.

A config error prints a message to standard error and exits with code 2.
Nothing runs.

On a terminal, the checklist lists available sections first, then unavailable
sections. Unavailable rows are dimmed, have no checkbox, and show
`(unavailable)` with the reason when there is one, for example
`(unavailable: missing command: my-tool)`. The cursor can move to unavailable
rows. Custom sections show `(custom)`. Disabled sections are omitted.

The keys are:

| Key | Action |
| --- | --- |
| `↑` / `↓` or `k` / `j` | Move |
| `space` | Select or clear an available section |
| `a` | Select all available sections, or clear all if all are selected |
| `enter` | Start the selected sections |
| `n` | Add a custom section |
| `e` | Edit the custom section under the cursor |
| `d` | Delete the custom section under the cursor |
| `q` or `ctrl+c` | Quit |

`n`, `e`, and `d` manage custom sections:

- `n` opens the add form. The fields are ID, Label (optional), and Command.
  The new section uses `require: <id>` and both platforms. The form shows
  these two values as read-only.
- `e` edits a custom section only when it is simple: one step, one single-line
  command, and no `env`, `ok_codes`, `ok_patterns`, `best_effort`, `sudo`, or
  `interactive`. For other custom sections, a note points to the YAML file,
  for example `edit in YAML: env`. Built-in sections cannot be edited.
- `d` deletes a custom section after a `delete <id>? y/n` prompt. `y` deletes.
  Any other key cancels, except `ctrl+c` quits. Built-in sections cannot be
  deleted; the note tells you to disable them in YAML.
- In the form, `tab` / `shift+tab` or `↑` / `↓` move between fields, `enter`
  saves, and `esc` cancels. In edit mode the ID is locked. `require` and
  `platform` are read-only. Edit them and advanced fields in the YAML file.

Unavailable custom rows can be edited when simple, or deleted. If a new
section is unavailable, the checklist shows a note with the reason.

During a run, `ctrl+c` cancels the current command and shows the summary.
`pgup` and `pgdown` scroll the log. In the summary, `↑` / `↓` selects a failed
section, `enter` shows or hides its log, and `q` quits. The exit code is 1 if
any section failed or the run was cancelled. It is 0 if no section failed.

### Operating system updates and `sudo`

Operating system sections are selected by default. They run last. Custom
sections can set `sudo: true` to use the same `sudo` preflight and skip
behavior as operating system sections.

On a terminal, if a selected section needs `sudo`, `update-all` runs `sudo -v`
first, with the terminal attached. If authentication fails, the run does not
start.

In plain mode, and in `update-all run`, `update-all` checks `sudo` without a
password prompt. If `sudo` needs a password, it skips the section that needs
`sudo` and prints a skip note. A `sudo` skip does not fail the run.

On Linux, `release-upgrade` runs `do-release-upgrade`. It is interactive. It
is not selected by default. Plain mode and `update-all run` never run it.
Select it in the checklist if you want it.

The `opencode-service` section is skipped automatically inside an opencode
terminal.

### Command line

Bare `update-all` has no flags. Use a subcommand for CLI use:

| Command | Description |
| --- | --- |
| `update-all list [--all] [--json]` | List sections and their status |
| `update-all run [--json] [id...]` | Run default-selected sections, or named sections |
| `update-all add <id> [--label LABEL] [--require COMMAND \| --no-require] [--run COMMAND]... [--force]` | Add a custom section, or replace one with `--force` |
| `update-all remove <id>` | Remove a custom section |
| `update-all validate [--json]` | Validate the config file without running anything |
| `update-all help [command]` | Show general help or help for one command |

Flags can appear before or after positional arguments. Value flags accept
`--flag value` and `--flag=value`. `--` ends flag parsing. `-h` and `--help`
print help and exit 0. An unknown command or flag, or a missing value, prints
an error and a pointer to `update-all help` to standard error, and exits with
code 2.

The config path is `$XDG_CONFIG_HOME/update-all/config.yaml` when
`XDG_CONFIG_HOME` is set and absolute, otherwise
`$HOME/.config/update-all/config.yaml`. There is no CLI flag and no custom
environment variable for this path.

Exit codes:

| Code | Meaning |
| --- | --- |
| 0 | Success, or a run finished with no failed section |
| 1 | A run finished with a failed section or was cancelled |
| 2 | Usage, config, write, or selection error before running |

#### `list`

- Without `--all`: lists the current platform's effective sections (not
  disabled), including unavailable sections.
- With `--all`: also lists disabled built-ins and sections for other
  platforms, including custom sections whose `platform` excludes the current
  OS.
- Status precedence: `disabled`, `other-platform`, then `available` or
  `unavailable` with a reason. `available` is false for disabled and
  other-platform rows.
- Text format: `<id>\t<status>\t<source>` per line, with ` (<reason>)`
  appended when the reason is non-empty. Status values are `available`,
  `unavailable`, `disabled`, and `other-platform`. Source values are
  `builtin` and `custom`.
- JSON prints one object on stdout:

```json
{
  "config": "/home/me/.config/update-all/config.yaml",
  "sections": [
    {
      "id": "brew",
      "label": "brew",
      "source": "builtin",
      "platform": ["linux", "darwin"],
      "require": "brew",
      "steps": ["brew update", "brew upgrade", "brew cleanup"],
      "available": true,
      "reason": "",
      "interactive": false,
      "default_selected": true,
      "sudo": false,
      "disabled": false
    }
  ]
}
```

`steps` is `[]` for built-in Go sections. `require` is `""` when there is no
requirement. The exit code is 0 even when sections are unavailable.

#### `run`

- Without IDs: runs the default-selected available sections, same as plain
  mode. Sudo skips, interactive sections excluded, operating system sections
  last.
- With IDs: looks up each ID in the full built-in and custom catalog for all
  platforms. Duplicate IDs are ignored. Sections run in canonical order, not
  argument order. If any ID is invalid, all errors are printed, nothing runs,
  and the exit code is 2. Error codes are `unknown_section`,
  `disabled_section`, `platform_mismatch`, `unavailable_section`, and
  `interactive_section`.
- Text output is the same as plain mode. Progress, results, and the failure
  summary go to stdout. Standard error is empty for exit 0 and exit 1 runs.
- With `--json`, stdout gets NDJSON events, one per line:

```json
{"type":"section_start","id":"brew","label":"brew"}
{"type":"line","id":"brew","line":"..."}
{"type":"section_result","id":"brew","label":"brew","status":"ok","note":"","duration_ms":1234}
{"type":"summary","ok":true,"failed":[],"skipped":[]}
```

`status` is `ok`, `current`, `skipped`, or `failed`. Command stdout and
stderr lines become `line` events. Best-effort warnings stay
`warning: <name>: <note>` lines. `section_result` includes `failed_step`
(`{"index":1,"command":"..."}`) when a required step fails, and `exit_code`
only when that step process exited (start errors and cancellation omit it).
`summary` is the last event. `failed` and `skipped` contain section IDs. `ok`
is false when any section failed or the run was cancelled. A sudo skip is a
`section_result` with status `skipped` and note `needs sudo (no terminal)`.
- Cancellation: text mode keeps the plain output. In JSON mode, the
  interrupted section gets status `failed` with note `cancelled`, not-started
  sections get status `skipped` with note `cancelled`, `summary.ok` is false,
  and the exit code is 1.
- With `--json`, a pre-run error (exit 2) leaves stdout empty and writes one
  object on stderr:

```json
{"type":"error","code":"invalid_selection","message":"...","details":[{"id":"nope","code":"unknown_section","message":"..."}]}
```

`details` is present for selection errors. `code` is `usage`, `config`, or
`invalid_selection`.

#### `add` and `remove`

`add` and `remove` have no `--json` output; their errors are plain text on
stderr.

`update-all add <id> [--label LABEL] [--require COMMAND | --no-require] [--run COMMAND]... [--force]`

- At least one `--run` is required. Repeat `--run` for more steps, in order.
- Label defaults to the ID. Require defaults to the ID. Use `--no-require` or
  `--require ""` to make the section always available. `--require` and
  `--no-require` are mutually exclusive. `--require` must not contain
  whitespace.
- A new ID adds a custom section at the end. An existing custom ID is an
  error unless `--force` is set. With `--force`, the section is replaced in
  place using only the flags, and advanced fields (`platform`, `sudo`,
  `interactive`, `env`, `ok_codes`, `ok_patterns`, `best_effort`) reset to
  defaults.
- Built-in IDs always fail, even with `--force`.
- Success prints `added <id>` or `replaced <id>` to stdout. Errors print to
  stderr and exit 2.

`update-all remove <id>`

- Removes a custom section, including a section for another platform.
- A missing ID or a built-in ID is an error with exit 2. The built-in message
  says to disable built-ins in the config.
- Success prints `removed <id>`.

#### `validate`

`update-all validate [--json]` loads and validates the config and built-ins
without running anything.

- Text success: `config ok: <path>` on stdout, exit 0.
- JSON success: `{"ok":true,"config":"<path>"}` on stdout, exit 0.
- Failure: an error message on stderr (or one JSON error object with
  `--json`), exit 2.

#### `help`

`update-all help [command]`, `-h`, and `--help` print general help or help for
one command to stdout and exit 0. An unknown command exits 2.

## Configuration

The config file path is `$XDG_CONFIG_HOME/update-all/config.yaml` when
`XDG_CONFIG_HOME` is set and absolute. Otherwise it is
`$HOME/.config/update-all/config.yaml`. This rule is the same on Linux and
macOS. There is no CLI flag and no custom environment variable for the path.

If the path cannot be resolved because neither `XDG_CONFIG_HOME` nor `HOME`
is set, every command except `help` prints an error to stderr and exits with
code 2. A missing config file means no custom sections and no disabled
built-ins. `update-all` loads and validates the config before it shows the
TUI or runs a command. Read, parse, or validation errors go to stderr with
the config path (and the YAML line when available), exit with code 2, and
nothing runs.

If the config path is a symlink, writes resolve the target and update the
target file, so the symlink stays intact. A dangling symlink is a config
error.

### Schema version 1

```yaml
version: 1
disabled:
  - mas
sections:
  - id: my-tool
    label: My Tool
    platform: [linux, darwin]
    require: my-tool
    sudo: false
    steps:
      - run: my-tool self-update
      - run: my-tool plugins update
        best_effort: true
        ok_codes: [11]
        ok_patterns:
          - "already up to date"
        env:
          MY_TOOL_NO_PROMPT: "1"
```

Top-level fields:

- `version` required; must be `1`.
- `disabled` optional list of built-in section IDs. Only built-ins can be
  disabled. Any built-in ID from either platform is valid; disabling a
  built-in for the other platform has no effect. Duplicate IDs are errors.
  Custom section IDs in `disabled` are errors. Disabled sections are omitted
  from the effective section list.
- `sections` optional ordered list of custom sections. Order is preserved.
  Duplicate IDs are errors. A custom ID that equals any built-in ID on either
  platform is an error. Built-ins cannot be overridden; disable them or leave
  them enabled.

Section fields:

- `id` required; must match `^[a-z0-9][a-z0-9._-]*$`.
- `label` optional; empty is treated as omitted; default is `id`.
- `platform` optional non-empty list from `linux`, `darwin`; default is both.
  A custom section whose platform excludes the current OS is omitted from
  effective runs and the TUI, but still exists for `list --all`, `remove`,
  validation, and ID collision checks.
- `require` optional command name or path; must not contain whitespace. The
  section is available when `exec.LookPath` finds the command. Otherwise it is
  unavailable with reason `missing command: <require>`. Omitted or empty means
  the section is always available.
- `sudo` optional bool; default `false`. Uses the same terminal `sudo`
  preflight in the TUI and `sudo` skip in plain mode and `update-all run`.
  Rejected with `interactive: true`.
- `interactive` optional bool; default `false`. Interactive sections are not
  selected by default and never run in plain mode or `update-all run`. The TUI
  runs them in the terminal. They must have exactly one step with a non-empty
  `run`, may set `env`, and must not set `best_effort`, `ok_codes`,
  `ok_patterns`, or `sudo`.
- `steps` required non-empty list for non-interactive sections.
- `special` is internal to embedded built-ins and rejected in the user
  config.

Step fields:

- `run` required non-empty string. The step runs as `/bin/sh -c <run>` with
  the absolute shell path. Shell quoting is your responsibility.
- `best_effort` optional bool; default `false`. A failed best-effort step is
  a warning and does not fail the section.
- `ok_codes` optional list of integers `0..255`. These exit codes count as
  success. `0` is always success.
- `ok_patterns` optional list of non-empty strings. A non-zero exit whose
  combined output contains a pattern reports `current` (already current).
- `env` optional map from non-empty keys (no `=`) to string values. The pairs
  are added to the process environment in sorted key order.

Validation is strict. Unknown fields anywhere, wrong types, multiple YAML
documents, and invalid values are errors. All steps in a section run even if
an earlier step fails. A required step failure fails the section. A missing
command inside the shell reports shell output plus exit 127, as in a shell.

### Writing the config

The CLI (`add`, `remove`) and the TUI write the file atomically as canonical
YAML: 2-space indent, field order `version`, `disabled`, `sections`, and a
trailing newline. Comments and manual formatting are not preserved when the
CLI or TUI rewrites the file. Manual editing remains supported.

The TUI can add and edit simple single-command custom sections. TUI edits
change `label` and `command` and keep the section position, `require`, and
`platform`. The TUI can delete any custom section shown in the checklist. To
change `require` or `platform`, or to use advanced fields (`env`, `ok_codes`,
`ok_patterns`, `best_effort`, `sudo`, `interactive`, multiple steps), edit the
YAML file.

Mutations refuse to change a file that does not load and validate cleanly.
CLI write errors go to stderr and exit with code 2. TUI add/edit errors stay in
the form; a TUI delete error shows as a checklist note.

## What it updates

Sections run one at a time. Sections run only when their availability check
passes: simple built-ins check their tool on `PATH`, custom sections check
`require` when set (omitted means always available), and special built-ins
keep their own checks. All steps in a section run, even if an earlier step
fails. A required step failure fails the section. Normal commands run with
standard input closed, so they cannot wait for input.

Simple built-in sections are embedded YAML data in
`internal/updater/builtin.yaml`. Special built-ins stay in Go code:
`oh-my-zsh`, `opencode-service`, `claude`, `codex`, `sdkman`, and
`cargo-packages`. Operating system sections also stay in Go code: `apt`,
`release-upgrade`, `softwareupdate`, and `mas`.

Effective order is:

1. Built-in non-OS sections (table order, minus disabled sections).
2. Custom sections in config order (current platform only).
3. Operating system sections for the current OS (minus disabled sections).

Operating system sections are always last.

| Section | Commands |
| --- | --- |
| brew | `brew update`, `brew upgrade`, `brew cleanup` |
| oh-my-zsh | The Oh My Zsh upgrade script, then `git pull --ff-only` in each custom plugin directory that is a git checkout |
| npm | `npm install -g npm`, `npm update -g` |
| pnpm | Update pnpm itself, then `pnpm update -g` |
| bun | `bun upgrade` (warning only on failure), then `bun update -g` |
| rustup | `rustup update` |
| opencode | `opencode update`, `opencode plugin update` |
| opencode-service | `opencode service restart` |
| claude | `claude update`, `claude plugin marketplace update` (warning only on failure), then `claude plugin update -y` for each updatable plugin from `claude plugin list --json` |
| pi | `pi update --all`, `pi update --models` |
| copilot | `copilot update`, `copilot plugin marketplace update` (warning only on failure), `copilot plugin update --all` |
| crush-providers | `crush update-providers`, `crush update-providers --source=hyper` |
| codex | `codex update`, only if the `codex` binary is in `~/.local/bin` |
| cursor-agent | `cursor-agent update` |
| antigravity-cli | `agy update` |
| hermes-agent | `hermes update` |
| uv | `uv self update`, `uv tool upgrade --all` |
| gh-extensions | `gh extension upgrade --all` |
| pipx | `pipx upgrade-all` |
| cloudflared | `cloudflared update` |
| rclone | `rclone selfupdate` |
| arduino | `arduino-cli update`, `arduino-cli upgrade --run-post-install` |
| sdkman | `sdk update`, `sdk upgrade`, with `sdk selfupdate` first only if SDKMAN enables it in its config |
| cargo-packages | `cargo install-update -a` |
| go-tools | `gup update` |
| apt (Linux) | `sudo apt update`, `sudo apt full-upgrade -y`, `sudo apt autoremove -y` |
| release-upgrade (Linux) | Interactive `do-release-upgrade`, not selected by default |
| softwareupdate (macOS) | `sudo softwareupdate -i -a` |
| mas (macOS) | `mas upgrade` |

Notes:

- `cloudflared update` with exit code 11 is treated as success.
- `claude plugin list --json` is parsed in Go. `jq` is not needed.
- Failure to upgrade `bun` itself is a warning only. It does not fail the
  bun section.
- Failure to refresh a plugin marketplace is a warning only.
- If `brew` is not on `PATH`, `update-all` adds known brew directories to
  `PATH` if they exist. This helps runs from cron, launchd, and ssh.

## Releasing

Push to `main` releases automatically after CI passes. Every push to `main`
publishes a release:

- `feat:` commits release a minor version.
- `fix:`, `docs:`, `chore:`, `ci:`, and non-conventional commits release a
  patch version.
- Breaking commits (`!` or `BREAKING CHANGE`) need a manual major release.

Auto-release never creates a new major tag. For a major release, update the
Go module path and imports, tag the commit manually, and push the tag:

```sh
git tag vMAJOR.0.0
git push origin vMAJOR.0.0
```

To dispatch a release manually, pass a tag ref:

```sh
gh workflow run release.yml --ref vX.Y.Z
```

The `tag` input is optional. Pushing a tag manually also works.

There is no version commit: the tag points at the tested commit. The
workflow verifies that the commit has the exact tag, runs the Go tests,
`go vet`, and the Node tests, cross-compiles the four binaries with the tag
as the program version, writes the version and asset checksums into
`package.json`, creates a GitHub Release with the four binaries and
`checksums.txt`, and publishes `@mfenderov/update-all` with provenance. If
that npm version already exists, the publish step is skipped, so a rerun
repairs a partial release.

One-time setup:

- The npm account must own the `mfenderov` scope.
- Configure an npm trusted publisher for `@mfenderov/update-all`:
  GitHub Actions, repository `mfenderov/update-all`, workflow `release.yml`,
  direct `npm publish` allowed. No `NPM_TOKEN` secret is needed.
- npm cannot use OIDC for the first publish of a new package. To bootstrap,
  publish a placeholder `0.0.1`, configure its trusted publisher, publish the
  first real release, then unpublish `0.0.1`.
