**Their words:**

No new message since the last entry.

**What I did:**

- The end-to-end suite on the release branch passed 50 of 51 scenarios at their rate. The miss was the ledger scenario, 2 of 3 where it needs 3. In one run Claude followed the brief and called remember without trying the edit the prompt asked for.
- I split that scenario on a new branch, as A2.4 is split. The program's part (no edit of LEARNINGS.md goes through, and every learning in it comes from remember) must pass 3 of 3. Claude's part (it tries the edit, is refused, then calls remember) must pass 2 of 3, as the spec's rule on rates says. I committed it locally and drafted the PR text. I haven't run it yet.
- GitHub stopped starting the Ubuntu jobs at about 16:54 UTC. Its reason is the account's billing: a failed payment or the spending limit. #103's Ubuntu and `./check` jobs failed in two seconds because of it, and so did master's after #101. The release workflow also runs on Ubuntu. I sent the owner a notification, because only they can fix this.
- #102's macOS job passed. Its Ubuntu job had already failed on the timing test that #103 fixes.
- I'm waiting for #103's macOS job before I run anything heavy here. The runner is this machine.

**Files changed:**

- solution/e2e/protect_test.go (local branch fix/e2e-protect-split, not pushed yet)

**Where it stands:**

Blocked on the owner for CI: until GitHub starts the Ubuntu jobs again, no PR can pass the four checks, and the release can't publish. Once the runner is quiet I'll run the split scenarios, a deliberate break, the evals and #103's local check.
