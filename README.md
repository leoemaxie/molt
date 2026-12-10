<h1 align="center">Molt</h1>

<p align="center">
  Move your developer environment to a new computer, and leave the mess behind.
</p>

<p align="center">
  <a href="https://github.com/leoemaxie/molt/actions/workflows/ci.yml"><img alt="CI" src="https://github.com/leoemaxie/molt/actions/workflows/ci.yml/badge.svg?branch=main"></a>
  <img alt="Go 1.24+" src="https://img.shields.io/badge/Go-1.24%2B-00ADD8?logo=go&logoColor=white">
  <img alt="Windows, macOS and Linux" src="https://img.shields.io/badge/platform-Windows%20%7C%20macOS%20%7C%20Linux-lightgrey">
  <a href="LICENSE"><img alt="MIT license" src="https://img.shields.io/badge/license-MIT-green"></a>
</p>

Copying files is easy. Setting up a new machine is not. Runtimes, global packages, PATH edits, Git and SSH settings, editor extensions and cloned repositories pile up over the years, and nobody writes them down.

Molt does the writing down for you. It scans your old machine, saves what it finds as a readable file, warns you about problems, and rebuilds everything on the new machine from a plan you approve first.

```text
 Old machine                         New machine
 -----------                         -----------
 molt scan    ->   molt-bundle/  ->  molt plan    (preview, changes nothing)
 molt doctor       molt.toml         molt apply   (asks before it runs)
```

Molt works between **any two of Windows, macOS and Linux**. See [Moving between operating systems](#moving-between-operating-systems).

## Quick start

**1. Install.** Each release has binaries for Windows, macOS and Linux (amd64 and arm64), plus `.deb`, `.rpm` and `.apk` packages. Or build from source with Go 1.24 or later:

```sh
go install github.com/leoemaxie/molt/cmd/molt@latest
```

Package manager channels (winget, Scoop, Homebrew) open with the first public release.

**2. On the old machine,** scan and check:

```sh
molt scan                        # writes a folder called molt-bundle
molt doctor -bundle molt-bundle  # lists problems to fix before you move
```

Open `molt-bundle/molt.toml` and set `include = false` on anything you do not want to take with you.

**3. Copy `molt-bundle` to the new machine.** Use a USB drive, a cloud folder or Git, or [send it over Wi-Fi](#moving-over-wi-fi). Then:

```sh
molt plan     # shows what would happen; changes nothing
molt apply    # asks first; if something fails, run it again to resume
```

Prefer a window to a terminal? Run `molt gui` and follow the pages in your browser. Everything stays on your computer.

## What Molt moves

| Area | What moves | How it comes back |
| --- | --- | --- |
| **Packages** | winget, Scoop, Homebrew, apt, dnf, pacman, zypper, Flatpak and snap packages you installed on purpose | The new machine's own package manager (Linux asks for `sudo` once) |
| **Languages** | Node, Python, Go, Rust, Java, Ruby, PHP, .NET, Bun, Dart and their global packages | Runtimes through [mise](https://mise.jdx.dev), packages through their own tool |
| **Git** | Global Git config | `git config --global` |
| **SSH** | Config and known hosts | Files copied. Private keys are never copied; Molt reminds you to move them |
| **Editor** | VS Code extensions, settings, keybindings and snippets | Extensions reinstalled, files copied |
| **Shell** | bash, zsh, fish and PowerShell profiles, Windows Terminal, tmux, Vim | Files copied, old file kept as a backup |
| **Environment** | User environment variables and PATH entries | Windows registry, or a file your shell profile loads on macOS and Linux |
| **Repositories** | Your Git repositories, remotes and pinned toolchain versions | `git clone` |

By default Molt installs the current version of each package. Add `-exact` to `plan` and `apply` to use the versions you had.

Need something else? Add it as a [plugin](docs/PLUGINS.md), usually a single TOML file. Find plugins with `molt plugins search` and install one with `molt plugins install NAME`. Installed plugins are pinned by SHA-256, and signatures decide which ones Molt trusts.

### Moving between operating systems

`molt plan` translates your bundle for the new system. For example, winget `Git.Git` becomes apt `git` on Ubuntu or brew `git` on a Mac, VS Code settings go to the new system's folder, and `%USERPROFILE%\go` becomes `$HOME/go`. Translated actions say so, such as `(was winget Git.Git)`. Anything that only made sense on the old system is listed as a manual step with the reason. Nothing is dropped silently.

Packages are matched through a [catalog](internal/catalog/packages.toml) of about 160 developer tools, checked weekly against the live package repositories. More in [docs/PLATFORMS.md](docs/PLATFORMS.md).

### Moving over Wi-Fi

No USB drive needed:

1. On the old computer, run `molt serve`. It prints a short code.
2. On the new computer, run `molt pull CODE`. Molt finds the old computer on your network.
3. Run `molt plan` and `molt apply` as usual.

The bundle and your package caches (npm, pip, Cargo, Go and more) copy over your own network. Every file is checked with SHA-256, so you do not download the same things twice. Add `-list` to see what is on offer first.

## What Molt leaves behind

Before you wipe the old machine, `molt doctor` points out:

- work that exists only there: uncommitted changes, unpushed commits, repositories with no remote
- runtimes past end of life, including versions pinned by a repository (`.nvmrc`, `go.mod`, `.python-version`)
- PATH entries that point nowhere, duplicates, and tools installed twice
- SSH keys without a passphrase
- things you have not touched in over a year

**Secrets never travel.** Files that contain credentials stay out of the bundle. Molt records where they are and reminds you to move them yourself.

## For scripts and AI agents

Every command accepts `--json` and prints one JSON document with a stable `schema` field. Exit codes are fixed, and `apply` will not run without `--yes` outside a terminal. `molt schema` prints the manifest's JSON Schema. See [AGENTS.md](AGENTS.md).

## How it works

Molt has a small core and three extension points: plugins, platform adapters and sources. The core knows nothing about any language or operating system; those parts teach it. Plugins only *propose* actions. Only the core changes your machine, and only after you approve the plan. The CLI and the desktop app (`molt gui`, or `molt-gui` in its own window) share one engine, so they behave the same way.

From 1.0 the manifest, plugin API and JSON output are stable.

## Documentation

| | |
| --- | --- |
| [Architecture](docs/ARCHITECTURE.md) | How the core, plugins and platforms fit together |
| [Writing plugins](docs/PLUGINS.md) | Add support for a new tool or language |
| [Operating systems](docs/PLATFORMS.md) | How moves between systems work |
| [Desktop app](gui/README.md) | The browser and native interfaces |
| [Compatibility](docs/COMPATIBILITY.md) | What stays stable across releases |
| [Roadmap](docs/ROADMAP.md) | What is built and what is next |
| [Security](SECURITY.md) | How secrets and transfers are protected |
| [Changelog](CHANGELOG.md) | What changed in each version |

## Contributing

Plugins are the easiest way in: most languages and package managers need one TOML file and no Go code. Publish yours to the [plugin registry](https://github.com/leoemaxie/molt-registry). See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).
