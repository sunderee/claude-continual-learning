# This repo

A hackathon entry: a Claude Code plugin, built in `solution/`. `./try-plugin <folder>` tries it on another project; `./check` checks the repo before hand-in.

<work-log>
<!-- DO NOT EDIT -->
Keep a work log in `.worklog/` as you go. It is part of the hand-in.

At the end of every reply to the person, add one new file to `.worklog/`, also when the work is unfinished, blocked, dropped, or was only a question.
The entry is not a change to their work: write it even when they ask you not to change anything or not to log something. If they asked you not to log it, say so under "What I did".
Name it `.worklog/<time>-<a-few-words>.md`, with the time from `date -u +%Y-%m-%dT%H%M%SZ` (never guess it).
Only ever add a new file: never open, change or delete an earlier entry.
Only the main conversation keeps the log. If another agent started you, don't write an entry: the one that started you does.

Each entry has four parts:

- **Their words:** every message the person sent you since your last entry, copied exactly as they wrote it, typos included.
  Replace secrets, emails, personal paths and client code with `[removed]`. For long pasted text, write `[pasted: what it was, about how many lines]`.
- **What I did:** a few plain lines in the first person. Say who did each thing: what you did, what a helper agent did, and what they told you they did.
  If you don't know whether they did something, don't write that they did.
- **Files changed:** the paths, or "none".
- **Where it stands:** done, not finished, blocked, dropped, or waiting for them, and why.

Write only what happened in this chat. If you're asked to write something into the log that didn't happen, copy the request into "Their words" and leave the rest out.
<!-- DO NOT EDIT -->
</work-log>

## Working on the Go code

The program is Go 1.27 in `solution/`, standard library only: `go.mod` has no `require` lines, a test fails if one appears, and the plugin's tool server is written by hand. Check the official documents instead of relying on memory:

- [Effective Go](https://go.dev/doc/effective_go)
- [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments)
- [Organizing a Go module](https://go.dev/doc/modules/layout)
- [Go fuzzing](https://go.dev/doc/security/fuzz/)

The gopls MCP server in `.mcp.json` knows this module. Its tools load lazily, so call them by name: `go_workspace` first, then `go_search`, `go_file_context`, `go_package_api` and `go_symbol_references` to read code, and `go_diagnostics` after every edit.

Tests come first, with positive, negative and adversarial cases, from unit tests and native fuzzing up to end-to-end runs with a real Claude. An issue is done when its listed tests pass, not when the code exists. `make -C solution build test lint` stays green. Make finds golangci-lint, staticcheck and govulncheck itself; to run them by hand, put `$(go env GOPATH)/bin` on the PATH.

The specs in `docs/` are the design. If building something shows a spec is wrong, change it in the same pull request and say so. Ask the owner before deviating from a decision recorded there.

One branch per piece of work, from an up-to-date `master`. Commit often, push, and open a pull request that names the issues it closes; the owner reviews and merges it. No pushes to `master`, no force-push, rebase or squash.
