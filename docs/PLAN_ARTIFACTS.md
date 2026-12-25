# Plan Artifacts

`molt plan -save` persists a reviewable plan with a deterministic ID. `molt apply PLAN_ID` executes that exact plan and aborts with `plan_drifted` if the bundle or host changed in a way the reviewer did not approve.

## Storage format

Saved plans live inside the bundle under `plans/`:

```text
molt-bundle/
  molt.toml
  plans/
    plan-7f3a91c2.json
```

Schema: `molt.planfile.v1`

| Field | Description |
| --- | --- |
| `id` | `plan-<8 hex chars>`, content-addressed from the fields below (excluding `created`) |
| `created` | Save timestamp (not included in ID hash) |
| `manifest_sha256` | SHA-256 digest of `molt.toml` at plan time |
| `host_os` | Target OS the plan was computed for |
| `only`, `exact` | Planner flags captured from `molt plan` |
| `actions` | Ordered action list identical to `molt plan --json` |
| `warnings` | Planning warnings |

The plan ID hashes `manifest_sha256`, `host_os`, planner options, and each action's ID, status, and elevation flag in order. Loading a saved plan recomputes the ID; tampered or corrupted files are rejected with `plan_invalid`.

## CLI usage

```sh
molt plan -save [-bundle DIR] [-only a,b] [-exact]
molt apply [-bundle DIR] [-yes] [-dry-run] PLAN_ID
```

- Saving is opt-in so `molt plan` remains read-only by default (works on read-only media).
- `apply PLAN_ID` reads `-only` and `-exact` from the saved plan; passing them on the command line is a usage error.
- `--yes` is still required non-interactively: a plan ID guarantees exact execution, not user approval.
- `molt.plan.v1` adds optional `plan_id` and `plan_file`; `molt.apply.v1` adds optional `plan_id`.

## Drift detection

Before executing, `apply PLAN_ID` re-plans on the current host and refuses to proceed (`exit 1`, code `plan_drifted`) if:

1. `molt.toml` no longer matches `manifest_sha256`.
2. The plan targets a different OS.
3. Any action is now `pending` that was not `pending` in the saved plan, or its content (command, files, elevation) changed.

Saved steps that have since become `satisfied` or disappeared do **not** trigger drift, allowing partial runs to resume cleanly using the same `PLAN_ID`.

## Compatibility and scope

All additions are backwards-compatible under [COMPATIBILITY.md](COMPATIBILITY.md). Cryptographic plan signing, expiration, and cross-host plan portability are out of scope.
