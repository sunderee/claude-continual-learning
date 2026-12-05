# Race-mode limit, PR #74 merged, ledger format (#13), PR #75

## Their words

Nice one! OK, so regarding the flaky test: I don't think we should create a separate PR for that, what we should do instead is loosen the race-mode limit right now, in this branch, document this as a comment under the PR, and then as far as I'm concerned, you can merge the PR and continue with #13.

## What I did

- **Left over from my previous reply.** My last entry was written before this happened: CI on PR #74 then failed in the ubuntu job. `TestCheckBudget` took 5.13 s with the race detector on, against its 5 s limit. I reran the failed job and it passed.
- **The race-mode limit, on `state/local-folder`, as they asked.**
  - I measured the scrub check's time per shape, three runs each. The slowest shape took 1.05 to 1.13 s with the race detector and about 105 ms without.
  - I raised the race-mode limit to 20 s (2379169). The 500 ms limit without the race detector is unchanged.
  - The gates passed and CI passed in all four jobs.
  - I documented the change in a comment on PR #74, then merged it with a merge commit and deleted the branch, as they allowed. It is 6a0ff96, and #14 closed.
- **Issue #13, on a new branch `ledger/format`.** No helper agents were used.
  - Tests first (30a55d7): the spec's example, read from the spec itself; a file with every form; changes that lose nothing; 95 broken files; values the renderer must refuse; and two fuzz targets.
  - The first draft of the tests had literal invisible characters where I had written escapes such as `\ufeff`. The tool I wrote with turned them into the characters. Go refused the byte-order marks, and I turned them back into escapes before committing.
  - The parser, the renderer and the spec's format rules (d7cd9fc).
  - One expectation in my failing tests was wrong (a forged heading in place of a statement), and I fixed it. I renamed the error types to `LineError` and `ParseErrors` because the linter asked for it.
  - **Mutation testing.** I broke the code on purpose 104 times.
    - At first, 92 breaks were caught and 2 did not compile; I rewrote those.
    - Seven survived because tests were missing; I added the tests (a4ed704).
    - Three survived because the check they broke was redundant; I removed those checks.
    - In the end, 101 of 101 were caught.
    - Partway through, I told them "99 breaks, 87 caught". That was a miscount: the real numbers were 104 and 92.
  - The full test file I committed in a4ed704 was not gofmt-formatted, which `make lint` caught. I fixed it in its own commit (feb1607).
  - Fuzzing: two minutes per target, 23.1 and 28.9 million inputs, and no failure. Then `make fuzz` over all nine targets.
  - I opened PR #75 (Closes #13). Its first CI run failed in the ubuntu job, because `TestLimits` timed the building of its 5 MB input along with the parse. That was my test's mistake. I fixed it (43f861a), CI passed in all four jobs, and I explained the failure in a comment on the PR.

## Files changed

- solution/internal/scrub/budget_race_test.go (PR #74, merged)
- docs/technical-spec.md
- solution/internal/ledger/doc.go
- solution/internal/ledger/entry.go
- solution/internal/ledger/parse.go
- solution/internal/ledger/render.go
- solution/internal/ledger/ledger_test.go
- solution/internal/ledger/fuzz_test.go
- solution/internal/ledger/budget_test.go
- solution/internal/ledger/testdata/example.md
- solution/internal/ledger/testdata/every-form.md
- solution/internal/ledger/testdata/new.md
- .worklog/2026-12-05T125825Z-race-limit-merge-and-ledger-format.md

## Where it stands

Waiting for them: PR #75 is open with CI green and needs their review. It lists seven decisions for them to check. The main ones:
- `Applies to` is optional and means everywhere when absent.
- Which changes the parser forgives.
- A duplicated id skips every learning that has it.
- Invisible characters are refused.

The next PR after it is #15, the ledger store.
