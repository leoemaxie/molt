# Event Stream and Structured Errors

While `--json` emits a single document upon completion, long-running commands like `apply` and `scan` may run for many minutes. `--json-stream` emits live progress as newline-delimited JSON (NDJSON) so automation and AI agents can report progress, surface manual tasks immediately, and detect failures early.

## Stream protocol

`--json-stream` implies `--json` and writes one compact JSON object per line to stdout (logs and prompts remain on stderr; non-interactive `apply` still requires `--yes`):

```json
{"schema":"molt.event.v1","seq":1,"time":"2026-12-10T10:00:00Z","type":"apply.started","data":{...}}
{"schema":"molt.event.v1","seq":2,"time":"2026-12-10T10:00:01Z","type":"step.started","data":{...}}
{"schema":"molt.apply.v1","ok":true,"data":{...}}
```

- Distinguish progress events from the terminal result by inspecting `schema`.
- Every normal exit (success or error) ends with the same final envelope `--json` produces (`molt.apply.v1`, `molt.error.v1`, etc.). A stream ending without a final envelope indicates abnormal process termination.
- Commands without progress events emit only the final envelope.

### `molt.event.v1` fields

| Field | Description |
| --- | --- |
| `seq` | Monotonic 1-based sequence number within the run; gaps indicate dropped lines |
| `time` | UTC timestamp (RFC 3339) |
| `type` | Event type (consumers must ignore unknown types) |
| `data` | Type-specific payload (consumers must ignore unknown fields) |

### `apply` events

| `type` | `data` fields |
| --- | --- |
| `apply.started` | `bundle`, `plan_id` (when using a saved plan), `dry_run`, `pending`, `manual`, `manual_done`, `satisfied` |
| `manual.required` | `action_id`, `plugin`, `description`, `reason`, `how_to_verify`, `mark_done` (emitted immediately after `apply.started` for each open manual step) |
| `step.started` | `index`, `total` (1-based), `action_id`, `plugin`, `description`, `elevated` |
| `step.output` | `action_id`, `stream` (`stdout` \| `stderr`), `line` |
| `step.finished` | `index`, `total`, `action_id`, `outcome` (`done` \| `skipped` \| `failed` \| `dry-run`), `duration_ms`, `error`, `backup` |

`step.output` lines stream in real time, truncated at 4096 bytes with carriage returns stripped, and scrubbed on a best-effort basis via `internal/secrets`. Do not rely on scrubbing for commands that intentionally print credentials.

### `scan` events

| `type` | `data` fields |
| --- | --- |
| `plugin.started` | `plugin` |
| `plugin.finished` | `plugin`, `items`, `elapsed_ms` |
| `plugin.failed` | `plugin`, `error` |
| `plugin.skipped` | `plugin` |

## Structured errors (`molt.error.v1`)

In addition to `code` (`usage`, `error`, `canceled`, `plan_drifted`) and `message`, `molt.error.v1` includes two optional fields for deterministic agent recovery:

- `reason`: Fine-grained stable slug for branching (ignore unknown values).
- `next`: Exact command to run next, when applicable (in interactive terminals, printed as `Next: <command>`).

| `reason` | `code` | Condition | `next` |
| --- | --- | --- | --- |
| `no_bundle` | `error` | No `molt.toml` found at `-bundle` | — |
| `approval_required` | `usage` | `apply` without `-yes` in non-interactive mode | `molt plan -save` (when no plan ID given) |
| `plan_not_found` | `error` | No saved plan matches `PLAN_ID` | `molt plan -save` |
| `plan_invalid` | `error` | Invalid plan ID or modified plan file | `molt plan -save` |
| `plan_drifted` | `plan_drifted` | Bundle or host changed since `plan -save` | `molt plan -save` |
| `no_manual_steps` | `error` | `molt done` called before manual steps were recorded | `molt verify` |
| `unknown_step` | `error` | `molt done` prefix matched zero or multiple steps | `molt verify` |

## Implementation notes

- A synchronized stream writer sequences events across concurrent `stdout`/`stderr` goroutines.
- Live command output flows through a context callback (`runner.WithOutput`), keeping the `Runner` interface, plugins, and GUI untouched.
- Fully additive under [COMPATIBILITY.md](COMPATIBILITY.md).

## Current scope

Progress events are currently emitted by `scan` and `apply` only (not `plan`, `doctor`, `serve`, or `pull`), and silent long-running commands do not emit heartbeats.
