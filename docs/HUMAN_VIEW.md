# The terminal view

What a person sees in a terminal. It uses the same progress data as the event stream ([EVENT_STREAM.md](EVENT_STREAM.md)): one source of truth, two renderings. Nothing here changes `--json`, `--json-stream`, flags or exit codes. Human text is not a contract; scripts should use the JSON.

## Principles

1. **Say the verdict first.** One line that tells the reader where they stand, before any list.
2. **What needs the person comes first.** Manual steps are the thing Molt cannot do for them, so they lead.
3. **Do not hide a failure.** A failed step keeps the output that explains it, and the end of the run repeats every failure, so it is not lost in scrollback.
4. **Quiet when nothing is wrong.** Routine steps collapse. Output of a step that worked disappears.
5. **Degrade to plain lines.** No cursor control unless output is a terminal that shows color. A pipe, `NO_COLOR` and `TERM=dumb` get stable text.

## `plan`

```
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

- The verdict omits zero parts. With nothing to do it says so.
- `Needs you` is always listed in full, with the reason.
- `Will run` is listed step by step, in execution order, when there are 15 or fewer or with `-verbose`. Above that it is grouped by plugin with counts, and how many need admin. The numbered list is always execution order, so the numbers mean something.
- A step that needs admin is marked wherever it is listed.

Not in this phase: showing what a step changes (`node 18.2 → 20.11`). Actions do not carry before and after versions, and adding them is a plugin protocol field. It is a good additive follow up.

## `apply`

Two modes, chosen once at the start:

| Mode | When | Looks like |
| --- | --- | --- |
| live | stdout and stdin are terminals and color is available | a timeline with one live line |
| plain | anything else, including `NO_COLOR` | two lines per step, no cursor control |

### Live

```
Applying 48 steps

  ✓  Install Git                                   1.8s
  ↻  31 steps done in an earlier run
  ✓  Install Node.js                               12.4s
  ⠹  Install Python 3.12                           8s
     │ Downloading python-3.12.1-amd64.exe
     │ Verifying checksum
```

- A finished step becomes one permanent line with its time. Its output is dropped.
- A failed step stays, with its error and the last 8 lines it printed.
- Steps finished by an earlier run collapse into one `↻` line, so a resume starts at the work that is left.
- The live region is one line with a spinner and elapsed time, plus the last 3 lines the step printed, dimmed. It is redrawn about 8 times a second, and on finish.
- Lines are cut to the terminal width and stripped of escape and control characters, so a tool that prints its own colors or a progress bar cannot break the redraw or move the cursor.
- The cursor is hidden while live and always restored, including on Ctrl-C.

### Plain

```
[3/48] Install Git
       done 1.8s
[4/48] Install Node.js
       failed
       exit status 1: ...
```

Each step prints its line when it starts, so a step that hangs in a log is visible. With `-verbose` the step's output follows, indented.

### The end

Both modes end with the same card. It repeats failures and manual steps, and says what to run next.

```
Apply   45 done · 2 failed · 1 done earlier · 3m 12s

Failed (2)
  ✗  Install Foo
     exit status 1: no such package

Needs you (3)
  !  Copy your SSH keys

Next   molt apply plan-7f3a91c2     finished steps are skipped
       Journal: /home/me/.local/state/molt/journal-9c1f.jsonl
```

A dry run says `Dry run   48 steps would run · nothing changed`.

## Palette and glyphs

Colors mean one thing each: green is done, yellow needs attention (manual, admin), red failed, cyan is a command or action to take, dim is detail. Bold marks headings. No other colors.

| Meaning | Unicode | ASCII |
| --- | --- | --- |
| done | `✓` | `+` |
| failed | `✗` | `x` |
| needs you | `!` | `!` |
| earlier run | `↻` | `=` |
| output line | `│` | `\|` |
| spinner | `⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏` | `-\|/` |

Unicode is used when the locale says UTF-8 (`LC_ALL`, `LC_CTYPE`, `LANG`) on Unix, and in Windows Terminal and other modern hosts on Windows (`WT_SESSION`, `TERM_PROGRAM`). Otherwise ASCII.

## Building blocks

- `internal/term` gains `Width(f)` (the console width, or 0 when unknown), `Unicode()` and a glyph set. Width uses `TIOCGWINSZ` on Linux and macOS, `GetConsoleScreenBufferInfo` on Windows, and falls back to `COLUMNS`, then 80. No dependencies are added.
- The live view takes a clock and a width, so tests drive it with fake time and replay its output through a small terminal model to check what is on screen at the end, with no leftovers.
- The plain and live views both take the engine's events and the executor's output callback, the same ones the stream uses.

## Not in this phase

The `scan` and `doctor` views, interactive item selection, and the version change column. The GUI is untouched.
