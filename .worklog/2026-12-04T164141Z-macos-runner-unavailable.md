# No macOS runner for PR #69's CI

## Their words

None since the last entry. This reply follows the end of a CI job I was waiting on.

## What I did

- PR #69's first CI run had its macOS job cancelled: GitHub reported that no hosted runner took the job "even after multiple attempts", with a notice about limited capacity for macOS arm64 runners. Linux and `./check` passed.
- I re-ran the failed job once. It failed again in the same way after 15 minutes in the queue.
- I tried to rule out the account running out of Actions minutes, but reading billing needs a `gh` scope the token doesn't have, so I don't know. I didn't ask for the scope.
- I committed and pushed this entry, which starts a new CI run and so tries the macOS job once more.

## Files changed

- `.worklog/2026-12-04T164141Z-macos-runner-unavailable.md` (this entry)

## Where it stands

Waiting for them: PR #69 is open. Its Linux job and `./check` pass, and its macOS job keeps failing to get a runner. The PR changes only the spec and the work log.
