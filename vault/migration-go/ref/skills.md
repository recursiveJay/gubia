# Skill and script changes (phase 2)

`skills/` and `vault/skills/` change together; mirrors are condensed, never copied.

## judge

- Read the whole task file from disk: the prompt is cut.
- Insert before the `[judge]`, except `[effort medium]`, which goes right after.
  Do not queue it if one is already pending.
- Block of a `[judge]`: its Scope plus its fixes. Block of a `[judge regression]`:
  only its fixes. A fix is a `[regression fix]` or the subtask `unblock` inserts,
  between the previous checkpoint (`[judge]` or `[judge regression]`) and this one.
  It belongs to the Scope without editing it.
- N = highest N in the block + 1, written on the affected lines whether or not they
  are unchecked. Suffix format in [marking.md](marking.md).
- With 5 <= N < 10 and no `[judge unblock]` for this checkpoint (pending or `[x]`):
  annotate, do not uncheck, insert one.
- Otherwise uncheck: only the last fix if there are fixes, else the affected
  implementation subtasks. With N >= 10 also create `stop.md`.
- N never resets: after removing `stop.md`, delete the block's suffixes.
- No token on a fail or when it cannot assess.
- Rewrite the rule at `judge.md:112-114`: an `[x]` no longer proves a token.

## unblock

- Read the whole task file from disk.
- Both actions: mark its own checkbox, then print the token. If the action is not
  completed, do neither.
- Action A never unchecks. Insert the fix right after `[judge unblock]`; it covers
  the repair and the implementation defects `unblock` verified. It may correct the
  `[judge]`; the fix does not edit it.
- A writes the full diagnosis to a sibling `NN-diagnosis-<slug>.md`, with the
  current criterion and evidence. Under the fix: at most 3 indented summary lines,
  which order reading the diagnosis first, plus its path. No code fences, headings
  or checkboxes; no link in the title. Replaces the `## Loop diagnosis` heading.
  Update the "edits only the task file" limit (`unblock.md:69-73`).
- Action B writes no file and no fix. It unchecks the block's subtasks with the
  highest N (all implementation ones if none has a suffix), at least one, keeps the
  suffixes, and may add up to 3 indented lines under each, same limits.
- "Stop the loop" becomes "end the iteration".

## scribe

- Mark `[scribe]` as the last step, after commit and consolidate (both sections of
  `review.md`).
- The plan subagent follows the diagnosis path.
- `[environment setup]` (`review.md:55`) becomes `[environment preparation]`.
- The mirror says it only writes under `vault/knowledge/`: fix it.

## Other skills

- `instrument` and the phase 0 Cleanup step read whole files from disk.
- `effort.md` (lines 21 and 32): stop marking; "do not mark" becomes "do not print
  the token".
- `scaffold_task.md`, `scaffold_plan.md`: no checkbox sublists; warn that a list
  item starting with a tag needs a checkbox.
- `run.md` and `gubia/SKILL.md`: exit 4, new stop reasons, engine marking.

## Scripts (stay in bash)

- `bootstrap-phase0.sh`: remove the "mark `[x]`" text; one `00` entry that replaces
  the placeholder; keep its state; do not overwrite an existing `00.md`; accept
  `[X]`.
- `effort-plan.sh`: ignore fenced blocks; accept `[X]`.
- `effort-expand-00.sh`: keep its `[x]` marks.
- Add repeat-run tests.

## Tests

`tests/fixtures/repo-minimal/fake-cli.sh` marks, propagates and writes `stop.md`:
adapt it.
