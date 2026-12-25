# Writing Plugins

Molt's core knows nothing about specific languages, package managers, or tools—plugins provide that knowledge.

| Type | Implementation | Best for |
| --- | --- | --- |
| **Declarative** | Single TOML file | Tools detectable via CLI commands/files with regex-parseable versions and install commands |
| **Executable** | Binary/script in any language speaking JSON over stdio | Tools requiring custom logic, file captures, or external API calls |

Plugins load in precedence order (later overrides earlier): built-in core pack → bundled `plugins/` → user plugin directory (`%APPDATA%\molt\plugins` on Windows, `~/.config/molt/plugins` on Unix) → `--plugin-dir` flags.

Validate any plugin before publishing:

```sh
molt plugins test my-plugin.toml
```

## Golden rule

**Plugins propose; the core executes.** A plugin may inspect the machine, but must never install software or modify files. It returns `pluginapi.Action` values, which the core presents for approval, executes, and journals.

## Declarative plugins (TOML)

```toml
api = 1                       # plugin API version
name = "deno"                 # lowercase alphanumeric and hyphens
version = "0.1.0"
description = "Deno runtime"
homepage = "https://deno.com"
platforms = []                # empty = all OSes, or e.g. ["windows", "linux"]
priority = 30                 # lower plans first (package managers: 10, runtimes: 30, default: 50)

[detect]
any_command = ["deno"]        # relevant if any command is on PATH
any_file = ["~/.deno"]        # ...or any path exists

[[collect]]
kind = "runtime"              # runtime | package | tool | extension | config | env | repo
name = "deno"                 # static name, or capture (?P<name>...) in pattern
command = ["deno", "--version"]
pattern = 'deno (?P<version>\d+\.\d+\.\d+)'
per_line = false              # apply pattern line-by-line when true
source = "deno"
exclude = []                  # item names to omit
eol_product = ""              # endoflife.date slug for EOL checks
include = true                # default inclusion in molt.toml

[install.runtime]             # one table per collected item kind
command = ["mise", "use", "--global", "deno@{version}"]
requires = ["mise"]           # prerequisite commands (bootstrapped automatically)
provides = ["deno"]           # commands unlocked for subsequent actions
exact_version = true          # requires matching version to count as satisfied
elevated = false              # run via sudo on Unix
```

Supported placeholders in `command`: `{name}`, `{version}`, `{major}`, `{minor}`.

Behavior notes:
- `collect` rules whose command is absent from `PATH` are skipped. Both stdout and stderr are matched.
- At plan time, the plugin re-collects on the target machine. Matching IDs (and versions when `exact_version = true`) are marked `satisfied`.
- Item kinds without an `[install.<kind>]` table automatically become `manual` actions.
- Declarative plugins cannot capture config files or handle secrets; use an executable plugin with `captures` for config files.

### Declaring cache shares

Plugins can expose safe, rebuildable cache directories under `~/` for `molt serve` / `molt pull`:

```toml
[[share]]
name = "npm-cache"
description = "npm download cache"
path = "~/.npm"
windows_path = "~/AppData/Local/npm-cache"
```

Never expose directories containing credentials. Declarative plugins gain the `share` capability automatically; executable plugins implement the `shares` method.

## Executable plugins (JSON stdio)

Place an executable named `molt-plugin-<name>` (`.exe`, `.cmd`, or `.bat` on Windows) in a plugin directory. Molt invokes it once per request with the method name as `argv[1]`, writes one JSON request to stdin, and reads one JSON response from stdout (stderr is surfaced on failure). Limits: 32 MiB response, 2-minute timeout per call.

| Method | Request fields | Response fields |
| --- | --- | --- |
| `describe` | — | `info` |
| `detect` | `platform` | `detected` |
| `collect` | `platform` | `items`, `captures` (optional) |
| `plan` | `platform`, `items` | `actions` |
| `doctor` | `platform`, `manifest` | `findings` |
| `shares` | `platform` | `shares` |

Example request and response:

```json
{ "api": 1, "method": "collect", "platform": { "os": "windows", "arch": "amd64", "home": "C:\\Users\\alex" } }
```

```json
{ "api": 1, "items": [ { "id": "tool:docker:nginx:latest", "kind": "tool", "name": "nginx:latest", "plugin": "docker", "include": false } ] }
```

On error, write `{"api": 1, "error": "message"}` and exit non-zero.

