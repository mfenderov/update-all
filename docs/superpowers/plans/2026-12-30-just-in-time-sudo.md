# Just-in-Time Sudo Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ask for sudo only immediately before a selected section that needs it, and clear the cached sudo ticket with `sudo -k` right after that section.

**Architecture:** The TUI run loop gains a per-section sudo auth step: probe with `sudo -n -v`, fall back to terminal-attached `sudo -v`, skip the section on failure, and call `sudo -k` after the section ends. Plain mode and `run`/`run --json` move their one-time sudo skip scan into the per-section loop and invalidate after each sudo section.

**Tech Stack:** Go 1.27, Bubble Tea v2 TUI, Go `testing`; no new dependencies.

**Spec:** `docs/superpowers/specs/2026-12-30-just-in-time-sudo-design.md`

## Global Constraints

- Go 1.27; no new Go or npm dependencies.
- Exact notes: TUI auth failure note `sudo authentication failed`; plain/run skip note `needs sudo (no terminal)`.
- `sudo -k` uses a fresh 5-second timeout context and ignores errors.
- `update-all` never reads or stores the sudo password; `sudo -v` runs through the terminal handover (`Options.Exec` in TUI).
- Run `gofmt` on changed Go files. Full `go test ./...` on this macOS host has one known pre-existing failure: `TestWriteSymlinkTarget/absolute_symlink_writes_target_and_keeps_link`; all other packages/tests must pass. Node tests must stay 15/15.

## Review Focus

- A non-sudo section before a sudo section starts immediately; no `sudo` call happens until the sudo section is reached.
- A run with no sudo sections makes no sudo calls at all.
- Auth failure or cancel at `sudo -v` skips only that section and continues; exit code stays 0.
- A sudo section that fails, is cancelled with `ctrl+c`, or is active at shutdown still runs `sudo -k` exactly once.
- A cancelled plain/`run` run before a sudo section does not run `sudo -n -v` or `sudo -k`; an unavailable-passwordless sudo section skips without `sudo -k`.

---

### Task 1: Add updater sudo invalidation helper

**Files:**
- Modify: `internal/updater/system.go`
- Test: `internal/updater/system_test.go`

**Interfaces:**
- Produces: `func SudoInvalidate(ctx context.Context) error` — runs `sudo -k` with stdin closed and output discarded.

- [ ] **Step 1: Write the failing tests**

Add to `internal/updater/system_test.go`:

```go
func TestSudoInvalidate(t *testing.T) {
	t.Run("success", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "")
		if err := SudoInvalidate(context.Background()); err != nil {
			t.Fatalf("SudoInvalidate() = %v, want nil", err)
		}
		assertLog(t, env.logPath, "sudo -k")
	})
	t.Run("failure", func(t *testing.T) {
		env := newStubEnv(t)
		env.installStub(t, "sudo", "exit 1")
		if err := SudoInvalidate(context.Background()); err == nil {
			t.Fatal("SudoInvalidate() = nil, want error")
		}
		assertLog(t, env.logPath, "sudo -k")
	})
}
```

- [ ] **Step 2: Run tests to verify failure**

Run: `go test ./internal/updater/ -run TestSudoInvalidate -v`
Expected: FAIL — `SudoInvalidate` undefined.

- [ ] **Step 3: Implement `SudoInvalidate`**

In `internal/updater/system.go`, add:

```go
// SudoInvalidate clears cached sudo credentials for the current user.
func SudoInvalidate(ctx context.Context) error {
	cmd := exec.CommandContext(ctx, "sudo", "-k")
	cmd.Stdin = nil
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}
```

- [ ] **Step 4: Verify pass and commit**

Run: `go test ./internal/updater/ -run 'TestSudo(Check|Invalidate)' -v`
Expected: PASS for all three sudo helper tests.

Commit (requires user approval before running):
`git add internal/updater/system.go internal/updater/system_test.go && git commit -m "feat: add sudo ticket invalidation helper"`

---

### Task 2: TUI per-section sudo auth and cleanup

**Files:**
- Modify: `internal/tui/model.go`
- Test: `internal/tui/model_test.go`
- Test: `internal/tui/view_test.go`

