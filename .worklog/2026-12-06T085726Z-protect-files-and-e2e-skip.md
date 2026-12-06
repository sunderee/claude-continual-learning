# Protected files (#19, #72) and the e2e skip list (#79)

## Their words

Nice work! Regarding decisions you've left for me: 1. Should email be refused in every field: I agree, new issue to refuse it everywhere, and then we can simply solve that with a solid regular expression (I'm pretty sure that Node packages class-validator or maybe even Zod contain a good regular expression we can use). 2. I'm OK with the user.name decision. 3. I agree with you. Otherwise, the PR has been reviewed, approved, and merged. Please continue.

## What I did

- I opened #78: refuse email addresses in every field, with a well-tested regular expression. I added the `user.name` decision to the spec's known limits.
- I finished #19 and #72 on `hooks/protect-files`: the `PreToolUse` hook refuses changes to `LEARNINGS.md` and the state folder, with Edit, Write or the shell. It also puts changes to instruction files through the secret check. I opened PR #81.
- The whole e2e suite failed, though each scenario passed alone. The scenario whose program cannot run made Claude Code list the plugin's tool server in `~/.claude/mcp-needs-auth-cache.json`, and later sessions skipped the server for 15 minutes. The spec said logged-in runs did not do this. I opened #79 and fixed it in PR #80, from `master`: the driver now removes only that entry, before each session and after the suite. I corrected the spec there too.
- In #80, 8 deliberate breaks of the new code were all caught. Without the final removal, the entry was left behind. The full suite then passed on that branch, and also on a local throwaway merge of both branches (10 of 10 scenarios), which I deleted afterwards.
- CI on Linux failed #81 twice on timing. It showed that a line of 1.5 million words took 771 ms there. Past the hook's second the hook gives no answer, so the command would run unchecked. I made Split stop at 100,000 words and protect refuse such a line as too long. I also checked the nested-script budget by size instead of time, sized two timing cases to the 1 MiB their budget names, and ran the timing tests one package at a time.
- 13 of 14 deliberate breaks of those changes are now caught. The last changes nothing.
- One lint run first failed because I had put an old golangci-lint first on the PATH. Once, a format error got pushed because my command chain hid make's exit code. I fixed it in a new commit.
- The four protection scenarios passed 3/3 again on the final commit. CI is green on #80 and #81.
- I updated my own notes on running nested Claude sessions with the skip-list finding.

## Files changed

- PR #80: `docs/technical-spec.md`, `solution/e2e/authcache.go`, `solution/e2e/authcache_test.go`, `solution/e2e/driver_test.go`
- PR #81: `docs/technical-spec.md`, `solution/Makefile`, `solution/writers_test.go`, `solution/cmd/continual-learning/handlers.go`, `solution/cmd/continual-learning/hook_test.go`, `solution/e2e/driver_test.go`, `solution/e2e/protect_test.go`, `solution/internal/protect/` (10 files), `solution/internal/shellcmd/` (5 files), `solution/internal/tools/catalog.go`, `solution/internal/tools/catalog_test.go`
- This entry

## Where it stands

Waiting for the owner to review PR #80 and PR #81. Their CI is green. #78 (emails in every field) is next, as its own PR.
