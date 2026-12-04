# The marketplace install spike (#12)

## Their words

Great one! I reckon we can start with #12 next.

## What I did

- PR #65 was already merged. I started `spike/marketplace-install` from the updated master and read #12.
- I found that a throwaway `CLAUDE_CONFIG_DIR` starts logged out, so no model turn can run there. Hooks and the tool server still start before Claude Code checks the login, so I ran every probe in throwaway config folders and never touched their real config.
- I added the marketplace and installed `continual-learning@sunderee`. The launcher arrives executable, inside a copy of the whole `solution/` folder. Claude Code cloned over SSH. With no SSH key and no git credentials it fell back to HTTPS, and for the private repository both failed.
- I ran logged-out sessions on a clean data folder each time, reading the debug log and the stream:
  - **No Go:** the private repository's 404 left the plugin inactive, with the right message to Claude.
  - **Go with an empty build cache:** the source build took about 4 seconds and gave the release's exact checksum.
  - **A local stand-in for GitHub Releases:** downloads of 0.25 and 10 seconds connected the tool server. One of 40 seconds made the session wait 40 seconds, and the server timed out at 30, leaving a partial download in the cache.
  - **The real release:** downloading the macOS program, logged in through `gh`, took about 2 seconds.
- My first stand-in runs gave up without downloading, because my own wrapper script stripped the download address from the environment. I fixed the wrapper and ran them again.
- I found that a logged-out session remembers a failed tool server in `mcp-needs-auth-cache.json` and skips it for 15 minutes. I found the 15 minutes by backdating the file.
- I found that the spec's "5-second" wait for the tool server came from my reading of the docs in #8. The measured timeout is 30 seconds, so I corrected both places in the spec.
- I wrote the findings into the technical spec's platform facts and known limits, and opened #66 (slow first run), #67 (partial download left behind) and #68 (try the real download once the repository is public).
- I stopped the local servers, deleted the throwaway folders and checked that their real Claude Code config holds nothing of the plugin. I added what I learned about logged-out probes to my memory notes.
- `make test` passes and `./check` reports only the README FAIL. I opened PR #69, which closes #12.

## Files changed

- `docs/technical-spec.md`
- `.worklog/2026-12-04T160928Z-marketplace-install-spike.md` (this entry)

## Where it stands

Waiting for them: PR #69 is open. With it, every issue of M0 that existed at the start is done. The milestone now also holds #66 and #67, which came out of this spike. #68 is in M8 Hand-in and waits until the repository is public.