**Interfaces:**
- Consumes: `updater.SudoCheckNonInteractive(ctx) error`, `updater.SudoInvalidate(ctx) error`.
- Produces in `internal/tui`:
  - `Options.SudoCheck func(context.Context) error` (nil => `updater.SudoCheckNonInteractive`)
  - `Options.SudoInvalidate func(context.Context) error` (nil => `updater.SudoInvalidate`)
  - messages `sudoCheckDoneMsg{index int, err error}`, `sudoAuthDoneMsg{index int, err error}` (replace `sudoDoneMsg`)
  - model fields `sudoCheck`, `sudoInvalidate`, `sudoActive`; keep `awaitingSudo`.

- [ ] **Step 1: Replace the old preflight tests with failing tests**

In `internal/tui/model_test.go`, delete `TestSudoPreflight` and add:

```go
func TestSudoAuthenticationIsDeferredToSudoSection(t *testing.T) {
	brew := testAvailableSection("brew")
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	checkCalls := 0
	invalidateCalls := 0
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{brew, apt},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			checkCalls++
			return errors.New("password required")
		},
		SudoInvalidate: func(context.Context) error {
			invalidateCalls++
			return nil
		},
	})
	m, _ = sendKey(m, specialKey(tea.KeyEnter))
	if m.phase != phaseRunning {
		t.Fatalf("phase = %v, want running", m.phase)
	}
	if len(rec.cmds) != 0 || checkCalls != 0 {
		t.Fatalf("sudo used before reaching sudo section: cmds=%d checks=%d", len(rec.cmds), checkCalls)
	}
	m, cmd := sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusOK}})
	if cmd == nil {
		t.Fatal("reaching sudo section returned nil cmd, want sudo check cmd")
	}
	msg, ok := cmd().(sudoCheckDoneMsg)
	if !ok || msg.index != 1 || msg.err == nil || checkCalls != 1 {
		t.Fatalf("sudo check msg = %#v, ok=%v, calls=%d", msg, ok, checkCalls)
	}
	m, _ = sendMsg(m, msg)
	if len(rec.cmds) != 1 || strings.Join(rec.cmds[0].Args, " ") != "sudo -v" {
		t.Fatalf("exec cmds = %v, want sudo -v", rec.cmds)
	}
	if invalidateCalls != 0 {
		t.Fatalf("invalidate called before section: %d", invalidateCalls)
	}
	m, _ = sendMsg(m, rec.lastDone()(nil))
	if !m.sudoActive {
		t.Fatal("sudoActive = false after sudo -v success")
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusOK}})
	if invalidateCalls != 1 {
		t.Fatalf("invalidate calls = %d, want 1", invalidateCalls)
	}
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
}

func TestSudoCheckSuccessSkipsPromptAndInvalidatesAfterFailure(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	rec := &testExecRecorder{}
	invalidateCalls := 0
	m := NewModel(Options{
		Version:        "test",
		Sections:       []updater.Section{apt},
		Exec:           rec.exec,
		SudoCheck:      func(context.Context) error { return nil },
		SudoInvalidate: func(context.Context) error { invalidateCalls++; return nil },
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	if len(rec.cmds) != 0 {
		t.Fatalf("exec called despite valid ticket: %v", rec.cmds)
	}
	m, _ = sendMsg(m, doneMsg{index: 0, result: updater.Result{Status: updater.StatusFailed, Note: "boom"}})
	if invalidateCalls != 1 {
		t.Fatalf("invalidate calls = %d, want 1", invalidateCalls)
	}
	if m.phase != phaseSummary {
		t.Fatalf("phase = %v, want summary", m.phase)
	}
}

func TestSudoAuthFailureSkipsSectionAndContinues(t *testing.T) {
	apt := testAvailableSection("apt")
	apt.Sudo = true
	brew := testAvailableSection("brew")
	rec := &testExecRecorder{}
	invalidateCalls := 0
	m := NewModel(Options{
		Version:  "test",
		Sections: []updater.Section{apt, brew},
		Exec:     rec.exec,
		SudoCheck: func(context.Context) error {
			return errors.New("password required")
		},
		SudoInvalidate: func(context.Context) error { invalidateCalls++; return nil },
	})
	m, cmd := sendKey(m, specialKey(tea.KeyEnter))
	m, _ = sendMsg(m, cmd())
	m, _ = sendMsg(m, rec.lastDone()(errors.New("exit status 1")))
	if m.results[0].Status != updater.StatusSkipped || m.results[0].Note != "sudo authentication failed" {
		t.Fatalf("apt result = %+v, want skipped auth failure", m.results[0])
	}
	if invalidateCalls != 0 {
		t.Fatalf("invalidate calls = %d, want 0 after auth failure", invalidateCalls)
	}
	if m.phase != phaseRunning || m.current != 1 {
		t.Fatalf("phase/current = %v/%d, want running/1", m.phase, m.current)
	}
	m, _ = sendMsg(m, doneMsg{index: 1, result: updater.Result{Status: updater.StatusOK}})
	if m.phase != phaseSummary || m.ExitCode() != 0 {
		t.Fatalf("phase/exit = %v/%d, want summary/0", m.phase, m.ExitCode())
	}
}

func TestCancelAndShutdownInvalidateActiveSudo(t *testing.T) {
	newActive := func(t *testing.T, invalidations *int) Model {
		apt := testAvailableSection("apt")
		apt.Sudo = true
		m := NewModel(Options{
			Version:        "test",
			Sections:       []updater.Section{apt},
			SudoCheck:      func(context.Context) error { return nil },
			SudoInvalidate: func(context.Context) error { *invalidations++; return nil },
		})
		m, cmd := sendKey(m, specialKey(tea.KeyEnter))
		m, _ = sendMsg(m, cmd())
		if !m.sudoActive {
			t.Fatal("sudoActive = false before cancel/shutdown check")
		}
		return m
	}
	t.Run("ctrl+c", func(t *testing.T) {
		calls := 0
		m := newActive(t, &calls)
		m, _ = sendKey(m, ctrlCKey())
		if calls != 1 || m.phase != phaseSummary {
			t.Fatalf("calls/phase = %d/%v, want 1/summary", calls, m.phase)
		}
	})
	t.Run("shutdownRun", func(t *testing.T) {
		calls := 0
		m := newActive(t, &calls)
		m.bridgeDone = nil
		m.cancel = nil
		m.shutdownRun()
		if calls != 1 {
			t.Fatalf("calls = %d, want 1", calls)
		}
	})
}
```

