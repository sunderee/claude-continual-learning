# The eval scores and the README

## Their words

No new message since the last entry.

## What I did

- The full eval run finished: 8 cases, 3 runs each, with and without the plugin, on Sonnet with Claude Code 2.1.336. With the plugin all 24 runs passed, a score of 1.00. Without it the score was 0.15, a mean gain of +0.85. The run took 161 seconds and cost $2.55.
- I wrote the README that replaces the challenge brief, for #49. I drew it from the specs, the trial on #47, the eval scores and issues #91 to #93. It covers what the plugin does job by job, how to install it, its one network call, what it writes where, the commands for the person, guards, secrets and limits.
- I checked three claims in it before committing.
  - The code says Claude's `end` tool refuses a blocked rule.
  - One more headless session in the trial project showed that "guard that rule" gives a reminding guard.
  - The product spec says Claude proposes trimming `CLAUDE.md` over 200 lines, not that the plugin keeps it short. I corrected that sentence, and three others that said more than the specs do.
- I removed the README exception from CI's `./check` step, so any FAIL or WARN now fails CI. I also described the eval suite in the technical spec's Testing section.
- I removed the plugin data folder that the extra session left in the user's Claude config.
- `make -C solution build test lint` passes, and `./check` passes the README.

## Files changed

- `README.md`, `.github/workflows/ci.yml`, `docs/technical-spec.md`, `solution/evals/`, `solution/Makefile`
- `.worklog/` (this entry and the three before it, not committed until now)

## Where it stands

Not finished: the pull request for #47, #48, #91, #92 and #93, with part of #49, goes up next. The other half of #49, someone else installing from the README, needs a person other than me.
