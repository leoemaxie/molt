# Architecture

Molt consists of a minimal core engine (`internal/engine`) with three extension points: **plugins**, **platform adapters**, and **transfer sources**. The CLI, desktop interface, and JSON automation layer are thin frontends over the same engine, preventing behavioral drift.

```text
            CLI            Desktop UI               --json (agents)
              \                 |                         /
               +--------- internal/engine ---------------+
               |  manifest   scan   doctor   plan  apply |
               +-----------------------------------------+
                  |                 |                  |
               plugins       platform adapters      sources
        (builtin, TOML, exec) (Windows, Linux, macOS) (bundle, peer)
                   \                |
                    +--- package catalog (data) ----+
```

## Core principles

1. **Tool- and OS-agnostic core:** No language, package manager, or OS-specific logic belongs in the engine.
2. **Plugins propose; the core executes:** Plugins return `pluginapi.Action` values. Only `internal/executor` mutates the host, and only after approval.
3. **Intent over commands:** Manifests record *what* is installed (e.g., "Node 22.11.0 via mise"), not shell scripts. Execution commands are generated at plan time for the target OS.
4. **Zero secrets in bundles:** Captured files are scanned for credentials (`internal/secrets`); files containing secrets become location reminders rather than copies.
5. **Idempotent and resumable:** Planning marks already-present items as `satisfied`, and the apply journal skips completed actions on re-run.

## Package map

| Package | Responsibility |
| --- | --- |
| `cmd/molt` | CLI entrypoint |
| `pkg/manifest` | Public manifest types, TOML serialization, validation, JSON Schema |
| `pkg/pluginapi` | Public plugin contract (`Info`, `Action`, `Finding`, stdio JSON protocol, Go SDK) |
| `internal/engine` | Primary API: `Scan`, `Doctor`, `Plan`, `Apply`, and progress events |
| `internal/plugin` | Plugin interfaces, `Env`, registry, and safe `Capture` helper |
| `internal/plugin/declarative` | TOML-based declarative plugin runtime |
| `internal/plugin/execplugin` | Subprocess JSON plugin adapter |
| `internal/plugin/loader` | Plugin discovery (built-in, bundled TOML, user directories, `--plugin-dir`) |
| `internal/builtin` | Core pack: winget, Scoop, env/PATH, Git, SSH, VS Code, shell profiles, Git repos |
| `plugins/` | Bundled TOML plugins for languages and package managers |
| `internal/platform` | OS adapters (`windows.go` plus shared POSIX adapter for Linux/macOS/Unix) |
| `internal/catalog` | Cross-OS package mapping and per-OS manager preference order |
| `internal/planner` | Dependency ordering, cross-OS translation, and tool bootstrapping |
| `internal/executor` | Action execution, journaling, resume, backups, and `PATH` refresh |
| `internal/doctor` | Manifest and live-host health audit rules |
| `internal/eol` | Embedded end-of-life data (endoflife.date) |
| `internal/secrets` | Credential detection and log scrubbing |
| `internal/peer` | Pairing-code-pinned HTTPS LAN transfer (`serve` / `pull`) |
| `internal/cli` | Terminal frontend, JSON envelopes, and NDJSON event stream |
| `internal/gui` | Embedded local web UI server |

## Data flow

- **Scan:** Loads applicable plugins and runs `Detect`/`Collect` concurrently with per-plugin timeouts. Deduplicates, sorts, and validates items into `molt-bundle/molt.toml`. Eligible config files are copied into `molt-bundle/files/<plugin>/` with SHA-256 checksums.
- **Doctor:** Evaluates built-in manifest rules (EOL versions, stale items, secret checks). When run against the source host, also executes live rules (`PATH` issues, duplicate tools) and plugin diagnostics (uncommitted Git work, unencrypted SSH keys).
- **Plan:** Translates cross-OS items (tagging OS-only items as manual, mapping packages through the catalog, remapping config/env/repo paths), invokes plugins in priority order (package managers → runtimes → tools → repos), marks already-present items `satisfied`, and injects bootstrap actions for missing prerequisite commands. Deterministic action IDs are hashed from action content.
- **Apply:** Executes pending actions sequentially, journaling before and after each step (`<state dir>/journal-<manifest hash>.jsonl`). Failures are recorded without aborting remaining independent steps; re-running skips completed steps. Replaced files are backed up to `<file>.molt-backup-<timestamp>`, and `PATH` is refreshed after each command.

## Extension points

- **Plugins:** Built-in Go, declarative TOML, or executable JSON plugins. See [PLUGINS.md](PLUGINS.md).
- **Platform adapters:** Implement `platform.Platform`. Windows updates user env/PATH in the Registry and broadcasts `WM_SETTINGCHANGE`. Unix systems share a POSIX adapter that manages `~/.config/molt/env.sh`, sources it from shell profiles via one marked line, and elevates via `sudo`/`doas`. See [PLATFORMS.md](PLATFORMS.md).
- **Package catalog (`internal/catalog/packages.toml`):** Pure data mapping tools across OS package managers.
- **Shares (`internal/peer`):** Plugins declare cache directories under `~/` for LAN transfer. `molt serve` serves them read-only over HTTPS using an ephemeral certificate pinned by the pairing code + 40-bit PIN; `molt pull` verifies every file by SHA-256 and confines writes to safe home-relative paths.

## Manifest format

Sorted TOML (`schema = 1`) for clean diffs. Item kinds: `runtime`, `package`, `tool`, `extension`, `config`, `env`, `repo`, `secret`. Item IDs follow `kind:plugin:name`. Home paths normalize to `~/...` (or `%USERPROFILE%\...` for Windows env values) so bundles work across usernames. Run `molt schema` for the full JSON Schema.

## Performance and footprint

- Concurrent plugin scanning and parallel repository discovery (reading `.git/config` and `.git/HEAD` directly instead of spawning `git`).
- Single third-party dependency (`go-toml/v2`), producing a ~4 MB static binary.
