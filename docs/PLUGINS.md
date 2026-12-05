# Writing plugins

Molt's core knows nothing about any language or tool. Plugins teach it. There are two kinds:

| Kind | Written as | Use when |
| --- | --- | --- |
| Declarative | One TOML file, no code | You can detect the tool with a command, read versions and package lists with a regex, and install with a command. This covers most languages. |
| Executable | A program in any language that speaks JSON over standard input and output | You need logic a data file cannot express. |

Plugins are loaded from, in order: the core pack built into Molt, the TOML plugins bundled in `plugins/`, the user plugin folder (`%APPDATA%\molt\plugins` on Windows, `~/.config/molt/plugins` elsewhere), and every `--plugin-dir`. A later plugin with the same name replaces an earlier one, so you can override a bundled plugin without forking Molt.

Test a plugin on your machine before sharing it:

```sh
molt plugins test my-plugin.toml
```

## The one rule

**Plugins propose; the core executes.** A plugin may read the machine, but it never installs or changes anything. It returns actions, and the core shows them in a plan, asks the user, runs them and journals them.

## Declarative plugins

```toml
api = 1                       # plugin API version
name = "deno"                 # lowercase letters, digits, hyphens
version = "0.1.0"
description = "Deno runtime"
homepage = "https://deno.com"
platforms = []                # empty means every OS; or ["windows"]
priority = 30                 # lower plans first; package managers 10, runtimes 30, default 50

[detect]
any_command = ["deno"]        # relevant if any command is on PATH
any_file = ["~/.deno"]        # ...or any file exists

[[collect]]
kind = "runtime"              # runtime, package, tool, extension, config, env, repo
name = "deno"                 # fixed name, or use a (?P<name>...) group
command = ["deno", "--version"]
pattern = 'deno (?P<version>\d+\.\d+\.\d+)'
per_line = false              # true: apply the pattern to every output line
source = "deno"
exclude = []                  # names to skip
eol_product = ""              # endoflife.date product, enables end of life checks
include = true                # default for collected items

[install.runtime]             # one table per item kind
command = ["mise", "use", "--global", "deno@{version}"]
requires = ["mise"]           # commands that must exist first; Molt bootstraps known ones
provides = ["deno"]           # commands this makes available to later actions
exact_version = true          # satisfied only when the same version is installed
elevated = false
```

Placeholders in install commands: `{name}`, `{version}`, `{major}`, `{minor}`.

How it behaves:

- A `collect` rule whose command is not on PATH is skipped. Standard output and standard error are both matched, because some tools (`java -version`) print to standard error.
- At plan time the plugin collects again on the new machine. An item with the same ID counts as installed. With `exact_version`, the version must match too.
- A kind with no `install` table becomes a manual step.
- Declarative plugins cannot collect secrets or files. Use an executable plugin with captures for files.

### Shares

A plugin can offer folders for the local network transfer. Each `[[share]]` names a folder under the home folder, and the person chooses whether to copy it.

```toml
[[share]]
name = "npm-cache"            # lowercase letters, digits, dots, hyphens; the bundle records it as "node-npm-cache"
description = "npm download cache"
path = "~/.npm"               # must start with ~/
windows_path = "~/AppData/Local/npm-cache"   # used on Windows instead of path
```

Offer only caches that are safe to copy and cheap to rebuild. Never offer folders with credentials. The plugin must declare the `share` capability (declarative plugins get it automatically), and a fixture can check it with `[[expect.share]]` entries. Executable plugins offer shares by answering the `shares` method.

## Executable plugins

An executable plugin is a program named `molt-plugin-<name>` (with `.exe`, `.cmd` or `.bat` on Windows) in a plugin folder. Molt starts it once per request with the method as its only argument, writes one JSON request to its standard input, and reads one JSON response from its standard output. Anything on standard error is shown when the plugin fails.

| Method | Request carries | Response carries |
| --- | --- | --- |
| `describe` | nothing | `info` |
| `detect` | `platform` | `detected` |
| `collect` | `platform` | `items` |
| `plan` | `platform`, `items` | `actions` |
| `doctor` | `platform`, `manifest` | `findings` |
| `shares` | `platform` | `shares` |

Request:

```json
{ "api": 1, "method": "collect", "platform": { "os": "windows", "arch": "amd64", "home": "C:\\Users\\leo" } }
```

Response:

```json
{ "api": 1, "items": [ { "id": "tool:docker:nginx:latest", "kind": "tool", "name": "nginx:latest", "plugin": "docker", "include": false } ] }
```

On failure, set `"error": "message"` and exit with a non-zero code. Responses are limited to 32 MiB, and each call to 2 minutes.

`describe` returns `info` with `name`, `version`, `api`, `description` and `capabilities` (any of `detect`, `collect`, `plan`, `doctor`, `share`). Only declared capabilities are called.

An `exec` action may also carry `fallback`, a second command the core runs if `command` fails, for example to install the latest version when an exact one is gone. Plugins should use it only for that kind of retry. Action types a plugin may propose: `exec` (`command`), `copy` (`source`, `target`), `env` (`name`, `value`), `path` (`value`) and `manual`. Every action needs `type`, `status` (`pending`, `satisfied` or `manual`) and `description`.

### Capturing files

A plugin never writes to the bundle. To carry a configuration file, `collect` returns `captures` beside its items, and the core copies each file with the same rules as the core pack: files over 1 MiB are refused, and a file that looks like it holds a credential is not copied; its item becomes a `secret` reminder instead.

