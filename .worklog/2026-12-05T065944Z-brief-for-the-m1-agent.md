# A brief for the agent that takes on M1

## Their words

Incredible work! I'd like to ask you for a prompt I can hand to another AI coding agent that will work on M1 issues. I'd really like that AI agent to work exactly how you did, because I found that style of work really good.

## What I did

- I reread my notes from earlier sessions on how they want work done. I read the seven M1 issues (#13 to #19) and their dependencies on GitHub, and the Makefile targets, so the brief names real commands.
- I wrote the brief from the rules they gave me and the way we worked in M0. It covers the project and the M1 issues with their dependencies, the steps of one piece of work from branch to stopping for review, the rules with no exceptions, how the work log was kept, asking and reporting, probing Claude Code, and this machine: the two `gh` logins, golangci-lint and the self-hosted runner. It doesn't decide the grouping into pull requests: the agent's first reply proposes one and waits for theirs.
- I checked two of its claims against the code: what the e2e driver's `childEnv` removes from the environment, and how `make fuzz` runs.
- I published it as a private page with a copy button: https://claude.ai/artifact/Hk7nY4aad4mhpxjg1wWuSt
- I found that the entry from my previous reply was already on master, in a commit they made themselves this morning (3e47feb), so this is the only entry left to commit.

## Files changed

- `.worklog/2026-12-05T065944Z-brief-for-the-m1-agent.md` (this entry, not committed: there is no work branch, and I don't push to `master`)

## Where it stands

Done: the brief is published. This entry waits uncommitted in the working copy, for them or for the first commit of the M1 agent's first branch, which the brief asks it to make.
