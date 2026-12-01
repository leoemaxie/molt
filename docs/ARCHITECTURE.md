# Architecture

Molt is a small core with three extension points. The CLI, the planned desktop app and AI agents are thin clients of one core API (`internal/engine`), so their behaviour cannot drift apart.

```text
            CLI            Desktop app (planned)        --json (agents)
              \                    |                        /
               +------------- internal/engine -------------+
               |  manifest   scan   doctor   plan   apply  |
               +--------------------------------------------+
                  |                    |                  |
               plugins          platform adapters       sources
        (builtin, TOML, exec)    (windows, unix)    (bundle now; peer in v2)
```

## Principles

1. **The core knows nothing specific.** No language, framework or OS logic lives in the engine. Plugins add tools, platform adapters add operating systems.
2. **Plugins propose, the core executes.** A plugin returns `pluginapi.Action` values. Only `internal/executor` changes the machine, after the user approves a plan.
3. **Intent, not commands.** The manifest says "Node 18.19.0 through mise", not "run this installer". Commands are produced at plan time on the target machine.
4. **Secrets never travel.** Captured files are scanned; a file with credentials becomes a reminder, not a copy.
5. **Safe to run twice.** Planning marks what is already present as satisfied, and the journal skips completed actions after a failure.

## Packages

| Package | Role |
| --- | --- |
| `cmd/molt` | Entry point |
| `pkg/manifest` | Manifest types, TOML load and save, validation, JSON Schema. Public. |
| `pkg/pluginapi` | Plugin contract: `Info`, `Action`, `Finding`, the JSON protocol, and a Go SDK (`Serve`). Public. |
| `internal/engine` | The one API: `Scan`, `Doctor`, `Plan`, `Apply`, progress events |
| `internal/plugin` | Plugin interfaces, `Env`, registry, `Capture` helper |
| `internal/plugin/declarative` | TOML plugins |
| `internal/plugin/execplugin` | Executable plugins over JSON |
| `internal/plugin/loader` | Builds the registry: built in, bundled TOML, plugin directories |
| `internal/builtin` | Core pack: winget, scoop, env, git, ssh, vscode, shell, repos |
| `plugins/` | Bundled declarative plugins: node, python, go, rust, java |
| `internal/platform` | OS adapters: paths, registry environment, PATH, bootstrap installers, elevation |
| `internal/planner` | Builds an ordered plan; adds bootstrap actions for missing tools |
| `internal/executor` | Runs actions with a journal and resume |
| `internal/doctor` | Rules engine and built in rules |
| `internal/eol` | Bundled end of life data from endoflife.date |
| `internal/secrets` | Credential detection with masking |
| `internal/cli` | Command line frontend |

## Data flow

**Scan.** The loader registers plugins. The engine runs every plugin that supports the OS, detects itself, and can collect, in parallel with a per plugin timeout. Items are attributed to their plugin, deduplicated, sorted and validated, then written to `molt-bundle/molt.toml`. Config files are captured to `molt-bundle/files/<plugin>/...` with their SHA-256 hash.

**Doctor.** Built in rules run over the manifest (end of life, stale items, secrets in the bundle). When the manifest describes the current machine, live rules also run (PATH problems, duplicate tools) and so do plugin checks (uncommitted work, SSH keys without a passphrase).

**Plan.** Included items are grouped by plugin and planned in plugin priority order (package managers, then runtimes, then tools, then repositories). Each plugin compares the manifest with the machine and marks present items satisfied. The planner then walks pending actions: when an action requires a command that is missing and not provided by an earlier action, it asks the platform for a bootstrap action (for example installing mise with winget and adding its shims folder to PATH). Action IDs are hashes of what the action does, so they are stable across runs.

**Apply.** The executor runs pending actions in order. Each is journaled before and after it runs (`<state dir>/journal-<manifest hash>.jsonl`). A failure is recorded and the run continues. A rerun skips actions the journal marks done. Copies back up a different existing file to `<file>.molt-backup-<time>`. After every command, PATH is reloaded so tools installed earlier in the run are found.

## Extension points

**Plugins** add what Molt can carry. See [PLUGINS.md](PLUGINS.md).

**Platform adapters** implement `platform.Platform`. v0.1 ships `windows` (registry environment through the standard library `syscall` package, `WM_SETTINGCHANGE` broadcast, winget bootstrap) and `unix` (scanning and development). A new OS is one implementation of the interface.

**Sources** decide where files come from. v0.1 reads captured files from the bundle and lets package managers download installers.

**Shares** (v2) are folders a plugin offers for the local network, such as the npm cache. The engine measures each one and records it in the manifest under `shares`. `internal/peer` serves them read only over HTTPS (`molt serve`) and fetches them (`molt pull`). The server's certificate is created for the session and trusted only if its fingerprint matches the first half of the pairing code; the second half is a PIN sent with each request, with wrong guesses limited. Every file is listed with its SHA-256, fetched with resume, verified, and only then moved into place. A client decides where a share lands from a home relative path and refuses paths outside the home folder or inside `.ssh`, `.gnupg`, `.aws`, `.kube` and `.config`. Plugins only propose shares; the core serves them.

## Manifest

TOML, schema version 1, sorted for clean diffs. Item kinds: `runtime`, `package`, `tool`, `extension`, `config`, `env`, `repo`, `secret`. IDs are `kind:plugin:name`. Paths under the home folder are stored as `~/...`, and Windows values as `%USERPROFILE%\...`, so a bundle works for a different user name. `molt schema` prints the JSON Schema.

## Performance

- Plugins run concurrently; each external command has a deadline.
- Repository discovery walks top level folders in parallel, skips dependency and build folders, and reads `.git/config` and `.git/HEAD` directly instead of starting Git per repository.
- One dependency (go-toml) and a single static binary of about 4 MB in release builds.

## Desktop app

`molt gui` serves a small local web app (`internal/gui`) that calls `internal/engine` directly and renders the same events the CLI prints. Plugins supply names and descriptions, so community plugins appear in the app without frontend code. See [gui/README.md](../gui/README.md).
