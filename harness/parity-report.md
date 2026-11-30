# Parity report

The bash engine (`./gubia`, `agents.sh`) against the Go engine (`cmd/gubia`,
`agents.toml`). Temporary, as the rest of this directory.

`harness/run.sh` exits 0: 207 scenarios, none with an unexplained difference.

| Group | Scenarios | `match` | Listed fix | Catalog reference | Open point |
|---|---|---|---|---|---|
| cli | 48 | 38 | 4 | 2 | 4 |
| loop | 42 | 30 | 7 | 0 | 5 |
| rotation | 54 | 32 | 16 | 0 | 6 |
| invocation | 24 | 22 | 0 | 1 | 1 |
| process | 39 | 36 | 1 | 0 | 2 |
| Total | 207 | 158 | 28 | 3 | 18 |

## Listed fixes and their tests

The rows are those of the "Fix" table of
`vault/migration-go/ref/parity.md`, in its order. Every test is a Go test:

    GOTOOLCHAIN=local go test -count=1 -v -run '^TestFix' ./...

| Row (bash behaviour) | Tests | Scenarios that show it |
|---|---|---|
| `model_index` out of range crashes with exit 1 | `TestFixModelIndexRange`, `TestFixModelIndexRangeEmptyList` (`internal/engine`) | `rotation-index-out-of-range`, `rotation-index-out-of-range-then-failure`, `rotation-index-out-of-range-by-agent`, `rotation-index-not-octal`, `rotation-index-empty-list` |
| `effort set` followed by exit != 0 is overwritten by rotation | `TestFixEffortSetDuringFailure` (`internal/engine`) | `rotation-level-set-by-failed-agent`, `rotation-level-set-again-by-failed-agent`, `rotation-level-index-set-by-failed-agent`, `rotation-level-set-during-streak`, `rotation-corrupt-index-by-failed-agent`, `rotation-corrupt-level-by-failed-agent` |
| A failure while preparing an iteration is ignored | `TestFixPreparationFailure`, `TestFixPreparationFailureAfterStopCheck` (`internal/engine`) | `loop-plan-deleted-by-agent`, `loop-prompt-unwritable` |
| `effort set` from a subdirectory creates another `state.env` | `TestFixEffortSetFromSubdirectory`, `TestFixRunIgnoresInheritedRoot` (`cmd/gubia`) | `cli-effort-set-subdirectory` |
| An escaped child keeps the lock after the engine exits | `TestFixLockNotInherited` (`internal/engine`) | `loop-lock-escaped-child` |
| Non-numeric `loop_max_logs` crashes with exit 1; `0` deletes every log | `TestFixLoopMaxLogs` (`internal/state`), `TestFixLoopMaxLogsExitCode` (`cmd/gubia`), `TestFixLoopMaxLogsOnReload` (`internal/engine`) | `cli-effort-set-bad-loop-max-logs`, `loop-prune-limit-zero`, `loop-prune-limit-not-a-number`, `loop-prune-limit-negative-overflow`, `loop-prune-limit-broken-by-agent` |
| A state key missing on reload keeps the previous or environment value | `TestFixMissingStateKey` (`internal/state`), `TestFixMissingStateKeyExitCode` (`cmd/gubia`), `TestFixMissingStateKeyOnReload` (`internal/engine`) | `cli-effort-set-missing-key`, `cli-effort-set-missing-checked-key`, `rotation-corrupt-checked-key-missing`, `rotation-corrupt-unchecked-key-missing`, `rotation-corrupt-key-removed-by-agent`, `rotation-corrupt-index-removed-by-agent`, `rotation-corrupt-key-removed-by-failed-agent` |
| The agent starts with SIGINT and SIGQUIT ignored | `TestFixAgentDefaultSignals` (`internal/engine`) | `process-agent-default-sigint` |

## Open points with no scenario

These differences of the "Open points" of `vault/migration-go/01-port.md` are
recorded there, and no scenario meets them:

- an exported `CDPATH`;
- an exported `IFS`, `OPTIND`, `SHELLOPTS` or `BASHOPTS`, and the warning on an
  inherited `SHLVL` of 999 or more;
