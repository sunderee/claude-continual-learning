**Their words:**

No new message since the last entry.

**What I did:**

- #98 (#54): I added a test that a guarded path rule a hook gives gets no "last used" count, and checked it with a deliberate break. I also corrected the comment on why guarded rules are not counted. I committed and pushed the review fixes and updated the PR description with what the review found, what I fixed and what I left.
- Locally, all tests passed. Lint failed at first because I had put an older golangci-lint ahead of Homebrew's on the PATH. With the plain PATH, lint passed.
- #94's macOS job failed on a timing test: the launcher's cached path took 52 and 77 ms against 50 ms, while I was running tests on the same machine. I re-ran the job, and its tests passed.
- I opened #99 to make that test sturdier. It now runs on its own and gets the 50 ms bound in the quiet pass, and 500 ms under the race detector. The code-review skill's reviewer found two points: the test did not check that it timed the cached path, and my reasoning about parallel tests was wrong. I fixed both, checked the new checks with three deliberate breaks, and lint passes.
- #98's ubuntu job failed once on GitHub's runner: splitting a 1 MiB line took 281 ms against 250 ms (50 to 70 ms here). I re-ran it.
- #51: on a local branch, not pushed yet, I drafted the demo project's setup script and the video script, nine scenes in three minutes. The setup runs under dash, and `doctor` lists the October rule as unused, as the last scene needs.
- I drafted the release PR's description and propose version 1.0.0.
- I left the uncommitted earlier entry that holds an example path alone; it needs the owner's decision.

**Files changed:**

- solution/cmd/continual-learning/usage_test.go, solution/internal/instr/unused.go, solution/cmd/continual-learning/deliver.go, solution/cmd/continual-learning/handlers.go, solution/internal/state/state.go, solution/internal/tools/catalog.go, solution/internal/tools/recall.go, solution/internal/tools/usage_test.go, docs/technical-spec.md (PR #98)
- solution/launcher_test.go, solution/budget_test.go, solution/budget_race_test.go (PR #99)
- demo/setup.sh, demo/README.md (local branch m8/demo)

**Where it stands:**

Not finished. I'm waiting for CI on #94, #98 and #99, which share one macOS runner. Then I merge #94, bring master and the README lines into #98, merge #98 and #99, and cut the release.
