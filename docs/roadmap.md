# Claude Continual Learning: development roadmap

Draft 1, 4 December 2026. The work is tracked as GitHub issues grouped into the milestones below. This file explains the order and what each milestone must prove. The issues themselves are the task list, so nothing is repeated here.

The hand-in deadline is Wednesday 9 December 2026, 09:00 CET.

## How the work is ordered

All six jobs are scored, so the plan reaches a thin version of each job before deepening any. A milestone is finished when its scenarios from the [product specification](product-spec.md) pass end to end with a real Claude, and no earlier.

Each job milestone starts with its end-to-end tests. They fail first and pass last.

The jobs are not built in their numbered order. Scope (job 3) comes before endings (job 2), because the standard example of a rule that ends is scoped to a folder. Guards (job 6) come before lessons (job 4), because a lesson is delivered through the guard's stop-once reminder. Clean instructions (job 5) come last among the six: a first, simple duplicate check ships with the ledger, and the audit needs everything else in place.

## Milestones

### M0 Foundations

A plugin that installs, starts and does nothing wrong. The Go module, CI, reproducible builds, the launcher that fetches the binary from GitHub Releases, the release workflow, the hook dispatcher that fails open, the tool server skeleton, recorded hook payloads as fixtures, and the end-to-end test driver.

Done when a clean clone, loaded with `./try-plugin`, downloads the released binary, injects a marker at session start, and the end-to-end driver sees it.

### M1 Ledger and secrets

The file format with its parser and renderer, the store with locking and atomic writes, provenance from git, the local state folder, the secret check with its adversarial corpus, and the refusal of direct edits to the ledger.

Done when every write path in the program goes through the secret check, and the fuzz targets for the parser and the check run clean.

### M2 Job 1: remember and recall

The `remember` and `recall` tools, the session-start brief, the nudge on prompts and the backstop at `Stop`.

Done when scenarios A1.1 to A1.5 pass.

### M3 Job 3: scope

Path, command and task scopes, shell command analysis, and delivery of scoped learnings at the right moment only.

Done when scenarios A3.1 to A3.5 pass.

### M4 Job 2: endings and staleness

End conditions and their evaluators, automatic ending, the `end` tool, and staleness checks for learnings and for instruction files.

Done when scenarios A2.1 to A2.7 pass.

### M5 Job 6: guards

The reminder, breach and block ladder, the `guard` tool, the commands only the person can run, and the adversarial corpus of command variants and tamper attempts.

Done when scenarios A6.1 to A6.6 pass.

### M6 Job 4: lessons from failures

Failure tracking, lesson capture at `Stop`, and delivery of a lesson before the known-bad command.

Done when scenarios A4.1 to A4.4 pass.

### M7 Job 5: clean instructions

Supersede instead of add, promotion of permanent learnings into native instruction files, the audit, and the line budget.

Done when scenarios A5.1 to A5.5 pass.

### M8 Hand-in

A trial on a fresh project, the README that replaces the challenge brief, the final release cut from the head of the default branch, the eval suite with its with-and-without numbers, the demo video, and the repository checks the challenge asks for.

Done when `./check` prints no FAIL, the repository is public, and a stranger can install the plugin from the README alone.

### M9 Extensions

The three extensions from the product specification. Built only after M8 is safe.

## Dependencies between milestones

```
M0 ── M1 ── M2 ── M3 ── M4
                   └──── M5 ── M6
             M2 ─────────────── M7 (needs M3 and M4 for the audit)
M2 … M7 ── M8 ── M9
```

## Risks

| Risk | What we do about it |
|---|---|
| The first-run download fails on the judge's machine | Build-from-source fallback, a clear inactive message, and a trial from a clean clone in M0 and again in M8 |
| Claude does not record a remark made in passing | The brief names the tools, the prompt nudge and the `Stop` backstop catch misses, and the end-to-end tests repeat each scenario to measure it |
| A secret reaches the ledger | Rejection in code on every write path, an adversarial corpus, fuzzing |
| Time runs out before all six jobs work | Thin version of every job first; M9 and the deeper parts of M7 are the first to be cut |
| A Claude Code update changes hook behaviour | Recorded payloads are stored with the version they came from; the contract tests show what moved |
