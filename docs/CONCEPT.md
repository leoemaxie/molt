# Concept

Molt migrates a developer's working environment to a new machine while leaving accumulated drift and obsolete configuration behind.

## Problem

Moving personal files is easy because they are static data. A developer environment is years of undocumented state: runtime versions, global packages, `PATH` modifications, Git and SSH configuration, editor extensions, and cloned repositories with pinned toolchains. Rebuilding this manually takes days, introduces subtle discrepancies, and wastes bandwidth redownloading large caches.

## Why existing approaches fall short

Dotfiles repositories, `winget export`, and dev containers assume discipline *before* the migration. Molt inverts that workflow: it inspects the machine as it actually is, infers a clean manifest, highlights issues to prune, and applies an approved plan on the target machine. The manifest becomes the dotfiles specification you never maintained.

## Design goals

1. **One approved plan:** Reconstruct a working environment predictably from a reviewable plan.
2. **Leave drift behind:** Surface unused tools, end-of-life runtimes, and unsafe configuration before migrating.
3. **Human-readable state:** Store intent in a diffable, version-controllable TOML manifest.
4. **Minimal core:** Isolate all language, tool, and OS specifics behind plugins and platform adapters.
5. **Safe by default:** Never mutate the host without explicit user approval.
6. **Multi-interface:** Serve CLI users, desktop UI users, and AI agents through one engine and stable JSON contracts.
7. **Bandwidth-conscious:** Reuse local package caches over LAN where possible.

## Explicit non-goals

Transferring raw secrets, copying Docker volumes or database state, and operating hosted cloud services.

See [ARCHITECTURE.md](ARCHITECTURE.md), [PLUGINS.md](PLUGINS.md), and [ROADMAP.md](ROADMAP.md).
