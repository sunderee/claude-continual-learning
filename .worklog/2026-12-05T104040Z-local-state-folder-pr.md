# Local state folder (#14), PR #74

## Their words

Fantastic!!! Regarding decisions you've left for me:
1. That is the correct approach, we should be careful by default, and I would rather see a false positive than to leak something. Great call, thank you!
2. No, this is OK.
3. That's OK, if it ever becomes a problem, we will open a new issue. Just make sure this is documented somewhere, please.
4. That's a solid one, thanks!

I have reviewed the PR, and merged it. Please proceed.

## What I did

- I saved a memory note from their answer to decision 1: when the secret check is unsure or cannot run, refuse; a false positive is better than a leak.
- I started the second M1 pull request, for issue #14, on a new branch `state/local-folder` from the updated master. No helper agents were used.
- I wrote the tests first and committed them as failing:
  - counters across 8 processes;
  - concurrent session updates;
  - the lock's deadline;
  - 11 kinds of corrupt files;
  - session ids that try to leave the folder;
  - pruning by age;
  - linked state folders;
  - secret checks on every update;
  - `git status` after every recorded hook.
- I built `state.Folder`:
  - `state.json` and `sessions/<id>.json`;
  - a `flock` on a `lock` file;
  - a re-read under the lock, the id and secret checks, and a write by rename;
  - corrupt files reset with one log line;
  - pruning at `SessionEnd`.
  
  The error log now opens the folder the same way. That fixes the M0 bug where a state folder linked inside the project hid the target's files from git.
- The writers corpus test caught a real leak: a `.env` value split over two `state.json` keys got through, because the keys were checked in random order. I made the check read keys in the order the file holds them, sorted. Keys and session lists must now be ids, which keeps free text out of them. I added tests for this first and committed them as failing.
- One failing test of my own was wrong: `TestLockWaitsForItsBudget` let a goroutine outlive the test. I fixed it to wait.
- I updated `docs/technical-spec.md`: the state folder's rules, the lock, and three known limits. One of them documents decision 3, as they asked: error-log records withheld whole.
- Mutation testing: 34 breaks, all caught in the end.
  - The first run caught 28. Five breaks did not compile and one was not caught: dropping the environment from the check.
  - I rewrote the five, and added a test for the missed one.
  - I also fixed the named-pipe test, which caught one break only by hanging, so that it fails in 2 seconds.
- Gates: `make -C solution build test lint` passes. The state tests pass 20 times with `-race -shuffle=on`. `./check` fails only on the README, which is expected.
- I opened PR #74 (Closes #14). CI passed in all four jobs.

## Files changed

- docs/technical-spec.md
- solution/cmd/continual-learning/handlers.go
- solution/cmd/continual-learning/main.go
- solution/cmd/continual-learning/state_test.go
- solution/internal/state/errorlog.go
- solution/internal/state/folder.go
- solution/internal/state/folder_test.go
- solution/internal/state/folder_unix_test.go
- solution/internal/state/state.go
- solution/internal/state/sys_other.go
- solution/internal/state/sys_unix.go
- solution/writers_test.go
- .worklog/2026-12-05T104040Z-local-state-folder-pr.md

Outside the repository: one memory note about failing closed on secrets.

## Where it stands

Waiting for them: PR #74 is open with CI green and needs their review. It lists five decisions I took for them to check; the main one is that state keys must now be ids. The next PR is #13, the ledger.
