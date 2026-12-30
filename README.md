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
rows. Available rows show markers after the label: `(interactive)` for
interactive sections (`(i)` on compact terminals), `(sudo)` for sections that
need `sudo`, and `(custom)` for custom sections. Unavailable rows append the
same markers after `(unavailable[: reason])`. Markers stay visible when a long
label is truncated; on very narrow rows, an unavailable reason and the
interactive marker may be dropped first. Disabled sections are omitted from
the checklist; use `update-all list --all` to see them.

Below the list, a preview line shows what the highlighted row does:
`runs: <step1> · <step2> ...` for a section with steps,
`interactive: <step>` for an interactive section, or `runs: Go-managed section`
for a Go special section with no steps. The count line shows
`<selected>/<available> selected`, adds `· <n> unavailable` when there are
unavailable sections, and adds `· ↑<n> more` or `· ↓<n> more` when rows are
hidden above or below the visible window. Notes show severity: info is plain,
warnings are yellow, and errors are red. Hints at the bottom match the current
phase and terminal width; narrow terminals keep the essential keys visible.

The keys are:

| Key | Action |
| --- | --- |
| `↑` / `↓` or `k` / `j` | Move |
| `space` | Select or clear an available section |
| `a` | Select all available non-interactive sections, or clear all available sections if all non-interactive sections are selected |
| `enter` | Start the selected sections |
| `n` | Add a custom section |
| `e` | Edit the custom section under the cursor |
| `d` | Delete the custom section under the cursor |
| `q` or `ctrl+c` | Quit |

`a` never selects interactive sections. Toggle an interactive section such as
`release-upgrade` explicitly with `space`. If all available non-interactive
sections are already selected, `a` clears all available rows, including any
manually selected interactive row.

`n`, `e`, and `d` manage custom sections:

- `n` opens the add form. The fields are ID, Label (optional), and Command.
  The new section uses `require: <id>` and both platforms. The form shows
  these two values as read-only. Built-in IDs are rejected; the error points
  to YAML and `update-all init`.
- `e` edits a custom section only when it is simple: one step, one single-line
  command, and no `env`, `ok_codes`, `ok_patterns`, `best_effort`, `sudo`, or
  `interactive`. For other custom sections, a note points to the YAML file,
  for example `edit in YAML: env`. Built-in sections cannot be edited in the
  TUI; `e` on a built-in row shows
  `edit built-ins in YAML (run update-all init)`.
- `d` deletes a custom section after a `delete <id>? y/n` prompt. `y` deletes.
  Any other key cancels, except `ctrl+c` quits. Built-in sections cannot be
  deleted; `d` on a built-in row shows `set enabled: false in YAML`.
- In the form, `tab` / `shift+tab` or `↑` / `↓` move between fields, `enter`
  saves, and `esc` cancels. In edit mode the ID is locked. `require` and
  `platform` are read-only. Edit them, `enabled`, and advanced fields in the
  YAML file. To edit built-in defaults, run `update-all init` to materialize
  the full defaults in YAML, then edit that file.

Unavailable custom rows can be edited when simple, or deleted. If a new
section is unavailable, the checklist shows a note with the reason.

During a run, `ctrl+c` cancels the current command and shows the summary. The
log follows the tail. When the log pane is shown, `pgup` and `pgdown` scroll
it. After scrolling up, the hints show `scrolled — pgdown to follow`, and
scrolling back to the bottom resumes following.

In the summary, the elapsed time is frozen when the run finishes. The verdict
`all done — no failures` is green; failed rows are red and show the failing
step, command, and exit code (falling back to the section note). Interactive
failures use the same formatting, for example
`failed at step 1 "do-release-upgrade" (exit 1)`. Interactive sections run in
the terminal, so their output is not captured in the summary log. `↑` / `↓`
selects a failed section, `enter` shows or hides its log, and
`q` quits. The summary log opens at the bottom of the output. When the log is
open, moving the selection shows the newly selected section's log, reset to
the bottom. On compact terminals, the open log replaces the failed list. The
summary hints match the current state: `enter/q quit` when there are no
failures, `↑/↓ select  enter show log  q quit` when failed rows are shown with
the log closed, and
`↑/↓ select  enter hide log  pgup/pgdn scroll  q quit` when the log is open.
The exit code is 1 if any section failed or the run was cancelled. It is 0 if
no section failed.

