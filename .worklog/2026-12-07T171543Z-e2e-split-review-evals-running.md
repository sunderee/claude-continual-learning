**Their words:**

No new message since the last entry.

**What I did:**

- #103's macOS job passed. I cancelled master's run, which could not pass because GitHub had refused its Ubuntu jobs for billing, so the runner stayed quiet. It can be re-run later.
- I ran the split ledger scenarios with a real Claude. The program's part passed 3 of 3, and Claude's part 3 of 3. In one run Claude again went straight to remember. With a deliberate break, the hook letting edits of LEARNINGS.md through, both failed 0 of 3. I removed the folders the driver kept from that break.
- I pushed the branch (no PR yet, so no CI) and ran the code-review skill. Its reviewer raised four points:
  - The split had moved the check of the plugin's refusal into the part that needs only 2 of 3. I agree and fixed it.
  - The ledger check could miss text a shell command added. A probe showed that a line added at the end already fails the parse, but a line in the intro passed. The strict part now requires the whole file to render back the same with no intro.
  - The split costs three more sessions per suite run. I kept it, as A2.4 does, and will say so in the PR.
  - A comment said "measures". I reworded it.
- Two one-session probes of Claude Code 2.1.336 showed that an edit whose old text the file does not hold fails before the hook sees it. So the strict part asks that at least one tried edit was refused, not every one.
- I started the evals on the release branch in the background.

**Files changed:**

- solution/e2e/protect_test.go (branch fix/e2e-protect-split, pushed; the latest commit is local)

**Where it stands:**

Not finished. When the evals end, I'll re-run the fixed scenarios and a second break, then open the PR. CI still needs the owner: GitHub isn't starting the Ubuntu jobs because of billing.
