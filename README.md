# update-all

One command to update everything on macOS and Linux.

## Install

```sh
curl -fsSL https://github.com/mfenderov/update-all/releases/latest/download/update-all -o ~/.local/bin/update-all
chmod +x ~/.local/bin/update-all
```

Make sure `~/.local/bin` is on your `PATH`. To pin a release, use
`releases/download/<tag>/update-all` (for example `v1.0.0`).

## Usage

```sh
update-all [-h|--help]
```

| Env | Effect |
| --- | --- |
| `UPD_ALL_OS=1` | Include OS updates (needs sudo): macOS `softwareupdate` + `mas`, Linux `apt full-upgrade` + `do-release-upgrade` |
| `UPD_ALL_RESTART_SERVICE=1` | Allow opencode service restart inside an opencode terminal |
| `UPD_ALL_NO_SELF_UPDATE=1` | Skip automatic self-update |
| `UPD_ALL_URL=<url>` | Override self-update release asset URL |
| `UPD_ALL_SHA256_URL=<url>` | Override checksum URL (default: `${UPD_ALL_URL}.sha256`) |

Before running tools, `update-all` checks the latest GitHub Release, verifies
`update-all.sha256` with `sha256sum`/`shasum`, syntax-checks with `zsh -fn`,
atomically replaces itself, and re-execs. Fetch, checksum, or validation
failures warn and continue with the current copy.

## What it updates

brew, oh-my-zsh, npm globals (+npm), bun globals (+bun), rustup, opencode
(+plugins, +service restart), claude (+marketplace, +plugins), pi, copilot,
crush providers, uv tools, gh extensions, pipx, cargo packages.

Non-interactive sections run with stdin closed and fail fast instead of hanging;
missing tools are reported as skipped, not failures. `xcode-select --install`
is omitted because it opens a GUI dialog.

Apple Silicon brew (`/opt/homebrew/bin`, with Intel `/usr/local/bin` fallback)
is added to `PATH` when missing, so the script works from launchd/cron/ssh.

## Releasing

Tag `main` and push the tag; `.github/workflows/release.yml` runs the checks,
generates `update-all.sha256`, and publishes the GitHub Release:

```sh
git tag v1.0.0
git push origin v1.0.0
```