### Operating system updates and `sudo`

Operating system sections are selected by default. They run last. The OS
defaults (`apt`, `release-upgrade`, `softwareupdate`, `mas`) are embedded YAML
sections; override them by ID in YAML like any other declarative built-in (see
What it updates). Custom sections can set `sudo: true` to use the same `sudo`
behavior as operating system sections.

In the TUI, `update-all` checks sudo with `sudo -n -v` only when it reaches a
selected `sudo: true` section. If a password is needed, the TUI pauses and
runs `sudo -v` in the terminal, so sudo asks for the password there.
`update-all` never reads or stores the password.

If authentication fails or is cancelled, that section is skipped with the note
`sudo authentication failed` and later sections continue.

Immediately after a `sudo: true` section finishes, whether it succeeded, failed,
or was cancelled, `update-all` runs `sudo -k` to clear the cached sudo ticket.
This happens in the TUI, in plain mode, and in `update-all run`.

In plain mode and in `update-all run`, `update-all` checks `sudo -n -v` right
before each sudo section and never prompts. If sudo needs a password, it skips
that section with the note `needs sudo (no terminal)`. A sudo skip does not
fail the run.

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
| `update-all init [--help]` | Write or update a full editable config with all built-in sections |
| `update-all validate [--json]` | Validate the config file without running anything |
| `update-all version \| --version \| -v` | Print the update-all version |
| `update-all help [command]` | Show general help or help for one command |

`update-all version`, `update-all --version`, and `update-all -v` print
`update-all <version>` to stdout and exit 0. They work at the top level only.
The version is the release tag injected at build time. Development builds fall
back to the Go build info version when available, and otherwise print `dev`.
The same version appears in the plain and TUI headers and in the JSON
`version` fields.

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
  disabled), including unavailable sections. Plain `list` and `list --json`
  are effective-only: disabled sections and sections for other platforms are
  omitted. Built-in overrides show their effective label, platform, require,
  steps, and flags in the built-in slot.
- With `--all`: also lists disabled sections and sections for other platforms,
  including built-ins and custom sections whose `platform` excludes the
  current OS. The JSON shape is the same as below (13 section fields; there is
  no separate override field).
- Status precedence: `disabled`, `other-platform`, then `available` or
  `unavailable` with a reason. `available` is false for disabled and
  other-platform rows.
- Piped text format: `<id>\t<status>\t<source>` per line, with ` (<reason>)`
  appended when the reason is non-empty. Status values are `available`,
  `unavailable`, `disabled`, and `other-platform`. Source values are
  `builtin` and `custom`.
- Terminal text format: when stdout is a terminal and `TERM` is not `dumb`,
  `list` prints an aligned table with `ID`, `STATUS`, and `SOURCE` columns,
  followed by a blank line and a footer:
  `<N> sections · <A> available · <U> unavailable · <D> disabled · <O> other-platform`.
- JSON prints one object on stdout:

```json
{
  "config": "/home/me/.config/update-all/config.yaml",
  "version": "v2.2.0",
  "sections": [
    {
      "id": "brew",
      "label": "brew",
      "source": "builtin",
      "platform": ["linux", "darwin"],
      "require": "brew",
      "steps": ["brew update", "brew upgrade", "brew cleanup"],
      "available": true,
      "status": "available",
      "reason": "",
      "interactive": false,
      "default_selected": true,
      "sudo": false,
      "disabled": false
    }
  ]
}
```

`version` is the effective update-all version. `status` is the same value as
the text output (`available`, `unavailable`, `disabled`, or `other-platform`).
`steps` is the command list for declarative sections and `pnpm`; other
built-in special (Go) sections report `[]`. `require` is `""` when there is
no requirement. The exit code is 0 even when sections are unavailable.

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
- Text output is the same as plain mode (see Plain output below). Progress,
  results, and the failure summary go to stdout. Standard error is empty for
  exit 0 and exit 1 runs.
- With `--json`, stdout gets NDJSON events, one per line:

```json
{"type":"section_start","id":"brew","label":"brew"}
{"type":"line","id":"brew","line":"..."}
{"type":"section_result","id":"brew","label":"brew","status":"ok","note":"","duration_ms":1234}
{"type":"summary","ok":true,"failed":[],"skipped":[],"ran":2,"cancelled":false,"duration_ms":1234,"version":"v2.2.0"}
```

