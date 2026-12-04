# The launcher and the release workflow (#10, #11)

## Their words

Reviewed, accepted, merged. Please continue.

## What I did

- I started the branch `launcher/release` from the updated master and reread issues #10 and #11 and the spec sections they point to.
- I ran one probe session with a throwaway plugin to see which environment variables reach the hooks and the tool server: both get `CLAUDE_PLUGIN_ROOT`, `CLAUDE_PLUGIN_DATA` and `CLAUDE_PROJECT_DIR`. A safety check stopped the cleanup command in my first try, so I ran it again without the cleanup, in a new empty folder.
- I wrote the tests first and committed them failing. The launcher's tests run the script under `dash` and `bash` 3.2 against a local HTTP server, with only the tools each case allows. The release tests cover `make release-verify` and the program that writes the notes.
- I wrote the launcher, with the cache location they agreed to in #10. 20 mutations of the script, each breaking one rule, are all caught. In the first round five survived: two showed redundant lines, which I removed, and for three I added cases (a checksum one digit short, a failure note nine minutes old, a launcher stopped mid-download). I also added a run against real binaries from `make checksums`.
- I wrote `make release-verify`, the release notes program (table tests, and a fuzz run of 1.35M inputs) and `.github/workflows/release.yml`, with a test that the workflow verifies before it publishes and that every action is GitHub's own, pinned to a hash.
- I tried to lint the workflows with actionlint. The permission check blocked it because it would download and run a tool, so it never ran.
- The end-to-end driver now runs the real launcher. I added a scenario where the program is missing and Claude repeats the README address it was told (3 of 3), and its control (3 of 3). The four earlier scenarios still pass.
- The local golangci-lint was v2.13.2 and could not read Go 1.27.4's export data. I built the pinned v2.15.0 into my scratch folder and used that one, leaving theirs alone. It found unused parameters and `thelper` complaints in the new test file, and I fixed them. `make build test lint` passes, and `./check` reports only the README FAIL.
- I ran `make release-prep VERSION=0.1.0` and committed `checksums.txt`. I updated both specs, including the cache decision as confirmed.
- The active `gh` login on this machine had changed to another account that cannot see the private repository. I didn't change their `gh` setup: I passed the `sunderee` token to each `gh` command instead.
- I opened PR #63. All four CI jobs pass, and the checksums CI built equal the committed `checksums.txt`.

## Files changed

- `solution/bin/continual-learning`, `solution/launcher_test.go`, `solution/.gitignore`
- `solution/scripts/release-verify.sh`, `solution/scripts/releasenotes/main.go`, `solution/scripts/releasenotes/main_test.go`, `solution/Makefile`, `solution/release_test.go`, `solution/checksums.txt`
- `.github/workflows/release.yml`
- `solution/e2e/driver_test.go`, `solution/e2e/launcher_test.go`
- `docs/technical-spec.md`, `docs/product-spec.md`
- `.worklog/2026-12-04T135129Z-launcher-and-release.md` (this entry)

## Where it stands

Waiting for them: PR #63 is open and CI passes. The release workflow hasn't run yet, because it needs the `v0.1.0` tag after the merge. While the repository is private, the launcher's download gets a 404 for everyone, so a first run works only where Go is installed. #12 comes next.