In `internal/tui/view_test.go`, delete the block from `// Sudo authentication failure stays an error.` through the end of its `if !strings.Contains(viewText(sudo), errorStyle.Render("sudo authentication failed"))` check (the delete-store error block after it stays).

- [ ] **Step 2: Run TUI tests to verify failure**

Run: `go test ./internal/tui/ -run 'TestSudo|TestCancelAndShutdown' -v`
Expected: FAIL — `sudoCheckDoneMsg` undefined, options fields missing, old preflight still runs.

- [ ] **Step 3: Implement the TUI flow**

In `internal/tui/model.go`:

1. Add `Options` fields `SudoCheck func(context.Context) error` and `SudoInvalidate func(context.Context) error`. In `NewModel`, default nil values to `updater.SudoCheckNonInteractive` and `updater.SudoInvalidate`; store in model fields `sudoCheck`, `sudoInvalidate`. Add `sudoActive bool`.
2. Replace `sudoDoneMsg` with `sudoCheckDoneMsg` and `sudoAuthDoneMsg` (both `{index int; err error}`); dispatch them in `Update` to `handleSudoCheckDone` / `handleSudoAuthDone`.
3. In `confirmStart`, remove the `RequiresSudo` block; always `return m.beginRun(selected)`.
4. In `beginRun`, reset `awaitingSudo = false` and `sudoActive = false`.
5. Split `startCurrentSection`:
   - invalid index => nil
   - interactive section => set `sectionStartedAt = time.Now()` and `startInteractive(sec)`
   - `sec.Sudo` => `return m.startSudoCheck(m.current)`
   - else => `return m.startSection(sec)`
   `startSection(sec)` sets `sectionStartedAt = time.Now()`, creates `events`/`bridgeDone`, returns `tea.Batch(startSectionCmd(...), m.spinner.Tick)`.
   `startSudoCheck(index)` sets `awaitingSudo = true`, `sudoActive = false`, `sectionStartedAt = time.Now()`, captures `check := m.sudoCheck` and `ctx := m.runCtx`, returns `func() tea.Msg { return sudoCheckDoneMsg{index: index, err: check(ctx)} }`.
6. `handleSudoCheckDone(msg)`:
   - ignore unless `phase == phaseRunning`, `awaitingSudo`, and `msg.index == m.current`.
   - if `msg.err == nil`: `awaitingSudo = false; sudoActive = true; return m.startSection(m.selected[m.current])`.
   - else return `m.execFn(exec.Command("sudo", "-v"), func(err error) tea.Msg { return sudoAuthDoneMsg{index: msg.index, err: err} })` (keep `awaitingSudo` true).