`status` is `ok`, `current`, `skipped`, or `failed`. Command stdout and
stderr lines become `line` events. Best-effort warnings stay
`warning: <name>: <note>` lines. `section_result` includes `failed_step`
(`{"index":1,"command":"..."}`) when a required step fails, and `exit_code`
only when that step process exited (start errors and cancellation omit it).
`failed_step.index` is 0-based; the plain and TUI step numbers are 1-based.
`summary` is the last event. `failed` and `skipped` contain section IDs. `ran`
is the number of sections that actually executed; it excludes sudo skips and
not-started cancelled sections. `cancelled` is true when the run was
cancelled. `duration_ms` is the total run time in milliseconds. `version` is
the effective update-all version. `ok` is false when any section failed or the
run was cancelled. A sudo skip is a `section_result` with status `skipped` and
note `needs sudo (no terminal)`.
- Cancellation: in text mode, the interrupted section gets status `failed`
  with note `cancelled`, not-started sections print
  `– <label> skipped: cancelled`, the footer prints `Cancelled.`, only the
  interrupted section is listed under `Failed sections`, and the exit code is
  1. In JSON mode, the interrupted section gets status `failed` with note
  `cancelled`, not-started sections get status `skipped` with note
  `cancelled`, `summary.ok` is false, and the exit code is 1.
- With `--json`, a pre-run error (exit 2) leaves stdout empty and writes one
  object on stderr:

```json
{"type":"error","code":"invalid_selection","message":"...","details":[{"id":"nope","code":"unknown_section","message":"..."}]}
```

`details` is present for selection errors. `code` is `usage`, `config`, or
`invalid_selection`.

#### Plain output

Bare `update-all` in plain mode and `update-all run` without `--json` use the
same text format.

- The first line is `update-all <version>`.
- Output layout depends on stdout. TTY layout is used only when stdout is a
  terminal and `TERM` is set and not `dumb`: `━━━ [i/n] <label> ━━━` section
  headers (index over chosen sections) and child output lines prefixed with
  `  │ `. When output is piped or not a terminal, layout keeps the plain
  format: `━━━ <label> ━━━` headers and unprefixed child lines.
- ANSI styling is added only when `NO_COLOR` is empty in addition to TTY
  layout: bold section headers, a green `✓`, a red `✗`, dim skipped lines, dim
  footer counts, and a green `All sections passed ✓`. With `NO_COLOR` set, TTY
  output keeps `[i/n]` and the `  │ ` prefix but has no ANSI styling.
- Section result lines are `✓ <label> ok (<duration>)`,
  `✓ <label> already current`, `– <label> skipped[: <note>]`, or a failure
  line. Durations format as `<ms>ms` below one second, `<s>s` with one decimal
  below one minute, or `XmYYs`.
- A failed section with step metadata prints
  `✗ <label> failed at step <i> "<command>" (exit <code>)`. When the step did
  not exit with a code, the note is appended:
  `✗ <label> failed at step <i> "<command>": <note>`. Here `<i>` is 1-based;
  JSON `failed_step.index` is 0-based. Without step metadata it prints
  `✗ <label> failed[: <note>]`.
- A sudo skip prints `– <label> skipped: needs sudo (no terminal)` and does
  not fail the run.
- The footer counts line is
  `ok N  current N  skipped N  failed N  elapsed <duration>`. `skipped`
  includes sudo skips and not-started cancelled sections.
  `Failed sections: <ids>` lists only sections with status failed, separated
  by spaces. `Cancelled.` prints when the run was cancelled.
- `All sections passed ✓` prints only when at least one section ran and none
  failed or was cancelled. When no section ran and the run was not cancelled
  (for example, only unavailable, interactive, or sudo-skipped sections were
  chosen), it prints `No sections ran.` and exits 0.
- A failing section sets exit code 1. A cancelled run sets exit code 1. A run
  with no failed section and no cancellation exits 0, including when no
  section ran.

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
- Built-in IDs always fail, even with `--force`. The error says to edit
  built-ins in YAML or run `update-all init`.
- Success prints `added <id>` or `replaced <id>` to stdout. Errors print to
  stderr and exit 2.
