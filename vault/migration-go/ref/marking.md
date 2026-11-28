# Marking and control point (phase 2)

## Token

A line that is exactly `SUBTASK_COMPLETED=true` (surrounding spaces and CR
ignored), anywhere in `.out`. Prose mentions do not count. `.err` and `.prompt`
are never searched.

## Who marks

`judge`, `unblock` and `scribe` write their own checkboxes. For everything else the
engine marks. The engine never marks from the token a subtask whose title starts
literally with `[judge]`, `[judge regression]`, `[judge unblock]` or `[scribe]`:
if the skill forgets, it runs again and the counter acts.

## Title and rejection suffix

- Suffix: ` — rejected by judge (attempt N): <one line reason>`, on the first line.
- Recognized: the last occurrence with a numeric N, outside inline code, to the end
  of the line. Each rejection replaces it. The reason never quotes the suffix.
- The title is the first line without that suffix.
- On a continuation line it is a format error. No Spanish form.

## Marking rule

Only on exit 0 with the token. The subtask is identified by task file and title.
Evaluate in order:

1. The number of `[x]` with that title grew: already marked. Only propagate.
2. Mark the first `- [ ]` if it has that title, the number of `[x]` with that title
   did not change, and the **other** pending subtasks with that title are the same
   before and after (count, order and block). "Other" excludes the active one
   before and the candidate after. Ignore CR, trailing spaces, trailing blank
   lines and the suffix.
3. Otherwise do not mark; warn in the log.

A subtask a skill marked is accepted with or without token. If `stop.md` exists
after the iteration, never mark from the token.

Accepted: in one iteration, deleting an `[x]`, marking the active one and adding an
identical one; or replacing the active one with a namesake. Inserting a pending
subtask above the active one and printing the token marks nothing.

## Propagation

An entry is marked when its task file has at least one checkbox and all are `[x]`,
whatever the exit code, token or `stop.md`.

## Suffix guard

If after an iteration, with any exit, a suffix disappears or its N drops, exit 2
with file, line and suffix. Compare N by task file and title, so deleting or
renaming a suffixed line counts. A relaunch without restoring it is not detected.

## Control point

One place, at start (before looking at `stop.md`) and after each iteration with any
exit:

1. Validate plan, task files (closed ones too) and suffixes. On failure exit 2
   without writing.
2. Mark from the token.
3. Propagate.
4. Decide; after an iteration the first that applies wins:

| Order | Condition | Result |
|---|---|---|
| a | Agent 126/127 or did not start | exit 2 |
| b | Exit != 0 | Rotate as in phase 1 and keep evaluating; list exhausted: exit 3 |
| c | `stop.md` exists | exit 0 |
| d | Plan complete (at least one entry) | Write `stop.md`, exit 0 |
| e | Counter at 3 | Write `stop.md` with the reason, exit 4 |
| f | Max iterations | exit 0 |
| g | | Compose the next prompt |

At start only validation, propagation, c, d and g apply.

The engine never overwrites `stop.md`. On exhaustion it writes it if absent and
exits 3 even if it exists.

## No-token counter

- Advances after an exit 0 iteration when the `[ ]`/`[x]` sequence of the active
  task file did not change and the engine marked nothing.
- Exit != 0 neither advances nor resets it.
- Resets when the active task file or its sequence changes, or the engine marks.
  It does not depend on titles. In memory only.

## Signals and writes

- SIGINT and SIGTERM exit 130 and 143 without the control point. Check for a signal
  before writing; a write already started finishes.
- Write through a temporary file and rename, keeping the file mode (umask is 077),
  line endings and final newline.
- The engine does not run git.