7. `handleSudoAuthDone(msg)`:
   - ignore unless `phase == phaseRunning`, `awaitingSudo`, and `msg.index == m.current`.
   - set `awaitingSudo = false`.
   - if `msg.err != nil`: set `sectionStartedAt = time.Now()` and return `m.advanceAfterResult(msg.index, updater.Result{Status: updater.StatusSkipped, Note: "sudo authentication failed"})`.
   - else: set `sudoActive = true` and return `m.startSection(m.selected[m.current])`.
8. Add `invalidateSudo()` with `const sudoCleanupTimeout = 5 * time.Second`: if `sudoActive`, set it false, create `context.WithTimeout(context.Background(), sudoCleanupTimeout)`, defer cancel, call `_ = m.sudoInvalidate(ctx)`.
9. Call `m.invalidateSudo()`:
   - at the start of `advanceAfterResult` (before `recordResult`),
   - in `cancelRun` (before `failCurrentAndRest`),
   - in `shutdownRun` (after cancelling run context).
   Also set `awaitingSudo = false` in `cancelRun` and `shutdownRun`.
10. Add `|| m.awaitingSudo` to the early returns of `handleLine` and `handleDone` so stale bridge messages are ignored while awaiting auth.

- [ ] **Step 4: Run TUI tests and format**

Run: `gofmt -w internal/tui/model.go internal/tui/model_test.go internal/tui/view_test.go && go test ./internal/tui/ -v`
Expected: PASS all TUI tests.

- [ ] **Step 5: Commit**

Commit (requires user approval): `git add internal/tui/ && git commit -m "feat: request sudo just in time in TUI and clear it after section"`

---

### Task 3: Plain mode, `run`, and `run --json` per-section sudo plus cleanup

**Files:**
- Modify: `plain.go`
- Modify: `cli_run.go`
- Test: `plain_test.go`
- Test: `cli_run_test.go`
- Test: `integration_test.go`

**Interfaces:**
- Consumes: `updater.SudoCheckNonInteractive(ctx) error`, `updater.SudoInvalidate(ctx) error`.
- Produces in package `main`: package var `sudoInvalidate = updater.SudoInvalidate`, plus `func invalidateSudoAfterSection()` or equivalent helper that calls `sudoInvalidate` with a fresh 5-second timeout context and ignores errors.

- [ ] **Step 1: Write failing/updated tests**

In `plain_test.go`:

1. Add helper:

```go
// stubSudoInvalidate replaces the sudo cleanup and returns a counter.
func stubSudoInvalidate(t *testing.T, err error) *int {
	t.Helper()
	calls := new(int)
	orig := sudoInvalidate
	sudoInvalidate = func(context.Context) error {
		*calls++
		return err
	}
	t.Cleanup(func() { sudoInvalidate = orig })
	return calls
}
```

2. Update `TestPlainSudoSkipAtCanonicalPosition`: add `invalidate := stubSudoInvalidate(t, nil)` and assert `*invalidate == 0`.
3. Update `TestPlainSudoOKRunsOSSection`: add `invalidate := stubSudoInvalidate(t, nil)` and assert `*invalidate == 1`.
4. Update `TestPlainSudoSkipUsesSudoField`: add `invalidate := stubSudoInvalidate(t, nil)` in each subtest and assert 0 in both.
5. Add:

```go
func TestPlainSudoCheckAndCleanupHappenAtSudoSection(t *testing.T) {
	var order []string
	origCheck, origInvalidate := sudoCheckNonInteractive, sudoInvalidate
	sudoCheckNonInteractive = func(context.Context) error { order = append(order, "check"); return nil }
	sudoInvalidate = func(context.Context) error { order = append(order, "cleanup"); return nil }
	t.Cleanup(func() { sudoCheckNonInteractive, sudoInvalidate = origCheck, origInvalidate })

	brew := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
	brew.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		order = append(order, "brew")
		return updater.Result{Status: updater.StatusOK}
	}
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	apt.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		order = append(order, "apt")
		return updater.Result{Status: updater.StatusOK}
	}
	out, code := runPlainForTest(context.Background(), []updater.Section{brew, apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0; output:\n%s", code, out)
	}
	if got := strings.Join(order, ","); got != "brew,check,apt,cleanup" {
		t.Fatalf("order = %q, want brew,check,apt,cleanup", got)
	}
}

func TestPlainSudoCleanupRunsWhenSectionFails(t *testing.T) {
	stubSudoCheck(t, nil)
	invalidate := stubSudoInvalidate(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusFailed, Note: "boom"})
	apt.Sudo = true
	out, code := runPlainForTest(context.Background(), []updater.Section{apt})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1; output:\n%s", code, out)
	}
	if *invalidate != 1 {
		t.Fatalf("invalidate calls = %d, want 1", *invalidate)
	}
}

func TestPlainCancelledBeforeSudoSectionSkipsSudoCalls(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	checkCalls, invalidateCalls := stubSudoCheck(t, errors.New("must not be called")), stubSudoInvalidate(t, errors.New("must not be called"))
	brew := fakeSection("brew", true, updater.Result{Status: updater.StatusOK})
	brew.Run = func(ctx context.Context, emit updater.Emit) updater.Result {
		cancel()
		return updater.Result{Status: updater.StatusOK}
	}
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	out, _ := runPlainForTest(ctx, []updater.Section{brew, apt})
	if *checkCalls != 0 || *invalidateCalls != 0 {
		t.Fatalf("sudo calls = %d/%d, want 0/0; output:\n%s", *checkCalls, *invalidateCalls, out)
	}
	if !strings.Contains(out, "– apt skipped: cancelled") {
		t.Fatalf("missing cancelled skip:\n%s", out)
	}
}
```

In `cli_run_test.go`:

1. Update `TestRunJSONSudoSkip`: add `invalidate := stubSudoInvalidate(t, nil)` and assert `*invalidate == 0`.
2. Add `TestRunJSONSudoRunsAndInvalidates`:

```go
func TestRunJSONSudoRunsAndInvalidates(t *testing.T) {
	stubSudoCheck(t, nil)
	invalidate := stubSudoInvalidate(t, nil)
	apt := fakeSection("apt", true, updater.Result{Status: updater.StatusOK})
	apt.Sudo = true
	events, code := runJSONEventsForTest(t, context.Background(), "v-test", []updater.Section{apt})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	if *invalidate != 1 {
		t.Fatalf("invalidate calls = %d, want 1", *invalidate)
	}
	results := eventsByType(events, "section_result")
	if len(results) != 1 || results[0].Status != "ok" {
		t.Fatalf("section_result events = %+v, want apt ok", results)
	}
}
```

3. Update `TestRunTextExplicitSelectionAndOrder`'s `wantLog` to add the `sudo -k` line: `"brew\nbrew\nbrew\nnpm\nnpm\nsudo\nsudo\nsudo\nsudo\n"`.

In `integration_test.go`:
- In `TestIntegrationPlainOrderAndVersion`, after `assertContains(t, stdout, "All sections passed ✓")`, add:
  `if log := env.log(t); !strings.Contains(log, "sudo -k") { t.Fatalf("missing sudo -k cleanup; log:\n%s", log) }`
- In `TestIntegrationOSSkipsWithoutPasswordlessSudo`, add after the `assertContains(t, log, "sudo -n -v")` check:
  `assertNotContains(t, log, "sudo -k")`

- [ ] **Step 2: Run tests to verify failure**

Run: `go test . -run 'TestPlainSudo|TestPlainCancelledBeforeSudo|TestRunJSONSudo|TestRunTextExplicitSelection' -v`
Expected: FAIL — `sudoInvalidate` undefined; cleanup count expectations fail.

- [ ] **Step 3: Implement plain/JSON changes**

In `plain.go`:
- Add `var sudoInvalidate = updater.SudoInvalidate` next to `sudoCheckNonInteractive`.
- Add helper `invalidateSudoAfterSection()`: create `context.WithTimeout(context.Background(), 5*time.Second)`, defer cancel, `_ = sudoInvalidate(ctx)`.
- Delete `sudoSkippedSections`.
- In `runPlainChosenStyle`: remove `sudoSkipped := sudoSkippedSections(ctx, chosen)`; call `runner.section(i+1, sec)`.
- In `plainRun.section(index, sec)`: remove the `sudoSkipped` parameter and branch; keep the cancellation check first; then:
  - if `sec.Sudo && sudoCheckNonInteractive(r.ctx) != nil`: print `– <label> skipped: needs sudo (no terminal)` via `r.skipped`, increment `r.stats.skipped`, return.
  - call `r.execute(index, sec)`; if `sec.Sudo`, call `invalidateSudoAfterSection()`.

