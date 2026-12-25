# AGENTS.md

Operational reference for AI agents and automation scripts invoking Molt, and engineering rules for agents modifying this repository.

## Using Molt

### Mandatory Rules

1. **Always use `--json` or `--json-stream`.** `--json` writes one JSON document to stdout; logs go to stderr. For long-running commands (`scan`, `apply`), prefer `--json-stream` to receive live progress events.
2. **Never run `molt apply --yes` without user approval of a saved plan.**
   - Run `molt plan --json -save`, present the pending actions to the user, and record `plan_id`.
   - After approval, run `molt apply --json --yes PLAN_ID`.
   - If the bundle or machine changed since planning, `apply` aborts with error code `plan_drifted` and makes no changes. Re-plan and re-confirm.
   - `--yes` is still required with a plan ID: the ID pins the plan, it does not grant approval.
3. **Hand off `status: "manual"` actions to the user.** Molt intentionally refuses actions such as copying SSH private keys. Under `--json-stream`, each open manual step is emitted immediately via `manual.required` with `how_to_verify` and `mark_done` commands, and `molt.apply.v1` lists them under `manual`.
   - After the user completes a step, run `molt verify --json` to re-check detectable state (e.g., key present, tool on `PATH`).
   - Run `molt done STEP` **only** when the user explicitly confirms they completed a step that Molt cannot automatically verify.
4. **Filter migrations via `molt.toml`.** Set `include = false` on items to exclude. Validate edits against `molt schema` before running `plan`.
5. **Surface cross-OS translations and exclusions.** Bundles from another OS are translated automatically by `plan`. Show users both translated actions (descriptions ending in `(was winget Git.Git)`) and manual actions explaining items that cannot migrate automatically.
6. **Handle elevation without prompting for passwords.** On Linux/macOS, actions with `"elevated": true` run via `sudo`. Without a TTY, Molt runs `sudo -n`, which fails unless credentials are cached (`sudo -v`) or Molt runs as root. Warn the user beforehand; never ask for their password.

### Command Reference

Flags accept single or double dashes (`-json` / `--json`). Every command accepts `--json-stream`.

| Command | Purpose | Side effects |
| --- | --- | --- |
| `molt scan --json [-out DIR] [-only a,b]` | Scan machine and write bundle | Writes bundle directory only |
| `molt doctor --json [-bundle DIR] [-fail-on error\|warning\|info\|never]` | Audit bundle and machine health | None |
| `molt plan --json [-bundle DIR] [-only a,b] [-exact] [-save]` | Compute actions; `-save` writes `plans/plan-<id>.json` and returns `plan_id` and `plan_file` | Writes `plans/` in bundle only with `-save` |
| `molt apply --json --yes [-bundle DIR] [-only a,b] [-dry-run] [-exact] [PLAN_ID]` | Execute pending actions; with `PLAN_ID`, executes that exact saved plan (`-only` and `-exact` are read from the plan) | Modifies machine |
| `molt verify --json [-bundle DIR]` | Re-check manual steps and return task checklist (`molt.verify.v1`) | Updates checklist in Molt state dir |
| `molt done --json [-bundle DIR] [-undo] STEP...` | Mark manual steps done (or reopen with `-undo`); `STEP` is a 4+ char ID prefix or `all` (`molt.done.v1`) | Updates checklist in Molt state dir |
| `molt plugins list --json` | List loaded plugins | None |
| `molt plugins test FILE --json [--fixtures DIR]` | Validate a plugin locally or against fixtures | None |
| `molt plugins search [QUERY] --json` | Search configured plugin registries | None |
| `molt plugins install NAME[@VERSION] --json --yes [--registry SRC] [--trust-key KEY]` | Install a plugin and pin SHA-256 in `plugins.lock` | Writes plugin directory |
| `molt plugins update --json --yes` / `remove NAME` / `verify` / `sync --bundle DIR --yes` | Manage installed plugins | Writes plugin directory |
| `molt serve --json [-bundle DIR] [-shares a,b] [-no-bundle] [-port N] [-listen ADDR]` | Share bundle and caches over LAN until stopped; prints addresses and pairing code (`molt.serve.v1`) | Opens read-only network listener |
| `molt pull --json [-find] [-list] [-dry-run] [-shares a,b] [-bundle DIR] [-no-bundle] [-to DIR] [ADDRESS] CODE` | Fetch bundle and shares from `molt serve` (`molt.pull.v1`); auto-discovers peer if `ADDRESS` omitted (refuses ambiguity); `-find` lists peers; exits 4 on file failure | Writes bundle and cache dirs under home |
| `molt gui [-no-open]` | Interactive web UI for humans (do not use from agents) | Only user-approved actions |
| `molt schema` | Print manifest JSON Schema | None |
| `molt version --json` | Print version, plugin API, and schema version | None |

### Output Envelopes and Error Codes

Success:

```json
{ "schema": "molt.plan.v1", "ok": true, "data": { }, "warnings": [] }
```

Failure:

```json
{ "schema": "molt.error.v1", "ok": false, "error": { "code": "usage", "reason": "approval_required", "message": "...", "next": "molt plan -save" } }
```

- `code` (stable, coarse): `usage`, `error`, `canceled`, `plan_drifted`.
- `reason` (optional, fine-grained slug for branching; ignore unknown values).
- `next` (optional exact recovery command).

