# Contributing

Contributions are welcome. The fastest way to expand Molt is by adding a declarative plugin for a language, runtime, or package manager.

## Adding a tool or language

1. Copy [examples/declarative/deno.toml](examples/declarative/deno.toml) and adapt the detection, collection, and install rules. Most tools require no Go code.
2. Add a conformance fixture in `plugins/fixtures/` with sample command output and expected items. See [Testing with fixtures](docs/PLUGINS.md#testing-with-fixtures).
3. Validate locally:
   ```sh
   molt plugins test your-plugin.toml --fixtures plugins/fixtures
   molt plugins test your-plugin.toml
   ```
4. Regenerate the bundled registry with `make registry` and open a pull request. CI fails if a bundled plugin lacks a fixture or if `registry/` is out of date.

You can also publish plugins independently through your own registry without modifying this repository; see [Registries](docs/PLUGINS.md#registries). For tools requiring custom logic, write an executable plugin ([docs/PLUGINS.md](docs/PLUGINS.md)).

## Working on the core

**Requirements:** Go 1.24+ and Git.

```sh
go build ./...
go vet ./...
GOOS=windows go vet ./...       # ensure Windows builds compile on all hosts
go test -race ./...
```

### Pull request checklist

- `gofmt -l .` produces no output and `golangci-lint run` passes.
- New behavior is covered by tests using `internal/plugin/plugintest` (fake platform, command runner, and temporary home). Tests must never touch the host's real home directory or registry.
- No new third-party dependencies without prior discussion (Molt currently depends only on `go-toml/v2`).
- Plugins never mutate the machine; they only return `pluginapi.Action` values.
- Never commit secret values in manifests, bundles, logs, or test fixtures.
- If modifying `internal/gui/web`, run `make fmt-web` and `make lint-web`.

## Style and commits

- **Documentation & CLI messages:** Use clear, concise, direct English. Error messages should state what failed and the exact next step.
- **Commit messages:** Use the imperative mood (e.g., `Add Deno plugin`) and reference relevant issues when applicable.
