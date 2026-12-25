# Roadmap

All planned engineering phases through v3 are implemented on the same modular core without requiring rewrites. Remaining items are release operations and real-hardware/user verification gates.

| Phase | Scope | Release Gate | Status |
| --- | --- | --- | --- |
| **v0.1 Core & CLI** | `scan`, `doctor`, `plan`, `apply`, core pack, declarative plugins, JSON CLI | End-to-end rebuild of a real Windows machine | Done |
| **v0.2 Plugin ecosystem** | Signed Git registries, `plugins.lock` SHA-256 pinning, conformance fixtures, 20+ bundled plugins, executable plugin registry builds | Maintainer registry signature + external contributor plugin | Built (gate open) |
| **v0.3 Desktop app** | `molt gui` local workbench + `molt-gui` native Wails v3 wrapper | Non-terminal user completes migration unaided + macOS/Linux native CI | Built (gate open) |
| **v1.0 Stable** | Frozen manifest schema 1, plugin API 1, and CLI JSON schemas; signed releases, SBOMs, OS packages | First tagged release + package manager channels + 1 stable cycle | Built (gate open) |
| **v2 LAN transfer** | `molt serve` / `molt pull`, pairing-code HTTPS, UDP discovery, SHA-256 cache transfer | Package catalog covers top tools on every OS (~160 tools) | Done |
| **v3 Cross-OS** | Windows/macOS/Linux adapters, cross-OS package catalog, path/env translation, 8 package managers | Real hardware verification to/from macOS and Linux → Windows | Built (gate open) |

## Remaining gates by phase

### v0.2 — Plugin ecosystem
- Publish the official registry signature using `scripts/release-key.sh --publish` against [leoemaxie/molt-registry](https://github.com/leoemaxie/molt-registry).
- Validate the contribution flow with an external plugin submission.

### v0.3 — Desktop interface
- Add macOS and Linux WebKit toolchains in CI for native `molt-gui` builds (Windows native binary is already built and shipped).
- Complete an end-to-end usability test with a non-terminal user.

### v1.0 — Public release
- Make the repository public and cut the first tagged release.
- Provision package channel repositories (`scoop-bucket`, `homebrew-tap`, `winget-pkgs` fork) and configure `PACKAGES_TOKEN`.
- Keep manifest schema 1 unchanged through a full release cycle (already holds across v2 and v3).

### v3 — Cross-OS verification
- Verified in real environments: Windows 11 → Ubuntu 24.04 and Ubuntu → Fedora 41.
- Remaining: real-hardware moves to/from macOS and Linux → Windows.
