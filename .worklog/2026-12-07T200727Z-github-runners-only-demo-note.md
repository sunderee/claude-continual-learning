**Their words:**

Nice one! Regarding the open questions:
1. Yes, commit it as it is. All good.
2. I agree, remove that path please.
3. Great job, thank you!
4. What's your recommendation? I don't mind, honestly.

Answer to my question on how CI should handle ./check's warning about the two work log entries: "Leave both uncommitted".

**What I did:**

- I took the self-hosted runner path out of CI, test first:
  - The go job now runs on its matrix's images, and setup-go's cache is on everywhere.
  - The runner test now reads every workflow file. It allows only GitHub's two images in the matrix and only `ubuntu-latest` elsewhere, and it fails on any use of `vars` or a self-hosted label.
  - The spec records the owner's decision.
  - The new test failed on master's workflow. It caught eight deliberate breaks and passed a new workflow on `ubuntu-latest`.
- The code-review skill's reviewer found three ways past my first version of the test: a label added through `matrix.include`, a variable read with brackets, and a workflow file the test didn't read. I closed all three.
- I committed the held entry, as the owner said, in #106. The reviewer pointed out that CI's `./check` job fails on any warning, and the entry makes it warn. So does my own 19:28 entry, which repeats the same made-up test path. I asked the owner, who chose to leave both entries uncommitted.
- To keep them out of master's history too, without rewriting a pushed branch:
  - I moved the main checkout to master with resets that never touch files on disk.
  - I copied the two CI commits onto a fresh branch.
  - Both entries are still on disk, unchanged.
- I recommended keeping the demo's simulated 40 sessions and telling the viewer. #107 does that: a small note stays on screen in scene 8 and calls the history simulated. Its reviewer raised three wording points, and I took all of them.
- `make -C solution build test lint` passes on the CI change, and `./check` has no FAIL.

**Files changed:**

- .github/workflows/ci.yml, solution/release_test.go, docs/technical-spec.md, one earlier .worklog entry and this one (new CI PR, replacing #106)
- demo/README.md (PR #107)

**Where it stands:**

Not finished. I'm opening the new CI PR and closing #106. Then I wait for CI on it and on #107, and merge both. The two entries stay uncommitted on this machine, as the owner chose.