In `cli_run.go` `runJSON`:
- Remove `sudoSkipped := sudoSkippedSections(ctx, chosen)`.
- Inside the loop after the cancellation check, add:
  ```go
  if sec.Sudo && sudoCheckNonInteractive(ctx) != nil {
      _ = encoder.Encode(skippedSectionResult(sec, "needs sudo (no terminal)"))
      skipped = append(skipped, sec.ID)
      continue
  }
  ```
- After the existing result-accounting block for a section (after the cancelled check), add:
  ```go
  if sec.Sudo {
      invalidateSudoAfterSection()
  }
  ```
  so cleanup runs even when the section fails or the context is cancelled during the section.

- [ ] **Step 4: Run tests and format**

Run: `gofmt -w plain.go cli_run.go plain_test.go cli_run_test.go integration_test.go && go test . -run 'TestPlain|TestRunJSON|TestRunText|TestIntegration|TestCLI' -v`
Expected: PASS (platform-gated Linux tests skip on macOS).

- [ ] **Step 5: Commit**

Commit (requires user approval): `git add plain.go cli_run.go plain_test.go cli_run_test.go integration_test.go && git commit -m "feat: check sudo per section and clear it after sudo sections in CLI modes"`

---

### Task 4: Remove unused `RequiresSudo`

**Files:**
- Delete: `internal/updater/sections_os.go`
- Test: `internal/updater/sections_os_test.go` (remove `TestRequiresSudo`)

**Interfaces:**
- Removes exported internal function `updater.RequiresSudo`; no callers remain after Task 2 and Task 3.

- [ ] **Step 1: Verify no callers remain**

Run: `grep -rn "RequiresSudo" --include=*.go .`
Expected: only `internal/updater/sections_os.go` and `internal/updater/sections_os_test.go`.

- [ ] **Step 2: Delete file and test**

Run: `rm internal/updater/sections_os.go`
Remove `TestRequiresSudo` from `internal/updater/sections_os_test.go`; keep all other OS section tests and imports used by them.

- [ ] **Step 3: Verify and commit**

Run: `gofmt -w internal/updater/sections_os_test.go && go test ./internal/updater/ -run 'TestOS|TestBuiltin' -v`
Expected: PASS; no `RequiresSudo` references remain from `grep -rn "RequiresSudo" --include=*.go .`.

Commit (requires user approval): `git add -A internal/updater && git commit -m "refactor: remove unused RequiresSudo helper"`

---

### Task 5: Update README sudo and config docs

**Files:**
- Modify: `README.md`

**Interfaces:**
- Documentation only.

- [ ] **Step 1: Update the `### Operating system updates and sudo` section**

Replace the paragraph that starts `On a terminal, if a selected section needs` and the plain-mode paragraph with text that states:

- In the TUI, update-all checks sudo with `sudo -n -v` only when it reaches a selected `sudo: true` section; if needed, it pauses the TUI and runs `sudo -v` in the terminal so sudo asks for the password. update-all never reads or stores the password.
- If authentication fails or is cancelled, that section is skipped with note `sudo authentication failed` and later sections continue.
- Immediately after a `sudo: true` section finishes (ok, failed, or cancelled), update-all runs `sudo -k` to clear the cached ticket, in the TUI, plain mode, and `update-all run`.
- Plain mode and `update-all run` check `sudo -n -v` right before each sudo section, never prompt, and skip with note `needs sudo (no terminal)` when a password is required; a sudo skip does not fail the run.

- [ ] **Step 2: Update the `sudo` config field description**

Replace the `- sudo optional bool` entry around line 571 with text matching the new per-section behavior: TUI prompts only when the section is reached and clears the ticket with `sudo -k` after the section; plain mode and `update-all run` check without prompting and skip the section when sudo needs a password.

- [ ] **Step 3: Verify README and commit**

Run: `grep -n -A18 "Operating system updates and .sudo." README.md` and confirm no sentence still claims sudo runs first or is checked once at run start.

Commit (requires user approval): `git add README.md && git commit -m "docs: describe just-in-time sudo and ticket cleanup"`

---

## Final verification

- `go test ./...` — all packages pass except the known pre-existing macOS failure `TestWriteSymlinkTarget/absolute_symlink_writes_target_and_keeps_link`; report that explicitly.
- `go vet ./...` — no output.
- `node --test bin/update-all.test.js scripts/set-release-manifest.test.js` — 15/15 pass.
- `grep -rn "RequiresSudo\|sudoSkippedSections\|sudoDoneMsg" --include=*.go .` — no matches.