- a `model_index` that does not fit in 64 bits;
- the signals other than HUP, INT and TERM between two iterations, SIGPROF
  included.

## Result of each scenario

The output of `harness/run.sh`, as it is. The items in brackets are those that
differ.

```text
cli-help: match
cli-help-corrupt-state: match
cli-no-arguments: match
cli-unknown-subcommand: match
cli-state-env-override: match
cli-plan-missing-argument: match
cli-plan-errors: match
cli-plan-unresolvable: open point: diagnostics of the shell and its tools [stderr]
cli-plan-outside-root: match
cli-plan-spellings: match
cli-plan-alias: match
cli-run-without-catalog: match
cli-run-absent-catalog-variable: match
cli-run-installed-catalog: match
cli-max-iterations-invalid: match
cli-max-iterations-bounds: match
cli-max-iterations-default: match
cli-max-iterations-overflow: open point: diagnostics of the shell and its tools [stderr]
cli-effort-set-levels: match
cli-effort-set-surgical: match
cli-effort-set-usage: match
cli-effort-set-invalid-state: match
cli-effort-set-empty-fallback-list: match
cli-effort-set-subdirectory-without-root: match
cli-effort-set-root: match
cli-effort-set-subdirectory: listed fix: effort set from a subdirectory creates another state.env [state.env]
cli-effort-set-override-and-root: match
cli-effort-set-missing-key: listed fix: a state key missing on reload keeps the previous or environment value [exit stderr state.env]
cli-effort-set-missing-checked-key: listed fix: a state key missing on reload keeps the previous or environment value [stderr]
cli-effort-set-bad-loop-max-logs: listed fix: non-numeric loop_max_logs crashes, 0 deletes every log [exit stderr state.env]
cli-effort-set-symlinked-state: match
cli-effort-set-read-only-state: match
cli-effort-set-read-only-directory: open point: diagnostics of the shell and its tools [stderr]
cli-effort-set-unreadable-state: open point: diagnostics of the shell and its tools [stderr]
cli-config-validate-ok: match
cli-config-validate-fresh-repo: match
cli-config-validate-missing-skills: match
cli-config-validate-partial-skills: match
cli-config-validate-state: match
cli-config-validate-startup: match
cli-config-validate-state-override: match
cli-config-validate-missing-catalog: match
cli-config-validate-absent-catalog-variable: match
cli-config-validate-installed-catalog: match
cli-config-validate-unloadable-catalog: catalog reference: an unloadable catalog is worded after the catalog format [stderr]
cli-config-validate-undefined-model: catalog reference: config validate checks of the catalog [stderr]
cli-config-validate-home-spelling: match
cli-config-validate-empty-home: match
loop-stop-file-present: match
loop-stop-file-by-agent: match
loop-stop-file-on-last-iteration: match
loop-stop-file-nested-plan: match
loop-stop-file-kinds: match
loop-stop-file-before-state: match
loop-max-iterations-reached: match
loop-max-iterations-per-run: match
loop-max-iterations-default: match
loop-lock-busy: match
loop-lock-busy-with-stop-file: match
loop-lock-per-plan: match
loop-lock-held-by-running-loop: match
loop-lock-held-by-other-engine: match
loop-lock-escaped-child: listed fix: an escaped child keeps the lock after the engine exits [exit stderr logs prompts argv env stdin umask pgroup]
loop-lock-unusable: open point: diagnostics of the shell and its tools [stderr]
loop-unloadable-catalog: open point: a catalog with invalid content is loaded before the lock [stdout stderr]
loop-lock-busy-unloadable-catalog: open point: a catalog with invalid content is loaded before the lock [exit stderr]
loop-prune-keeps-latest: match
loop-prune-keeps-one: match
loop-prune-by-time: match
loop-prune-same-second: match
loop-prune-leaves-the-rest: match
loop-prune-limit-changed-by-agent: match
loop-prune-limit-quoted: match
loop-prune-limit-leading-zero: match
loop-prune-limit-overflow: match
loop-prune-limit-not-octal: open point: diagnostics of the shell and its tools [stderr]
loop-prune-limit-zero: listed fix: non-numeric loop_max_logs crashes, 0 deletes every log [exit stderr logs prompts argv env stdin umask pgroup]
loop-prune-limit-not-a-number: listed fix: non-numeric loop_max_logs crashes, 0 deletes every log [exit stderr logs prompts argv env stdin umask pgroup]
loop-prune-limit-negative-overflow: listed fix: non-numeric loop_max_logs crashes, 0 deletes every log [exit stderr logs prompts argv env stdin umask pgroup]
loop-prune-limit-broken-by-agent: listed fix: non-numeric loop_max_logs crashes, 0 deletes every log [exit stderr logs prompts argv env stdin umask pgroup]
loop-relaunch-after-stop: match
loop-relaunch-after-pruning: match
loop-relaunch-numbering: match
loop-relaunch-without-logs: match
loop-plan-changed-by-agent: match
loop-inherited-anchors: match
loop-logs-unusable: open point: diagnostics of the shell and its tools [stderr]
loop-plan-deleted-by-agent: listed fix: a failure while preparing an iteration is ignored [exit stderr logs prompts argv env stdin umask pgroup]
loop-plan-deleted-with-stop-file: match
loop-prompt-unwritable: listed fix: a failure while preparing an iteration is ignored [exit stderr state.env]
rotation-on-failure: match
rotation-each-level: match
rotation-exit-codes: match
rotation-across-runs: match
rotation-surgical-write: match
rotation-symlinked-state: match
rotation-read-only-state: match
rotation-state-override: match
rotation-index-leading-zero: match
rotation-index-octal: match
rotation-empty-index-by-agent: match
rotation-read-only-directory: open point: diagnostics of the shell and its tools [stderr]
rotation-level-changed-by-agent: match
rotation-level-set-again: match
rotation-level-set-again-then-failure: match
rotation-level-index-changed-by-agent: match
rotation-level-changed-between-runs: match
rotation-level-change-after-failure: match
rotation-level-other-keys-changed-by-agent: match
rotation-level-set-by-failed-agent: listed fix: effort set followed by exit != 0 is overwritten by rotation [stdout state.env argv env stdin]
rotation-level-set-again-by-failed-agent: listed fix: effort set followed by exit != 0 is overwritten by rotation [stdout state.env argv env]
rotation-level-index-set-by-failed-agent: listed fix: effort set followed by exit != 0 is overwritten by rotation [stdout state.env argv env stdin]
rotation-level-set-during-streak: listed fix: effort set followed by exit != 0 is overwritten by rotation [exit stdout stderr logs prompts stop.md argv env stdin umask pgroup]
rotation-exhaustion-low: match
rotation-exhaustion-medium: match
rotation-exhaustion-high: match
rotation-exhaustion-from-the-middle: match
rotation-exhaustion-after-success: match
rotation-exhaustion-on-last-iteration: match
rotation-exhaustion-below-maximum: match
rotation-exhaustion-single-model: match
rotation-exhaustion-stop-file-link: match
rotation-exhaustion-stop-file-unwritable: open point: diagnostics of the shell and its tools [stderr]
rotation-corrupt-at-start: match
rotation-corrupt-unchecked-values: match
rotation-corrupt-value-by-agent: match
rotation-corrupt-thinking-by-failed-agent: match
rotation-corrupt-index-removed-by-failed-agent: match
rotation-corrupt-state-deleted: open point: diagnostics of the shell and its tools [stderr]
rotation-corrupt-state-unreadable: open point: diagnostics of the shell and its tools [stderr]
rotation-corrupt-state-deleted-by-failed-agent: open point: diagnostics of the shell and its tools [stderr]
rotation-corrupt-state-unreadable-by-failed-agent: open point: diagnostics of the shell and its tools [stderr]
rotation-corrupt-checked-key-missing: listed fix: a state key missing on reload keeps the previous or environment value [stderr]
rotation-corrupt-unchecked-key-missing: listed fix: a state key missing on reload keeps the previous or environment value [exit stderr logs prompts argv env stdin umask pgroup]
rotation-corrupt-key-removed-by-agent: listed fix: a state key missing on reload keeps the previous or environment value [exit stderr logs prompts argv env stdin umask pgroup]
rotation-corrupt-index-removed-by-agent: listed fix: a state key missing on reload keeps the previous or environment value [exit stderr logs prompts argv env stdin umask pgroup]
rotation-corrupt-key-removed-by-failed-agent: listed fix: a state key missing on reload keeps the previous or environment value [exit stderr state.env logs prompts argv env stdin umask pgroup]
rotation-corrupt-index-by-failed-agent: listed fix: effort set followed by exit != 0 is overwritten by rotation [exit stderr state.env logs prompts argv env stdin umask pgroup]
rotation-corrupt-level-by-failed-agent: listed fix: effort set followed by exit != 0 is overwritten by rotation [state.env]
rotation-index-out-of-range: listed fix: model_index out of range crashes with exit 1 [exit stderr logs prompts argv env stdin umask pgroup]
rotation-index-out-of-range-then-failure: listed fix: model_index out of range crashes with exit 1 [exit stderr state.env logs prompts argv env stdin umask pgroup]
rotation-index-out-of-range-by-agent: listed fix: model_index out of range crashes with exit 1 [exit stderr logs prompts argv env stdin umask pgroup]
rotation-index-not-octal: listed fix: model_index out of range crashes with exit 1 [exit stderr logs prompts argv env stdin umask pgroup]
rotation-index-empty-list: listed fix: model_index out of range crashes with exit 1 [exit stderr]
invocation-codex-thinking-true: match
invocation-codex-thinking-false: match
invocation-claude-thinking-true: match
invocation-claude-thinking-false: match
invocation-omp-thinking-true: match
invocation-omp-thinking-false: match
invocation-devin-thinking-true: match
invocation-devin-thinking-false: match
invocation-prompt-bytes: match
invocation-engine-stdin: match
invocation-special-paths: match
invocation-literal-model: match
invocation-inherited-environment: match
invocation-inherited-empty-state-override: match
invocation-inherited-empty-catalog-override: catalog reference: file and variable names [env]
invocation-stdout-output: match
invocation-file-output-written: match
invocation-file-output-missing: match
invocation-file-output-contents: match
invocation-file-output-failed-agent: match
invocation-file-output-kinds: match
invocation-file-output-stdout-replaced: match
invocation-file-output-stale: match
invocation-file-output-unreadable: open point: diagnostics of the shell and its tools [stderr]
process-agent-exit-126: match
process-agent-exit-127: match
process-agent-exit-126-unwrapped: match
process-agent-exit-127-unwrapped: match
process-agent-exit-127-file-output: match
process-agent-exit-others: match
process-command-not-found: match
process-command-not-found-without-systemd-run: match
process-command-not-executable: match
process-command-is-directory: match
process-command-bad-interpreter: match
process-command-without-shebang: match
process-agent-signal-death: open point: diagnostics of the shell and its tools [stderr]
process-agent-signal-death-file-output: match
process-agent-default-sigint: listed fix: agent starts with default SIGINT and SIGQUIT [stdout state.env]
process-engine-sigint: match
process-engine-sigterm: match
process-engine-sighup: match
process-engine-sigusr1: match
process-engine-sigusr2: match
process-engine-sigalrm: match
process-engine-sigquit: match
process-engine-sigpipe-ignored: match
process-engine-started-ignoring-sighup: match
process-engine-started-ignoring-sigint: match
process-engine-started-ignoring-sigterm: open point: signals ignored at the start of the engine [exit stdout stderr logs prompts argv env stdin umask pgroup]
process-engine-signal-file-output: match
process-engine-signal-stubborn-group: match
process-engine-signal-during-shutdown: match
process-group-ends-at-sigterm: match
process-group-survives-sigterm: match
process-group-after-failed-agent: match
process-memory-limit: match
process-memory-limit-empty: match
process-memory-limit-reread: match
process-memory-limit-wrapper-fails: match
process-memory-limit-without-systemd-run: match
process-memory-limit-empty-without-systemd-run: match
process-memory-limit-systemd-run-not-executable: match
```
