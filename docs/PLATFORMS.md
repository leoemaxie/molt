# Operating Systems and Package Managers

Molt migrates environments between any pair of Windows, macOS, and Linux using three decoupled components designed so that adding a package manager or OS is primarily data:

| Component | Location | Responsibility |
| --- | --- | --- |
| Platform adapter | `internal/platform` | System folders, persistent env/`PATH`, elevation, core bootstrap rules |
| Package manager plugin | `plugins/<manager>.toml` | Detecting, listing explicitly installed packages, and installing packages |
| Package catalog | `internal/catalog/packages.toml` | Cross-manager package name mapping and per-OS preference order |

## Cross-OS migration flow

1. **Scan** records source-machine intent (e.g., winget `Git.Git`, VS Code config under `%APPDATA%`, `GOPATH=%USERPROFILE%\go`).
2. **Plan** translates items before plugin planning runs:
   - Items tagged for another OS (`attrs.os`, such as PowerShell profiles or Windows-only Git settings) become explicit `manual` steps.
   - Packages from an unavailable manager are resolved through `packages.toml` to the highest-priority manager present on the target host (e.g., winget `Git.Git` → apt `git` on Ubuntu or Homebrew `git` on macOS). Descriptions note the origin: `Install git (was winget Git.Git)`. Unmapped packages become `manual` steps.
   - Captured config files with `attrs.base` (e.g., `base = "config"`) remap to the target OS's equivalent directory (`%APPDATA%\Code\User` ↔ `~/.config/Code/User` ↔ `~/Library/Application Support/Code/User`).
   - Home-relative environment variables translate bidirectionally (`%USERPROFILE%\go` ↔ `$HOME/go`); OS-specific absolute paths (e.g., `C:\Tools`) become `manual` steps.
   - Repositories outside the home directory remap under `~/` (e.g., `D:\code\app` → `~/code/app`).
3. **Bootstrap** resolves missing prerequisite commands in dependency order—first via platform bootstrap rules (e.g., `mise`, Homebrew), then via the package catalog (e.g., installing `curl` via `apt` before `mise`).
4. **Apply** runs elevated Unix actions through `sudo` (prompted once interactively, `sudo -n` non-interactively) and ensures shell profiles source `~/.config/molt/env.sh`.
5. **Pull** remaps transferred package caches to the target OS's expected paths (e.g., `~/AppData/Local/npm-cache` → `~/.npm`) and skips OS-exclusive shares (such as Scoop caches on Linux).

## Adding a package manager

Adding a package manager requires no Go code:

1. **Create `plugins/<name>.toml`** to list explicitly installed packages (excluding transitive dependencies) and define install commands:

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

   [prepare]                       # optional: runs once before the first install
   description = "Sync xbps repositories"
   command = ["xbps-install", "-S"]
   elevated = true

   [install.package]
   command = ["xbps-install", "-y", "{name}"]
   requires = ["xbps-install"]
   elevated = true
   ```

2. **Add a conformance fixture** at `plugins/fixtures/<name>.fixture.toml`. CI fails if a bundled plugin lacks a fixture.
3. **Register in `internal/catalog/packages.toml`:**

   ```toml
   [[manager]]
   name = "xbps"
   command = "xbps-install"
   os = ["linux"]

   [prefer]
   linux = ["apt", "dnf", "pacman", "zypper", "xbps", "brew", "flatpak", "snap"]
   ```

   Packages sharing a standard Linux name can use `distro = "git"` (covering `apt`, `dnf`, `pacman`, `zypper`), overriding per manager only where names diverge.
4. **Verify:** Run `go test ./internal/catalog ./internal/conformance`, `make registry`, and `go run ./scripts/catalogcheck -manager <name>`.

## Adding an operating system

Unix-like operating systems reuse the shared POSIX adapter (`internal/platform`), requiring only a small platform file defining overrides:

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

The shared POSIX adapter handles XDG directories (overridable per OS, as macOS does for `~/Library/Application Support`), persistent env/`PATH` in `~/.config/molt/env.sh` sourced from `~/.profile`/bash/zsh profiles, `sudo`/`doas` elevation, and post-install `PATH` refreshes. Non-POSIX systems implement `platform.Platform` directly (see `windows.go`).

Finish by:
1. Adding the OS to `[prefer]` and relevant `[[manager]]` entries in `internal/catalog/packages.toml`.
2. Adding the `GOOS` target to `make cross` and the release matrix.
3. Adding cross-OS planner coverage in `internal/planner/crossos_test.go`.

## Annotating OS-specific items

- `attrs.os = "windows"`: Marks an item as single-OS; the planner converts it to a `manual` step on other systems (used for PowerShell/Windows Terminal configs and OS-specific Git settings like `core.autocrlf`).
- `attrs.base` + `attrs.rel`: Locates a captured config relative to a logical system directory (e.g., `base = "config"`).
- `windows_path` on `[[share]]`: Specifies the Windows cache location alongside Unix `path`.
