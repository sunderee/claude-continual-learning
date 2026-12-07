**Their words:**

No new message since the last entry.

**What I did:**

- #104's re-run got a macOS machine and passed all four checks, and I merged it. I removed its worktree and local branch.
- I merged master into the release branch. That brought in #101 (the demo), #103 and #104. In `solution/` they change only test files. `TAG=v1.0.0 make release-verify` rebuilt the four binaries, and they still match `checksums.txt`.
- My first commit of the log entries failed: zsh read the list in a variable as one path, so nothing was committed or pushed. I redid it with an array, committed five entries (not the one waiting for the owner) and pushed.
- `make -C solution build test lint` passes on the merged branch. `./check` has no FAIL; its two warnings are about the held entry.
- I updated #102's description: the billing note is gone, and it records the master merge, the checks after it, and that #68 now follows the tag.
- I read #68, so the download trial can start right after the release.

**Files changed:**

- five .worklog entries, and the merge of master (PR #102)

**Where it stands:**

Not finished. I'm waiting for #102's CI. Then I merge it, tag v1.0.0, check the published files, and run the #68 trial.