```json
{ "api": 1,
  "items": [ { "id": "config:docker:daemon.json", "kind": "config", "name": "Docker daemon settings", "include": true } ],
  "captures": [ { "item_id": "config:docker:daemon.json", "path": "~/.docker/daemon.json" } ] }
```

`path` must start with `~/`. The captured item gets an `artifact` and `attrs.target`. At plan time, propose a `copy` action with `source` set to the item's `artifact.path` and `target` starting with `~/`; the core keeps it only in that shape, marks it satisfied when the same file is already there, and turns any other copy into a manual step. In Go, implement `CollectWithCaptures` instead of `Collect`.

Findings carry `severity` (`info`, `warning`, `error`), `title`, and optionally `detail`, `fix`, `item_id` and `location`.

### Go SDK

Go plugins implement `pluginapi.Handler` plus any of `Detector`, `Collector`, `Planner` and `Doctor`, then call `pluginapi.Serve`. Capabilities are derived from the interfaces you implement. See [examples/docker-plugin](../examples/docker-plugin/main.go):

```go
func main() { pluginapi.Serve(docker{}) }
```

## Testing with fixtures

A fixture describes a fake machine and what your plugin must do on it. It needs none of the plugin's tools, so it gives the same answer on every computer and in CI. Every bundled plugin has at least one fixture in `plugins/fixtures/`, and a test fails if one is missing.

```toml
plugin = "node"
name = "node with global packages"
os = "windows"                      # the fake machine's OS (default windows)

[files]                             # optional files in the fake home folder
"~/.nvmrc" = "22"

[[command]]                         # what each command prints; others are not installed
line = "node --version"
stdout = "v22.11.0\n"

[[command]]
line = "npm ls --global --depth=0"
stdout = "├── typescript@5.6.3\n"

[expect]
detected = true
exact = true                        # no items beyond those listed
[[expect.item]]
id = "runtime:node:node"
version = "22.11.0"

[[plan]]                            # the action an item gets on an empty machine
kind = "package"
name = "typescript"
command = ["npm", "install", "--global", "typescript"]
```

Run it with `molt plugins test node.toml --fixtures plugins/fixtures`. On top of your expectations, the kit checks rules every plugin must follow: item IDs start with `kind:plugin:`, items name the plugin, the items form a valid manifest, and plan actions carry the right plugin and item. Without `--fixtures`, `molt plugins test` runs the plugin against the real machine instead.

## Registries

A registry is a folder or a web location holding `index.json`, its signature `index.json.sig` and the plugin files. Any static host works, including a Git repository served over HTTPS. This repository publishes one in `registry/`, generated from `plugins/` with `make registry`.

Install and manage plugins from one:

```sh
molt plugins search ruby
molt plugins install ruby                 # newest version
molt plugins install ruby@0.1.0           # exact version
molt plugins install ./my-plugin.toml     # a local file, recorded as unsigned
molt plugins update                       # newer versions of what is installed
molt plugins verify                       # compare files with plugins.lock
molt plugins remove ruby
molt plugins sync --bundle molt-bundle    # install the plugin versions a bundle was scanned with
```

Choose a registry with `--registry` (a folder or https URL, repeatable) or the `MOLT_REGISTRY` environment variable.

Installed plugins live in the `registry` folder inside your Molt plugin folder, and `plugins.lock` pins each one by SHA-256 with its registry and signer. At startup Molt loads a managed plugin only when its file still matches the lock. A plugin that does not match is skipped with a warning and never runs.

### Trust

Registries are signed with Ed25519 keys, using the standard library. Molt installs from a registry only when its index is signed by a key you trust: the keys built into Molt, the keys in `trusted.keys` in your plugin folder, or a key you pass with `--trust-key`. Every artifact is also checked against the SHA-256 in the index, and downloads over plain HTTP are refused except to localhost.

`--allow-unsigned` accepts an unsigned registry or an unknown signer. Installing an executable plugin, or anything from an unsigned source, asks for approval first. Scripts and agents pass `--yes`; without it a non interactive install refuses.

### Publishing a registry

```sh
molt registry keygen mykey                     # writes mykey.key (secret) and mykey.pub (share)
molt registry build ./plugins -out registry    # copies each plugin to plugins/NAME/VERSION/ and writes index.json
molt registry sign registry -key mykey.key     # writes index.json.sig
molt registry check registry                   # verifies every artifact hash
```

`build` keeps earlier versions already in the index, so users can still install them. The format is `molt.registry.v1`.

An executable plugin is a folder in the source directory holding `molt-plugin.toml` and its builds:

```toml
name = "docker"
version = "0.1.0"
description = "Docker contexts and images"
platforms = ["windows", "linux", "darwin"]

[[artifact]]
os = "windows"
arch = "amd64"
file = "molt-plugin-docker-windows-amd64.exe"   # in this folder; copied into the registry

[[artifact]]
os = "darwin"
arch = "arm64"
url = "https://github.com/you/molt-docker/releases/download/v0.1.0/molt-plugin-docker-darwin-arm64"
sha256 = "…"                                      # required with url
```

`build` hashes each local file, copies it to `plugins/NAME/VERSION/`, and runs the build that matches the current machine with `describe` to check its name and version agree with `molt-plugin.toml`. Builds hosted elsewhere are listed by URL with the SHA-256 you give.

## Versioning

Plugins declare `api = 1`. The core refuses plugins for another API version with a clear message instead of guessing. New optional fields may be added within API 1; anything that breaks an existing plugin raises the API version.
