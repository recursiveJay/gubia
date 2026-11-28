# Phase 2: cut prompt and engine marking

Starts after the phase 1 merge, with its own plan and worktree.

## Goal

The agent sees the work up to the active subtask. The engine marks it.

## References

- [ref/prompt-cut.md](ref/prompt-cut.md): format rules, cut, contract,
  `gubia prompt`.
- [ref/marking.md](ref/marking.md): token, marking, control point, exit codes.
- [ref/skills.md](ref/skills.md): changes to skills and scripts.

## Order

1. Pure parser and composer package, with table tests.
2. `gubia prompt <plan>`.
3. Activate the cut prompt.
4. Engine marking, with the skill changes in the same change.
5. A `just` recipe that installs the binary and syncs the skills together.
6. Update `vault/spec/`, `vault/skills/` mirrors and `README.md`.

## Minimum tests

- No pending subtask title after the active one appears in the prompt.
- A checkbox inside a code block is ignored.
- The indented detail of an active `[judge]` is complete in the prompt.
- An exhausted task file with a pending entry never leaks the whole plan.
- A token in prose or in the contract does not count.
- A plan edited during an iteration never gets the wrong line marked.
- Each format error exits 2 with file and line.
- Running each helper script twice keeps the plan valid and the `[x]` marks.

## Compatibility

None. A half-done plan continues if it meets the strict format; otherwise exit 2
and fix it by hand. Install engine and skills together; there is no version check.

Existing plans may fail the strict format: for example indented checkboxes, a
tag bullet without a checkbox, or an entry marked `[x]` over pending subtasks.

## Done when

- The minimum tests and `just test` pass.
- `gubia prompt` prints exactly what `run` would send.
- Skills, mirrors and specs describe the new behaviour.

## Open points

- Fence closing: proposal, follow CommonMark (same character, at least the
  opening length). An unclosed fence is an error.
- `gubia prompt` on a plan with no checkboxes but with other format errors:
  proposal, errors win.
- Final contract text and file separators in the composed prompt.
- A list item that starts with a tag in backticks and has no checkbox is an
  error. No case exists in the plans reviewed; the contract and scaffold warn.
- A legacy judge tag from older plans is not in the tag list. It passes
  validation, so a token could mark that subtask. No support is planned.
