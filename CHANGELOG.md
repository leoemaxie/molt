# Changelog

All notable changes to Molt are documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/), and this project adheres to [Semantic Versioning](https://semver.org).

## [Unreleased]

### Added

- **Cross-OS migrations (v3):**
  - End-to-end migrations between any pair of Windows, macOS, and Linux.
  - Package translation catalog (~160 developer tools) mapping packages across winget, Scoop, Homebrew, apt, dnf, pacman, zypper, Flatpak, and snap, with weekly live repository checks (`scripts/catalogcheck`).
  - Automatic cross-OS path translation for captured config files, home-relative environment variables, and repositories; unsupported OS-specific items surface as explicit manual steps.
  - Declarative package manager plugins for Homebrew, Homebrew Casks, apt, dnf, pacman, zypper, Flatpak, and snap, plus optional `[prepare]` hooks (`apt-get update`, Flathub setup).
  - Native Linux and macOS platform adapters persisting variables and `PATH` in `~/.config/molt/env.sh` with single-prompt `sudo` elevation.
  - Dependency-aware bootstrapping via the package catalog (e.g., installing `curl` before `mise`).
  - Cross-OS cache remapping in `molt pull`.
- **Agent & CLI ergonomics:**
  - Saved plan artifacts (`molt plan -save`, `molt apply PLAN_ID`, `molt.planfile.v1`) with deterministic IDs and `plan_drifted` protection.
  - NDJSON progress streaming (`--json-stream`, `molt.event.v1`) with best-effort secret scrubbing and structured error fields (`reason`, `next`).
  - Persistent manual-step tracking (`molt verify`, `molt done`, `molt.verify.v1`, `molt.done.v1`) and automatic PATH/state verification.
  - Interactive live terminal renderer and first-screen status summary.
- **v1.0 stability & release engineering:**
  - Frozen contract tests for manifest schema 1, plugin API 1, and all CLI JSON schemas documented in [AGENTS.md](AGENTS.md) and [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md).
  - Release artifacts with signed build provenance, SBOMs, `.deb`/`.rpm`/`.apk` packages, Windows desktop binary (`molt-gui`), and Scoop/Homebrew/winget manifests.
  - Official registry key management script (`scripts/release-key.sh`).
- **Executable plugins & registry:**
  - Optional `captures` and `shares` support in Plugin API v1 for executable plugins.
  - `molt registry build` support for multi-platform executable plugins via `molt-plugin.toml`.
- **Local network transfer (v2):**
  - `molt serve` and `molt pull` for LAN transfer of bundles and package caches (npm, pip, Cargo, Go, NuGet, Maven, Scoop) over pairing-code-pinned HTTPS with SHA-256 verification and resume.
  - UDP local peer discovery (`molt pull -find`, `molt pull CODE`, and GUI peer discovery) plus `-listen ADDR` binding.
  - Exact version pinning (`-exact` on `plan` and `apply`) with optional `fallback` action commands.
- **Desktop interface (v0.3):**
  - Workbench UI (`molt gui`) with sidebar navigation, filterable tables, sticky action bar, log drawer, `Ctrl+K` command palette, theme switcher, and per-plugin scan selection.
  - Native desktop wrapper (`gui/native`) upgraded to Wails v3 on Windows.
  - Local network share/pull screens in the GUI.
- **Plugin ecosystem (v0.2):**
  - Signed Ed25519 plugin registries, `plugins.lock` SHA-256 pinning, and CLI management (`plugins search`, `install`, `update`, `remove`, `verify`, `sync`).
  - Publisher tooling (`molt registry keygen`, `build`, `sign`, `check`) and fixture-based conformance kit (`molt plugins test --fixtures`).
  - Bundled declarative plugins for Ruby, PHP, .NET, Bun, and Dart.

### Changed

- Refactored `internal/gui/web` into native ES modules and four stylesheets formatted with Prettier and linted with oxlint (`make fmt-web`, `make lint-web`).
- `result.actions` in `molt.apply.v1` now serializes as `[]` instead of `null` when empty.
- Added `cli.MainContext` for cancellable CLI execution.

### Fixed

- Fixed GUI version badge rendering (`vv0.0.0`), scan progress grammar (`undefined items`, `1 items`), verbose plugin error overflow, and cross-OS notice copy.

## [0.1.0] - Initial Prototype

### Added

- Core CLI (`scan`, `doctor`, `plan`, `apply`, `plugins`, `schema`, `version`) with `--json` output and deterministic exit codes.
- Manifest schema 1 (TOML) with JSON Schema generation.
- Plugin API 1 supporting built-in, declarative (TOML), and executable (JSON stdio) plugins, plus a Go SDK.
- Built-in plugins for winget, Scoop, environment/PATH, Git, SSH, VS Code, shell profiles, and Git repositories.
- Bundled declarative plugins for Node, Python, Go, Rust, and Java.
- Windows platform adapter using the Windows Registry via standard library syscalls.
- Health checks (`doctor`) for EOL runtimes, broken/duplicate `PATH` entries, stale items, secrets, uncommitted/unpushed Git work, and unencrypted SSH keys.
- Journaled `apply` with resume, automatic file backups, and tool bootstrapping.
