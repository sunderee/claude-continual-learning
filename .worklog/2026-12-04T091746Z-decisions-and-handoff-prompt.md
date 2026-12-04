# Decisions applied and handoff prompt

**Their words:**

> Nice one! Let me give you some answers/guidelines for the future:
> 1. That’s fine. The way we’ll work is that you’ll look into the issue (or issues; perhaps multiple can be tied up together into a single piece of work), create a new branch, work there, commit often, and push to the remote. You’ll then open a PR; any validations will run, and after I review it, I’ll merge it, and you’ll continue with subsequent work. However, this won’t happen in this session; I’ll start a new session, and from that new session the real work will begin. Therefore, would you be kind enough to hand me a prompt I can carry over to another AI coding agent so we can begin working on issues as part of milestone M0?
> 2. We’ll open-source the repository later. For now, it’s private.
> 3. Yeah, these numbers do change my mind. If the MCP SDK brings the binary up from 3 to 7.4 MB, and just that alone, it makes no sense. Use a hand-written server, please. Thank you for your due diligence!
> 4. That sounds good to meme.
> 6. Yes, this is correct.
> 7. License: I was thinking about using GNU AGPLv3 (https://choosealicense.com/licenses/agpl-3.0/). I don’t mind being a bit restrictive.

**What I did:**

- I changed `docs/technical-spec.md` and `docs/product-spec.md` for their decisions: a hand-written MCP server with no dependencies instead of the SDK, the GNU AGPL v3 license, and the two assumptions they confirmed (the ledger name and the shipping order). Two assumptions stay listed as open: where the downloaded binary is cached, which they did not answer, and the reminder-then-block mechanic.
- I updated GitHub issues #1, #2, #3, #8 and #10 to match, and added their working agreement (branch, commit often, pull request, they review and merge) to the scope of #3.
- I committed the spec changes to the branch `docs/specs-and-roadmap` and pushed them, so pull request #56 now includes them. I did not merge it.
- I wrote the handoff prompt for the next session and gave it to them in my reply. It is not saved as a file in the repo.
- I saved a note on their working agreement to my own memory folder (outside the repo).
- After writing this entry I commit it to the same branch and push it.

**Files changed:**

- `docs/technical-spec.md`
- `docs/product-spec.md`
- this entry

**Where it stands:** done for this session. Pull request #56 waits for their review and merge. The real work starts in a new session with milestone M0.
