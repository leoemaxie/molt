# Molt

Molt moves your developer environment to a new machine, and leaves the mistakes behind.

Files are easy to move. A development environment is not: it is years of runtimes, global packages, PATH edits, Git and SSH settings, editor extensions and repositories that nobody wrote down. Molt scans the old machine, writes what it finds into a readable manifest, tells you what to fix, and rebuilds the environment on the new machine from a plan you approve.

```text
old machine                         new machine
-----------                         -----------
molt scan    ->  molt-bundle/  ->   molt plan
molt doctor      molt.toml          molt apply
                 files/
```

Molt moves between **any two of Windows, macOS and Linux**. A move to another system translates what it can: winget `Git.Git` becomes apt `git` on Ubuntu or brew `git` on a Mac, VS Code settings land in the new system's folder, `%USERPROFILE%\go` becomes `$HOME/go`. Whatever only made sense on the old system is listed with the reason, never silently dropped. See [operating systems](docs/PLATFORMS.md) and the [roadmap](docs/ROADMAP.md).

## What it carries

| Plugin | What | How it is recreated |
| --- | --- | --- |
| winget, scoop | Windows packages and Scoop buckets | `winget install`, `scoop install` |
| brew, brew-cask | Homebrew formulae and macOS applications | `brew install`, `brew install --cask` |
| apt, dnf, pacman, zypper, flatpak, snap | Linux packages you installed on purpose | The distribution's own installer, through `sudo` asked once |
| env | User environment variables and PATH entries | The Windows registry, or a file your shell profiles load on macOS and Linux; home paths made portable |
| node, python, go, rust, java, ruby, php, dotnet, bun, dart | Runtimes and global packages (npm, pipx, cargo, gem, composer, dotnet tool, bun, pub) | Runtimes through [mise](https://mise.jdx.dev), packages through their own tool |
| git | Global Git config, one item per key | `git config --global` |
| ssh | SSH config and known hosts; reminders for private keys | Files copied; keys never copied |
| vscode | Extensions, settings, keybindings, snippets | `code --install-extension`, files copied |
| shell | Shell profiles (bash, zsh, fish, PowerShell), Windows Terminal, tmux, Vim | Files copied, old file kept as a backup |
| repos | Git repositories, their remotes and the toolchain versions they pin | `git clone` |

Moving without a USB drive? Run `molt serve` on the old computer. It prints a code. On the new computer run `molt pull CODE`, which finds the old one, then `molt plan` and `molt apply`. The bundle and your package caches (npm, pip, Cargo, Go and more) copy over your own network, checked by SHA-256, so you do not pay to download them twice. Add `-list` to see what is offered first. By default Molt installs current versions; add `-exact` to `plan` and `apply` to use the versions you had.

Prefer not to use a terminal? Run `molt gui` and follow the pages in your browser. Everything stays on your computer.

Between operating systems, packages go through a [catalog](internal/catalog/packages.toml) of about 160 developer tools under every package manager's name, checked weekly against the live repositories.

Anything else is a plugin away. Find one with `molt plugins search`, install it with `molt plugins install NAME`, or write your own as one TOML file. Installed plugins are pinned by SHA-256 and verified signatures decide what Molt trusts. See [writing plugins](docs/PLUGINS.md).

## What it leaves behind

`molt doctor` reports, before you wipe the old machine:

- work that exists only on this machine: uncommitted changes, unpushed commits, repositories without a remote
- runtimes past end of life, including versions pinned by a repository's `.nvmrc`, `go.mod` or `.python-version`
- PATH entries that point nowhere, duplicate entries, and tools installed more than once
- SSH keys without a passphrase
- items you have not touched in over a year

Secrets never travel. Files that contain credentials are not copied into the bundle; Molt records where they are and reminds you to move them yourself.

## Quick start

On the old machine:

```powershell
molt scan            # writes .\molt-bundle
molt doctor -bundle molt-bundle
```

Review `molt-bundle\molt.toml` and set `include = false` on anything you do not want. Copy the `molt-bundle` folder to the new machine (USB drive, cloud folder, Git, email). Then:

```powershell
molt plan            # shows what would happen; changes nothing
molt apply           # asks before running; resumes after a failure
```

## Install

Each release publishes binaries for Windows, macOS and Linux (amd64 and arm64), `.deb`, `.rpm` and `.apk` packages, and the desktop app for Windows, with signed build provenance (`gh attestation verify FILE --repo leoemaxie/molt`).

Package manager channels open with the first public release:

```sh
winget install leoemaxie.molt            # Windows
scoop bucket add molt https://github.com/leoemaxie/scoop-bucket && scoop install molt
brew install --cask leoemaxie/tap/molt   # macOS and Linux
sudo apt install ./molt_*_linux_amd64.deb
go install github.com/leoemaxie/molt/cmd/molt@latest   # from source, Go 1.24 or later
```

## For scripts and agents

Every command takes `--json` and prints one JSON document with a stable `schema` field. Exit codes are fixed, `apply` never runs without `--yes` outside a terminal, and `molt schema` prints the manifest's JSON Schema. See [AGENTS.md](AGENTS.md).

## How it is built

A small core, three extension points, and frontends that share one API. The core knows nothing about any language or operating system; plugins, platform adapters and sources teach it. Plugins propose actions; only the core changes the machine, after you approve the plan. Details in [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).

The desktop app (`molt gui` in a browser, or `molt-gui` in its own window) runs on the same core; see [gui/README.md](gui/README.md). From 1.0 the manifest, plugin API and JSON output are stable; see [compatibility](docs/COMPATIBILITY.md).

## Contributing

Plugins are the easiest way in: most languages and package managers need one TOML file and no code. Publish yours to the [plugin registry](https://github.com/leoemaxie/molt-registry). See [CONTRIBUTING.md](CONTRIBUTING.md).

## License

MIT. See [LICENSE](LICENSE).
