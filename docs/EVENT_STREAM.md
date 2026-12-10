# Event stream and structured errors

`--json` prints one document when a command ends. For `apply` that can be an hour, with nothing in between. `--json-stream` prints progress as it happens, so an agent can narrate, react to a failure early, and show a person what is going on.

## The stream

`--json-stream` makes stdout newline delimited JSON: one compact object per line, no other text. It works on every command. Commands with progress print events, then the final line is the same envelope `--json` would have printed (`molt.apply.v1`, `molt.error.v1`, and so on). Commands without progress print just that final line.

```
{"schema":"molt.event.v1","seq":1,"time":"2026-12-10T10:00:00Z","type":"apply.started","data":{...}}
{"schema":"molt.event.v1","seq":2,"time":"...","type":"step.started","data":{...}}
{"schema":"molt.apply.v1","ok":true,"data":{...}}
```

A reader tells events from the result by `schema`. The last line is always an envelope, even on failure. If the process dies before printing one, the stream ended abnormally.

`--json-stream` implies `--json`. Logs and prompts stay on stderr, and prompts still need `-yes`.

### `molt.event.v1`

| Field | Meaning |
| --- | --- |
| `seq` | 1, 2, 3 ... within this run. A gap means a lost line. |
| `time` | UTC, RFC 3339. |
| `type` | One of the types below. A reader ignores types it does not know. |
| `data` | Fields for the type. A reader ignores fields it does not know. |

### Events from `apply`

| `type` | `data` |
| --- | --- |
| `apply.started` | `bundle`, `plan_id` (when applying a saved plan), `dry_run`, `pending`, `manual`, `satisfied` |
| `manual.required` | `action_id`, `plugin`, `description`, `reason`. One per manual step, sent right after `apply.started`, so an agent can hand the tasks to the user at once instead of at the end. |
| `step.started` | `index`, `total` (1 based), `action_id`, `plugin`, `description`, `elevated` |
| `step.output` | `action_id`, `stream` (`stdout` or `stderr`), `line` |
| `step.finished` | `index`, `total`, `action_id`, `outcome` (`done`, `skipped`, `failed`, `dry-run`), `duration_ms`, `error`, `backup` |

`step.output` lines are sent while the command runs. Each line is cut at 4096 bytes, and carriage returns are dropped so a progress bar does not become one huge line. Output is passed through the secret scrubber (`internal/secrets`) first, which hides tokens and credential assignments it recognizes. That is best effort: do not rely on it for a command that prints secrets.

### Events from `scan`

| `type` | `data` |
| --- | --- |
| `plugin.started` | `plugin` |
| `plugin.finished` | `plugin`, `items`, `elapsed_ms` |
| `plugin.failed` | `plugin`, `error` |
| `plugin.skipped` | `plugin` |

`plan` and `doctor` print no events yet.

### How it is built

- The CLI keeps one stream writer. It numbers events and takes a lock, because command output arrives from two goroutines (stdout and stderr).
- Output lines reach it through a callback in the context (`runner.WithOutput`), so the `Runner` interface and plugins do not change. The fake runner never calls it.
- The callback is separate from `engine.Event`, which the GUI also consumes. The GUI is unchanged.

## Structured errors

`molt.error.v1` keeps `code` and `message`. Two optional fields are added:

| Field | Meaning |
| --- | --- |
| `reason` | A stable slug for the cause, finer than `code`. Agents branch on it. |
| `next` | The exact command to run to continue, when there is one. |

`code` keeps its meaning: `usage`, `error`, `canceled`, `plan_drifted`. Existing situations keep their existing `code`; the new `reason` refines them without changing anything a reader already matches on.

| `reason` | `code` | When | `next` |
| --- | --- | --- | --- |
| `no_bundle` | `error` | `plan`, `apply` or `doctor` find no `molt.toml` | none (copy the bundle here) |
| `approval_required` | `usage` | `apply` without `-yes` and without a terminal | `molt plan -save`, when no plan ID was given |
| `plan_not_found` | `error` | `apply PLAN_ID` with no such saved plan | `molt plan -save` |
| `plan_invalid` | `error` | the argument is not a plan ID, or the saved file was edited | `molt plan -save` |
| `plan_drifted` | `plan_drifted` | the bundle or machine changed since `plan -save` | `molt plan -save` |

In a terminal the error is the same text, with `next` printed as a last line: `Next: molt plan -save`.

Other errors keep `code: "error"` and no `reason`. Reasons are added where an agent can act on them, so the list grows; readers ignore reasons they do not know.

## Compatibility

All additive under `docs/COMPATIBILITY.md`: a new schema `molt.event.v1`, a new flag, two optional fields on `molt.error.v1`. Exit codes, `--json` output and existing `code` values do not change.

## Not in this phase

Events from `plan`, `doctor`, `pull` and `serve`. A stream over a socket for the GUI (the GUI keeps its own job log). Heartbeat events for silent long commands.
