# update-all

One command to update development tools on macOS and Linux. `update-all` is a
Go program with a terminal UI.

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

There are no flags and no configuration environment variables. If you pass
an argument, the program prints `update-all takes no arguments` to standard
error and exits with code 2.

On a terminal, `update-all` shows a checklist. Sections that are not
installed are listed as unavailable at the bottom. The keys are:

| Key | Action |
| --- | --- |
| `↑` / `↓` or `k` / `j` | Move |
| `space` | Select or clear the section |
| `a` | Select all, or clear all if all are selected |
| `enter` | Start the selected sections |
| `q` or `ctrl+c` | Quit |

During a run, `ctrl+c` cancels the current command and shows the summary.
`pgup` and `pgdown` scroll the log. In the summary, `↑` / `↓` selects a
failed section, `enter` shows or hides its log, and `q` quits. The exit code
is 1 if any section failed. It is 0 if no section failed.

When standard input or standard output is not a terminal, or `TERM` is empty
or `dumb`, `update-all` runs in plain mode. Plain mode runs the available
sections that are selected by default, in order, and prints progress as text.
It never runs interactive sections.

### Operating system updates and `sudo`

Operating system sections are selected by default. They run last.

On a terminal, if an operating system section needs `sudo`, `update-all`
runs `sudo -v` first, with the terminal attached. If authentication fails,
the run does not start.

In plain mode, `update-all` checks `sudo` without a password prompt. If
`sudo` needs a password, it skips the operating system section and prints a
skip note. A `sudo` skip does not fail the run.

On Linux, `release-upgrade` runs `do-release-upgrade`. It is interactive. It
is not selected by default. Plain mode never runs it. Select it in the
checklist if you want it.

The `opencode-service` section is skipped automatically inside an opencode
terminal.

## What it updates

Sections run one at a time, in this order. A section runs only if its tool
is installed. All steps in a section run, even if an earlier step fails. A
required step failure fails the section. Normal commands run with standard
input closed, so they cannot wait for input.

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