- After a successful add or replace, if the effective requirement is non-empty
  and not found on `PATH` (after the same brew `PATH` check as `list` and
  `run`), a warning prints to stderr:
  `warning: command "<require>" is not on PATH; section "<id>" is unavailable. Re-add with --no-require or --require <command> to change it.`
  The stdout success line is unchanged and the exit code stays 0.
  `--no-require`, `--require ""`, or a requirement found on `PATH` prints no
  warning.

`update-all remove <id>`

- Removes a custom section, including a section for another platform.
- A missing ID or a built-in ID is an error with exit 2. The built-in message
  says built-ins cannot be removed; set `enabled: false` or remove its override
  entry in YAML.
- Success prints `removed <id>`.

#### `init`

`update-all init [--help]` writes a full editable config with every built-in
section, or merges missing built-ins into an existing config. It has no
`--json` output.

- New config file: creates the file with every built-in entry in canonical
  order. Declarative entries copy the embedded defaults (`label`, `platform`,
  `require`, `sudo`, `interactive`, and `steps`). Go special sections are
  written as `id` + `special` references. Every entry gets `enabled: true`.
  The internal `os` field is never written. Prints `initialized <path>`.
- Existing config file: validates the file first. An invalid file is an error
  with exit 2 and is left untouched. A valid file is merged:
  - Existing built-in entries keep their fields, edits, and `enabled` value
    and move to their canonical built-in slots.
  - Missing built-in entries are added at canonical slots with `enabled: true`,
    or `enabled: false` if their ID is in the legacy `disabled` list.
  - Custom sections keep their file order after the built-in entries.
  - Legacy top-level `disabled` is migrated to `enabled: false` and removed:
    an existing entry with explicit `enabled` keeps that value; an existing
    entry without `enabled` gets `enabled: false`; a missing entry is added
    with `enabled: false`. Effective enabled state is preserved.
  - Prints `updated <path>`, with ` (added: id1, id2)` appended when built-in
    entries were added (canonical order). A second run with nothing missing
    prints `updated <path>` and writes identical bytes.
- Writes use canonical YAML and the same atomic and symlink rules as other
  mutations. Errors print to stderr and exit 2.
- Materialized entries are frozen user overrides. `init` has no baseline
  tracking: a built-in copied by `init` keeps the written definition until you
  edit or delete its entry. Delete the entry to return to the current embedded
  default. Built-ins missing from the file (including new built-ins added by a
  later version) use the current embedded default automatically; rerun
  `update-all init` to materialize them.

#### `validate`

`update-all validate [--json]` loads and validates the config and built-ins
without running anything.

- Text success, file exists: `config ok: <path>` on stdout, exit 0.
- Text success, missing file:
  `config ok: <path> (no file; using built-in defaults)` on stdout, exit 0.
- JSON success: `{"ok":true,"config":"<path>","exists":true}` on stdout,
  exit 0. `exists` is false when the config file does not exist.
- Failure: an error message on stderr (or one JSON error object with
  `--json`), exit 2.

#### `help`

`update-all help [command]`, `-h`, and `--help` print general help or help for
one command to stdout and exit 0. The general help lists commands, examples,
the config path, and exit codes. Per-command help includes flags and JSON
shapes where relevant. An unknown command exits 2.

## Configuration

The config file path is `$XDG_CONFIG_HOME/update-all/config.yaml` when
`XDG_CONFIG_HOME` is set and absolute. Otherwise it is
`$HOME/.config/update-all/config.yaml`. This rule is the same on Linux and
macOS. There is no CLI flag and no custom environment variable for the path.

If the path cannot be resolved because neither `XDG_CONFIG_HOME` nor `HOME`
is set, every command except `help` (`-h`, `--help`) and `version`
(`--version`, `-v`) prints an error to stderr and exits with code 2. A missing
config file means the embedded built-in defaults are used unchanged: no
overrides, no custom sections, and no disabled built-ins.
`update-all` loads and validates the config before it shows the TUI or runs a
command. Read, parse, or validation errors go to stderr with the config path
(and the YAML line when available), exit with code 2, and nothing runs.

If the config path is a symlink, writes resolve the target and update the
target file, so the symlink stays intact. A dangling symlink is a config
error.

### Schema version 1

