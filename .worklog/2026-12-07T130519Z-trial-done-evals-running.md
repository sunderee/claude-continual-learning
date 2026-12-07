# The trial is done; the eval suite is running

## Their words

No new message since the last entry.

## What I did

- `master`'s CI run passed after the merge of #90, and I stopped the local runner.
- For #47, I ran the trial on a fresh project. I loaded the plugin from a fresh clone, with the flags `./try-plugin` uses. The project was a small pnpm app I made up, with commits by two invented people. I ran 17 headless sessions with the default model, plus the plugin's terminal commands. The plugin data folder started empty: the release is a 404 while the repository is private, so the program was built from source, and the tool server connected after 4.4 seconds.
- All six jobs worked. Decisions, rules and lessons were recorded with who and why. A rule ended when its branch was merged. A stale line in `CLAUDE.md` was found and replaced, not duplicated. A rule for `src/api` reached Claude only there. A failed `npm test` became a lesson. A new decision replaced an old one. A rule was blocked when the person said it kept being broken, and Claude would not lift the block, even with every permission bypassed. Claude also kept a made-up token out of the ledger.
- I posted the notes on #47, and opened #91, #92 and #93 for three things the README must explain: how a rule gets a guard, why Claude Code asks before writing `.claude/rules/`, and where to run the person's commands.
- I removed the plugin data folder the trial left in the user's Claude config.
- For #48, on a new branch, I wrote eight eval cases for `claude plugin eval`, at least one per job, each with a seed script that builds its project. I also added `make evals`.
  - A first probe showed that the plugin's hooks and its real tool server run inside the eval.
  - A seeded rule about a branch never ends, because the plugin never saw the branch's own commit. That is how the spec defines it, so that case ends on a date instead.
  - One pass on Sonnet scored every case 1.0 with the plugin. The mean gain over the run without it was +0.73. One case scored the same without the plugin, so I made its fixture stop giving the answer away.
- The full run, 8 cases, 3 runs each, with and without the plugin, is going now.

## Files changed

- `solution/evals/` (eight cases and a `.gitignore`), `solution/Makefile` (the `evals` target), on the branch `m8/evals`, not committed yet
- This entry

## Where it stands

Not finished: waiting for the full eval run, then the pull request for #48, then the README.
