**Their words:**

I turned on secret scanning, go ahead.

**What I did:**

- I checked the repository's settings: secret scanning is on and has raised no alerts so far. Its first scan of the history may not have finished, so I'll look again before tagging.
- I checked the re-runs of #103 and #104. `./check` passed on both. The Ubuntu jobs are running. The macOS jobs ask for GitHub's `macos-latest`, not the removed runner, and are queued for a free machine.

**Files changed:**

- none

**Where it stands:**

Not finished. I'm waiting for CI on #103 and #104. Then I'll merge them, bring master into the release branch, merge #102 and tag v1.0.0.
