# Manual Steps, `verify`, and Landing Status

Some migration steps intentionally require human action—such as transferring SSH private keys or installing software unavailable in any package manager. Molt tracks these steps in a persistent checklist that survives across runs, automatically verifies detectable state, and exposes structured task handoffs to agents.

## State persistence

Manual steps are stored alongside the apply journal, keyed by the `molt.toml` SHA-256 digest:

```text
<state dir>/manual-<manifest hash>.json
```

Editing `molt.toml` starts a fresh checklist. Each entry tracks the stable action ID, plugin, description, reason, first-seen timestamp, and completion status:

| State / Resolution | Meaning |
| --- | --- |
| `open` | Pending user action |
| `verified` | Automatically resolved: a fresh full plan no longer lists the step as manual (e.g., file exists or tool is on `PATH`). Reopens if the condition regresses. |
| `acknowledged` | Marked done by the user via `molt done`. Persists even when Molt cannot verify it; reversible with `molt done -undo`. |

State transitions by command:
- `apply` records manual steps at start (skipped on `-dry-run`), never marking steps `verified` (since `-only` filters steps).
- `verify` re-plans in full, records open steps, and marks resolved steps `verified`.
- `done` sets or clears `acknowledged`.
- `plan` reads the checklist to exclude acknowledged steps from the open count.

For packages unavailable on the target OS, if the catalog knows which commands the package provides and all are present on `PATH`, planning marks the step satisfied so `verify` resolves it automatically.

## CLI commands

```sh
molt verify [-bundle DIR]
molt done [-bundle DIR] [-undo] ID...   # 4+ char ID prefix, or "all"
```

Example output:

```text
Manual steps   2 open · 1 done

Open (2)
  !  Install Contoso.InHouseTool yourself
     no package manager on this machine offers it
     when done: molt done a1b2c3d4e5f6

Done (1)
  ✓  Move SSH key id_ed25519 (~/.ssh/id_ed25519) yourself     verified

molt verify checks again.
```

### Agent integration

`molt verify --json` (`molt.verify.v1`) and `molt done --json` (`molt.done.v1`) return structured task objects:

```json
{
  "id": "a1b2c3d4e5f6",
  "plugin": "winget",
  "task": "Install Contoso.InHouseTool yourself",
  "why": "no package manager on this machine offers it",
  "state": "open",
  "via": "",
  "how_to_verify": "molt verify",
  "mark_done": "molt done a1b2c3d4e5f6"
}
```

`molt.apply.v1` includes an optional `manual` array of these tasks, and `manual.required` events carry `how_to_verify` and `mark_done`. Error reasons: `no_manual_steps` (next: `molt verify`) and `unknown_step` (next: `molt verify`).

## Landing status screen

Running `molt` with no arguments in an interactive terminal reads only cheap local metadata (bundle header, journal, checklist, saved plans—no scan or plan) and recommends the single next command:

| Detected state | Recommended next step |
| --- | --- |
| No bundle in current directory | `molt scan` (source) or `molt pull` (target) |
| Local bundle, never applied | `molt doctor -bundle molt-bundle` |
| Bundle from another host, never applied | `molt plan -save` |
| Apply started, open manual steps remain | `molt verify` |
| Apply started, no open manual steps | `molt apply` (resume) |

Non-interactive invocations print standard CLI help.

## Desktop UI integration

`molt gui` shares the same state file via `GET /api/manual`, `POST /api/manual/verify`, and `POST /api/manual/done`, rendering an interactive checklist with a **Check again** button on the completion screen.

## Compatibility

Fully additive under [COMPATIBILITY.md](COMPATIBILITY.md). Custom plugin-defined verification checks are deferred to a future iteration.
