# AGENTS.md

Guidance for AI agents and scripts that **use** Molt, and for agents that **work on** this repository.

## Using Molt

### Rules

1. Always pass `--json`. Output is exactly one JSON document on stdout. Logs and progress go to stderr. For `apply` and `scan`, which can run for minutes, pass `--json-stream` instead to see progress as it happens (see "Event stream" below).
2. Never run `molt apply --yes` unless the user approved the plan. Run `molt plan --json -save` first, show the user the pending actions, then `molt apply --json --yes PLAN_ID` with the `plan_id` it printed. That applies exactly what the user saw. If the bundle or machine changed since, apply refuses with error code `plan_drifted` and changes nothing; plan again and show the user the new plan. `--yes` is still needed: a plan ID makes the plan exact, it does not approve it.
3. Treat `status: "manual"` actions as tasks for the user. Molt cannot do them, by design (for example copying SSH keys). With `--json-stream`, each one arrives as a `manual.required` event as soon as `apply` starts, so you can hand them over without waiting for the end. Each carries `how_to_verify` and `mark_done` commands, and `molt.apply.v1` lists them under `manual`. After the user says they did one, run `molt verify --json`: it re-checks what Molt can see (a key now in place, a tool now on `PATH`) and reports `open`. Mark a step done on the user's word only with `molt done STEP`, and only when they told you they did it.
4. To change what moves, edit `molt.toml`: set `include = false` on an item. Validate edits against `molt schema` before running `plan`.
5. A bundle from another operating system is fine: `plan` translates it. Actions whose description ends in "(was winget Git.Git)" were translated; manual actions explain what could not move. Show both to the user.
6. On Linux and macOS, actions with `"elevated": true` run through `sudo`. Without a terminal Molt uses `sudo -n`, which fails unless the user has run `sudo -v` recently or Molt runs as root. Tell the user before applying; never ask for their password.

### Commands

| Command | Purpose | Changes the machine |
| --- | --- | --- |
| `molt scan --json [-out DIR] [-only a,b]` | Scan and write a bundle | Writes the bundle folder only |
| `molt doctor --json [-bundle DIR] [-fail-on error\|warning\|info\|never]` | Report problems | No |
| `molt plan --json [-bundle DIR] [-only a,b] [-exact] [-save]` | List actions. With `-save`, also write the plan to `plans/` in the bundle and return `plan_id` and `plan_file` | Writes the bundle folder only, and only with `-save` |
| `molt apply --json --yes [-bundle DIR] [-only a,b] [-dry-run] [-exact] [PLAN_ID]` | Run pending actions. With a plan ID, run exactly that saved plan (`-only` and `-exact` come from the plan) | Yes |
| `molt verify --json [-bundle DIR]` | Re-check the manual steps and list them as tasks (`molt.verify.v1`: `open`, `done`, `steps` with `task`, `why`, `state`, `how_to_verify`, `mark_done`) | Writes the manual steps list in Molt's state folder |
| `molt done --json [-bundle DIR] [-undo] STEP...` | Mark manual steps done on the person's word, or reopen them with `-undo`. A step is the start of its ID (4 or more characters) or `all` (`molt.done.v1`) | Writes the manual steps list in Molt's state folder |
| `molt plugins list --json` | List plugins | No |
| `molt plugins test FILE --json [--fixtures DIR]` | Check a plugin, on this machine or against fixture machines | No |
| `molt plugins search [QUERY] --json` | Search registries | No |
| `molt plugins install NAME[@VERSION] --json --yes [--registry SRC] [--trust-key KEY]` | Install a plugin and pin it in `plugins.lock` | Writes the plugin folder |
| `molt plugins update --json --yes` / `remove NAME` / `verify` / `sync --bundle DIR --yes` | Manage installed plugins | Writes the plugin folder |
| `molt serve --json [-bundle DIR] [-shares a,b] [-no-bundle] [-port N] [-listen ADDR]` | Share the bundle and its cache folders on the local network until stopped. Prints addresses and a pairing code (`molt.serve.v1`) | Opens a network port; read only |
| `molt pull --json [-find] [-list] [-dry-run] [-shares a,b] [-bundle DIR] [-no-bundle] [-to DIR] [ADDRESS] CODE` | Fetch the bundle and shares from a computer running `serve` (`molt.pull.v1`). Without an address it looks on the network; it refuses to guess between several computers. `-find` lists them. Exit 4 if any file failed | Writes cache folders under the home folder |
| `molt gui [-no-open]` | Local web interface for people. Agents should use the commands above, not this | Only what the person approves in it |
| `molt schema` | Print the manifest JSON Schema | No |
| `molt version --json` | Version, plugin API, schema | No |

Flags work with one or two leading dashes (`-json` and `--json`). Every command also accepts `--json-stream`.

### Output envelope

```json
{ "schema": "molt.plan.v1", "ok": true, "data": { }, "warnings": [] }
```

On failure:

```json
{ "schema": "molt.error.v1", "ok": false, "error": { "code": "usage", "reason": "approval_required", "message": "...", "next": "molt plan -save" } }
```

`code` is coarse and stable: `usage`, `error`, `canceled`, and `plan_drifted` (a saved plan no longer matches the bundle or machine; nothing was changed). `reason` and `next` are optional. `reason` is a finer slug to branch on, and `next` is the exact command to run to continue. Ignore reasons you do not know.

