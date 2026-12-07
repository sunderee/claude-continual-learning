**Their words:**

No new message since the last entry.

**What I did:**

- #103 passed all four checks on GitHub's runners, and I merged it. I removed its worktree and local branch, and updated local master.
- On #104, `./check` and the Ubuntu job passed. The macOS job never got a machine: GitHub cancelled it after 15 minutes ("not acquired by Runner of type hosted even after multiple attempts", with a notice about macOS arm64 capacity). I re-ran the failed job.

**Files changed:**

- none (PR #103 merged)

**Where it stands:**

Not finished. I'm waiting for #104's macOS job. After #104 merges, I'll bring master into the release branch, merge #102 when its checks pass, and tag v1.0.0.
