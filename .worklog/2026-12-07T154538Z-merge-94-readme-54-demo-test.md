**Their words:**

No new message since the last entry.

**What I did:**

- #94 passed all four checks after the re-run, and I merged it with a merge commit. Then I fast-forwarded the local master.
- #98's ubuntu job failed again, this time on a different timing test: 9,000 distinct commands took 329 ms against 250 ms on GitHub's runner. Here, master and #98 both take 130 to 145 ms on that case, and #98's change doesn't run on that path. So it's the runner, not the change.
- I merged master into #98's branch and added three things to the README: the audit finding learnings that never come up (as an extension beyond the six jobs), what the local state now counts, and that the counts are per machine. I pushed it; CI is running.
- For #99, I re-ran the `until` timing test on a quiet machine: 77 to 109 ms against 250 ms. All its tests and lint pass.
- For #51, I wrote a test for the demo setup script. It runs under dash and bash, in a folder whose name starts with a dash and holds a space and a quote, on a git setup that signs every commit with a failing program and refuses every commit with a hook. The test failed until I made the script skip signing and hooks. Twelve deliberate breaks of the script, each applied alone, were all caught. The test needs #98's code, so I ran it with temporary copies in #98's worktree and removed them afterwards. The demo branch is local and not pushed.

**Files changed:**

- README.md (PR #98)
- demo/setup.sh, solution/demo_test.go (local branch m8/demo)

**Where it stands:**

Not finished. I'm waiting for CI on #99 and #98. Next: merge #99 and #98, push the demo branch and open its PR, then cut the release.
