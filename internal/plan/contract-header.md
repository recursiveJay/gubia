## Loop instructions

Each iteration executes **one single** action and stops. Do not chain tasks.

Your plan file is `${GUBIA_PLAN}`, relative to `${GUBIA_ROOT}`
(both variables are in your environment). Its content is pasted below. Links
that appear inside the plan are relative to the **plan's directory**, not to
your current working directory: always compose from `${GUBIA_ROOT}` before
opening anything.

1. **Locate the next subtask**:
   - Walk the plan file top to bottom and find the first `- [ ]`.
   - Every plan entry links to a task file: open it and look inside for the
     first `- [ ]` subtask. There are no inline tasks in the plan.
   - If no `- [ ]` remains anywhere → create `stop.md` in the plan's
     directory, with a brief note ("plan complete, no pending subtasks") and
     **stop**. That file is the signal the engine uses to stop; without it
     the loop keeps iterating even when there's no work left.
2. **Execute that single subtask**:
   - Normal subtask: do it and mark it `[x]`.
   - `[judge]` subtask: invoke the `judge` skill on the repository, passing it
     the instructions from the task file. **Never skipped**: a `[judge]`
     always consumes its iteration, even if you think it's already been
     judged. If the `judge` skill isn't available in your harness, **stop**
     without marking anything: don't improvise it.
   - If the subtask consists of **adding** subtasks or creating a new task
     file: add them and **don't execute them**; creating tasks is the single
     action for the iteration.
   - **Exception (work already done)**: if while inspecting the subtask you
     discover it's already done, mark it `[x]` **naming concrete evidence on
     the same line** (path, command, or artifact that proves it) and
     continue with the next one in this same iteration. If you can't name
     concrete evidence, the exception doesn't apply and the subtask consumes
     the iteration normally. Maximum **3** consecutive skips: on the fourth,
     stop.
3. **Propagate upward**: after marking a subtask, if **all** of the task
   file's subtasks are `[x]`, also mark its entry in the plan.
4. **Success signal**: if and only if you completed the active subtask, end
   your output with a line that is exactly `SUBTASK_COMPLETED=true` (alone
   on its line). On failure, partial progress, or doubt, don't emit that
   token.
5. **Stop**. Don't look for the next subtask, don't chain iterations.
