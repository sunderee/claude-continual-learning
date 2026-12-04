# A CI runner on the owner's Mac for the macOS job (#70)

## Their words

Hm... Can we set up local GitHub runner by some chance? We might soon be running out of Action minutes.

## What I did

- I read the CI workflow to see what its jobs would do on their Mac. `./check` installs Claude Code globally with npm, so it has to stay on GitHub. The macOS job installs Go tools into `~/go/bin`, so a runner needs Go folders of its own. On a private repository the macOS job is about 30 of the roughly 36 minutes a CI run costs.
- I asked them two questions. They chose to move only the macOS job, and to run the runner only when started, not as a service.
- I opened issue #70 and started `ci/self-hosted-macos` from master. The branch had picked up `origin/master` as its upstream, so I removed that before pushing anything.
- I committed a failing test first. It allows only the macOS entry of the `go` job to use the `MACOS_RUNNER` variable, keeps every other job and the release workflow on `ubuntu-latest`, and requires setup-go's cache to be off exactly where the self-hosted runner is used. Then I changed `ci.yml` so the macOS entry runs on the runner `MACOS_RUNNER` names, or on `macos-latest` when the variable is unset. The test first counted my comment as a use of the variable, so I made it skip comment lines. I recorded the setup in the technical spec. `make build test lint` passes, and `./check` reports only the README FAIL.
- On their Mac, I downloaded Actions runner 2.338.2 from GitHub's `actions/runner` release into `~/actions-runner/claude-continual-learning` and checked it against the release's published SHA-256. I registered it as `continual-learning-mac`, without the Mac's hostname. I replaced the PATH it captured from my session with a plain system PATH, gave it its own `GOPATH` and Go, golangci-lint and staticcheck caches, and wrote a `start.sh` that runs it with a clean environment.
- I set the repository variable `MACOS_RUNNER` to `continual-learning-mac` and opened PR #71.
- The first macOS job failed with `tar: command not found`, because my `start.sh` had left the runner itself without a PATH. I fixed `start.sh` to use the runner's `.path`, restarted the runner and re-ran the job. It passed on their Mac in 4 minutes 41 seconds, and the Linux and macOS checksums matched. Their `~/go/bin` was untouched.
- The job log names the Mac's hostname and shows paths in their home folder, and run logs become public with the repository. I added deleting those logs before going public to #70 and to the spec.

## Files changed

- `.github/workflows/ci.yml`, `solution/release_test.go`, `docs/technical-spec.md`
- `.worklog/2026-12-04T170535Z-self-hosted-macos-runner.md` (this entry)
- Outside the repository: `~/actions-runner/claude-continual-learning` (the runner, with `start.sh`), and the repository variable `MACOS_RUNNER`.

## Where it stands

Waiting for them: PR #71 is open and its CI passed with the macOS job on their Mac. I started the runner for this PR's CI and will stop it once the run for this entry's push is done. From then on it runs only when someone starts it with `start.sh`. PR #69 is still open; its branch has the old workflow, so its macOS job still goes to GitHub.
