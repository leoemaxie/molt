# Operating systems and package managers

Molt moves a developer environment between any two of Windows, macOS and Linux. Three pieces make that work, and each is small on purpose, so a new operating system or package manager is mostly data.

| Piece | Where | What it knows |
| --- | --- | --- |
| Platform adapter | `internal/platform` | Folders, persistent environment variables and PATH, elevation, how to install the tools a plan needs first |
| Package manager plugin | `plugins/<manager>.toml` | How to list what a manager installed and how to install one package |
| Package catalog | `internal/catalog/packages.toml` | The same tool's name in every manager |

## How a move between systems works

1. **Scan** records intent on the old machine: winget `Git.Git`, VS Code settings under the config folder, `GOPATH=%USERPROFILE%\go`.
2. **Plan** on the new machine, before any plugin runs:
   - An item made for one system only (`attrs.os`, for example a PowerShell profile or `core.autocrlf`) becomes a manual step elsewhere.
   - A package whose manager does not run here, or is missing and cannot be installed, is looked up in the catalog and moved to the most preferred manager present: winget `Git.Git` becomes apt `git` on Ubuntu, brew `git` on macOS. The plan says "Install git (was winget Git.Git)". A package with no equivalent becomes a manual step that says so.
   - Then plugins plan as usual. Copies of files captured relative to a base folder (`attrs.base = "config"`) land in this system's folder: VS Code settings go from `%APPDATA%\Code\User` to `~/.config/Code/User` or `~/Library/Application Support/Code/User`. Environment values translate the home folder both ways (`%USERPROFILE%\go` and `$HOME/go`); a value naming a place only the old system has, such as `C:\Tools`, becomes a manual step. Repositories outside the home folder move under it (`D:\code\app` becomes `~/code/app`).
3. **Bootstrap** installs commands the plan needs that are missing: first by the platform's own rule (mise, Homebrew), then by the catalog package that provides the command, through the best manager present. Chains resolve in order: mise needs curl, curl comes from apt.
4. **Apply** runs elevated steps through `sudo` on Unix (asked once up front in a terminal, `sudo -n` without one) and makes sure shell profiles load the variables Molt set.
5. **Pull** puts caches where the new system's tools look, not where the old system kept them: the npm cache from `~/AppData/Local/npm-cache` lands in `~/.npm`. A share with no counterpart here (Scoop's cache on Linux) is skipped.

## Adding a package manager

No Go code. Three edits and a test run.

1. **Plugin.** Write `plugins/<name>.toml`. Collect what the person installed on purpose (not dependencies), and say how to install one package:

   ```toml
   api = 1
   name = "xbps"
   version = "0.1.0"
   description = "Packages installed with xbps (Void Linux)"
   platforms = ["linux"]
   priority = 10

   [detect]
   any_command = ["xbps-install"]

   [[collect]]
   kind = "package"
   command = ["xbps-query", "-m"]
   pattern = '^(?P<name>.+)-(?P<version>[^-]+_\d+)$'
   per_line = true

   [prepare]                       # optional: once, before the first install
   description = "Sync the xbps repositories"
   command = ["xbps-install", "-S"]
   elevated = true

   [install.package]
   command = ["xbps-install", "-y", "{name}"]
   requires = ["xbps-install"]
   elevated = true                 # runs through sudo on Unix
   ```

2. **Fixture.** Add `plugins/fixtures/<name>.fixture.toml` with what the commands print and the items you expect. A test fails if a bundled plugin has none.
3. **Catalog.** In `internal/catalog/packages.toml`, add the manager and where it ranks, then a column on the packages it offers:

   ```toml
   [[manager]]
   name = "xbps"
   command = "xbps-install"
   os = ["linux"]

   [prefer]
   linux = ["apt", "dnf", "pacman", "zypper", "xbps", "brew", "flatpak", "snap"]
   ```

   Packages that share a name across distributions can use `distro = "git"` (apt, dnf, pacman, zypper); give `xbps = "..."` where it differs.

4. Run `go test ./internal/catalog ./internal/conformance`, `make registry`, and check names against the live repositories with `go run ./scripts/catalogcheck -manager xbps` once a checker for it exists.

## Adding an operating system

One small Go file plus the steps above for its package managers. Unix-like systems reuse the POSIX adapter, so the file only says what differs:

```go
//go:build freebsd

package platform

func current() Platform {
	return posix{
		bootstrap:   func(_ posix, command string) ([]pluginapi.Action, bool) { return nil, false },
		installDirs: []string{"/usr/local/bin", "$HOME/.local/bin", miseShims},
	}
}
```

What the POSIX adapter already provides:

- Folders: XDG (`~/.config`, `~/.local/share`, `~/.local/state/molt`), overridable per system as macOS does with `~/Library/Application Support`.
- Persistent variables and PATH in `~/.config/molt/env.sh`, which Molt sources from `~/.profile` and the bash and zsh profiles with one marked line. Hand edits below the managed lines are kept.
- `sudo` or `doas` elevation, and PATH refresh after each install so later steps find new tools.

A system that is not Unix-like implements the `platform.Platform` interface directly, as `windows.go` does. Everything above the adapter (engine, planner, plugins, catalog, transfer) is shared.

Then:

1. Add the system to `[prefer]` in the catalog and to `os` of the managers that run on it.
2. Add its GOOS to `make cross` and the release matrix.
3. Add a planner test that plans a bundle from each other system on it, like `internal/planner/crossos_test.go`.

## Marking what does not travel

Plugins say when something only makes sense on one system:

- `attrs.os = "windows"` on an item: the planner turns it into a manual step elsewhere. The core pack uses it for PowerShell and Windows Terminal files, and for Git settings such as `core.autocrlf`, `credential.helper` and values that name an absolute program path.
- `attrs.base` and `attrs.rel` on a captured file: where it lives relative to a system folder, so it lands in the right place anywhere. `base = "config"` is the folder applications keep settings in.
- Declarative plugins give `windows_path` beside `path` for shares; executable plugins return the right path for the system they run on.
