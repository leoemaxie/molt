# Compatibility promise

From 1.0, Molt keeps these stable. Tests fail when any of them changes, so a break cannot slip in unnoticed.

| Contract | Version | Guarded by |
| --- | --- | --- |
| Manifest (`molt.toml`) | schema 1 | `pkg/manifest/testdata/schema.v1.json`, and a test that every Go field is in the JSON Schema |
| Plugin protocol and Go SDK | API 1 | `pkg/pluginapi/testdata/protocol.v1.json` |
| JSON output of every command | `molt.<command>.v1` | Each schema is listed in [AGENTS.md](../AGENTS.md), checked by `internal/cli/contract_test.go` |
| Exit codes | 0 to 4 | [AGENTS.md](../AGENTS.md) |
| Registry index | `molt.registry.v1` | `internal/registry` tests |
| Declarative plugin format | API 1 | conformance fixtures in `plugins/fixtures` |

## What may change within a version

- **New optional fields.** A reader that does not know a field ignores it (JSON) or a plugin never sees it (TOML plugins are parsed by Molt). Add the field, rerun the frozen test with `-update`, and say so in the changelog.
- **New values that old readers handle safely.** For example a new item kind is not allowed in schema 1, because old Molt rejects unknown kinds; a new `attrs` key is allowed, because attributes are free form.
- **New commands, flags and schemas.**
- **Catalog and plugin data.** The package catalog and bundled plugins are data and change in any release.

## What needs a new version

Removing or renaming a field, changing its type or meaning, or making an optional field required. Then:

- Manifest: schema 2. `manifest.Parse` keeps reading schema 1 and migrates it; a frozen copy for schema 2 sits beside the one for schema 1.
- Plugin API: API 2. The core keeps speaking API 1 to plugins that declare it for at least one major version.
- JSON output: `molt.<command>.v2`, emitted only when asked for, until the next major version.

## Since the freeze

Moves between operating systems (Molt 3) were added without breaking any contract above. Everything they need rides in fields that already existed:

- `attrs.os` marks an item that only makes sense on one system.
- `attrs.base` and `attrs.rel` place a captured file relative to a system folder.
- The plugin protocol gained the optional `captures` and `shares` fields and the `shares` method.

The event stream and structured errors ([EVENT_STREAM.md](EVENT_STREAM.md)) were additive too: the `molt.event.v1` schema, the `--json-stream` flag, and the optional `reason` and `next` fields on `molt.error.v1`. Existing `code` values, `--json` output and exit codes did not change.

Manual steps ([MANUAL_STEPS.md](MANUAL_STEPS.md)) were additive: the `molt verify` and `molt done` commands with their schemas `molt.verify.v1` and `molt.done.v1`, an optional `manual` array on `molt.apply.v1`, optional `manual_done`, `how_to_verify` and `mark_done` fields on two events, and the error reasons `no_manual_steps` and `unknown_step`. `molt.plan.v1` is unchanged.

`result.actions` in `molt.apply.v1` is now `[]` instead of `null` when nothing ran. It was always documented as a list, so this repairs readers that loop over it; no field changed type.

Saved plans ([PLAN_ARTIFACTS.md](PLAN_ARTIFACTS.md)) were also additive: the `molt.planfile.v1` schema, the optional `plan_id` and `plan_file` fields on `molt.plan.v1`, the optional `plan_id` field on `molt.apply.v1`, the `-save` flag, an optional plan ID argument to `apply`, and the error code `plan_drifted`. Exit codes did not change.
