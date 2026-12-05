# Ledger order bug found by fuzzing, PR #75

## Their words

None since my last entry, which I wrote earlier in this same reply. This entry covers the work that came after it, so the log ends on how things really stand.

## What I did

- After I pushed the previous entry (02f1135), the macOS job on PR #75 failed. Its 20-second fuzz run of `FuzzParse` found a real bug in my parser within 7 seconds. In a file whose `## Ended` comes before `## Active`, `Parse` returned an ended learning before an active one. `Render` writes the active ones first, so the result did not read back as itself. My two-minute local fuzz runs had not reached that input.
- The macOS job runs on the self-hosted runner on this Mac, so I copied the failing input from the runner's work folder. I kept it in `testdata/fuzz/FuzzParse`, as the scrub package keeps its finding, and added a unit test for it. I committed both while they failed (c4d1e17).
- I fixed `Parse` to return the active learnings first, then the ended ones, each in file order (266d202).
- I checked the fix:
  - I added a break for the new rule to the mutation list; 102 of 102 breaks are now caught.
  - `FuzzParse` ran two more minutes without a failure.
  - The ledger tests passed 10 times with `-race -shuffle=on`, and `make -C solution build test lint` passed.
  - CI passed in all four jobs.
- I explained the finding and the fix in a comment on PR #75. No helper agents were used.

## Files changed

- solution/internal/ledger/parse.go
- solution/internal/ledger/render.go
- solution/internal/ledger/ledger_test.go
- solution/internal/ledger/testdata/fuzz/FuzzParse/a54cf4a820a34b78
- .worklog/2026-12-05T131900Z-ledger-order-fuzz-finding.md

## Where it stands

Waiting for them: PR #75 is open with CI green and needs their review, with the decisions listed in its description. The next PR after it is #15, the ledger store.
