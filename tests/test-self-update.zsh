#!/usr/bin/env zsh
emulate -L zsh
setopt no_unset pipe_fail 2>/dev/null || setopt pipefail 2>/dev/null || true

REPO_ROOT=${0:A:h:h}
SRC="$REPO_ROOT/update-all"

typeset -i PASS=0 FAIL=0

file_mode() {
  stat -c '%a' "$1" 2>/dev/null || stat -f '%OLp' "$1"
}

make_sandbox() {
  local base=$1 with_curl=$2 with_sha=${3:-1}
  mkdir -p "$base/bin" "$base/tools" "$base/home" "$base/tmp" "$base/remote" "$base/link"
  cp -p "$SRC" "$base/bin/update-all"
  chmod 755 "$base/bin/update-all"

  local cmd target
  local -a cmds=(zsh mktemp cp cmp mv rm chmod env uname mkdir ln cat)
  (( with_curl )) && cmds+=(curl)
  (( with_sha )) && cmds+=(sha256sum shasum)
  for cmd in "${cmds[@]}"; do
    target=$(command -v "$cmd" 2>/dev/null) || continue
    ln -sf "$target" "$base/tools/$cmd"
  done

  # Prevent update-all from prepending /opt/homebrew/bin (or /usr/local/bin)
  # when brew is absent, which would run real host package managers in tests.
  cat <<'EOF' > "$base/tools/brew"
#!/bin/sh
exit 0
EOF
  chmod 755 "$base/tools/brew"
}

write_sha256() {
  local file=$1 out=${2:-"${1}.sha256"} hash rest
  if command -v sha256sum >/dev/null; then
    IFS=$' \t' read -r hash rest < <(sha256sum "$file")
  else
    IFS=$' \t' read -r hash rest < <(shasum -a 256 "$file")
  fi
  print -r -- "${hash}  ${file:t}" > "$out"
}

