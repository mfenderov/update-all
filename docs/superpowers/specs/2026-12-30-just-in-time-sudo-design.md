# Just-in-Time Sudo Design

Date: 2026-12-30
Status: Approved direction, pending implementation plan

## Intent

`update-all` must ask for a sudo password only when it reaches a selected
section that needs sudo. It must not keep a cached sudo ticket after that
section finishes, so other processes in the same terminal cannot reuse the
ticket.

## Current behavior

- The TUI runs `sudo -v` when the user presses Enter, before any section runs.
  It does this whenever a selected section has `sudo: true`
  (`internal/tui/model.go`, `confirmStart`).
- OS sections are selected by default and run last. On macOS,
  `softwareupdate` has `sudo: true`, so the default checklist prompts for a
  password before the first update.
- Plain mode, `update-all run`, and `run --json` check `sudo -n -v` once at
  run start and skip all sudo sections when that fails
  (`sudoSkippedSections` in `plain.go`).
- Neither mode invalidates the sudo ticket after a sudo section.

## Goals

1. Ask for sudo only immediately before a selected section with `sudo: true`.
2. Keep the password inside `sudo`. `update-all` never reads, stores, or
   forwards it.
3. Run only that section while the ticket is valid.
4. Invalidate the ticket with `sudo -k` immediately after the section ends, in
   both TUI and plain/`run` modes, including when the section fails or is
   cancelled.
5. If authentication fails or the user cancels at the prompt, mark that
   section skipped with note `sudo authentication failed` and continue.
6. In plain mode and `update-all run`, check `sudo -n -v` just before each sudo
   section, never prompt, and keep note `needs sudo (no terminal)` when
   skipped.

## Non-goals

- Do not change which sections are selected by default.
- Do not change the `sudo: true` or `interactive` config rules.
- Do not change sudo configuration or use password helpers such as
  `SUDO_ASKPASS`.
- Do not change visual layout, except removal of the early prompt.

## Constraints and limits

- `sudo` caches credentials per terminal by default. Another process in the
  same terminal can reuse a ticket while a sudo section runs. Invalidation
  right after the section keeps that window as short as possible.
- `sudo -k` runs without a password and needs no terminal. Cleanup uses a
  fresh 5-second timeout context so a cancelled run context does not skip it.
- Cleanup errors are ignored; they must not change section status or exit code.

## Approaches considered

- **A. Just-in-time auth plus immediate invalidation (chosen).** Check before
  each sudo section, prompt only when needed, run the section, then run
  `sudo -k`. Small state machine in the TUI; per-section check in plain mode.
- **B. Make sudo/OS sections opt-in.** Remove default selection. Simpler, but
  users lose default OS updates and it does not contain custom sudo sections.
- **C. Keep the early prompt and add a confirmation screen.** Explains the
  prompt, but still asks early and still leaves the ticket valid.

## Decisions

### TUI flow

1. Enter starts the run without a sudo check.
2. Before a selected section with `sudo: true`:
   - Run `updater.SudoCheckNonInteractive` (`sudo -n -v`).
   - On success, run the section.
   - On failure, pause the TUI and run `sudo -v` through `Options.Exec`
     (default `tea.ExecProcess`) so the terminal belongs to sudo.
3. On `sudo -v` success, run the section. On failure or cancel, record the
   section as skipped with note `sudo authentication failed` and continue.
4. After any sudo section finishes (ok, current, failed, or cancelled), run
   `updater.SudoInvalidate` (`sudo -k`) before advancing or showing the
   summary. This also applies when `sudo -n -v` succeeded from a pre-existing
   ticket.
5. Run cancellation (`ctrl+c`) and program shutdown while a sudo section is
   active invalidate the ticket.

### Plain and `run` flow

- Remove the run-start `sudoSkippedSections` scan.
- When the loop reaches a section with `sudo: true`, run
  `sudo -n -v`. If it fails, emit the existing skip result and note
  `needs sudo (no terminal)` without a header. If it succeeds, run the
  section and then call `sudo -k` with a fresh 5-second timeout context.
- Text and `--json` modes behave the same.

### Updater helper

- Add `updater.SudoInvalidate(ctx context.Context) error` in
  `internal/updater/system.go`: `sudo -k`, stdin closed, output discarded.
- Remove `updater.RequiresSudo` after all callers move to per-section checks.

### Test injection

- TUI `Options` gains `SudoCheck func(context.Context) error` and
  `SudoInvalidate func(context.Context) error`; nil uses the updater
  functions.
- Main-package tests continue to replace `sudoCheckNonInteractive` and gain
  `sudoInvalidate` for stubbing.

## What is left to the implementation plan

- Exact message types and state fields for TUI sudo auth.
- Test cases for ordering, auth skip, invalidation, cancellation, and shutdown.
- README updates for the sudo section and command behavior.
