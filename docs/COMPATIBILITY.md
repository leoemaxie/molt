# Compatibility Policy

From v1.0 onward, Molt guarantees stability across the following public contracts. Automated contract tests fail the build on unintended changes.

| Contract | Version | Verification |
| --- | --- | --- |
| Manifest (`molt.toml`) | Schema `1` | `pkg/manifest/testdata/schema.v1.json` + Go-to-Schema parity test |
| Plugin protocol & Go SDK | API `1` | `pkg/pluginapi/testdata/protocol.v1.json` |
| CLI JSON output | `molt.<command>.v1` | `internal/cli/contract_test.go` against [AGENTS.md](../AGENTS.md) |
| CLI exit codes | `0`–`4` | Documented in [AGENTS.md](../AGENTS.md) |
| Registry index | `molt.registry.v1` | `internal/registry` tests |
| Declarative plugin format | API `1` | Conformance fixtures in `plugins/fixtures/` |

## Permitted changes within a major version

- **Additive optional fields:** Unknown JSON fields are ignored by readers; unknown TOML plugin fields are ignored by older parsers. Update frozen snapshots with `-update` and document the addition in [CHANGELOG.md](../CHANGELOG.md).
- **Safe value extensions:** Free-form `attrs` keys may be added freely. Closed enums (such as manifest item `kind`) cannot gain new values in schema 1 because older parsers reject unknown kinds.
- **New commands, flags, and schemas.**
- **Catalog and bundled plugin updates:** Treated as data and updated in any release.

## Breaking changes (requiring a new version)

Removing or renaming fields, altering field types or semantics, or making optional fields required triggers a version bump:

- **Manifest (`schema 2`):** `manifest.Parse` continues reading and migrating schema 1; frozen fixtures for both versions coexist.
- **Plugin API (`API 2`):** The core continues speaking API 1 to API 1 plugins for at least one major release.
- **CLI JSON (`molt.<command>.v2`):** Emitted only when explicitly requested until the next major release.

## Additive history since the v1 freeze

All post-1.0 capabilities were delivered without breaking any frozen contract:

- **Cross-OS migrations (v3):** Uses existing `attrs.os`, `attrs.base`, and `attrs.rel` fields, plus optional `captures`, `shares`, and `shares` method in Plugin API 1.
- **Event stream & structured errors ([EVENT_STREAM.md](EVENT_STREAM.md)):** Added `molt.event.v1`, `--json-stream`, and optional `reason` and `next` fields on `molt.error.v1`.
- **Manual step tracking ([MANUAL_STEPS.md](MANUAL_STEPS.md)):** Added `molt verify` (`molt.verify.v1`), `molt done` (`molt.done.v1`), optional `manual` array on `molt.apply.v1`, optional fields on `apply.started`/`manual.required`, and error reasons `no_manual_steps` and `unknown_step`.
- **Saved plan artifacts ([PLAN_ARTIFACTS.md](PLAN_ARTIFACTS.md)):** Added `molt.planfile.v1`, `-save`, optional `PLAN_ID` argument on `apply`, optional `plan_id`/`plan_file` fields on `molt.plan.v1`/`molt.apply.v1`, and error code `plan_drifted`.
- **Empty slice serialization:** `result.actions` in `molt.apply.v1` now serializes as `[]` rather than `null` when empty, matching its documented array type.