| `reason` | Meaning | `next` |
| --- | --- | --- |
| `no_bundle` | No `molt.toml` at `-bundle` path | None (copy bundle first) |
| `approval_required` | `apply` invoked without `-yes` in non-interactive mode | `molt plan -save` (when no plan ID given) |
| `plan_not_found` | No saved plan matches `PLAN_ID` | `molt plan -save` |
| `plan_invalid` | Malformed plan ID or modified plan file | `molt plan -save` |
| `plan_drifted` | Bundle or machine changed since `-save` | `molt plan -save` |
| `no_manual_steps` | `molt done` invoked before any manual steps were recorded | `molt verify` |
| `unknown_step` | `molt done` prefix matched zero or multiple steps | `molt verify` |

### Event Stream (`--json-stream`)

`--json-stream` implies `--json` and emits compact NDJSON to stdout: zero or more `molt.event.v1` progress lines followed by the final command envelope (`molt.apply.v1`, `molt.error.v1`, etc.). A stream ending without a final envelope indicates abnormal termination. Ignore unknown event types and fields; a gap in `seq` indicates dropped lines. Full spec: [docs/EVENT_STREAM.md](docs/EVENT_STREAM.md).

```json
{"schema":"molt.event.v1","seq":2,"time":"2026-12-10T10:00:01Z","type":"step.started","data":{"index":1,"total":48,"action_id":"a1b2c3","plugin":"winget","description":"Install Git"}}
```

- `apply` emits `apply.started` (`manual` = open steps, `manual_done` = acknowledged steps), `manual.required` (one per open manual step, including `how_to_verify` and `mark_done`), then `step.started`, `step.output` (best-effort secret scrubbing), and `step.finished`.
- `scan` emits `plugin.started`, `plugin.finished`, `plugin.failed`, and `plugin.skipped`.

### Emitted Schemas

Breaking changes increment the version suffix:

`molt.scan.v1`, `molt.doctor.v1`, `molt.plan.v1`, `molt.planfile.v1` ([docs/PLAN_ARTIFACTS.md](docs/PLAN_ARTIFACTS.md)), `molt.apply.v1`, `molt.verify.v1`, `molt.done.v1`, `molt.event.v1`, `molt.plugins.v1`, `molt.plugin-test.v1`, `molt.plugin-fixtures.v1`, `molt.plugin-search.v1`, `molt.plugin-install.v1`, `molt.plugin-update.v1`, `molt.plugin-remove.v1`, `molt.plugin-verify.v1`, `molt.plugin-sync.v1`, `molt.registry-keygen.v1`, `molt.registry-build.v1`, `molt.registry-sign.v1`, `molt.registry-check.v1`, `molt.serve.v1`, `molt.pull.v1`, `molt.version.v1`, `molt.error.v1`.

### Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success |
| `1` | Runtime error |
| `2` | Invalid usage, or `apply` refused without `--yes` |
| `3` | `doctor` reported findings at or above `-fail-on` (default `error`) |
| `4` | `apply` or `pull` completed with one or more failed items (re-run to resume) |

### Standard Workflow

```sh
molt scan --json > scan.json                      # source machine
molt doctor --json -bundle molt-bundle            # exit 3: resolve errors first
# transfer molt-bundle to target machine
molt plan --json -save                            # target machine: present plan, record plan_id
molt apply --json --yes plan-7f3a91c2             # execute only after user approves plan_id
```

## Working on This Repository

- **Toolchain & dependencies:** Go 1.24+. The only third-party dependency is `github.com/pelletier/go-toml/v2`. Do not add dependencies without strong justification.
- **Package layout:** `pkg/` is public API (`manifest`, `pluginapi`); `internal/` holds implementation. See [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md).
- **Web UI (`internal/gui/web`):** Native ES modules with no build step. After editing, run `make fmt-web` and `make lint-web`, then rebuild the Go binary (assets are embedded).
- **Pre-commit checks:** `gofmt -l .` (must be empty), `go vet ./...`, `GOOS=windows go vet ./...`, and `go test -race ./...` must all pass.
- **Read-only plugins:** Plugins never mutate the machine. They return `pluginapi.Action` values; only `internal/executor` executes changes.
- **Zero secrets in artifacts:** Never write secret values to manifests, bundles, logs, or test fixtures. Use `internal/secrets` and `plugin.Env.Capture`.
- **Prefer declarative plugins:** Add new languages, tools, or package managers as TOML files in `plugins/` with a fixture in `plugins/fixtures/`, then run `make registry`. Package managers also require a column in `internal/catalog/packages.toml` (see [docs/PLATFORMS.md](docs/PLATFORMS.md)).
- **OS isolation:** Do not branch on OS outside `internal/platform`, plugin `platforms`, and the package catalog. Tag OS-specific items with `attrs.os`.
- **Catalog validation:** Verify package names against live repositories with `go run ./scripts/catalogcheck -manager NAME`.
- **Frozen v1 contracts:** `pkg/manifest/testdata` and `pkg/pluginapi/testdata` freeze schema 1 and plugin API 1. Only additive changes may update them (`-update`); see [docs/COMPATIBILITY.md](docs/COMPATIBILITY.md).
- **Plugin trust:** Non-interactive `plugins install` without `--yes` exits `2` for executable plugins or unsigned sources. Never pass `--allow-unsigned` or `--trust-key` without explicit user instruction.
- **Test isolation:** Use `internal/plugin/plugintest` (fake platform, runner, and temporary home). Never read or modify the real home directory or registry in tests.
