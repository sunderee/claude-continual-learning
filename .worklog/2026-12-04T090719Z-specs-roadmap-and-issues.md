# Specs, roadmap and GitHub issues

**Their words:**

> Fantastic work! Here are my answers:
> 1. Shipping the binary: my idea was a suggestion, meaning to use GitHub Releases and just pull a binary from there. I think that’s the cleanest approach. We can also create a requirement for the machine on which this plugin will run to have the latest version of Go installed.
> 2. Ledger shape: I agree with you, one readable file in the project root.
> 3. Local state: I agree with you; inside the project, in our case, this should be .claude/claude-continual-learning.
> 4. Tool server: please use the Go MCP SDK as the dependency if necessary. I don’t mind that.
> 5. Names: the working name is “Claude Continual Learning”. I’ve created a GitHub repository already and pushed the code to it.
> 6. Who: I agree with your suggestion.
> 7. Dev tools: I agree; install what you need.
>
> After you've written all these files, I would really appreciate it if you could create all the necessary GitHub Issues (and Milestones, if it makes sense), including all the tags, etc. Let’s orgicely before we start doing anything. Feel free to start committing everything to the remote.

**What I did:**

- They told me they created a GitHub repository and pushed the code to it. I checked it: it is private, its default branch is `master`, and it has one commit.
- I installed `gopls`, `staticcheck` and `govulncheck` with `go install`.
- I fetched the official MCP Go SDK in my scratchpad to measure it: version 1.9.0, eight further modules in the build, binary about 7.4 MB against about 3 MB without it.
- I wrote `docs/product-spec.md`, `docs/technical-spec.md` and `docs/roadmap.md` from their decisions, my proposal they accepted and the probe results. Where I had to fill a gap I listed it under "Assumptions to confirm" in the specs.
- I created 24 labels, 10 milestones and 55 issues in their GitHub repository with the `gh` CLI, from a plan I first validated with a dry run.
- I made the branch `docs/specs-and-roadmap`, committed the three documents and the three earlier work log entries, pushed it, and opened pull request #56 against `master`. I did not merge it.
- After writing this entry I commit it to the same branch and push it.
- I wrote no plugin code.

**Files changed:**

- `docs/product-spec.md`
- `docs/technical-spec.md`
- `docs/roadmap.md`
- this entry

**Where it stands:** waiting for them. The pull request needs their review and merge, and the specs list assumptions for them to confirm. `./check` still shows two expected FAILs: `solution/` holds only the manifest, and the README is still the challenge brief.
