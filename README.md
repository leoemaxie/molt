<h1 align="center">Molt</h1>

<p align="center">
  Migrate your developer environment to a new machine without carrying over years of drift.
</p>

<p align="center">
  <a href="https://github.com/leoemaxie/molt/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/leoemaxie/molt/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <img alt="Go 1.24+" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white">
  <img alt="Windows, macOS and Linux" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-lightgrey">
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-green"></a>
</p>

Moving files to a new machine is straightforward; rebuilding a working development environment is not. Runtimes, global packages, `PATH` entries, Git and SSH configuration, editor extensions, and cloned repositories accumulate over years and are rarely documented.

Molt reverse-engineers your existing setup into a readable, diffable TOML manifest, audits it for issues before you migrate, and reproduces it on the target machine from an explicit, reviewable execution plan.

```text
 Source machine                       Target machine
 --------------                       --------------
 molt scan     ->  molt-bundle/   ->  molt plan    (preview; read-only)
 molt doctor       molt.toml          molt apply   (executes after approval)
```

Molt supports migrations between **any pair of Windows, macOS, and Linux**. See [Cross-OS migrations](#cross-os-migrations).

## Quick start

### 1. Install

Download a prebuilt binary (Windows, macOS, Linux; `amd64` and `arm64`) or `.deb`/`.rpm`/`.apk` package from GitHub Releases, or install from source with Go 1.24+:

```sh
go install github.com/leoemaxie/molt/cmd/molt@latest
```

Winget, Scoop, and Homebrew channels will be published with the first public release.

### 2. Scan and audit the source machine

```sh
molt scan                        # writes molt-bundle/molt.toml
molt doctor -bundle molt-bundle  # flags issues to address before migrating
```

Review `molt-bundle/molt.toml` and set `include = false` on any item you want to leave behind.

### 3. Transfer and apply on the target machine

Copy `molt-bundle/` via USB, cloud sync, Git, or [over your local network](#local-network-transfer), then run:

```sh
molt plan     # inspect proposed actions without modifying the machine
molt apply    # prompts for approval; safe to re-run to resume after failures
```

Prefer a graphical workflow? Run `molt gui` to launch a local web interface backed by the same engine. All data stays on your machine.

## What Molt migrates

| Category | Captured | Restored via |
| --- | --- | --- |
| **Packages** | Explicitly installed winget, Scoop, Homebrew, apt, dnf, pacman, zypper, Flatpak, and snap packages | Target OS package manager (`sudo` prompted once on Linux/macOS) |
| **Languages** | Node, Python, Go, Rust, Java, Ruby, PHP, .NET, Bun, Dart, and global packages | Runtimes via [mise](https://mise.jdx.dev); global packages via native tooling |
| **Git** | Global Git configuration | `git config --global` |
| **SSH** | Config and `known_hosts` | File copy; private keys are never copied and appear as manual steps |
| **Editor** | VS Code extensions, settings, keybindings, and snippets | Extension installs and config file copies |
| **Shell** | bash, zsh, fish, and PowerShell profiles, Windows Terminal, tmux, Vim | File copy (existing files are backed up first) |
| **Environment** | User environment variables and `PATH` entries | Windows Registry, or `~/.config/molt/env.sh` sourced by Unix shell profiles |
| **Repositories** | Git repositories, remotes, and pinned toolchain versions | `git clone` |

By default, Molt installs current package versions on the target machine. Pass `-exact` to `plan` and `apply` to pin the recorded versions (falling back to latest if unavailable).

Need another tool or runtime? Add a [plugin](docs/PLUGINS.md)—most tools require only a single TOML file. Discover community plugins with `molt plugins search` and install them with `molt plugins install NAME`. Installed plugins are SHA-256 pinned in `plugins.lock` and verified against Ed25519 registry signatures.

### Cross-OS migrations

`molt plan` automatically translates bundles across operating systems:

- **Packages:** Mapped through a [catalog](internal/catalog/packages.toml) of ~160 developer tools verified weekly against live repositories (e.g., winget `Git.Git` translates to apt `git` on Ubuntu or Homebrew `git` on macOS). Translated steps note their origin, such as `(was winget Git.Git)`.
- **Configs & paths:** Captured files land in native OS directories (e.g., VS Code settings map between `%APPDATA%\Code\User`, `~/.config/Code/User`, and `~/Library/Application Support/Code/User`), and home-relative environment variables translate bidirectionally (`%USERPROFILE%\go` ↔ `$HOME/go`).
- **Unsupported items:** OS-specific items are never dropped silently; they appear as explicit manual steps with a clear reason.

See [docs/PLATFORMS.md](docs/PLATFORMS.md) for details.

### Local network transfer

Transfer your bundle and package caches directly over LAN without external storage:

1. On the source machine, run `molt serve`. Molt prints a short pairing code.
2. On the target machine, run `molt pull CODE`. Molt discovers the peer automatically.
3. Run `molt plan` and `molt apply` as usual.

Transfers use HTTPS pinned to the pairing code, verify every file by SHA-256, skip existing files, and support resume. Package caches (npm, pip, Cargo, Go, NuGet, Maven, Scoop) are placed in the target OS's native cache locations. Pass `-list` to inspect available shares first.

## Pre-migration health checks

Before wiping your old machine, `molt doctor` flags:

- **Local-only Git work:** uncommitted changes, unpushed commits, and repositories without remotes.
- **End-of-life runtimes:** installed versions and repository-pinned versions (`.nvmrc`, `go.mod`, `.python-version`).
- **Environment issues:** broken or duplicate `PATH` entries and duplicate tool installations.
- **Security hygiene:** SSH private keys without a passphrase.
- **Stale items:** tools or packages unused for over a year.

**Secrets never enter a bundle.** Molt scans captured files for credentials, refuses to copy files containing secrets, and records only their paths as manual reminders. For encrypted `.env` migration, see the companion tool [spore](https://github.com/leoemaxie/spore).

## Automation and AI agents

Every CLI command supports `--json` (single JSON document with a versioned `schema` field) and `--json-stream` (newline-delimited progress events). Exit codes are deterministic, `apply` requires `--yes` in non-interactive shells, and `molt schema` outputs the manifest JSON Schema. See [AGENTS.md](AGENTS.md).

## Architecture

Molt keeps its core minimal and delegates tool, runtime, and OS specifics to three extension points: **plugins**, **platform adapters**, and **transfer sources**. Plugins are strictly read-only—they propose `Action` values, and only the core executor mutates the machine after user approval. Both the CLI and desktop UI (`molt gui` / `molt-gui`) wrap the same Go engine.

From v1.0 onward, the manifest schema, plugin API, and CLI JSON contracts are frozen and guarded by automated tests.

## Documentation

| Document | Description |
| --- | --- |
| [Architecture](docs/ARCHITECTURE.md) | Core engine, extension points, and data flow |
| [Writing plugins](docs/PLUGINS.md) | Authoring declarative TOML and executable JSON plugins |
| [Operating systems](docs/PLATFORMS.md) | Cross-OS translation, package managers, and platform adapters |
| [Desktop interface](gui/README.md) | Local web UI and native Wails desktop app |
| [Compatibility](docs/COMPATIBILITY.md) | Versioning and stability guarantees |
| [Roadmap](docs/ROADMAP.md) | Completed phases and remaining release gates |
| [Security](SECURITY.md) | Threat model, secret handling, and transfer security |
| [Changelog](CHANGELOG.md) | Release history |

## Contributing

The easiest way to contribute is adding a declarative TOML plugin and fixture, or publishing to the [official plugin registry](https://github.com/leoemaxie/molt-registry). See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).