- `describe` returns `info` (`name`, `version`, `api`, `description`, `capabilities`, optional `priority` and `platforms`). Molt invokes only declared capabilities.
- Supported action types: `exec` (`command`, optional `fallback`), `copy` (`source`, `target`), `env` (`name`, `value`), `path` (`value`), and `manual`. Every action requires `type`, `status` (`pending`, `satisfied`, or `manual`), and `description`.
- `doctor` findings carry `rule`, `severity` (`info`, `warning`, `error`), `title`, and optional `detail`, `fix`, `item_id`, and `location`.

### Capturing configuration files

Executable plugins never write directly to `molt-bundle`. Return `captures` alongside `items` in `collect`:

```json
{
  "api": 1,
  "items": [ { "id": "config:docker:daemon.json", "kind": "config", "name": "Docker daemon settings", "include": true } ],
  "captures": [ { "item_id": "config:docker:daemon.json", "path": "~/.docker/daemon.json" } ]
}
```

Paths must start with `~/`. The core enforces the 1 MiB size limit and credential scan (converting files containing secrets into `secret` reminders). At plan time, propose a `copy` action with `source` set to `item.artifact.path` and `target` starting with `~/`.

### Go SDK

Go plugins can implement `pluginapi.Handler` plus any of `Detector`, `Collector` (or `CollectWithCaptures`), `Planner`, and `Doctor`, then serve with `pluginapi.Serve`. See [examples/docker-plugin/main.go](../examples/docker-plugin/main.go):

```go
func main() { pluginapi.Serve(docker{}) }
```

## Testing with fixtures

Fixtures simulate a host machine deterministically for CI and cross-platform validation. Every bundled plugin requires at least one fixture in `plugins/fixtures/`.

```toml
plugin = "node"
name = "node with global packages"
os = "windows"

[files]
"~/.nvmrc" = "22"

[[command]]
line = "node --version"
stdout = "v22.11.0\n"

[[command]]
line = "npm ls --global --depth=0"
stdout = "├── typescript@5.6.3\n"

[expect]
detected = true
exact = true
[[expect.item]]
id = "runtime:node:node"
version = "22.11.0"

[[plan]]
kind = "package"
name = "typescript"
command = ["npm", "install", "--global", "typescript"]
```

Run `molt plugins test node.toml --fixtures plugins/fixtures` to verify conformance (ID prefixes, plugin attribution, manifest validity, and planned actions). Omit `--fixtures` to test against the live host.

## Registries

A registry is any local folder or HTTPS static host serving `index.json`, its Ed25519 signature `index.json.sig`, and plugin artifacts (`molt.registry.v1`). This repository generates its bundled registry in `registry/` via `make registry`.

### Consuming registries

```sh
molt plugins search ruby
molt plugins install ruby                 # latest version
molt plugins install ruby@0.1.0           # pinned version
molt plugins install ./my-plugin.toml     # local file (recorded as unsigned)
molt plugins update                       # update installed plugins
molt plugins verify                       # verify installed files against plugins.lock
molt plugins remove ruby
molt plugins sync --bundle molt-bundle    # install plugin versions recorded in a bundle
```

Configure registries via `--registry` (repeatable) or `MOLT_REGISTRY`. Installed plugins are pinned by SHA-256 in `plugins.lock`; modified files are skipped at startup. Molt enforces HTTPS (except `localhost`), verifies Ed25519 index signatures against trusted keys (`trusted.keys` or `--trust-key`), and requires explicit approval (`--yes` non-interactively) for executable plugins or unsigned sources (`--allow-unsigned`).

### Publishing a registry

```sh
molt registry keygen mykey                     # generates mykey.key (private) and mykey.pub
molt registry build ./plugins -out registry    # copies artifacts and updates index.json
molt registry sign registry -key mykey.key     # writes index.json.sig
molt registry check registry                   # validates every artifact SHA-256
```

To publish an executable plugin, place a `molt-plugin.toml` alongside its platform binaries (or remote HTTPS URLs with required `sha256` digests):

```toml
name = "docker"
version = "0.1.0"
description = "Docker contexts and images"
platforms = ["windows", "linux", "darwin"]

[[artifact]]
os = "windows"
arch = "amd64"
file = "molt-plugin-docker-windows-amd64.exe"

[[artifact]]
os = "darwin"
arch = "arm64"
url = "https://github.com/you/molt-docker/releases/download/v0.1.0/molt-plugin-docker-darwin-arm64"
sha256 = "…"
```

`molt registry build` hashes local artifacts and executes the host-matching binary with `describe` to verify its metadata matches `molt-plugin.toml`.

## Versioning

Plugins declare `api = 1`. The core rejects unknown API versions explicitly. Additive optional fields may be introduced within API 1; breaking changes increment the API version.
