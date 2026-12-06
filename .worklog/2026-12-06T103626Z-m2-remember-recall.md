# M2: remember, recall, the brief and the capture nudge

## Their words

[pasted: the brief for milestones M2 to M7, about 200 lines]

Answers to my four questions at the start, as picked:

- Cap download at 20 s (Recommended)
- 3/3 code, 2/3 model (Recommended)
- Confirm as written (Recommended)
- Issue's expression as is

## What I did

- I asked the owner four questions before starting: how to settle #66, what pass rate the end-to-end tests need, whether the guard ladder stands, and which email expression #78 uses. I saved the answers in my notes and in the specs.
- I wrote the tests first for #78 and each M2 issue, saw them fail, then wrote the code: the email check in the ledger, `remember`, `recall`, the path and command matchers, the session-start brief, the cue reader, and the hooks for the nudge and the backstop.
- I broke the code on purpose, one change at a time, to see the tests fail: 14 of 14 breaks of the email check, 30 of 30 of the tools and matchers, and 49 of 49 of the brief, the cue reader and the hooks once I had added tests for the 5 the first round missed.
- I ran the job 1 scenarios with a real Claude. Before the code, A1.1 failed 3 of 3 and the rest passed, because Claude read LEARNINGS.md itself. After it, A1.1 still failed 3 of 3: Claude recorded the remark every time but named only the speaker. I reworded the `said_by` description and it passed 3 of 3, with and without the nudge.
- Reading my own cue reader again, I found that the dot of `.env` ended a sentence early, so a question counted as a rule, and that "I don't know why" counted as an order. I fixed both, with tests.
- The full end-to-end suite then failed one older scenario: it wanted LEARNINGS.md unchanged after a refused edit, which held only while `remember` was a stub. I changed its check to want every learning in the file to come from `remember`; it passed 3 of 3.
- I updated the specs: the guard ladder confirmed, the email rule, the brief's limits, how cues are read, the tools, the new packages and the pass rates.

## Files changed

- `solution/internal/ledger/`: `email.go`, `email_test.go`, `store.go`, `budget_test.go`, `export_test.go`
- `solution/internal/scope/`: `scope.go`, `scope_test.go`
- `solution/internal/tools/`: `learnings.go`, `remember.go`, `recall.go`, `catalog.go` and their tests
- `solution/internal/brief/`, `solution/internal/capture/`: new, with tests
- `solution/cmd/continual-learning/`: `handlers.go`, `main.go` and their tests
- `solution/e2e/`: `driver_test.go`, `remember_test.go`, `tools_test.go`, `protect_test.go`
- `docs/product-spec.md`, `docs/technical-spec.md`
- This entry, and the entry of the session that wrote the brief

## Where it stands

Not finished: the pull request is about to be opened. Every scenario of the full end-to-end suite passed at its agreed rate, the gates passed, and every fuzz target ran 20 seconds clean. Still to do: CI, a code review, and the merge.
