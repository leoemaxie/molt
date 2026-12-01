# Changelog

All notable changes are listed here. The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow [Semantic Versioning](https://semver.org).

## [Unreleased]

### Added after the first local transfer release

- The bundle travels over the network too. `molt serve` offers it as the reserved share `bundle`, and `molt pull` puts it in `-bundle DIR` (skip with `-no-bundle`). A move is now serve, pull, apply, with no USB drive.
- Automatic discovery: a sharing computer answers a local broadcast (UDP 47653) with its name and port only, never the code. `molt pull CODE` finds it, `molt pull -find` lists what is nearby, and the desktop interface has "Find my old computer".
- `-exact` on `plan` and `apply`, and a checkbox in the desktop interface: install the versions recorded in the bundle with winget (`--version`), Scoop (`app@version`) and VS Code (`ext@version`). A new optional `fallback` command on actions runs the latest version when the exact one is gone. Off by default, so a move still gets patched software.
- Plain language explanations for network problems, including the Windows firewall prompt and networks that keep devices apart.
- Desktop interface: choose which plugins a scan runs.

### Added in the local network transfer phase (v2)

- `molt serve` and `molt pull`: copy package caches from the old computer over the local network. A pairing code carries a fingerprint of the one-time certificate and a PIN, so a stranger on the same network can neither read nor impersonate. Files are verified by SHA-256, skipped when already present, and resumed after a break. Schemas `molt.serve.v1` and `molt.pull.v1`.
- Plugins can offer shares (capability `share`; `[[share]]` in declarative plugins). The manifest records them under an optional `shares` list, so schema 1 files stay valid.
- Shares from the node, python, rust, go, dotnet and java plugins and from Scoop. The node plugin now installs with `--prefer-offline` so the copied npm cache is used.
- Desktop interface: "Share downloads over Wi-Fi" on the old computer and "Get downloads from my old computer" on the new one.
- `cli.MainContext`, a `Main` with a cancellable context.

### Added in the desktop interface phase (v0.3)

- `gui/native`: the same interface in a native window through Wails, as its own Go module. Written, not yet compiled.
- `molt gui`: a local app for people who prefer not to use a terminal. Scan, health check, choose what to take, open a bundle, review the plan and install with live progress, a practice run, stop and resume. It uses the same engine as the CLI, adds no dependency, and listens on the loopback address only with a private token.

### Added in the plugin ecosystem phase (v0.2)

- Plugin registries: `molt plugins search`, `install`, `update`, `remove`, `verify` and `sync`, with `plugins.lock` pinning each plugin by SHA-256. A managed plugin that no longer matches its pin is not loaded.
- Ed25519 signed registry indexes, a trusted key list, and refusal of unsigned or untrusted sources without explicit approval.
- `molt registry keygen`, `build`, `sign` and `check` for publishers, and the `registry/` folder generated from the bundled plugins.
- Conformance kit: fixture machines (`plugins/fixtures`) and `molt plugins test --fixtures`. A test requires every bundled plugin to have a fixture.
- New bundled plugins: Ruby, PHP, .NET, Bun, Dart.

### Added in v0.1

- `molt scan`, `doctor`, `plan`, `apply`, `plugins`, `schema` and `version` commands, each with `--json` output and fixed exit codes.
- Manifest schema 1 (TOML) with JSON Schema.
- Plugin API 1: built in, declarative (TOML) and executable (JSON over standard input and output) plugins, with a Go SDK.
- Core pack: winget, Scoop, environment and PATH, Git, SSH, VS Code, shell profiles, repositories.
- Bundled declarative plugins: Node, Python, Go, Rust, Java.
- Windows platform adapter using the registry through the standard library.
- Doctor rules: end of life runtimes and pinned versions, PATH problems, duplicate tools, stale items, secrets, uncommitted and unpushed work, SSH keys without a passphrase.
- Journaled apply with resume, backups for replaced files, and bootstrap of missing tools.
