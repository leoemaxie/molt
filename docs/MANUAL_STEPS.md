# Manual steps, `verify` and the first screen

Some steps Molt cannot do for you: copy a private key, install a tool no package manager offers. They are the part of a move most likely to be forgotten, because they sit at the end of a long list. This makes them a checklist that survives between runs, can be checked by Molt where possible, and is handed to an agent as a task with a reason.

## The checklist

Manual steps are recorded in a small state file next to the journal:

```
<state dir>/manual-<manifest hash>.json
```

It is keyed like the journal, by the hash of `molt.toml`, so each bundle has its own list. Editing the manifest starts a new list. The file holds, for each manual step seen: its ID (the same stable action ID as in a plan), plugin, description, reason, when it was first seen, and when and how it was done.

A step is **open** until it is done. It is done in one of two ways:

| How | Meaning |
| --- | --- |
| `verified` | Molt checked. On a fresh plan the step is no longer manual: the key now exists, the tool is on `PATH`, the file is there. If it comes back (the tool is uninstalled), it reopens. |
| `acknowledged` | The person said so with `molt done`. Kept even if Molt cannot see it, because for many steps Molt has nothing to look at. It can be undone with `molt done -undo`. |

Writers of the file:

- `apply` records manual steps when it starts (not on a dry run). It never marks anything verified, because `-only` makes a plan that is missing steps.
- `verify` records, then resolves: any recorded step missing from the full fresh plan is marked verified.
- `done` acknowledges or undoes.
- `plan` only reads. It shows acknowledged steps as done and counts only open ones.

### One new automatic check

A package that no package manager here offers becomes "Install X yourself". If the catalog knows which commands the package provides and all of them are on `PATH`, the planner now reports it as already here, so installing it by hand resolves the step on the next plan. Other manual steps keep working as before.

## Commands

```
molt verify [-bundle DIR]            re-check, then show the checklist
molt done [-bundle DIR] [-undo] ID...    mark steps done (ID is at least 4 characters of a step ID, or "all")
```

`verify` output:

```
Manual steps   2 open · 1 done

Open (2)
  !  Install Contoso.InHouseTool yourself
     no package manager on this machine offers it
     when done: molt done a1b2c3d4e5f6

Done (1)
  ✓  Move SSH key id_ed25519 (~/.ssh/id_ed25519) yourself     verified

molt verify checks again.
```

### For agents

`molt verify --json` (`molt.verify.v1`) and `molt done --json` (`molt.done.v1`) return steps as tasks:

```json
{ "id": "a1b2c3d4e5f6", "plugin": "winget", "task": "Install Contoso.InHouseTool yourself",
  "why": "no package manager on this machine offers it", "state": "open", "via": "",
  "how_to_verify": "molt verify", "mark_done": "molt done a1b2c3d4e5f6" }
```

`molt.apply.v1` gains an optional `manual` array of the same objects, and the `manual.required` event gains `how_to_verify` and `mark_done`, so the handoff is complete at the moment apply starts. `apply.started` counts open steps in `manual` and acknowledged ones in `manual_done`. `plan --json` is unchanged: its `counts.manual` still counts every manual step, and `verify` says which are open.

Errors: `no_manual_steps` (nothing recorded yet; next is `molt verify`) and `unknown_step` (no step, or more than one, starts with that text).

## The first screen

`molt` with no arguments in a terminal shows where you are and one next step, using only what is cheap to read: the bundle in the current folder, the journal, the checklist and saved plans. It plans nothing and scans nothing. Without a terminal it prints the help, as before.

```
Molt   moves your developer environment to a new machine

Bundle   molt-bundle  ·  scanned on OLD-PC (windows) 2 days ago  ·  214 items
State    started here  ·  2 manual steps open

Next   molt verify
```

| State | Next |
| --- | --- |
| no bundle in this folder | `molt scan` on the old computer, `molt pull` on the new one |
| a bundle made on this computer, nothing applied | `molt doctor -bundle molt-bundle` |
| a bundle from another computer, nothing applied | `molt plan -save` |
| apply has run here, manual steps open | `molt verify` |
| apply has run here, none open | `molt apply`, which continues where it stopped |

## The GUI

The GUI shares the package and the state file with the CLI, so a step marked done in one shows as done in the other. Its finish screen turns "Still for you to do" into a checklist: a box to tick for each step, a Check again button that runs the same re-check as `verify`, and done steps shown as done. New endpoints: `GET /api/manual`, `POST /api/manual/verify`, `POST /api/manual/done`. Starting an install records the manual steps, as `apply` does.

## Compatibility

Additive under `docs/COMPATIBILITY.md`: two commands, two schemas (`molt.verify.v1`, `molt.done.v1`), optional fields on `molt.apply.v1` and the `manual.required` event, two error reasons, a state file nothing else reads. Exit codes and `--json` output of existing commands are unchanged. Human text is not a contract.

## Not in this phase

Per step check hints from plugins (a `check` field in the plugin protocol), reminders, and an interactive checklist in the terminal.
