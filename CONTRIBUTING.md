# Contributing

Thanks for helping. The fastest way to make Molt useful for more people is a plugin.

## Add a language or tool

1. Copy `examples/declarative/deno.toml` and adapt it. Most tools need no code.
2. Add a fixture in `plugins/fixtures/` that describes a fake machine with sample command output. See [Testing with fixtures](docs/PLUGINS.md#testing-with-fixtures).
3. Run `molt plugins test your-plugin.toml --fixtures plugins/fixtures`, and `molt plugins test your-plugin.toml` on a machine that has the tool.
4. Run `make registry` to regenerate `registry/`, then open a pull request. A test fails if a plugin has no fixture or `registry/` is stale.

You can also publish a plugin from your own registry without touching this repository. See [Registries](docs/PLUGINS.md#registries).

If a TOML file cannot express it, write an executable plugin. See [docs/PLUGINS.md](docs/PLUGINS.md).

## Work on the core

Requirements: Go 1.24 or later and Git.

```sh
go build ./...
go vet ./...
GOOS=windows go vet ./...       # Windows code must compile everywhere
go test -race ./...
```

Before you open a pull request:

- `gofmt -l .` prints nothing, and `golangci-lint run` passes.
- New behaviour has a test. Use `internal/plugin/plugintest` for a fake platform, a fake command runner and a temporary home; tests must never touch your real home folder or registry.
- No new dependencies without discussion. Molt depends only on go-toml.
- Plugins never change the machine; they return actions.
- Never put secret values in manifests, bundles, logs or fixtures.

## Writing style

Docs and messages use plain, standard English, short sentences and no em dashes. Messages tell the user what happened and what to do next.

## Commit messages

Use the imperative mood ("Add Deno plugin"). Reference an issue when there is one.
