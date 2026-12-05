# Roadmap

Each phase plugs into an interface that already exists, so none needs a rewrite. Every phase through v3 is built; what remains are the gates that need people and real hardware, listed under each phase.

| Phase | Scope | Gate to move on |
| --- | --- | --- |
| **v0.1 Core and CLI** | Scan, doctor, plan and apply; core pack; declarative plugins; JSON output for agents | Rebuilds a real, messy Windows machine end to end |
| **v0.2 Plugin ecosystem** | Plugin registries (Git repositories with an index), lockfile pinned by SHA-256, signed official plugins, conformance kit with fixture machines, more languages; bundled TOML plugins published to the registry | An outside contributor ships a plugin without touching the core |
| **v0.3 Desktop app** | `molt gui`: local app on the same engine: scan, health report, checklist, install with resume; `molt-gui`, the same pages in a native window | Someone who avoids the terminal completes a move unaided |
| **v1.0 Stable** | Plugin API and manifest schema frozen; signed releases; winget, Scoop and Homebrew packages, deb, rpm and apk | Manifest schema unchanged for a full release cycle |
| **v2 Local network transfer** | A peer source: copy installers, SDKs and caches from the old machine by SHA-256 over the local network, download only what is new | Package name catalog covers the top tools on each OS |
| **v3 Moves between operating systems** | Linux and macOS adapters; a data catalog mapping package names across winget, Scoop, Homebrew, apt, dnf, pacman, zypper, Flatpak and snap | A real move from each system to each other system |

## v0.1 Core and CLI: done

Known limits, by design: winget, Scoop and VS Code install the latest version unless you pass `-exact`, which tries the recorded version and falls back to the latest; runtimes through mise always keep their exact version.

## v0.2 Plugin ecosystem: built, gate open

Done: registry client and publisher commands, lockfile pinned by SHA-256, Ed25519 signing and a trusted key list, conformance fixtures, thirteen language and tool plugins and eight package manager plugins. `molt registry build` lists executable plugins from a `molt-plugin.toml` beside their builds, and checks each build describes itself as the manifest says. Executable plugins capture files and offer shares through the core, with the same secret checks as the core pack. The official registry is public at [leoemaxie/molt-registry](https://github.com/leoemaxie/molt-registry), with a contribution guide and a checker that runs without Molt.

Open: sign the registry with the official key (`scripts/release-key.sh --publish`, run by the maintainer, who keeps the key), and the gate: an outside contributor shipping a plugin through the registry.

## v0.3 Desktop app: built, gate open

Done: the interface for both sides of a move, served by `molt gui` and tested in a real browser; the native window (`gui/native`, Wails v3) built and run on Windows 11, serving the same pages in process with no network port; choosing which plugins a scan runs. Releases ship `molt-gui` for Windows.

Open: the gate, a person who avoids the terminal finishing a move unaided; native builds for macOS and Linux, which need their own toolchains (WebKit) in CI.

## v1.0 Stable: built, gate running

Done: frozen copies of manifest schema 1 and plugin API 1 that fail the build when changed, a test that the JSON Schema matches the Go types, a test that [AGENTS.md](../AGENTS.md) lists every JSON schema the CLI emits, and [COMPATIBILITY.md](COMPATIBILITY.md) stating the promise. Releases carry signed build provenance and SBOMs, and publish deb, rpm and apk packages, the Windows desktop app, and Scoop, Homebrew and winget manifests. A snapshot release built and the Linux packages installed on Ubuntu and Fedora.

Open: the first tagged release; the package channel repositories (`scoop-bucket`, `homebrew-tap`, a `winget-pkgs` fork) and the `PACKAGES_TOKEN` secret; making the repository public so `go install` and downloads work. The gate (schema unchanged for a release cycle) holds so far: moves between operating systems needed no schema change.

## v2 Local network transfer: done

Plugins offer folders to share (npm, pip, Cargo, Go, NuGet and Maven caches, Scoop downloads), scans record them, `molt serve` and `molt pull` move them and the bundle over the local network, and computers find each other. Transfers use HTTPS pinned by a pairing code, verify every file by SHA-256, skip what is already there and resume after a break. A test moves a bundle and a cache between two separate Molt processes with separate home folders; a pull from a computer with another operating system puts caches where the new system's tools look. The gate is met: the catalog covers about 160 tools, at least 80 installable on each system.

Known limit: winget keeps no installer cache, so winget packages still download.

## v3 Moves between operating systems: built, gate open

Done:

- Platform adapters: Windows, Linux, macOS and other Unix systems (one POSIX adapter, with per system folders and bootstrap rules). Persistent variables and PATH on Unix live in `~/.config/molt/env.sh`, which shell profiles load; `sudo` is asked once.
- Package manager plugins for Homebrew, casks, apt, dnf, pacman, zypper, Flatpak and snap, each one TOML file with a fixture.
- The package catalog, with per system preference, aliases, packages that belong to one system, and a weekly check of every name against the live repositories.
- Planning translates packages, configuration paths, environment values and repository paths, and lists what cannot move with the reason. Missing commands are installed through the catalog, resolving chains such as mise needing curl.
- Verified for real: a bundle scanned from a Windows 11 developer machine applied in a clean Ubuntu 24.04 (all translated packages installed, a second plan has nothing left to do), and an Ubuntu bundle applied in Fedora 41.

Adding a system or package manager is described in [PLATFORMS.md](PLATFORMS.md): a package manager is data only, a Unix-like system is one small Go file.

Open: the gate, real moves to and from macOS (needs Mac hardware), and from Linux to Windows.