| `reason` | Meaning | `next` |
| --- | --- | --- |
| `no_bundle` | No `molt.toml` where `-bundle` points | none; copy the bundle there |
| `approval_required` | `apply` needs `-yes` and there is no terminal | `molt plan -save` when no plan ID was given |
| `plan_not_found` | No saved plan with that ID | `molt plan -save` |
| `plan_invalid` | Not a plan ID, or the saved file was edited | `molt plan -save` |
| `plan_drifted` | The bundle or machine changed since the plan was saved | `molt plan -save` |
| `no_manual_steps` | `molt done` before any manual step was recorded | `molt verify` |
| `unknown_step` | `molt done` named no step, or more than one | `molt verify` |

### Event stream

`--json-stream` makes stdout newline delimited JSON, one compact object per line, and implies `--json`. Lines with `"schema": "molt.event.v1"` are progress events; the last line is always the same envelope `--json` would print (`molt.apply.v1`, `molt.error.v1`, ...). If a stream ends without one, the process died. Ignore event types and fields you do not know. Full reference: [docs/EVENT_STREAM.md](docs/EVENT_STREAM.md).

```json
{"schema":"molt.event.v1","seq":2,"time":"2026-12-10T10:00:01Z","type":"step.started","data":{"index":1,"total":48,"action_id":"a1b2c3","plugin":"winget","description":"Install Git"}}
```

`apply` sends `apply.started` (`manual` counts the steps still open, `manual_done` those the person already did), one `manual.required` per open manual step (with `how_to_verify` and `mark_done`), then `step.started`, `step.output` (a line the step printed, secrets scrubbed best effort) and `step.finished` for each step. `scan` sends `plugin.started`, `plugin.finished`, `plugin.failed` and `plugin.skipped`. A gap in `seq` means a lost line.

Schemas: `molt.scan.v1`, `molt.doctor.v1`, `molt.plan.v1`, `molt.planfile.v1` (the saved plan file, see [docs/PLAN_ARTIFACTS.md](docs/PLAN_ARTIFACTS.md)), `molt.apply.v1`, `molt.verify.v1`, `molt.done.v1`, `molt.event.v1` (a progress line, see Event stream), `molt.plugins.v1`, `molt.plugin-test.v1`, `molt.plugin-fixtures.v1`, `molt.plugin-search.v1`, `molt.plugin-install.v1`, `molt.plugin-update.v1`, `molt.plugin-remove.v1`, `molt.plugin-verify.v1`, `molt.plugin-sync.v1`, `molt.registry-keygen.v1`, `molt.registry-build.v1`, `molt.registry-sign.v1`, `molt.registry-check.v1`, `molt.serve.v1`, `molt.pull.v1`, `molt.version.v1`, `molt.error.v1`. A breaking change gets a new suffix.

### Exit codes

| Code | Meaning |
| --- | --- |
| 0 | Success |
| 1 | Error |
| 2 | Invalid usage, or `apply` refused to run without `--yes` |
| 3 | `doctor` found a problem at or above `-fail-on` (default `error`) |
| 4 | `apply` finished with failed actions; run it again to resume |

### Typical flow

```sh
molt scan --json > scan.json                      # old machine
molt doctor --json -bundle molt-bundle            # exit 3 means fix errors first
# copy molt-bundle to the new machine
molt plan --json -save                            # new machine; show the user, note plan_id
molt apply --json --yes plan-7f3a91c2             # after the user approves that plan
```

## Working on this repository

- Go 1.24 or later. The only third party dependency is `github.com/pelletier/go-toml/v2`. Do not add dependencies without a strong reason.
- Layout: `pkg/` is public API (`manifest`, `pluginapi`); `internal/` is everything else. See `docs/ARCHITECTURE.md`.
- The GUI page (`internal/gui/web`) is plain ES modules with no build step. After changing it run `make fmt-web` and `make lint-web`, and rebuild the binary because the files are embedded.
- Before you finish: `gofmt -l .` prints nothing, `go vet ./...`, `GOOS=windows go vet ./...`, `go test -race ./...` all pass.
- Plugins never change the machine. They return `pluginapi.Action` values; only `internal/executor` executes.
- Never write secret values to a manifest, a bundle, a log or a test fixture. Use `internal/secrets` and the `plugin.Env.Capture` helper, which refuses files that hold secrets.
- Prefer a declarative plugin in `plugins/` over Go code for a new language, tool or package manager. Add a fixture in `plugins/fixtures/` and run `make registry`. A package manager also gets a column in `internal/catalog/packages.toml`; see `docs/PLATFORMS.md`.
- Never key behaviour on the operating system outside `internal/platform`, plugins' `platforms`, and the catalog. Mark items that only make sense on one system with `attrs.os`.
- Catalog names must exist in the live repositories: `go run ./scripts/catalogcheck -manager NAME`.
- `pkg/manifest/testdata` and `pkg/pluginapi/testdata` freeze the 1.0 contracts. Only additive changes may update them (`-update`); see `docs/COMPATIBILITY.md`.
- A non interactive `plugins install` without `--yes` exits 2 when the plugin is executable or the source is unsigned. Never add `--allow-unsigned` or `--trust-key` on your own; ask the user.
- Tests use `internal/plugin/plugintest` (fake platform, fake runner, temporary home). Do not touch the real home directory or registry in tests.
