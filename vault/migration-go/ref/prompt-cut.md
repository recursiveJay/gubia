# Format rules, cut and prompt (phase 2)

## Checkboxes

Outside fenced code blocks (```` ``` ```` or `~~~`, any indentation), in `plan.md`
and task files, the only valid checkbox is `- [ ] `, `- [x] ` or `- [X] ` at
column 0. There are no checkbox sublists: contract, scaffold, `judge` and
`unblock` forbid them.

## Tags

Closed list: `[judge]`, `[judge regression]`, `[judge unblock]`, `[scribe]`,
`[effort low|medium|high]`, `[create evidence]`, `[environment preparation]`,
`[regression fix]`.

A tag is recognized only at the start of a list item, after removing Markdown
formatting (`*`, `_`, `~`, backticks, `\`), ignoring case, and when not followed
by `(` or `[`.

## Entries and links

- An entry is `- [ ] [text](path)` (or `[x]`, `[X]`): the task file link comes
  right after the checkbox, on the first line.
- The rest of that line holds no other link or image outside inline code. Links on
  other lines are ignored.
- The path is relative, ends in `.md`, has no `..`, spaces, `#`, `?`, `%`, `<`,
  `>`, `(`, `)`, and is not decoded. The `](<path>)` form is not accepted.
- The target exists, is a regular file, stays inside the plan directory after
  symlinks are resolved, and is not `plan.md` or `stop.md`.

## Format errors (exit 2, file and line)

The whole plan is validated, including pending and closed task files. All errors
are listed.

- A list item (`-`, `*`, `+`, `1.`), at any indentation, that starts with brackets
  that are empty or whose content without spaces is `x`, `X`, `-`, `~` or `/`,
  followed by a space or end of line, and is not a valid checkbox. So `- []byte`
  and links are not errors.
- A valid checkbox glued to its text.
- A tag without a checkbox.
- A checkbox title with any other `[judge ...]` variant, or with a tag that
  matches only after the formatting is removed or case ignored.
- A plan with no entries; a task file with no checkbox.
- Any broken link rule above; two entries that resolve to the same file (report
  both lines).
- An entry marked `[x]` whose task file has pending subtasks.
- An unclosed code fence.
- A rejection suffix on a continuation line (see `marking.md`).

## Cut

The active entry is the first `- [ ]` in `plan.md`; the active subtask is the
first `- [ ]` in its task file. In each of those two files, show everything up to
the line before the **second** `- [ ]`.

```
- [x] subtask N
- [ ] subtask N+1      <- active
--- cut: the agent gets everything above
- [ ] subtask N+2
```

- `[x]` items after the active one stay visible (a judge can uncheck an earlier
  subtask). So do headings and prose before the cut.
- If the active item is the last pending one, the file is shown to its end.
- Cut by line number on the original file. Never rewrite or regenerate Markdown.
- Closed task files are validated but not added to the prompt.
- Never send the whole plan as a fallback.

## Composed prompt

Contract, then `Active subtask: <path>:<line>: <title>`, then the cut `plan.md`,
then the cut task file. Paths are relative to `GUBIA_ROOT`; no absolute paths.

## Contract

- The plan lists task files; each task file lists subtasks.
- Execute only the active subtask, then stop. Later content is omitted on purpose.
- Do not mark the active subtask unless the invoked skill says so, and do not edit
  its line.
- Print `SUBTASK_COMPLETED=true` alone on a line if you completed it, even if it is
  already marked. A judge does not print it on a fail or when it cannot assess.
- Work already done: write the evidence on an indented line under the subtask,
  print the token and stop. No chaining.
- A `[judge]` subtask is never skipped; if the skill is missing, stop.
- A subtask that adds subtasks adds them and does not execute them.
- No checkbox sublists.

Removed: locating the subtask, the chained "already done" exception, and
propagation by the agent. The contract text never has the token alone on a line.

## `gubia prompt <plan>`

Read-only: creates and writes nothing, `state.env` included.

| Case | Result |
|---|---|
| Normal | Prints exactly the prompt `run` would send |
| Format errors | Lists them, no prompt, exit 2 |
| Nothing pending | Prints `no pending subtasks`, exit 0 |
| Plan with no checkboxes | Prints the file as is, without contract, exit 0 (`run` exits 2) |
| A task file is complete but its entry is pending | Computes as if marked, warns on stderr |
