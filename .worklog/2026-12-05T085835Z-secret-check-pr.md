# The secret check and its corpus: PR #73

## Their words

> Hey there buddy, how's it going? All the work that is set up for you is located in @.worklog/2026-12-05T065944Z-brief-for-the-m1-agent.md . Please proceed with your work.
>
> Additiona notes:
> - Don't hesitate to ask me as many questions as possible. If anything is unclear, or you'd rather run a decision through me than to guess, ask me right away.
> - You can commit the brief document as well as part of your work.
> - The brief doesn't fix how the M1 issues are grouped into PRs. The way we should do that is by looking at the issue, and understanding which ones are standalone (meaning one issue equals one PR) and which ones can be tied up together (meaning multiple issues into one PR).
> - You have the full permission to investigate across my machine any historic Claude Code sessions that I had for additional context (if necessary).

Their answers to my four questions:

> Six PRs, secrets first (Recommended)
>
> New M1 issue, in #19's PR (Recommended)
>
> Refuse any symlink (Recommended)
>
> Pass only next to a git word (Recommended)

## What I did

- I read the brief and the M1 issues, and checked that `make -C solution build test lint` passed on master before I changed anything.
- I asked four questions and they chose: six PRs with the secrets work first; a new issue for the instruction-file secret check, which I opened as #72; refusing any symbolic link to `LEARNINGS.md`; and letting a 40- or 64-character hex string pass only after a git word.
- With a probe I confirmed a bug in M0's error log: a state folder that is a symbolic link makes the log write into the folder it points to. The fix belongs to #14's PR.
- I committed the brief's work log entry, then the tests for #17 and #18 as a failing commit: the corpus as templates, the writers test, the spec test, the fuzz targets and the error-log tests.
- I wrote `internal/scrub` and passed every error-log record through it. While doing so I fixed three flaws in my own tests and made the check fast enough for its budget (120 ms on 1.5 MB, where the first version took 672 ms).
- The planted-secret fuzzer found a real hole: a token broken by zero-width spaces read as a placeholder when `XXXX` followed it. I fixed it and kept the input as a seed.
- I broke the code on purpose 30 ways, one at a time, without committing any break. The first round missed 7. I added tests for five of them and removed the dead code behind the other two. On the final code, all 28 breaks that still apply are caught.
- I rewrote the spec's "Secret checks" section, with the measured rates and the list of disguises the check misses.
- I opened PR #73 (closes #17 and #18). All four CI jobs passed, on the self-hosted macOS runner and on GitHub's Ubuntu runner. I stopped the runner afterwards and started it again for this entry's push.
- No helper agents were used.

## Files changed

- `.worklog/2026-12-05T065944Z-brief-for-the-m1-agent.md` (committed as written)
- `solution/internal/scrub/` (`scrub.go`, `formats.go`, `names.go`, `dotenv.go`, `entropy.go`, `doc.go`, and their tests)
- `solution/internal/scrub/scrubtest/` (the corpus, the `.env` data and the template filler)
- `solution/internal/scrub/testdata/fuzz/FuzzPlantedSecret/d82323afbef435bf`
- `solution/internal/state/errorlog.go`, `solution/internal/state/errorlog_test.go`
- `solution/cmd/continual-learning/main.go`, `solution/cmd/continual-learning/main_test.go`, `solution/cmd/continual-learning/hook_test.go`
- `solution/writers_test.go`, `solution/secrets_spec_test.go`
- `solution/Makefile`
- `docs/technical-spec.md`
- `.worklog/2026-12-05T085835Z-secret-check-pr.md`

## Where it stands

Waiting for them: PR #73 needs their review, and its body lists eight decisions for them, the first being that an unreadable `.env` blocks every write. The next PR, for #14, starts only after they review this one.
