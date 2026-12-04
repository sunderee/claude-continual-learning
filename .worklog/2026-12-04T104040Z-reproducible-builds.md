# Reproducible builds for issue #5 in pull request #59

## Their words

Reviewed, approved, merged. Please continue. Regarding #10, I agree with the proposal in the GitHub issue.

## What I did

- Pulled master, which now holds PR #58, and created the branch `build/reproducible-checksums` for issue #5.
- Noted their #10 decision: the binary is cached in `${CLAUDE_PLUGIN_DATA}/bin/<version>/`, with `.cache/` in the plugin folder as the fallback. I will write it into the product spec in #10's pull request.
- Measured a build of the four targets with an empty build cache (about 9 seconds here). Checked that make passes a command-line VERSION to recipes through the environment, without running it as shell, and that macOS's sha256sum prints the same format as GNU's.
- Wrote the tests first and committed them failing. They cover a second build with an empty cache, and a build on a stand-in for another machine from a dirty git tree, with hostile Go settings. One changed byte of source or of VERSION must change every checksum. They also cover release-prep, 19 refused versions, and restoring the files when the build fails.
- Implemented it: release builds pin the toolchain and override GOFLAGS, the go env file, GOEXPERIMENT, cgo and the GOAMD64 and GOARM64 levels. I added `make checksums` and `make release-prep`, the latter backed by `scripts/release-prep.sh`.
- Fixed two mistakes in my own tests along the way. make drops the leading space in `VERSION= 1.2.3`, so that case was valid. My chosen byte in main.go occurred twice, which the test's guard caught.
- Removed each protection in turn from the Makefile (six of them) and ran the reproducibility test each time. It failed every time, so each one is caught. The Makefile was restored after each run.
- Changed CI so each runner uploads its checksums and a new job requires Linux and macOS to match. I updated the technical spec, pushed, and opened PR #59.
- CI passed in about 4 minutes. The checksums from both runners and from this Mac are identical.

## Files changed

- `solution/Makefile`, `solution/scripts/release-prep.sh` (new), `solution/release_test.go` (new)
- `.github/workflows/ci.yml`, `docs/technical-spec.md`
- `.worklog/2026-12-04T104040Z-reproducible-builds.md` (this entry)

## Where it stands

Waiting for them: PR #59 is open with CI green. Next would be #6 and #7 (hook payload fixtures and the hook dispatcher) once they merge it.