```yaml
version: 1
sections:
  - id: brew
    enabled: true
    require: brew
    steps:
      - run: brew update
      - run: brew upgrade
      - run: brew cleanup
  - id: claude
    special: claude
    enabled: true
  - id: mas
    enabled: false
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
- `disabled` optional legacy list of built-in section IDs. Only built-ins can
  be listed. Any built-in ID from either platform is valid; listing a built-in
  for the other platform has no effect. Duplicate IDs are errors. Custom
  section IDs in `disabled` are errors. Prefer per-section `enabled: false`.
  Precedence: an entry's explicit `enabled` wins; when a built-in entry omits
  `enabled`, membership in `disabled` applies to it. `update-all init` migrates
  this list to `enabled: false` and clears `disabled`.
- `sections` optional ordered list of section entries. Entries can be built-in
  overrides, custom sections, or both. Duplicate IDs are errors. Built-in
  entries resolve in their canonical built-in slots; custom sections keep their
  file order. A built-in ID missing from this list uses the embedded default.

Built-in overrides (entries whose `id` is a built-in ID on either platform):

- Toggle-only: only `id` and optional `enabled`. Inherits the embedded built-in
  definition (or the Go special for special built-ins). Use it to keep or
  disable a built-in without copying its commands, for example `- id: mas` with
  `enabled: false`.
- Full declarative override: `id` plus a declarative body (`steps`, or
  `interactive: true` with one step, and normal section fields). Replaces the
  embedded body, stays `source: builtin` in the built-in slot, and OS built-ins
  stay last. Omitted `platform` inherits the embedded built-in's platform (for
  example `platform: [linux]` for `apt`). Other omitted fields use normal
  defaults: `require` empty means always available, `label` defaults to `id`,
  `sudo: false`, `interactive: false`. Explicit `enabled` wins over legacy
  `disabled`; an omitted `enabled` still falls back to `disabled` for that ID.
- Special reference: `id` + `special` with the same name + optional `enabled`,
  and no other fields. Valid only for the known Go special sections:
  `oh-my-zsh`, `opencode-service`, `claude`, `codex`, `sdkman`,
  `cargo-packages`, and `pnpm`. A mismatched `special`, unknown special name,
  or any extra field (including `steps`, `require`, `label`, `platform`,
  `sudo`, or `interactive`) is an error.
- Partial overrides are errors: for example `label` only, `require` without
  steps, or `platform` without steps. The message is
  `section "<id>": built-in override needs steps, a matching special, or only enabled`.
- A custom section ID cannot use `special` or `os`.

Section fields:

- `id` required; must match `^[a-z0-9][a-z0-9._-]*$`. A built-in ID declares an
  override as above; any other ID declares a custom section (steps required;
  `special` and `os` rejected).
- `enabled` optional bool; default `true`. `enabled: false` disables a built-in
  or custom section without deleting its entry. Disabled sections are omitted
  from effective runs, the TUI, and plain `list`/`list --json`; `list --all`
  shows them as `disabled`. Explicit `enabled` wins over legacy `disabled`.
- `label` optional; empty is treated as omitted; default is `id`.
- `platform` optional non-empty list from `linux`, `darwin`; default is both
  for custom sections, and the embedded built-in's platform for a full
  built-in override that omits it. A section whose platform excludes the
  current OS is omitted from effective runs and the TUI, but still exists for
  `list --all`, `remove` (custom sections), validation, and ID collision
  checks.
- `require` optional command name or path; must not contain whitespace. The
  section is available when `exec.LookPath` finds the command. Otherwise it is
  unavailable with reason `missing command: <require>`. Omitted or empty means
  the section is always available. A full built-in override does not inherit
  the embedded `require`; set it explicitly to keep the tool check.
- `sudo` optional bool; default `false`. In the TUI, `update-all` asks for the
  password only when it reaches the section, and clears the sudo ticket with
  `sudo -k` after the section. In plain mode and `update-all run`, it checks
  sudo without prompting and skips the section when sudo needs a password.
  Rejected with `interactive: true`.
- `interactive` optional bool; default `false`. Interactive sections are not
  selected by default and never run in plain mode or `update-all run`. The TUI
  runs them in the terminal. They must have exactly one step with a non-empty
  `run`, may set `env`, and must not set `best_effort`, `ok_codes`,
  `ok_patterns`, or `sudo`.
- `steps` required non-empty list for non-interactive sections that declare a
  body (custom sections and full built-in overrides). Toggle-only built-in
  entries omit `steps` and all other body fields.
- `special` only valid as a special reference on a matching known special
  built-in ID; rejected on custom sections and on full overrides.
- `os` is internal to the embedded built-in data and rejected in the user
  config. OS built-in IDs (`apt`, `release-upgrade`, `softwareupdate`, `mas`)
  keep their OS placement automatically; a full override inherits the embedded
  platform when `platform` is omitted.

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

The CLI (`add`, `remove`), `update-all init`, and the TUI write the file
atomically as canonical YAML: 2-space indent, trailing newline, top-level field
order `version`, `disabled`, `sections`, and section field order `id`,
`enabled`, `label`, `platform`, `require`, `sudo`, `interactive`, `special`,
`steps` (the internal `os` field is never written). `init` writes explicit
`enabled: true` on every default entry. Comments and manual formatting are not
preserved when the CLI, `init`, or TUI rewrites the file. Manual editing
remains supported. See `init` above for materialized defaults and merge
semantics.

The TUI can add and edit simple single-command custom sections. TUI edits
change `label` and `command` and keep the section position, `require`, and
`platform`. The TUI can delete any custom section shown in the checklist.
Built-in sections are edited in YAML only: run `update-all init` to write the
full editable defaults, edit the YAML file, and restart `update-all`. In the
TUI, `e` on a built-in shows `edit built-ins in YAML (run update-all init)` and
`d` shows `set enabled: false in YAML`. To change `require` or `platform`, to
set `enabled`, to use built-in overrides, or to use advanced fields (`env`,
`ok_codes`, `ok_patterns`, `best_effort`, `sudo`, `interactive`, multiple
steps), edit the YAML file.

Mutations refuse to change a file that does not load and validate cleanly.
`update-all init` refuses an invalid existing config without writing. CLI
write errors go to stderr and exit with code 2. TUI add/edit errors stay in
the form; a TUI delete error shows as a checklist note.

## What it updates

Sections run one at a time. Sections run only when their availability check
passes: simple built-ins check their tool on `PATH`, custom sections check
`require` when set (omitted means always available), and special built-ins
keep their own checks. All steps in a section run, even if an earlier step
fails. A required step failure fails the section. Normal commands run with
standard input closed, so they cannot wait for input.

All declarative built-in defaults are embedded YAML data in
`internal/updater/builtin.yaml`, including the OS sections `apt`,
`release-upgrade`, `softwareupdate`, and `mas`. OS sections carry an internal
`os: true` flag in the embedded data (rejected in user config) so they stay
last. Default IDs are unchanged. Override any declarative
built-in by ID in YAML, or materialize all defaults with `update-all init` and
edit them.

Special built-ins stay in Go code: `oh-my-zsh`, `opencode-service`, `claude`,
`codex`, `sdkman`, `cargo-packages`, and `pnpm`. Their Go logic cannot be
edited in YAML. You can keep them (the default), disable them with
`enabled: false` in a toggle-only or `special` reference entry, or replace one
with a full declarative override with steps under the same ID.

Effective order is:

1. Built-in non-OS sections (canonical order, minus disabled sections;
   overrides replace the entry in its slot).
2. Custom sections in config order (current platform only, minus disabled
   sections).
3. Operating system sections for the current OS (canonical order, minus
   disabled sections; overrides replace the entry in its slot).

Operating system sections are always last.

| Section | Commands |
| --- | --- |
| brew | `brew update`, `brew upgrade`, `brew cleanup` |
| oh-my-zsh | The Oh My Zsh upgrade script, then `git pull --ff-only` in each custom plugin directory that is a git checkout |
| npm | `npm install -g npm`, `npm update -g` |
| pnpm | Standalone: `pnpm self-update`, then `pnpm update -g`. Corepack-managed: `pnpm update -g` only |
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

- `update-all` treats pnpm as Corepack-managed when the `pnpm` command on
  `PATH`, or the target of its symlink, has a path containing `corepack`
  (case-insensitive). Corepack manages the pnpm version, so the pnpm section
  skips `pnpm self-update` and runs only `pnpm update -g`. `list --json` shows
  the steps that apply to the detected pnpm. If `update-all init` materialized
  the pnpm entry before v2.3.1, that entry is a full declarative override:
  delete it or replace it with a `special: pnpm` reference to get the
  Corepack-aware section.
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
