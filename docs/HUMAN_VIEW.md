# Terminal UI Design

Molt's interactive terminal renderer consumes the same progress events as `--json-stream` ([EVENT_STREAM.md](EVENT_STREAM.md)), ensuring a single source of truth across human and machine output. Human terminal formatting is not a stability contract; scripts must use `--json` or `--json-stream`.

## Design principles

1. **Verdict first:** Lead with a one-line summary before any detailed list.
2. **Surface human tasks immediately:** Manual steps always appear at the top.
3. **Preserve failure context:** Failed steps retain their trailing output and are repeated in the final summary so errors are never lost in scrollback.
4. **Stay quiet on success:** Completed routine output collapses into a single timed line.
5. **Graceful degradation:** Cursor control and color activate only on capable TTYs; pipes, `NO_COLOR`, and `TERM=dumb` emit clean, deterministic plain text.

## `plan` view

```text
Plan   48 to run · 3 need you · 112 already here · 2 need admin

Needs you (3)
  !  Copy your SSH keys
     keys are never moved, by design

Will run (48)
  winget     31 steps, 2 need admin
  vscode     12 steps
  git         5 steps
  Use -verbose to list every step.

Already here (112)
  Use -verbose to list them.

Run molt apply plan-7f3a91c2 to carry out the 48 steps.
```

- Zero counts are omitted from the verdict line.
- Manual steps always print in full with reasons.
- Pending steps list individually in execution order when `<= 15` (or with `-verbose`); larger plans group by plugin with counts and elevation indicators.

## `apply` view

| Mode | Trigger | Behavior |
| --- | --- | --- |
| **Live** | Interactive TTY with color support | Single animated active region (spinner, elapsed time, last 3 dimmed output lines, ~8 FPS) above a permanent timeline |
| **Plain** | Pipes, non-TTY, `NO_COLOR`, `TERM=dumb` | Line-oriented status output with no ANSI cursor movement (`-verbose` includes indented command output) |

Live mode details:
- Completed steps collapse to `✓ <description> <duration>`; earlier journaled steps collapse into a single `↻ N steps done in an earlier run` line.
- Failed steps stay expanded with their error and last 8 output lines.
- Output lines are truncated to terminal width and stripped of ANSI/control sequences; cursor visibility is always restored (including on `Ctrl-C`).
- Both modes finish with a summary card repeating failures, open manual steps, the resume command, and the journal path.

## Color and glyph tokens

- **Colors:** Green (done), yellow (attention/manual/admin), red (failed), cyan (next command), dim (secondary detail), bold (headings).
- **Glyphs:** Unicode (`✓`, `✗`, `!`, `↻`, `│`, Braille spinner) when UTF-8/modern terminals are detected (`LC_ALL`/`LC_CTYPE`/`LANG`, `WT_SESSION`, `TERM_PROGRAM`), falling back to ASCII (`+`, `x`, `!`, `=`, `|`, `-\|/`).

## Implementation

`internal/term` detects console width via `TIOCGWINSZ` (Unix), `GetConsoleScreenBufferInfo` (Windows), `COLUMNS`, or defaults to `80` with zero external dependencies. The live renderer accepts injectable clock and width parameters for deterministic unit testing.
