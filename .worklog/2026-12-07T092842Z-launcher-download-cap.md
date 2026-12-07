# #66 and #67: the launcher's first download

## Their words

No new message since the last entry.

## What I did

- I merged PR #87 (M7) once its four CI jobs passed. Issues #43 to #46 are closed.
- I merged the updated `master` into the branch with my rebuilt draft for #66 and #67. The draft:
  - caps a first download at 20 seconds: `curl --max-time 20`, and for `wget` a watchdog;
  - runs the download in the background, so a signal stops the launcher and its download at once;
  - removes, in later runs, a partial file left by a launcher that was killed outright.
- Against `master`'s launcher, every new test failed. With the fix, all launcher tests passed. One test found a bug on `master` since M0: after a download that failed partway, the build from source failed too, on the file the download left.
- I broke the launcher on purpose 11 times, and the tests caught every break.
- I ran a real Claude Code against a download server that stalls. With `master`'s launcher, the session's first turn came after 66 seconds, without the tools, and a partial file stayed in the cache. With the fix, the first turn came after 26 seconds, with the tools.
- That probe showed the spec wrong in one place: Claude Code waits only 5 seconds for the tool server, then keeps connecting it in the background. I corrected it, and the program's size, now 4.4 to 4.7 MB.
- I opened PR #88. The code-review skill at high effort found eight problems, and I fixed six.
  - The important one: on a first run, two launchers download at the same time, so the first session needs about 470 KB/s, not 240. I wrote that into the spec's known limits. Sharing one download would be a design change, so I opened issue #89 for the owner instead.
  - I left two races in the watchdog unfixed, each needing a window of microseconds. The pull request says why.
- A timing test failed once in my gates while the macOS CI job ran on this machine, and it passed when the machine was quiet.

## Files changed

- `solution/bin/continual-learning`
- `solution/launcher_test.go`
- `docs/technical-spec.md`
- This entry

## Where it stands

Not finished: PR #88 is open. Still to do: CI on the final commit, then the merge.
