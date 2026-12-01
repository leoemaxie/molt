# Concept

Molt moves a developer's working environment from an old machine to a new one, and leaves the accumulated mistakes behind.

## Problem

Files move easily because they are data. A development environment is years of small decisions nobody wrote down: runtime versions, global packages, PATH and environment variables, Git and SSH settings, editor extensions, repositories and the toolchains they pin. Rebuilding it by hand takes days, misses things, and in places where data is expensive costs real money in repeated downloads.

## The gap

Dotfiles managers, `winget export` and dev containers all work only if the developer was disciplined before the move. Molt reverses the order: it infers the manifest from the machine as it is, then lets the user review, fix and apply it. The manifest it produces is the dotfiles repository the user never wrote.

## Goals

1. Rebuild a working environment on a new machine with one approved plan.
2. Leave unused tools, outdated runtimes and unsafe configuration behind.
3. Produce a manifest people can read, edit, diff and commit.
4. Keep the core small; put every language, framework and OS behind plugins.
5. Never change a machine without showing the plan first.
6. Serve developers in the terminal, people who avoid the terminal through a desktop app, and AI agents through stable JSON output.
7. Work offline where possible and minimise downloads.

## Non goals for v1

Moves between different operating systems, transferring secrets, copying Docker volumes or databases, and any hosted service.

See [ARCHITECTURE.md](ARCHITECTURE.md), [PLUGINS.md](PLUGINS.md) and [ROADMAP.md](ROADMAP.md).