no_leftover_tmps() {
  local dir=$1
  local -a leftovers
  leftovers=("$dir"/.update-all.*(N))
  (( ${#leftovers} == 0 ))
}

assert_contains() {
  local haystack=$1 needle=$2 label=$3
  if [[ $haystack != *"$needle"* ]]; then
    print -u2 -- "  assertion failed ($label): missing '$needle'"
    return 1
  fi
}

assert_not_contains() {
  local haystack=$1 needle=$2 label=$3
  if [[ $haystack == *"$needle"* ]]; then
    print -u2 -- "  assertion failed ($label): unexpected '$needle'"
    return 1
  fi
}

assert_self_line() {
  local haystack=$1 prefix=$2 label=$3
  assert_contains "$haystack" "update-all (self)" "$label header" || return 1
  assert_contains "$haystack" "update-all (self) ━━━"$'\n'"  $prefix" "$label line" || return 1
}

run_case() {
  local name=$1
  shift
  local base
  base=$(mktemp -d "${TMPDIR:-/tmp}/upd-test.XXXXXX")
  local rc=0
  (
    trap 'chmod 755 "$base/bin" 2>/dev/null || true; rm -rf "$base"' EXIT
    "$@" "$base"
  ) || rc=$?
  if (( rc == 0 )); then
    PASS=$(( PASS + 1 ))
    print -- "PASS $name"
  else
    FAIL=$(( FAIL + 1 ))
    print -- "FAIL $name"
  fi
}

run_sandboxed() {
  local base=$1
  shift
  env -i \
    PATH="$base/tools" \
    HOME="$base/home" \
    TMPDIR="$base/tmp" \
    TERM=dumb \
    "$@"
}

test_help_skips_network() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  out=$(run_sandboxed "$base" UPD_ALL_URL="file:///nonexistent/update-all" "$base/bin/update-all" --help 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_contains "$out" "UPD_ALL_NO_SELF_UPDATE" "help env" || return 1
  assert_contains "$out" "UPD_ALL_URL" "help url" || return 1
  assert_contains "$out" "UPD_ALL_SHA256_URL" "help sha256 url" || return 1
  assert_not_contains "$out" "update-all (self)" "no self header" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_opt_out_skips() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  out=$(run_sandboxed "$base" UPD_ALL_NO_SELF_UPDATE=1 UPD_ALL_URL="file:///nonexistent/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "skipped:" "opt-out note" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_reexec_guard_skips() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  out=$(run_sandboxed "$base" UPD_ALL_REEXEC=1 UPD_ALL_URL="file:///nonexistent/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_not_contains "$out" "update-all (self)" "reexec silent" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_unchanged_reports_current() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  write_sha256 "$base/bin/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/bin/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_contains "$out" "already current" "current msg" || return 1
  [[ -x "$base/bin/update-all" ]] || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_updated_replaces_and_reexecs_with_args() {
  local base=$1 out rc=0 mode_before mode_after
  make_sandbox "$base" 1
  chmod 750 "$base/bin/update-all"
  mode_before=$(file_mode "$base/bin/update-all")
  cat <<'EOF' > "$base/remote/update-all"
#!/usr/bin/env zsh
print -- "REEXEC_ARGC:$#"
print -- "REEXEC_MARKER:${(j:|:)@}"
print -- "REEXEC_ENV:${UPD_ALL_REEXEC:-0}"
EOF
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" alpha "beta gamma" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_contains "$out" "REEXEC_ARGC:2" "arg count preserved" || return 1
  assert_contains "$out" "REEXEC_MARKER:alpha|beta gamma" "args forwarded separately" || return 1
  assert_contains "$out" "REEXEC_ENV:1" "reexec guard set" || return 1
  cmp -s "$base/bin/update-all" "$base/remote/update-all" || return 1
  [[ -x "$base/bin/update-all" ]] || return 1
  mode_after=$(file_mode "$base/bin/update-all")
  [[ $mode_after == "$mode_before" ]] || { print -u2 -- "  mode changed: $mode_before -> $mode_after"; return 1; }
  no_leftover_tmps "$base/bin" || return 1
}

test_sha256_url_override_works() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cat <<'EOF' > "$base/remote/update-all"
#!/usr/bin/env zsh
print -- "REEXEC_OVERRIDE:ok"
EOF
  write_sha256 "$base/remote/update-all" "$base/remote/custom.checksum"
  out=$(run_sandboxed "$base" \
    UPD_ALL_URL="file://$base/remote/update-all" \
    UPD_ALL_SHA256_URL="file://$base/remote/custom.checksum" \
    "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_contains "$out" "REEXEC_OVERRIDE:ok" "override checksum succeeded" || return 1
  cmp -s "$base/bin/update-all" "$base/remote/update-all" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_non_executable_target_reexecs_preserving_mode() {
  local base=$1 out rc=0 mode_before mode_after
  make_sandbox "$base" 1
  chmod 644 "$base/bin/update-all"
  mode_before=$(file_mode "$base/bin/update-all")
  cat <<'EOF' > "$base/remote/update-all"
#!/usr/bin/env zsh
print -- "REEXEC_ARGC:$#"
print -- "REEXEC_MARKER:${(j:|:)@}"
print -- "REEXEC_ENV:${UPD_ALL_REEXEC:-0}"
EOF
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" zsh "$base/bin/update-all" alpha "beta gamma" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_contains "$out" "REEXEC_ARGC:2" "arg count preserved" || return 1
  assert_contains "$out" "REEXEC_MARKER:alpha|beta gamma" "args forwarded separately" || return 1
  assert_contains "$out" "REEXEC_ENV:1" "reexec guard set" || return 1
  cmp -s "$base/bin/update-all" "$base/remote/update-all" || return 1
  mode_after=$(file_mode "$base/bin/update-all")
  [[ $mode_after == "$mode_before" ]] || { print -u2 -- "  mode changed: $mode_before -> $mode_after"; return 1; }
  no_leftover_tmps "$base/bin" || return 1
}

test_sigterm_cleans_up_temp_file() {
  local base=$1 pid="" waited=0 curl_pid=""
  make_sandbox "$base" 0
  local sleep_bin
  sleep_bin=$(command -v sleep)
  ln -sf "$sleep_bin" "$base/tools/sleep"
  cat <<EOF > "$base/tools/curl"
#!/bin/sh
echo \$\$ > "$base/curl-pid"
sleep 5
EOF
  chmod 755 "$base/tools/curl"
  # Invoke env directly so $pid is update-all itself (a function wrapper forks an extra subshell).
  env -i PATH="$base/tools" HOME="$base/home" TMPDIR="$base/tmp" TERM=dumb \
    UPD_ALL_URL="https://example.invalid/update-all" "$base/bin/update-all" >/dev/null 2>&1 &
  pid=$!
  while [[ ! -f "$base/curl-pid" ]] && (( waited < 50 )); do
    sleep 0.05
    waited=$(( waited + 1 ))
  done
  [[ -f "$base/curl-pid" ]] || { kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; print -u2 -- "  curl stub never started"; return 1; }
  curl_pid=$(<"$base/curl-pid")
  local term_rc=0
  kill -TERM "$pid" 2>/dev/null || true
  wait "$pid" 2>/dev/null || term_rc=$?
  kill "$curl_pid" 2>/dev/null || true
  (( term_rc == 143 )) || { print -u2 -- "  expected exit 143 after SIGTERM, got $term_rc"; return 1; }
  no_leftover_tmps "$base/bin" || { print -u2 -- "  leftover .update-all.* temp file after SIGTERM"; return 1; }
}

test_symlink_updates_resolved_target() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cat <<'EOF' > "$base/remote/update-all"
#!/usr/bin/env zsh
print -- "REEXEC_MARKER:$*"
EOF
  write_sha256 "$base/remote/update-all"
  ln -s "$base/bin/update-all" "$base/link/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/link/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  [[ -L "$base/link/update-all" ]] || return 1
  cmp -s "$base/bin/update-all" "$base/remote/update-all" || return 1
  assert_contains "$out" "REEXEC_MARKER:" "reexec ran" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_checksum_mismatch_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nprint -- TAMPERED\n' > "$base/remote/update-all"
  print -r -- "0000000000000000000000000000000000000000000000000000000000000000  update-all" > "$base/remote/update-all.sha256"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "checksum mismatch warn" || return 1
  assert_contains "$out" "All sections passed" "continued" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_missing_checksum_file_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nprint -- NO_SUM\n' > "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "missing sum warn" || return 1
  assert_contains "$out" "All sections passed" "continued" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_malformed_checksum_file_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nprint -- BAD_SUM\n' > "$base/remote/update-all"
  print -r -- "not-a-sha256-hash" > "$base/remote/update-all.sha256"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "malformed sum warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_missing_checksum_tool_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1 0
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nprint -- NO_TOOL\n' > "$base/remote/update-all"
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "missing sha tool warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_fetch_failure_warns_and_continues() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/missing" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "fetch warn" || return 1
  assert_contains "$out" "All sections passed" "continued" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_bad_syntax_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nif then broken\n' > "$base/remote/update-all"
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "syntax warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_bad_shebang_html_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '<!doctype html><html>404</html>\n' > "$base/remote/update-all"
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "shebang warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_crlf_shebang_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\r\nprint -- ok\r\n' > "$base/remote/update-all"
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "crlf warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_empty_remote_warns_and_keeps_original() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  : > "$base/remote/update-all"
  write_sha256 "$base/remote/update-all"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "warning:" "empty warn" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_unwritable_dir_skips() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  cp -p "$base/bin/update-all" "$base/orig"
  printf '#!/usr/bin/env zsh\nprint -- UPDATED\n' > "$base/remote/update-all"
  chmod 555 "$base/bin"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  chmod 755 "$base/bin"
  (( rc == 0 )) || return 1
  assert_self_line "$out" "skipped:" "unwritable skip" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_missing_curl_skips() {
  local base=$1 out rc=0
  make_sandbox "$base" 0
  cp -p "$base/bin/update-all" "$base/orig"
  out=$(run_sandboxed "$base" UPD_ALL_URL="file://$base/remote/update-all" "$base/bin/update-all" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "skipped:" "missing curl skip" || return 1
  cmp -s "$base/bin/update-all" "$base/orig" || return 1
  no_leftover_tmps "$base/bin" || return 1
}

test_non_zsh_target_skips() {
  local base=$1 out rc=0
  make_sandbox "$base" 1
  printf '#!/bin/sh\necho keep\n' > "$base/sh-target"
  chmod 755 "$base/sh-target"
  cp -p "$base/sh-target" "$base/orig"
  printf '#!/usr/bin/env zsh\necho replace\n' > "$base/remote/update-all"
  # Strip the final `update-all "$@"` invocation so we can call `_upd_self_update` directly.
  sed '$d' "$base/bin/update-all" > "$base/lib.zsh"
  out=$(env -i PATH="$base/tools" HOME="$base/home" TMPDIR="$base/tmp" TERM=dumb \
    UPD_ALL_URL="file://$base/remote/update-all" \
    zsh -c 'source "$1"; _UPD_SELF="$2"; _c_bold=""; _c_cyan=""; _c_green=""; _c_reset=""; typeset -a _upd_skipped; _upd_self_update' \
    _ "$base/lib.zsh" "$base/sh-target" 2>&1) || rc=$?
  (( rc == 0 )) || return 1
  assert_self_line "$out" "skipped:" "non-zsh skip" || return 1
  cmp -s "$base/sh-target" "$base/orig" || return 1
  no_leftover_tmps "$base" || return 1
}

run_case test_help_skips_network test_help_skips_network
run_case test_opt_out_skips test_opt_out_skips
run_case test_reexec_guard_skips test_reexec_guard_skips
run_case test_unchanged_reports_current test_unchanged_reports_current
run_case test_updated_replaces_and_reexecs_with_args test_updated_replaces_and_reexecs_with_args
run_case test_sha256_url_override_works test_sha256_url_override_works
run_case test_non_executable_target_reexecs_preserving_mode test_non_executable_target_reexecs_preserving_mode
run_case test_sigterm_cleans_up_temp_file test_sigterm_cleans_up_temp_file
run_case test_symlink_updates_resolved_target test_symlink_updates_resolved_target
run_case test_checksum_mismatch_warns_and_keeps_original test_checksum_mismatch_warns_and_keeps_original
run_case test_missing_checksum_file_warns_and_keeps_original test_missing_checksum_file_warns_and_keeps_original
run_case test_malformed_checksum_file_warns_and_keeps_original test_malformed_checksum_file_warns_and_keeps_original
run_case test_missing_checksum_tool_warns_and_keeps_original test_missing_checksum_tool_warns_and_keeps_original
run_case test_fetch_failure_warns_and_continues test_fetch_failure_warns_and_continues
run_case test_bad_syntax_warns_and_keeps_original test_bad_syntax_warns_and_keeps_original
run_case test_bad_shebang_html_warns_and_keeps_original test_bad_shebang_html_warns_and_keeps_original
run_case test_crlf_shebang_warns_and_keeps_original test_crlf_shebang_warns_and_keeps_original
run_case test_empty_remote_warns_and_keeps_original test_empty_remote_warns_and_keeps_original
run_case test_unwritable_dir_skips test_unwritable_dir_skips
run_case test_missing_curl_skips test_missing_curl_skips
run_case test_non_zsh_target_skips test_non_zsh_target_skips

total=$(( PASS + FAIL ))
print -- "${PASS}/${total} passed"
(( FAIL == 0 ))
