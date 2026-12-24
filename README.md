# update-all

One command to update everything. Runs on macOS and Linux.

## Install

```sh
curl -fsSL https://github.com/mfenderov/update-all/releases/latest/download/update-all -o ~/.local/bin/update-all
chmod +x ~/.local/bin/update-all
```

Make sure `~/.local/bin` is on your `PATH`.

Pin to a specific release by using `releases/download/<tag>/update-all`, e.g.:

```sh
curl -fsSL https://github.com/mfenderov/update-all/releases/download/v1.0.0/update-all -o ~/.local/bin/update-all
```

## Usage

```sh
update-all [-h|--help]
UPD_ALL_OS=1 update-all                 # include the machine itself (needs sudo)
UPD_ALL_RESTART_SERVICE=1 update-all   # allow opencode service restart inside an opencode terminal
UPD_ALL_NO_SELF_UPDATE=1 update-all    # skip automatic self-update from GitHub Releases
UPD_ALL_URL=<url> update-all           # override self-update release asset URL
UPD_ALL_SHA256_URL=<url> update-all    # override checksum URL (default: ${UPD_ALL_URL}.sha256)
```

### Self-update

Before running tool updates, `update-all` fetches the latest GitHub Release
(`releases/latest/download/update-all` and `update-all.sha256`), verifies the
SHA-256 checksum (`sha256sum` or `shasum -a 256`), checks the shebang and
`zsh -fn` syntax, atomically replaces the script (preserving its mode), and
re-`exec`s immediately so fixes apply in the same run. If the fetch, checksum,
or validation fails, it prints a warning and continues with the current copy.

Set `UPD_ALL_NO_SELF_UPDATE=1` when testing local edits, or point `UPD_ALL_URL`
(and optionally `UPD_ALL_SHA256_URL`) at a specific release tag URL to pin a
version.

## Releasing

Tag a commit on `main` and push the tag to trigger `.github/workflows/release.yml`,
which runs the syntax and test checks, generates `update-all.sha256`, and
publishes the GitHub Release:

```sh
git tag v1.0.0
git push origin v1.0.0
```

## What it updates

brew, oh-my-zsh, npm globals (+npm itself), bun globals (+bun itself), rustup,
opencode (+plugins, +service restart), claude (+marketplace, +plugins),
pi, copilot, crush providers, uv tools, gh extensions, pipx, cargo packages.

The machine itself is opt-in via `UPD_ALL_OS=1` (needs sudo):

- macOS: `softwareupdate -i -a` (macOS, Safari, Xcode CLT, firmware) + `mas upgrade` (Xcode.app and App Store apps)
- Linux: `apt full-upgrade` + `do-release-upgrade` (stays interactive on purpose)

Every non-interactive section runs with stdin closed. Anything that wants
confirmation fails fast instead of hanging a daemon/cron/launchd run.
Missing tools are reported as skipped, not as failures.

## macOS notes

- Apple Silicon brew (`/opt/homebrew/bin`) is added to `PATH` when missing, so the script also works from launchd/cron/ssh. Intel (`/usr/local/bin`) fallback included.
- `xcode-select --install` is deliberately absent: it pops a GUI dialog and would hang a headless run.
