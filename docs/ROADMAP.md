# Roadmap

Each phase plugs into an interface that already exists, so none needs a rewrite. A phase starts when the gate before it is met.

| Phase | Scope | Gate to move on |
| --- | --- | --- |
| **v0.1 Core and CLI** | Scan, doctor, plan and apply on Windows; core pack; declarative plugins; JSON output for agents | Rebuilds a real, messy Windows machine end to end |
| **v0.2 Plugin ecosystem** | Plugin registries (Git repositories with an index), lockfile pinned by SHA-256, signed official plugins, conformance kit with fixture machines, more languages; bundled TOML plugins move to the registry | An outside contributor ships a plugin without touching the core |
| **v0.3 Desktop app** | `molt gui`: local app on the same engine: scan, health report, checklist, install with resume. A native window can wrap it later | Someone who avoids the terminal completes a move unaided |
| v1.0 Stable | Plugin API and manifest schema frozen; signed releases; winget and Scoop packages | Manifest schema unchanged for a full release cycle |
| **v2 Local network transfer** (now) | A peer source: copy installers, SDKs and caches from the old machine by SHA-256 over the local network, download only what is new | Package name catalog covers the top tools on each OS |
| v3 Moves between operating systems | Linux and macOS adapters; a data catalog mapping package names across winget, Scoop, Homebrew and apt | |

## Status of v0.2

Done: registry client and publisher commands, lockfile pinned by SHA-256, Ed25519 signing and a trusted key list, conformance fixtures, and five more language plugins. Still open: publish the first signing key and the official registry repository, list executable plugins in an index without editing it by hand, and the gate itself, an outside contributor shipping a plugin without touching the core. Bundled plugins stay inside the binary so the first scan works offline; the same files are published in the registry.

## Status of v0.3

Done: the interface for both sides of a move, served by `molt gui`, tested in a real browser against fake and real machines. Still open: the gate (a person who avoids the terminal finishing a move unaided, on Windows), building and testing the native window written in `gui/native`, and picking individual plugins to scan.

## Status of v2

Done: plugins offer folders to share (npm, pip, Cargo, Go, NuGet and Maven caches, Scoop downloads), scans record them in the bundle, `molt serve` and `molt pull` move them over the local network, and the desktop interface has a screen for each side. Transfers use HTTPS pinned by a pairing code, verify every file by SHA-256, skip what is already there and resume after a break. Tested over loopback and in a real browser; not yet between two real Windows computers. Since then the bundle travels the same way, computers find each other on the network, and winget, Scoop and VS Code can install the recorded versions (`-exact`). Still open: winget keeps no installer cache, so winget packages still download, and the gate (a package catalog covering the top tools on each OS).

## Known gaps in v0.1

- winget, Scoop and VS Code install the latest version unless you pass `-exact`, which tries the recorded version and falls back to the latest. Runtimes through mise always keep their exact version.
- Executable plugins cannot capture files.
- Moves between different operating systems are not supported yet.
- The desktop app is not built yet.
