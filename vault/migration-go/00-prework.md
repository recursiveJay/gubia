# Prework

Manual steps. They touch `$HOME` and the user's shell, so no loop iteration runs
them. Run them from the main checkout unless a step says otherwise.

1. Review `vault/migration-go/`.
2. Create the phase 1 worktree and branch:
   `git worktree add ../gubia-go-port -b migration-go/phase-1`
3. Move the briefs to that branch (worktrees share the stash) and commit them
   there. Nothing is public until the branch is pushed.

   ```bash
   git stash push -u -- vault/migration-go vault/todo/post-go-migration.md vault/TODO.md
   cd ../gubia-go-port && git stash pop
   git add vault/migration-go vault/todo/post-go-migration.md vault/TODO.md
   git commit -m "docs(vault): add Go migration briefs"
   ```

   An older stash (`pre-migration-go`: `init.md` and the superseded sketch) stays
   untouched: do not pop it.
4. In the main checkout, replace the engine symlink with a copy, so a merge cannot
   change the engine in use:
   `cp --remove-destination "$PWD/gubia" ~/.local/bin/gubia`
5. In the worktree, get the bats submodule: `git submodule update --init`
6. In the worktree, record the baseline: `env -u GUBIA_AGENTS_SH just test` (147
   pass on 2026-11-25) and `scripts/lint-gubia.sh`. The run tests need a user
   systemd session bus; without it 23 fail.
7. In the worktree, create the plan from [01-port.md](01-port.md) with
   `/gubia init` and `/gubia phase0`.
8. Launch with the installed bash catalog, so the loop does not depend on the
   catalog it is changing. In the shell, before starting the session that runs
   `/gubia run` (an `export` made inside an agent session may not persist):
   `export GUBIA_AGENTS_SH="$HOME/.config/gubia/agents.sh"`

## Done when

- The briefs are committed on the phase 1 branch.
- `~/.local/bin/gubia` is a regular file.
- The worktree exists, its tests pass and it has a phase 1 plan.
