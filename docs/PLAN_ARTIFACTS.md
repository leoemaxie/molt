# Plan artifacts

`molt plan -save` writes the plan it shows to a file with a stable ID. `molt apply PLAN_ID` carries out exactly that plan, and refuses if the machine or the bundle changed in a way the reviewer did not see.

The point is a reviewable approval. A person or an agent can read a plan, approve it, and know that what runs later is what was read.

## Files

A saved plan lives in the bundle, so it travels with it:

```
molt-bundle/
  molt.toml
  plans/
    plan-7f3a91c2.json
```

Schema `molt.planfile.v1`:

| Field | Meaning |
| --- | --- |
| `id` | `plan-` and 8 hex characters. Derived from the content below, so the same plan on the same machine has the same ID. |
| `created` | When the plan was saved. Not part of the ID. |
| `manifest_sha256` | Hash of the `molt.toml` the plan was made from. |
| `host_os` | The operating system the plan was made for. |
| `only`, `exact` | The options the plan was made with. |
| `actions` | The full action list, as `molt plan --json` prints it. |
| `warnings` | Planning warnings. |

The ID is the first 8 hex characters of a SHA-256 over the manifest hash, the host OS, the options, and each action's ID, status and elevation flag, in order. Action IDs are already hashes of what an action does (see `assignIDs`), so a changed command changes the plan ID.

Loading a file recomputes the ID. A file that was edited by hand, or damaged, no longer matches its own ID and is refused.

## Commands

```
molt plan -save [-bundle DIR] [-only a,b] [-exact]
molt apply [-bundle DIR] [-yes] [-dry-run] PLAN_ID
```

- Saving is opt in, so `plan` still changes nothing unless asked. A bundle on read only media can still be planned.
- `apply PLAN_ID` takes the options from the file. Passing `-only` or `-exact` with an ID is a usage error.
- `-yes` is still required without a terminal. A plan ID makes the plan exact; it does not replace approval. An agent still needs the user's go ahead before it passes `-yes`.
- `plan --json -save` adds `plan_id` and `plan_file` to `molt.plan.v1`. `apply --json` adds `plan_id` to `molt.apply.v1`. Both are new optional fields.

## What counts as drift

`apply PLAN_ID` plans again on the current machine and compares with the saved plan. It refuses when:

1. `molt.toml` no longer has the saved hash.
2. The plan was made for another operating system.
3. A step is pending now that was not pending in the saved plan, or is pending with different content (command, files, elevation).

It does not refuse when saved steps are now satisfied or gone. That is what a resumed run looks like: after a partial apply the finished steps become satisfied, and running the same ID again must continue. Fewer steps than approved is always safe.

The refusal lists the differing steps and says to run `molt plan -save` again to review the new plan. It exits 1 with error code `plan_drifted`.

## Compatibility

All changes are additive under `docs/COMPATIBILITY.md`: a new schema, new optional fields on two existing schemas, a new flag, and an optional positional argument. Exit codes do not change. `apply` without an ID behaves as before.

## Not in this phase

Signing plans, expiry, and applying a plan on another machine than the one that made it. A plan is bound to its host OS and to what is installed there.
