**Their words:**

No new message since the last entry.

**What I did:**

- #105 passed all four checks, and I merged it. GitHub closed #68 and #50 with it.
- I moved the local checkout to master, fast-forwarded it and deleted the merged branch. No pull request is open, and no extra worktree is left.
- I read the open hand-in issues:
  - #52 is done when `./check` shows no FAIL and no unread warning. Its two warnings both come from the uncommitted entry of 13:24 UTC, which holds the test path `/home/sam` and waits for the owner. The rules don't let me change that entry.
  - #49 needs someone else to install the plugin from the README alone.

**Files changed:**

- none (PR #105 merged)

**Where it stands:**

Release done: v1.0.0 is published and checked, and a newcomer's install works. Waiting for the owner on three things:
- whether to commit the held entry as it is, which would leave a warning that has been read and settle #52;
- whether to remove the self-hosted path from the CI workflow;
- the video (#51) and a person's README install (#49).
