# Claude Continual Learning: technical specification

Draft 2, 4 December 2026. Read the [product specification](product-spec.md) first; this document says how the plugin does what that one promises. Scenario numbers such as A2.1 refer to it.

## Platform facts we build on

Checked on Claude Code 2.1.336, macOS. "Probe" means one or two headless sessions with a throwaway plugin, so each is observed, not measured. "Docs" means the official Claude Code documentation.

| Fact | Source |
|---|---|
| A `PreToolUse` hook that returns `permissionDecision: "deny"` stops the call in default and in bypass-permissions mode. Claude sees the reason text word for word. | Probe |
| Context returned by a `PreToolUse` hook reaches Claude after the tool has run. Only a deny acts before the call. | Probe |
| Hooks can add context at `SessionStart`, `UserPromptSubmit`, `PostToolUse` and `PostToolUseFailure`. Each field is capped at 10,000 characters. | Probe, docs |
| A failing shell command fires `PostToolUseFailure` with the command and the error text. | Probe |
| A `.claude/rules/*.md` file with `paths:` and a nested `CLAUDE.md` load only when a matching file is read. `InstructionsLoaded` reports which file loaded and why. | Probe |
| A `Stop` hook can make Claude continue once; the second `Stop` carries `stop_hook_active: true`. | Probe |
| A prompt-type hook runs from a plugin, but a "no" ends the whole turn. We do not use them. | Probe |
| Tools from a plugin's MCP server are loaded lazily unless the server is marked `"alwaysLoad": true` in `.mcp.json`. Without the flag, Claude did not call ours from its description alone (0 of 2), and when told to call it, it ran a tool search first (2 of 2). With the flag, the session waits for the server, and Claude called the tool without a search (5 of 5). It waits at most 5 seconds, then goes on and keeps connecting the server in the background, within its 30-second connect timeout (2026-12-07, #66). The per-tool `_meta` key `anthropic/alwaysLoad` did not make the session wait (a search first in 1 of 2). | Probe, docs |
| A `PreToolUse` hook that returns `allow` for our own tool removes the permission prompt. In a headless session with no tools allowed, the call runs with the hook and is denied without it. | Probe, e2e test |
| Installing from a marketplace copies only the plugin folder and runs no build step. `--plugin-dir` loads the folder in place. | Docs |
| `claude plugin install continual-learning@sunderee` puts the whole plugin folder, 97 files with the tests, in `<config>/plugins/cache/sunderee/continual-learning/<version>/`, named after `plugin.json`'s version. The launcher stays executable. Adding the marketplace took about 6 seconds and installing under 1. | Probe |
| `claude plugin marketplace add owner/repo` clones over SSH, then over HTTPS if SSH fails. Neither asks for a login, so a private repository needs a GitHub SSH key or a git credential helper that already holds a token. | Probe |
| For a plugin installed from a marketplace, `CLAUDE_PLUGIN_DATA` is `<config>/plugins/data/<plugin>-<marketplace>`, here `continual-learning-sunderee`. It does not exist before the first session, and the launcher creates its cache there. | Probe |
| A release file of a private repository is a 404 for anyone who is not logged in. While this repository was private, until 7 December 2026, the launcher's download failed for everyone, and only a machine with Go got the program. | Probe |
| Hooks and the tool server start before Claude Code checks the login, so a logged-out session in a throwaway config folder shows everything the launcher does. Only the model's turn fails. | Probe |
| On a first run the session waits for the tool server, which Claude Code gives 30 seconds to connect, and for the `SessionStart` hook, which has no timeout. The server connected after a download of 0.25 seconds from a local stand-in for GitHub Releases, after one of 10 seconds, and after a source build of about 4 seconds with an empty Go build cache (0.5 seconds with a warm one). After a download of 40 seconds it timed out and the session ran without the tools (#66). Downloading the macOS program from the real release, then 2.8 MB, took about 2 seconds, logged in. With a download that stalls, before the 20-second cap the first turn came after 66 seconds, without the tools, and the hook's build from source failed on the partial file its download left. With the cap it came after 26 seconds: both launchers gave up on the download after 20, built the program with an empty Go build cache, and the server connected after 25.8. The `SessionStart` hook held the first turn until then. Once launchers shared one download (#89), a first run against a stand-in that sends about 460 KB/s made one request between the two launchers; it took 9.5 seconds, and the server connected after 10.4. | Probe |
| A newcomer with no SSH key, no git credentials and no Go on the `PATH` can install the plugin from the public repository and gets the released program in the first session. Tried on macOS arm64 with the 1.0.0 release, from a fresh config folder (2026-12-07, #68): adding the marketplace failed over SSH and succeeded over HTTPS, in 4.4 seconds in all, and installing took 0.5. In the first session the launcher downloaded the 4.4 MB program, and its checksum matched. The `SessionStart` hook ended after 1.19 seconds, which includes the download, and the tool server connected after 1.24. The next hook took 16 ms. | Probe |
| When the tool server's launcher gives up and exits, Claude Code takes the closed connection for a server of an older protocol and starts it once more. The second launcher finds the failure note and gives up at once. | Probe |
| A launcher stopped at the tool server's timeout leaves its `curl` running, and `curl` finishes writing `.part.<pid>` in the cache (#67). The file stays, so the launcher was killed outright and its trap never ran. Later launchers now remove such a file once it is a minute old. | Probe |
| A tool server that fails to connect is written to `mcp-needs-auth-cache.json` in the config folder, and later sessions skip it for 15 minutes, even once the program is in place. This happens in logged-out sessions. On 2026-12-06 it also happened in 3 of 3 logged-in end-to-end runs whose server failed, though three earlier ones had left no entry (#79). The end-to-end driver removes the plugin's entry before each session and after the suite. A logged-out probe has to delete it before each session. | Probe, e2e test |
| The program Go built from the installed plugin's source on macOS arm64 had the same SHA-256 as the released file. | Probe |
| `bin/` in a plugin is on the PATH of Claude's shell tool, not of hook commands. Hooks and the tool server both get `CLAUDE_PLUGIN_ROOT`, `CLAUDE_PLUGIN_DATA` and `CLAUDE_PROJECT_DIR`. | Docs, probe |
| macOS runs `#!/bin/sh` scripts with bash 3.2. | Probe |
| macOS 27 has its own `sha256sum`, in `/sbin`. With `-c` it reads the list of checksums from a pipe only when given `-` as the file; without it, it prints its usage and checks nothing. GNU `sha256sum` and `shasum` read `-` the same way. The launcher hashes a file without `-c`, so either works for it. | Probe |
| The transcript file format is internal and changes between versions. We never read it. | Docs |
| A stand-in Go binary is about 3 MB per platform, rebuilds to identical bytes, and answers in about 20 ms. | Probe |
| A third-party plugin name cannot start with `claude-`, `anthropic-`, `anthropics-` or `cc-plugin-`: `claude plugin validate` rejects it. A marketplace name and a plugin's `displayName` may contain "Claude". | Docs, `claude plugin validate` |
| A plugin hook can be a `command` with `args` and no shell. `${CLAUDE_PLUGIN_ROOT}` is filled in, and a plugin path with a space in it works. | Probe |
| The payloads differ from the docs' examples in places. `SessionStart` at startup carries neither `model` nor `permission_mode`. A rule with `paths: src/**` is reported with `globs: ["src"]`. A call to a plugin's tool carries `mcp_server: {"name": "plugin:continual-learning:learnings", "source": "plugin"}`, and its `tool_response` is a list of content blocks. In headless mode `--resume` keeps the session id, and `/compact` works and fires `SessionStart` with `source: compact`. | Recorded payloads |
| On macOS, Go 1.27.4's `os.Root.OpenFile` with `O_CREATE` sometimes fails with "no such file or directory" while another process creates the same file (277 of 6,000 concurrent opens). `os.OpenFile` on the full path never failed. A second try opens the file. | Probe |
| Claude Code 2.1.336 first asks the tool server for `server/discover`, from MCP 2026-07-28. On "method not found" it falls back to `initialize` with protocol version 2025-11-25. A tool call's `params` carry `_meta` with `claudecode/toolUseId` and a `progressToken`. | Recorded |
| Claude Code sets `CLAUDE_PROJECT_DIR` for the tool server, so its errors reach the project's `errors.log`. | Docs, e2e test |
| With `--output-format stream-json --verbose`, each hook that ran is reported in a `system` line of subtype `hook_response`, with what it printed; for `SessionStart` these come before the `init` line. A call denied by a hook or for want of permission is listed in the result's `permission_denials`, and its reason is the text of the call's `tool_result`. A project's own `SessionStart` hook runs in `-p` with `--setting-sources project,local`. | Probe |

## Architecture

One Go program does all the work. It has three roles, chosen by its first argument.

| Role | Started by | Lives for | Does |
|---|---|---|---|
| `hook` | Claude Code, once per hook event | Milliseconds | Reads the event as JSON on stdin, decides, answers on stdout |
| `mcp` | Claude Code, at session start | The session | Serves the tools Claude calls to record, end and look up learnings |
| Everything else | The person, in a terminal | One command | Lists, shows, ends, unblocks, checks health |

Claude never writes the ledger. It calls a tool, and the program stamps the id, the date and the git user, checks for secrets and duplicates, and writes the file. A hook refuses direct edits to the ledger and the state folder.

A POSIX shell launcher sits in front of the program. Hooks, the tool server and the person all go through it, so the program can be fetched on first use.

## Repository layout

The Go module lives inside `solution/`, because a marketplace install copies only that folder and the build-from-source fallback needs the source.

```
solution/
  .claude-plugin/plugin.json
  .mcp.json                         the tool server: launcher, role mcp
  hooks/hooks.json                  every hook: launcher, role hook
  bin/continual-learning            the launcher (POSIX sh)
  VERSION                           the release the launcher fetches
  checksums.txt                     SHA-256 of that release's four binaries
  go.mod                            no require lines, so no go.sum
  cmd/continual-learning/           main package
  internal/
    ledger/      file format, parser, renderer, store
    scrub/       secret checks
    protect/     refusing changes to the ledger and the state folder,
                 and secrets in instruction files
    scope/       path globs, command patterns and task keywords
    shellcmd/    splitting a shell line into commands and words
    until/       end conditions
    stale/       missing paths and commands
    guard/       reminder, breach, block
    lesson/      failures and what then worked
    instr/       comparing statements, where learnings live in the
                 instruction files, and the audit
    hook/        event decoding, dispatch, answers
    brief/       the session-start brief
    capture/     cues of a decision in a prompt, the nudge and the
                 backstop
    tools/       the hand-written MCP server and its tools
    state/       the local state folder
    gitx/        calls to git
    cli/         commands for the person
  scripts/       release-prep.sh, release-verify.sh, and releasenotes/,
                 which writes a release's notes
  e2e/           tests with a real Claude (build tag e2e), and the
                 hook payload recorder (build tag record)
  evals/         cases for claude plugin eval
docs/            these documents
.github/workflows/
```

## Dependencies

The program uses the Go standard library and nothing else. `go.mod` has no `require` lines, and a test fails the build if one appears.

The tool server is written by hand in `internal/tools`. It speaks JSON-RPC 2.0 as newline-delimited JSON over stdin and stdout and answers five methods: `initialize`, `notifications/initialized`, `ping`, `tools/list` and `tools/call`. It answers `server/discover`, which Claude Code tries first, with "method not found", and Claude Code then uses `initialize`. The probe's version of this needed about 70 lines.

The official MCP Go SDK was considered and rejected on 4 December 2026. Version 1.9.0 brought eight further modules into the build (`google/jsonschema-go`, `segmentio/asm`, `segmentio/encoding`, `yosida95/uritemplate`, and `golang.org/x/oauth2`, `sync`, `sys`, `time`) and raised the binary from about 3 MB to about 7.4 MB.

Development tools are not dependencies of the program and never enter its `go.mod`: `gopls`, `golangci-lint`, `staticcheck`, `govulncheck`.

The repository is licensed under the GNU Affero General Public License, version 3 or any later version (`AGPL-3.0-or-later`).

## Distribution and the launcher

The decision: release binaries come from GitHub Releases, and a machine with Go can build from source instead.

On each call the launcher:

1. Uses the binary named by `CONTINUAL_LEARNING_BIN` if that is set. Development and tests use this.
2. Otherwise reads `VERSION`, which must be one line of `MAJOR.MINOR.PATCH`, maps `uname -sm` to one of the four targets, and looks for `continual-learning_<os>_<arch>` in the cache: `${CLAUDE_PLUGIN_DATA}/bin/<version>/`, or `.cache/<version>/` inside the plugin folder when that variable is unset. Nearly every call ends here, having started one process, `uname`, before the program.
3. If it is missing, downloads it for that version from the repository's GitHub Releases with `curl` or `wget`, verifies its SHA-256 against its line in `checksums.txt` with `sha256sum` or `shasum`, and moves it into place atomically. Launchers that start together, as the `SessionStart` hook's and the tool server's do on a first run, share one download (#89). The first takes a lock, the folder `.lock` in the cache holding its process id. The others check each second, for at most 30 seconds, until they can take it, and then look again for the program, which they run, and for a failure noted in the last 10 minutes, which they give as their own. A launcher holds a lock once its id is in it, and writes its id only into a lock with no `pid` file yet, with the shell's `noclobber`, so of launchers that write at once only one holds it (#95). This needs a shell whose `noclobber` creates the file in one step, with `O_EXCL`, as dash and bash do, the shells the tests run. A lock is left over when its process is gone, because its launcher was killed outright, or when it held no process id a second ago and still holds none, because its launcher was killed, or is held up, as on a busy machine, between making it and writing its id. Such a lock is taken over by one launcher at a time, under a second lock, `.lock.take`, and only if it still holds what that launcher saw, since another may have taken it over already. A lock with no `pid` file is taken over by writing one's own id into it, so that a launcher held up before writing its own finds that id there and waits like the others. A lock with a dead launcher's id is removed. One with an empty `pid` file, which `noclobber` cannot write into, may be a live launcher's that is writing its id, so it is left for the sweep. A launcher that made the lock but could not write its id, and finds no other there, as on a full disk, goes on on its own at once. A launcher removes its lock only while it still holds its own process id. Without `sleep`, after 30 seconds, or at the third lock left over, a launcher downloads on its own. Each download goes into a file of its own, so launchers that download at the same time all run the program and leave one copy. A file that fails the check is deleted and never run. The download gets 20 seconds in all, so that a first run holds up the start of a session no longer, and a build from source still fits in the tool server's 30 seconds (#66). `curl` keeps to it with `--max-time`. `wget`'s `-T` limits only each wait for the network, so a watchdog, which needs `sleep`, stops it; without `sleep`, `wget` is not used.
4. If the download fails and `go` is on the PATH, builds from the source in the plugin folder, after removing what the download left, since `go build` does not write over a file that is not a program. It uses the installed Go only (`GOTOOLCHAIN=local`), so a hook call never downloads a toolchain.
5. If nothing works, prints one line saying why and exits 0. The session carries on without the plugin. During a `SessionStart` hook the launcher also answers with context that tells Claude the plugin is inactive, why, and where the README is. It notes the failure in the cache and, for the next 10 minutes, gives up at once instead of trying again, so a session with no network is not slowed down on every hook call.

The download runs in the background, so a signal stops the launcher at once, with its download, and the partial file is removed: a shell runs its trap only after the command in the foreground ends. A launcher killed outright, which Claude Code may do to the tool server's, cannot clean up, and its download may go on writing for the rest of its 20 seconds (#67). So every launcher, on the fast path too, removes a partial file in the cache that nothing has written to for over a minute (`find -mmin +1`, which counts a minute or two), and a lock, or a lock for taking one over, made over a minute ago. It leaves newer ones, which may be another launcher's download in progress. With neither there, this starts no process.

The launcher is POSIX sh. Its tests run it under `dash` and under `bash` 3.2, which is what runs it on macOS, with a `PATH` that holds only the tools each case allows, against a local HTTP server that `CONTINUAL_LEARNING_DOWNLOAD_URL` points it at.

Builds are reproducible: `CGO_ENABLED=0`, `-trimpath`, `-buildvcs=false`, `-ldflags "-s -w -buildid="`, and a pinned toolchain in `go.mod`. The `toolchain` line is only a minimum, so release builds set `GOTOOLCHAIN` to it. They also override every setting of the caller's that changes the bytes: `GOFLAGS` and the go env file (`GOENV=off`, because an empty `GOFLAGS` falls back to that file), `GOEXPERIMENT`, and the `GOAMD64` and `GOARM64` levels. Tests build the four binaries again on a stand-in for another machine (another folder, home, user, `GOPATH` and build cache, a dirty git tree, and each of those settings set to change the bytes) and require the same checksums. A release works like this. `make release-prep VERSION=x.y.z` checks the version, bumps it in `VERSION` and in `plugin.json`, which a test keeps equal, builds the four binaries and writes `checksums.txt` in the format `sha256sum -c` and `shasum -a 256 -c` read. If any step fails, it puts the three files back. That commit is tagged. The release workflow runs `make release-verify`, which checks that the tag names `VERSION`, rebuilds from the tag and fails unless its checksums equal the committed ones. Only then does it upload the binaries and `checksums.txt`. A reviewer can therefore check that a downloaded binary is the source they read.

Until the repository went public on 7 December 2026, its release files were a 404 for anyone who is not logged in, so the download was tried only against a local stand-in for GitHub Releases (#12). The first real download, from the 1.0.0 release, passed its checksum, and the tool server connected after 1.24 seconds. The platform facts' row on a newcomer's first install has the details (#68).

Targets: `darwin/arm64`, `darwin/amd64`, `linux/amd64`, `linux/arm64`.

## The ledger file

`LEARNINGS.md` is Markdown with a strict, line-based layout. The program parses it and writes it back in one canonical form, so parsing and rendering round-trip to identical bytes.

```markdown
# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-k7q2m9 · rule
Leave `src/web/pricing/` alone.

- Why: The redesign branch rewrites it, so edits would conflict.
- Said by: Ana
- Recorded by: Sam
- On: 2026-12-04
- Applies to: paths `src/web/pricing/**`
- Until: branch `redesign` is merged
- Guard: remind
- Refs: `src/web/pricing/`

## Ended

### L-b3x8tt · decision
Use moment.js for dates.

- Why: It was already in the project.
- Said by: Sam
- Recorded by: Sam
- On: 2026-11-20
- Ended: 2026-12-04, superseded by L-9d2f4c
```

Rules of the format:

- An id is `L-` plus six lowercase letters or digits, drawn at random, so two branches cannot mint the same one. If two learnings have the same id, neither is used, and each later one is reported.
- A learning is a heading `### <id> · <kind>`, where the kind is `decision`, `rule` or `lesson`, then its statement on the next line, then one field per line, written `- Name: value`. `Why`, `Said by`, `Recorded by` and `On` are required. `Applies to`, `Until`, `Guard`, `Refs` and `Lives in` are optional. `Ended` is required under `## Ended` and refused under `## Active`. The program writes the fields in that order and reads them in any order.
- `Applies to` is one of `everywhere`, `paths <globs>`, `commands <patterns>`, `tasks <keywords>`. A learning without it applies everywhere, and the program leaves the field out when it says everywhere.
- `Until` is one of `date <YYYY-MM-DD>`, `` branch `<name>` is merged ``, `` tag `<glob>` exists ``, `` path `<p>` exists ``, `` path `<p>` is gone ``, or free text in double quotes for a condition only a person can confirm.
- Globs, patterns, keywords, the items of `Refs`, and the branch, tag or path of `Until` are written in backticks; a list separates them with commas, as in `` paths `src/api/**`, `src/db/**` ``. An item cannot hold a backtick. The ledger keeps items as written; what they match is up to the scope and end-condition code.
- `Lives in` is the instruction file the learning lives in, in backticks, and the date it was found there, as in `` `CLAUDE.md` since 2026-12-06 ``. The file is `CLAUDE.md`, `CLAUDE.local.md`, `.claude/CLAUDE.md` or a `.md` file under `.claude/rules/`, named from the project's root with `/`, with no `.` or `..` part, and a name the ledger can hold as an item in backticks; the date follows the last ` since `. The program records it ("Scope and delivery"); a new learning cannot come with it.
- `Guard` is `remind` or `block since <date>`. `Ended` is the date, a comma and the reason, as in `2026-12-04, superseded by L-9d2f4c`. A date is `YYYY-MM-DD` and must be a real day.
- A statement, a line of the intro and the value of each field are single lines of at most 500 characters. They must be valid UTF-8 and hold no control characters, no line or paragraph separators, and no invisible formatting characters, such as a zero-width space, a change of text direction or the tag characters that can hide text from a reader. The zero-width joiner and non-joiner are allowed, since emoji and some scripts need them. A statement cannot start with `#`, `- ` or a merge conflict marker, which would make it read as a heading, a field or a conflict. The program refuses to write any value that would read back as something else, so no field can forge a heading, a field or another learning.
- The text between the title and `## Active` is the intro. The program keeps a person's changes to it.
- The parser also reads a file that differs from the canonical form only in ways that lose nothing: a byte-order mark, CRLF line endings, blank lines, spaces and tabs at either end of a line, spacing inside a value, fields in another order, and a missing `## Ended` heading. The program writes it back in the canonical form, with LF line endings.
- A file larger than 1 MiB is refused whole. One of that size, of learnings or of lines the parser cannot read, parses in 16 to 50 ms on a laptop.
- A line the parser cannot read is reported with its line number at session start. The entry it belongs to is skipped, the others still work, and the program refuses to rewrite the file until the line is fixed, so a hand edit is never lost.
- The ended list keeps the 30 learnings that ended last, by their dates; of two that ended on the same day, it keeps the one higher in the list. Git history has the rest.

The parser's tests in `internal/ledger` fix the rest of the grammar, and `internal/ledger/testdata/every-form.md` holds every form.

The store in `internal/ledger` is the only code that reads or writes the file; a test fails if code anywhere else opens it. Its rules, each fixed by a test there:

- A new learning goes to the end of the active list, under an id drawn at random that no learning in the file has. A learning that ends moves to the top of the ended list. Several that end at once, as when their conditions are met, end in one change; one another session has already ended is skipped. A learning that supersedes another takes its place, and the other ends on the new one's date with the reason `superseded by <id>`.
- A `LEARNINGS.md` that is a symbolic link is refused wherever it points, inside the project too, and nothing is read or written through it. One that is not a regular file, or is read-only, is an error and is left as it is.
- A change that would make the file larger than 1 MiB is refused.
- A new learning is recorded by git's `user.name`, as git reads it in the project folder, and dated by the program's clock, in the clock's own time zone. A recorder or a date that comes with the learning is ignored. `Said by` is the name given, or else the recorder. Each new learning asks git again.
- A name, given or from git, keeps letters, marks, digits, the punctuation `.`, `,`, `-`, `'` and `’`, and the zero-width joiner and non-joiner. Any run of other characters becomes one space, and spaces at either end go, so a name cannot break the layout, forge a field or carry Markdown. A name with an `@` in it, a fullwidth or small one included, or with `at` between brackets, as in `ana (at) example.com`, is refused as an email address. So is a name left with no letter or digit, or one longer than 100 characters. A `Said by` that is refused refuses the learning.
- A new learning whose statement, `Why`, scope items, `Until` or `Refs` hold an email address is refused, and so is an end whose reason holds one. The error names the field and asks for the address to be left out, or for the person or team to be named instead. One expression finds an address inside text: Zod's `email`, MIT licensed, without its `^` and `$`, with a fullwidth or small `@` read as `@`. It also matches an SSH remote such as `git@github.com:org/repo.git`, which is refused too. A file a person edits by hand is not checked, like any hand edit.
- When git is not found, has no `user.name`, cannot be asked, or gives a name that is refused, the recorder is `unknown`. The session-start brief then says why and how to set a name, without repeating what git holds.
- The secret check reads the text a change adds: every field of a new learning together, or the reason a learning ended. For a new learning it also reads the names as they were given and as git gave them, since making a name safe can break a secret into pieces the check no longer knows.
- The program records, in one change, the instruction file each of many active learnings lives in, dated today, or that one lives in the ledger alone. A learning that already lives in that file keeps its date, and one that has ended keeps the field as it was.
- A caller may look at the ledger under the lock before a new learning is added or supersedes another, and refuse the change; `remember` refuses one close to what the project holds that way ("Keeping instructions clean").
- A change keeps the file's permissions. A new file gets those of any new file.

## Local state

`.claude/continual-learning/` holds what should not be committed. The folder contains a `.gitignore` with a single `*`, so it ignores itself and the project's own `.gitignore` is not touched. The program creates the folder, `.gitignore` first, the first time it has something to write. Reading creates nothing.

| File | Holds |
|---|---|
| `state.json` | Breach counts per guard, delivery counts per learning, time of the last checks, for each learning with a branch condition the last commit seen on the branch outside the default branch, and the count of sessions with, for each learning a hook gives, the session it last came up in (#54) |
| `sessions/<session id>.json` | Per-session flags: reminders already given and when the last was, the last 10 shell commands that failed with an excerpt of each error and a later command that worked, learnings already delivered, learnings that ended at a `Stop` and that Claude has not been told of. Removed after 14 days. |
| `errors.log` | The program's own errors, one line each. At 256 KiB it becomes `errors.log.old`, replacing the one before. |
| `lock` | Nothing. Every change to `state.json`, a session file or `LEARNINGS.md` holds an advisory lock on it. |
| `LEARNINGS.md.tmp` | A new `LEARNINGS.md` while a change writes it |

Every write here passes the same secret check as the ledger.

The rules for the folder and its files, each fixed by a test in `internal/state`:

- The folder must be a folder. If it is a symbolic link, the program refuses it wherever it points and writes nothing through it; its errors then go to stderr. Inside the project, its `.gitignore` would hide the target's new files from git. A `.claude` folder that is a link to elsewhere in the project is followed, and one that leads out of it is refused, since every path goes through `os.Root`.
- A session id is 1 to 128 letters, digits, `-` and `_`, starting with a letter or a digit. Any other id is refused, so no id names a file outside `sessions/`.
- The keys of `state.json` and the lists of rules and learnings in a session file hold ids of the same form, never free text. The secret check reads the keys in the order the file holds them, sorted, so two keys next to each other in the file are next to each other for the check.
- A branch's commit in `state.json` must be a commit id as git prints it: 40 hexadecimal digits, or 64 in a SHA-256 repository. Any other value is refused. The secret check does not read these values, since it would take any commit id for a random secret.
- A file that is not a regular file, is larger than 1 MiB, is not the JSON the program writes (a byte-order mark, a name given twice and invalid UTF-8 included), or holds an id of another form, is reset to empty, with one line in `errors.log`.
- A change is written to `<file>.tmp` and then renamed over the file, so a reader sees the old file or the new one, never part of either. There is no `fsync`.
- A change the secret check refuses is refused whole, and the file stays as it was, with one exception: a session's failed commands, the only free text a session file holds, are checked first, one by one, and a failure the check refuses is dropped, or all of them when a secret runs from one into the next. A failure passed the check when it was kept, but a `.env` file written since may hold a value it holds, and refusing the whole file would stop every later change to the session.
- At `SessionEnd` the program removes the files in `sessions/` last changed more than 14 days ago, by their modification time, a `.tmp` left by a write cut short included. It leaves folders and links in `sessions/` alone.

## Hooks

All hooks are command hooks that run the launcher with the argument `hook`, without a shell. Each event has one entry and no matcher, so every tool and every session source reaches the program.

| Event | What the program does |
|---|---|
| `SessionStart` | Evaluates end conditions and staleness. Records which instruction file each active learning lives in ("Scope and delivery"). Injects the brief: what the ledger is, the names of the tools, the active project-wide learnings that are not in an instruction file, and notices (rules that ended, lines that look stale, parse errors, lines of learnings that ended or are gone, root instruction files over their budget). Runs again after compaction. |
| `UserPromptSubmit` | Tells Claude, once, of the learnings that ended at a `Stop` of the session. Injects learnings scoped to a task the prompt mentions. Sets a per-session flag when the prompt has cues of a decision or correction, and adds a one-line nudge to record it. Stores no prompt text. |
| `PreToolUse` | Allows our own tools without a prompt. Refuses direct edits to the ledger and state folder, shell commands that run the person-only commands `end` and `unblock`, and an edit to an instruction file whose new content contains a secret: "Protected files" says how. Then the guards: stop once with the reminder, count a breach, or block ("Guards"). Then stops the first shell command of a session that a command-scoped learning without a guard matches, with the learning as the reason. |
| `PostToolUse` | After a `Read`, `Edit`, `Write`, `MultiEdit` or `NotebookEdit` of a file under a scoped path, injects the learnings for that path once per session. After a shell command succeeds, notes it for lesson detection. After a call of `remember` that recorded a learning, clears the session's cue flag. After an `Edit`, `Write` or `MultiEdit` of an instruction file, records which file each active learning lives in, so that one Claude just moved there is no longer delivered by a hook. |
| `PostToolUseFailure` | Records a failed shell command and a checked excerpt of its error for this session, as "Learning from failures" says. |
| `Stop` | Checks the end conditions again when the last check was 10 minutes ago or more, and ends the learnings whose condition is met. If the prompt had decision cues and nothing was recorded, asks Claude once to record it or move on. If a failure was followed by a command that worked and no lesson exists, asks once the same way. Never asks when `stop_hook_active` is true. |
| `InstructionsLoaded` | Gets no answer. The audit reads the instruction files itself, so it needs no record of which loaded. |
| `SessionEnd` | Forgets the session's failed commands, and prunes old session files. Must finish within the 1.5 second budget. |

The brief holds at most 9,000 characters, under the 10,000 a hook's context takes. Each learning is one line of at most 500 characters: its id, kind, who said it and when, the statement cut at 280 characters, why cut at 120, and its end condition. Line breaks in a learning or a notice become spaces, so no text can start a line of its own. When not every project-wide learning fits, the last line says how many were left out and that `recall` finds them. Lines of the ledger that cannot be read are notices with their line numbers, five at most, and the learnings they are in are left out.

Cues are read sentence by sentence. A sentence ends at a line break, and at `.`, `!` or `?` followed by a space, a closing mark or the end of the line, so the dots of `.env`, `./build.sh` and `v1.2` end nothing. A sentence that ends in a question mark is a question and has no cue, and code fenced with ```` ``` ```` or `~~~` is skipped. A dash, such as the `-` of a list item, breaks a clause as a comma does, and quote marks around a word are dropped. A cue is a word or phrase matched whole, ignoring case: words of a decision (agreed, decided, stick with), a rule (always, never, don't, make sure, we use, from now on), a preference (prefer, instead), a condition (until) and a correction (actually, that's wrong, and a sentence that opens with "No,"). "Don't" and "do not" count only where an order starts: at the start of a sentence or clause, or after words such as "please", "we" and "but", so "I don't know why" is no cue. "Never mind" and "as always" are no cues. A call of `remember` counts as a capture when its result starts `Recorded L-`. The backstop clears the flag when it asks, so it asks once per prompt with cues.

A hook never breaks a session. Any internal error, panic or timeout ends with exit code 0, no output, and a line in `errors.log`. The target for one hook call is under 50 ms.

The program reads at most 4 MiB of an event. It refuses an event that is longer, is not valid UTF-8, gives a field twice, or has a field of the wrong type. Field names must match exactly, case included, and unknown fields are ignored. An event it does not handle gets no answer and no log line. Each call has a budget of one second, reading included, which keeps `SessionEnd` inside its 1.5 seconds. An answer the event cannot take, such as a deny outside `PreToolUse` or a second request to go on at `Stop`, is dropped and logged. When `errors.log` cannot be written, the line goes to stderr, which Claude Code shows only in its debug log.

## Tools served to Claude

| Tool | Purpose |
|---|---|
| `remember` | Record a learning: kind, statement, why, said by, applies to, until, refs, and optionally what it supersedes and what it is distinct from |
| `end` | End a learning, with a reason, which is required |
| `recall` | Find learnings by text, path or command, with provenance, ended ones included |
| `guard` | Attach a guard to a rule, or switch it to block when the person reports repeated breaking |
| `audit` | Return findings on the instruction files and the ledger: stale references, likely duplicates, files over budget, scoped lines in a root file, lines of learnings that ended |

There is no tool that lifts a block.

`guard` takes `mode`, `remind` or `block`, and either `id`, the id of an active learning, or `instruction`, a rule quoted as it is written on one line of `CLAUDE.md`, `CLAUDE.local.md`, `.claude/CLAUDE.md` or a `.md` file under `.claude/rules/`, outside fenced code. With `instruction` it also takes `applies_to`, what the guard checks, and optionally `why` and `said_by`. An active learning that says the same as the line, ignoring case, gets the guard; otherwise the line is recorded as a rule first, and its why, when none is given, names the file and line. The scope must be one a guard can check, as "Guards" says, or nothing is written. The store dates a block. No call of `guard` sets a blocked rule back to remind, `end` refuses to end a blocked learning, and `remember` refuses to supersede one: each says that only the person can lift a block, and how. The store makes the last two checks inside the change, under the lock, so a block another session sets a moment before still holds. Given a line that an active learning already holds with another scope, `guard` refuses and names the learning's scope.

`remember` takes `applies_to` and `until` in the forms the ledger writes, and forgives missing backticks and the letter case of the first word. A refused call names the argument and writes nothing. The secret check runs over every argument first, so a secret refuses the call with the advice how to restate it whatever else is wrong. A command in `applies_to` must be one simple command, its words as the shell reads them, with no `&&`, `|`, `;`, quotes or redirection, or a regular expression: a pattern is matched against one simple command at a time, so `cd app && npm test` would match nothing. For a learning that ends when a branch is merged, `remember` also keeps the commit the branch is at, if git has the branch and it has a commit outside the default branch. It gives git one second for that, not a hook's 250 ms, and records the learning without the commit when git takes longer. `end` takes the id of an active learning and a reason. The store dates the end, and the reason passes the same checks as a learning's fields: one line of at most 500 characters, no email address and no secret. An unknown id points to `recall`, and an ended one says so. A secret in any argument refuses the whole call, and the error never holds the secret. The result gives the new id and asks Claude to mention the learning in one line. `remember` refuses a learning close to what the project holds, and takes `supersedes` and `distinct_from` to go on, as "Keeping instructions clean" says; for a learning that can live in an instruction file, the result asks Claude to add its line there, as "Scope and delivery" says. The result of `end` for a learning that lives in an instruction file asks Claude to remove its line. `recall` matches the words of its query as plain text, ignoring case, against everything a learning holds, ended ones included. The learnings that hold the most words come first, at most 20, and the result says how many more match. A path finds the learnings whose globs match it. A command finds those whose patterns match one of its simple commands, as `internal/shellcmd` splits it: a pattern matches a command that starts with its words, and its first word is compared by its last part, so `/usr/bin/npm install` matches `npm install`. With a path or a command, the result also counts the active learnings that apply everywhere, since they apply there too.

The server is marked `alwaysLoad` in the plugin's `.mcp.json`, so the five descriptions are in Claude's context from the start of each session and Claude calls a tool without looking it up. At startup the session waits up to 5 seconds for the server, then goes on and keeps connecting it in the background, for at most its 30-second connect timeout. The program starts in milliseconds. A first run has to fit in those 30 seconds, or that session runs without the tools: the download gets at most 20 seconds, and a build from source after it took about 5 more with an empty Go build cache (#66). The session-start brief still names the tools and says when to use them.

The input schemas and descriptions are in `internal/tools/catalog.go`. No schema allows a property it does not list. `recall` and `audit` are marked read-only. Every tool is marked as neither destructive nor reaching outside the project, because both hints default to true in MCP: an ended learning stays in the ledger, and the ledger is in git.

The `PreToolUse` hook allows a call of one of the five tools by its exact full name, such as `mcp__plugin_continual-learning_learnings__remember`. A tool with the same short name from another server or plugin gets no answer, so Claude Code asks as usual.

The server reads one message per line, up to 4 MiB; a longer line is read to its end, held to 4 MiB, and answered with an error. A message it cannot carry out gets the JSON-RPC error for it and one line in `errors.log`, since it may mean Claude Code has changed. Two kinds of message get no answer: notifications, and responses, since the server sends no requests. `server/discover` is answered "method not found" without a log line, because Claude Code expects that answer. Arguments that are not a JSON object, or are over 64 KiB, come back as an error result instead, which Claude reads and can correct. A tool that panics returns an internal error and logs the stack.

## Commands for the person

The person runs these in a terminal, as `continual-learning <command>`, in the project's folder or any folder below it. The project is the nearest folder at or above the working folder that holds a `LEARNINGS.md`, or else the top of its git repository, or else the working folder.

| Command | What it does |
|---|---|
| `list` | The active learnings, then the ended ones, each with its id, kind and statement, and a line with its scope, end condition, guard with its breach count, and end |
| `show <id>` | One learning as the ledger writes it, with its breach and delivery counts |
| `end <id> <reason>` | Ends a learning, a blocked one too, with the reason given, which passes the same checks as the `end` tool's |
| `unblock <id>` | Sets a blocked guard back to remind, resets its breach count, and lets every session be reminded of it once more. It fails for a learning that is not blocked. |
| `doctor` | Reports the program's version and path, git, the project, the ledger with each line it cannot read, and the state folder. Notes what the `audit` tool finds, from the same code. |
| `version` | Prints the release version |

A command exits with 0 when it worked, 1 when it failed and 2 when it was called wrongly. `doctor` fails when the ledger cannot be read whole, git is not on the `PATH`, or the state folder is refused; the audit's findings are notes. Claude may run `list`, `show`, `doctor` and `version` through its shell tool. The `PreToolUse` hook refuses a line that runs `end` or `unblock` ("Protected files"), since they end a learning and lift a block.

## Scope and delivery

Each learning reaches Claude by one route.

| Learning | Route |
|---|---|
| Permanent, applies everywhere | One line in `CLAUDE.md`, added by Claude as an edit the person approves |
| Permanent, applies to paths | A `.claude/rules/` file with `paths:`, added the same way |
| Has an end condition, or is scoped to a command or task, or carries a guard | Stays in the ledger and is delivered by hooks |

A learning can live in an instruction file when it is permanent, with no end condition, carries no guard, and applies everywhere or to paths. When `remember` records one, its result gives Claude the line to add, the statement followed by the id in brackets, as in `- Use pnpm for package management. (L-k7q2m9)`, and the file: `CLAUDE.md` for a learning that applies everywhere, and for one scoped to paths a file under `.claude/rules/` named for the letters and digits of its first glob, at most 60 characters, as `.claude/rules/src-api.md` for `src/api/**` and `.claude/rules/go.md` for `**/*.go`, or another rules file with the same paths. A new rules file starts with frontmatter whose `paths:` lists the globs; a glob that names a folder gets `/**`, since in the ledger it holds everything under it. Claude makes the edit with its file tools, so Claude Code asks the person to approve it unless they accept edits already. If they refuse, the learning stays in the ledger and takes the hook route.

The program finds where learnings live at each `SessionStart`, and after an edit of an instruction file. A line of an instruction file, outside fenced code and the frontmatter of a rules file, holds an active learning when it names its id, or when it says its statement, letter case and spacing aside, in a file Claude Code loads wherever the learning applies: `CLAUDE.md`, `CLAUDE.local.md` or `.claude/CLAUDE.md`, or for a learning scoped to paths the rules file named for it. A file whose name the ledger cannot hold is left out. The program records the file in `Lives in`, and the brief and the scoped deliveries leave the learning out, so it reaches Claude by one route; the brief counts how many live in the instruction files. When no line holds a learning that `Lives in` names a file, the field is cleared, the hook route takes the learning back, and a notice asks Claude to propose ending it if its line was removed on purpose; after an edit, the notice comes with the edit's `PostToolUse`, since the next session start finds the field cleared. A line that names a learning that ended, and no active one, gets a notice that proposes removing the line, or replacing it with the line of the learning that superseded it. When the ledger has lines the parser cannot read, the program writes nothing, but the brief still leaves out what the instruction files hold. A guard and an end condition still act on a learning that lives in an instruction file; only its delivery stops.

Superseding a learning that lives in an instruction file, or a line of one, gives Claude the line to put in its place, whatever the new learning's scope, end condition or guard, since the person keeps that rule there; a guard and an end condition act on it there as on any learning. Only a learning that can live in an instruction file and belongs in another one, as a learning scoped to paths belongs under `.claude/rules/` rather than in `CLAUDE.md`, moves there, and Claude is asked to remove the old line. Ending a learning that lives in an instruction file asks Claude to remove its line.

The hook route differs by scope, because of when hook context arrives. A path-scoped learning is injected after Claude first reads or edits a matching file in a session. A task-scoped learning is injected with the prompt. A command-scoped learning has to arrive before the command, so the first matching call in a session is denied with the learning as the reason, and the repeat passes. A learning that carries a guard gets the guard's reminder instead, and there the repeat is a breach ("Guards").

Path globs support `*`, `**` and `?`, are matched against paths relative to the project root, and can never match outside it. `**` spans any number of folders, none included; `*` and `?` stay inside one name; a glob that names a folder, with or without its trailing slash, holds everything under it. Letter case is ignored, as the disks of macOS ignore it. Unicode forms are compared as written: the standard library has no normalization, so a name typed with a composed é does not match one written as e and a combining accent. A file is matched by where it really is: a relative path is read from the folder the call was made in, and links are followed as far as they exist, each `..` taken after the link before it, as the system does. So a link into the project matches and a link out of it does not. The root is found among the folders that hold the file by what it is, not by how its name is written, so a link to it, or its name in another letter case on a disk that ignores case, still finds it.

Command patterns are sequences of words matched against each simple command in a shell line, after `internal/shellcmd` has split the line into simple commands, as "Protected files" describes, and removed wrappers such as `env VAR=x`, `command` and `sudo`. In `cd dir && npm test`, `cd dir` is a command of its own. The first word is compared by its last element, so `/usr/local/bin/npm` is `npm`. A word may hold `*` and `?` as a glob does, so `np?` matches `npx`, except that they match a slash too: a command's words are not paths, and `git push origin *` matches `feature/x`. A word that is not a well-formed glob, such as the `[` of `[ -f`, is plain text. Other words are compared as written, letter case included, as the shell runs them. A pattern between slashes, such as `/^git (push|tag)( |$)/`, is a regular expression, matched against each simple command with its words joined by single spaces; one that does not compile matches nothing. Go's `regexp` runs in linear time, so a pattern from a committed file cannot hang a hook. A scope is a reminder, not a fence: the shapes of a line that the pattern `npm install` catches and those it misses, such as `$(echo npm) install` or `npm i`, are listed in `solution/internal/scope/testdata/caught.txtar` and `missed.txtar`, and the tests read both.

Task scope is keyword matching on the prompt. Words are compared ignoring case, the words of a keyword must follow one another, and a possessive 's is dropped. A word matches its English plural either way, roughly: with s, with es, or with ies for a final y, when the singular has three letters or more. So `migration` matches "two migrations" and "the migration's down step", `category` matches "categories", and none matches "immigration" or "migrator". The rule is rough: `new` matches "news".

A delivery lists each learning as the brief does, under a line that says why it came, and stays under the brief's 9,000 characters, counting the learnings it leaves out and pointing to `recall`. The session file records the ids delivered, so each learning comes once per session, and `state.json` counts the deliveries for the audit. Only the learnings a delivery lists are recorded and counted; those it had no room for come with the next call that matches them. Compaction and `/clear` take what was delivered out of Claude's context, so at `SessionStart` from either the session's record of deliveries and guard reminders is cleared and the learnings can come again; a resumed session keeps its context and its record. The stop before a command says to take the learning into account and to run the command again if it still fits. The protect check comes first: a line refused for changing LEARNINGS.md is refused for that alone, and the learning waits for the next matching line. A hook's stop holds in every permission mode, bypass included.

## End conditions and staleness

| Condition | How it is checked |
|---|---|
| `date` | Against the program's clock, in its own time zone, as the store dates every change. A learning ends on its end date, not the day after. |
| `branch <name> is merged` | A commit the plugin saw on the branch, outside the default branch's history, is now in it. That commit is the branch's tip, local or else on the remote `origin`, or, once the branch is gone, the one kept for it. The default branch is the one `origin/HEAD` names, and the local `main`, or else `master`. A branch with no commit of its own is not merged when the default branch moves past it. When it cannot be shown, as after a squash merge or a rebase, Claude is asked to confirm with the person. |
| `tag <glob> exists` | `git tag --list`, where `*` also matches a `/` |
| `path <p> exists` / `is gone` | A file check inside the project root |
| Quoted text | Never checked by code. Shown with the rule; Claude ends it through the `end` tool when the person says it happened. |

Conditions are evaluated at session start and at `Stop`. The program never runs a command taken from the ledger: the file is committed and shared, so a line in it must not be able to execute anything. Git is called with a list of arguments, never through a shell. A branch is passed as a full ref, such as `refs/heads/<name>`, and a tag's glob after `--`, so a name with shell characters or a leading dash is only a name. A branch name git would read as more than a name, with `^`, `~`, `..`, `@{` or a glob, matches no branch. A path is read through `os.Root`, so one that leads out of the project, by `..`, by being absolute or through a link, cannot be checked.

How the checks run:

- At session start every condition code can check is checked, and at `Stop` again when the last check was 10 minutes ago or more. A ledger with no such condition is only read, and nothing is written.
- A learning whose condition is met moves to the ended list, dated by the store, with the condition as its reason, such as `` branch `redesign` is merged `` or `its end date 2026-12-31 came`. The brief says it ended and no longer lists it; one that ended at a `Stop` is told with the session's next prompt. Either way Claude is told once.
- A check answers met, not met, or cannot tell. Cannot tell ends nothing, and the condition is checked again the next time: outside a git repository, with no default branch the plugin knows, or when git takes longer than 250 ms in one check. A git call still running when the 250 ms are up is stopped.
- Git is asked for the tips of every branch the conditions name in one call, `git for-each-ref`, and for those merged into the default branch in one more for each of its commits. Only a branch that is gone costs calls of its own. The conditions are checked in a random order, so when git runs out of time, those left get their turn in a later check.
- Every learning that ends in one check ends in one change of the ledger. A session start with 900 conditions, 300 of them met at once, and a 5,000-line `CLAUDE.md` takes 118 ms on the development Mac.
- `state.json` keeps, for each learning with a branch condition, the last commit seen on the branch outside the default branch: from `remember`, when the branch has a commit of its own, and from each check. So a branch merged and then deleted is still told merged, by a merge commit or a fast-forward. A learning's commit is dropped once it ends, and kept while the ledger cannot be read, or when the learning is newer than the ledger the check read.
- When a branch is gone, and the commit kept for it is not in the default branch or none was kept, the brief asks Claude to confirm with the person and to call `end` if it was merged. So it does when the branch points into the default branch at a commit the plugin never saw on it. It asks once a week at most for each learning, and three questions at most in one brief; the others wait for a later session.
- What ended at a `Stop` is told with the next prompt only once the ledger can be read; until then it is kept for a later prompt. If only some lines cannot be read, the learnings it can read are told.
- Several learnings that end at once end in one change. When the store refuses a reason, as one that looks like a secret, they are ended one by one, so the others still end; when it refuses the file, none is tried again.

Staleness has two sources. A learning's `Refs` are checked for existence. Instruction files are scanned for path-like text in backticks, for `npm`, `pnpm` and `yarn` script names checked against `package.json`, and for `make` targets checked against the `Makefile`. Findings go to Claude at session start with the file and line, and Claude proposes the edit.

What counts as stale, each case fixed by a test in `internal/stale`:

- A path is one word, relative, with a slash, a file extension or a leading dot, and no URL, glob, variable or option. It is stale when it is not there. A path without an extension, such as `and/or` or `feature/x`, counts only when its first folder exists. A version number such as `v1.2.3` is no path, and `Node.js` is a product, not a file. A path with `..` or one that is absolute is not checked.
- `npm run <s>`, `npm test`, and `pnpm` or `yarn` with a script name are stale when the `package.json` at the root has no such script. With no `package.json` at the root, as in a monorepo, or one that cannot be read, nothing is flagged.
- `make <target>` is stale when the `Makefile` at the root has no such target. The target is the first word that is no option, no option's value, such as the folder after `-I`, and no assignment. A `make` that reads another folder or file, with `-C`, `-f` or their long forms, is not checked. With no `Makefile` at the root, nothing is flagged. A `Makefile` with an `include`, a pattern rule or a variable in a target may make any target, so it flags nothing.
- A missing path that git ignores, such as `.env`, is made on each machine, so it is not flagged. Outside a git repository, or when git takes longer than 250 ms to say, it is.
- The instruction files are `CLAUDE.md`, `CLAUDE.local.md` and `.claude/CLAUDE.md` at the project's root, and the `.md` files under `.claude/rules`, 200 at most. A `CLAUDE.md` in a subfolder is not scanned, since Claude Code loads it only when it reads files there. Fenced code is skipped, as is a file over 1 MiB or one with a NUL byte. A 5,000-line `CLAUDE.md` with two 1 MiB rules files is scanned in about 120 ms.
- A learning is flagged once, for the first of its `Refs` that is gone. Claude is asked to propose to the person to update it, with `remember` and `supersedes`, or to end it.
- The lines of instruction files are listed under one notice that asks Claude to propose a fix for each and, once the person approves, to replace the line and add no second one that contradicts it.

The brief lists at most 10 notices and counts the rest. They come in this order: lines of the ledger that cannot be read, questions about gone branches, learnings that ended, a recorder git cannot name, learnings whose references are gone, and stale lines of instruction files. The brief lists three learnings that ended one by one, and the rest by id in one more notice, so every question and every learning that ended fits within the 10.

## Guards

A guard sits on a rule whose scope code can check: command patterns, matched against each simple command of a Bash call as "Scope and delivery" says, or path globs, matched against the file a call of Edit, Write, MultiEdit or NotebookEdit changes. A rule that applies everywhere or to a task cannot have one, since only a model can judge it, and the `guard` tool says so. Nor can a pattern that would match every call, such as `*`, `**` or `/.*/`, or a regular expression that does not compile.

1. In `remind` mode, the first matching call in a session is denied. The reason carries the rule, who said it and when, and why, and says that running the call again anyway breaks the rule and blocks it.
2. If Claude makes a matching call again in that session, the hook lets it pass, and that is the breach: the count in `state.json` goes up by one. It counts in every permission mode, also when the person then refuses the call at a permission prompt, since Claude made it after the reminder. A matching call within a second of the last reminder is reminded too, and breaks nothing: Claude sends several calls at once, and their hooks run before it has read the reminder, while a call it makes after reading one takes a turn of the model.
3. With one breach on record, the guard switches to `block since <date>` in the ledger, dated by the store. Every later matching call is denied, in every session and every permission mode, bypass included. The reason says that only the person can lift it.
4. The `guard` tool attaches a guard, or switches one to block at once when the person reports that the rule keeps being broken.
5. A block ends when the rule ends, when the person runs `continual-learning unblock`, or when they edit the ledger by hand.

No tool lifts a block. Claude's tools refuse every route to it, as "Tools served to Claude" says, the hook refuses a shell line that runs `end` or `unblock`, and the ledger and the state folder are protected files.

A call that is stopped breaks no rule: a call reminded of one rule is no breach of another it repeats, and nor is a call that the stop before a command denies. Compaction and `/clear` take the reminders out of Claude's context, so after either the next matching call is reminded again; a resumed session keeps them. When the session file cannot be written, a guard reminds at every matching call and counts no breach, since it cannot tell a repeat. A learning that carries a guard reaches Claude through the guard, and the stop before a command is not given again for it.

Matching text is a tripwire, not a boundary. `solution/cmd/continual-learning/testdata/guards.txtar` holds the adversarial corpus: calls a guard blocks, and calls it lets through, each with one line on why. With the scope corpus, `caught.txtar` and `missed.txtar`, it drives the tests, and the README's lists of what is caught and what is not come from the three.

## Learning from failures

`PostToolUseFailure` records the failed command for the session. When a later command in the same session succeeds and no lesson covers the failed one, the `Stop` hook asks Claude once whether the failure reflects how the project works. Claude decides and, if so, records a lesson scoped to the failed command. A lesson is delivered like any learning scoped to a command: the next session's first attempt at the failed command is stopped with the lesson.

The rules, each fixed by a test in `internal/lesson` or of the hooks:

- Only a shell command that ran and failed counts: its error starts `Exit code N`. One that a hook or the person refused, or that timed out, does not, nor an interrupted one, nor one whose every simple command only looks around, such as `grep` with no match, `ls` of a missing file, `test -f`, `cd` or `git status`: such a failure says nothing about how the project works.
- The session file keeps the command on one line, at most 500 bytes, and the start of its error, at most 300 bytes, in place of an earlier failure of the same command, and the last 10 failures at most. Both are cut before the word that crosses the limit, so a secret is kept whole, where the check sees it, or not at all. A command that the secret check refuses is not kept; an error that it refuses is kept without its excerpt.
- A later shell command that worked is kept with a failure when it may be the way round it: another command, not one that only looks around, with a word in common. Only the simple commands that do more than look around count, the program by the last part of its path, and options do not. So `pnpm test` pairs with `npm test` and `make release` with `make deploy`, and `git status`, `git log` or `cd app && make build` pair with neither. A failure keeps the last three such commands, since the way round tends to come after the commands that set it up, and keeps them when the same command fails again. The same command working is a retry: the failure passed by itself, and it goes. A command put in the background has only started, and counts for nothing.
- At `Stop`, unless `stop_hook_active` is true, the paired failures that no active learning scoped to a matching command covers are asked about in one question. It names each failed command, its excerpt and the commands that worked, and the simple commands a lesson about it applies to: for `cd app && npm test`, `npm test`, since a pattern is matched against one simple command at a time. It asks Claude to record a lesson with `applies_to` set to those, or nothing for a one-off such as a network timeout. Every paired failure is then forgotten, so each is asked about once. When the ledger cannot be read, `Stop` cannot tell what is covered: it asks nothing, forgets nothing, and logs why. The question and the capture backstop go in one answer when both apply.
- At `SessionEnd` the session's failures are forgotten. Nothing of a failure outlives its session unless it became a lesson.

A correction from the person takes the prompt nudge: the nudge and `remember`'s description say that a correction of which command to run is a lesson that applies to the command it corrects.

## Keeping instructions clean

On `remember`, the program compares the new statement with active learnings of the same scope and with lines of the instruction files, using normalised word overlap. If something close exists, the write is refused and the candidates are returned. Claude then calls again with the id to supersede, or states that the two are distinct. Whether two statements contradict is Claude's judgment; forcing the choice is the program's job.

The words of a statement are compared in lower case, without words that say little about what a rule is about, such as "the", "always", "never", "use" and "instead", and with a plural and the endings -ed and -ing taken off, roughly. Negations are among the words left out, since "always push to main" and "never push to main" are about one thing. A path, a version or a name with dots or dashes, such as `moment.js` or `date-fns`, is one word. Two statements are close when they have the same words, or share two or more that are at least half of all their words, so "Use npm for package management" and "Use pnpm for package management" are close, and "Run the tests with pnpm test" and "Run the linter with pnpm lint" are not.

Two learnings have the same scope when both apply everywhere, or both are of one kind with an item in common, letter case aside. Lines of the instruction files, outside fenced code and the frontmatter of a rules file, are compared only with a learning that applies everywhere or to paths, which an instruction file can hold. A heading is no candidate, and nor is a line that holds an active learning, as "Scope and delivery" says: that line is the learning. The refusal lists at most five candidates, the closest first, each with its key: the id of a learning, or a line as `file:line`, such as `CLAUDE.md:3`, with its kind and scope or its file, and what it says. `supersedes` takes either key. Superseding a line records the learning as new, with nothing to end, and asks Claude to replace the line ("Scope and delivery"); a line that holds an active learning stands for that learning. `distinct_from` lists the keys of candidates the learning neither repeats nor replaces. The check runs inside the store's change, under the lock, so a learning another session records a moment before is seen.

The audit, which the `audit` tool and `doctor` both report, finds:

- lines of the instruction files that say what an earlier line says, in the same words as the comparison above reads them, within a file or across files;
- active learnings close to an earlier one of the same scope, which may repeat or contradict it;
- `CLAUDE.md`, `CLAUDE.local.md` or `.claude/CLAUDE.md` over its budget of 200 lines, since Claude Code loads them whole in every session;
- lines of those files that apply only to some paths, which belong in a file under `.claude/rules/`: a line that opens by naming a path, as "In `src/api/`, validate every request body", or "Under src/web:";
- lines that name a learning that has ended;
- references to what is gone, of learnings and of lines, as "End conditions and staleness" says;
- learnings that have not come up in the last 30 sessions, as "Learnings that never come up" says.

The session-start brief gives a notice for a root instruction file over its budget, which names the lines that apply only to some paths and proposes the file under `.claude/rules/` to move them to.

### Learnings that never come up

A learning that never comes up may no longer matter, and it still costs a place in the ledger and in every comparison (#54). A learning comes up when a hook gives it to Claude or `recall` returns it. The plugin counts this for an active learning that applies to paths, commands or a task, has no guard, and lives in no instruction file, and lists no other. One that applies everywhere is in every brief, and one that lives in an instruction file is loaded by Claude Code, so neither is ever given. A guarded rule is not given before a command, since its guard reminds instead, and the person chose to enforce it, so it is not for the audit to question.

`state.json` counts the sessions started in the project on this machine, the `SessionStart` events whose source is `startup`; resuming, `/clear` and compaction go on a session. For each learning it counts, it keeps the session the learning last came up in: a hook's delivery, or a `recall` that lists it. A learning gets its first value at the start of the first session that sees it, so a new learning, or a fresh clone, starts its count then. The value of a learning that is no longer counted is dropped. A session is counted only when the ledger can be read whole and holds a learning to count, so a project with nothing to count gets no state folder. A headless run, `claude -p`, starts a session too, and counts. The count comes after the brief is ready and waits at most 200 milliseconds for the state lock, so it never costs the session its brief; a session it could not count is logged. `recall` waits as long to note what it returned, and answers without the note when it cannot.

The audit lists each counted learning that has not come up in the last 30 sessions, with its kind and scope, and tells Claude to ask the person whether it still matters, and to end it only if they say so, with their reason. Nothing ends on its own. Claude often calls `recall` to look at a learning the audit lists, and that counts as its coming up, so a learning is listed once in 30 sessions, not at every audit until the person answers. The counts are per machine, since the state folder is not in git, so a learning a teammate's sessions use may still be listed. `recall` keeps its note in the state folder, which is the plugin's own record, not a change to the project, so the tool stays marked read-only.

## Secret checks

Four layers, in `internal/scrub`, run in this order. The first that finds something rejects the whole write. The message names the layer and what the text looks like, such as "a GitHub token", and never the value.

The check reads the text of one write, such as the fields of a learning, in several forms: each field as written; with its backslash escapes undone, as a log record or a JSON string writes them; with percent-encoding decoded; with each stretch of 12 or more base64 characters decoded, when it decodes to readable text; and all fields joined, with spaces, line breaks and invisible characters such as a zero-width space taken out. The joined form catches a token spaced out or split over two fields. Only the format and value layers read it.

1. Known formats: Anthropic, OpenAI, GitHub, npm, AWS, Slack, Stripe, Google, GitLab, Hugging Face and SendGrid keys and tokens, Slack webhook addresses, Stripe webhook secrets, JSON Web Tokens, private key blocks, credentials inside URLs, bearer tokens, and `Authorization: Basic` headers that decode to a user and a password. Each expression names only the parts every token of its kind has, so a new length still matches. A match whose random part is a placeholder passes: elided with `...`, in angle brackets, a variable such as `$X`, `${X}` or `{{x}}`, a word such as `example` or `your`, `xxxx`, or fewer than four different characters. Each expression runs only near its prefixes, such as `ghp_`, so the time the check takes grows with the length of the text and no faster.
2. A value given to a name that looks secret. A name is split into words at punctuation and changes of case, so `DB_PASSWORD`, `apiKey` and `x-api-key` read alike. A strong name holds `password`, `passwd`, `passphrase`, `pwd`, `pass`, `secret`, `token` or `credential`, or `key` after a word such as `api`, `access`, `private`, `signing`, `session` or `client`. A name with `key` alone is weak. A name that ends in a word about the secret rather than the secret, such as `url`, `file`, `id`, `path` or `ttl`, does not look secret, and neither do `PWD` and `OLDPWD`. The layer reads `name=value`, `name: value`, `name := value`, `name => value`, quoted names and values, and `name is value` in prose. The value of a strong name counts unless it is under 6 characters, a placeholder, a reference such as `process.env.API_KEY` or `GITHUB_TOKEN`, code, or one word. Words joined together count from 16 characters, as a passphrase. In prose the value must also mix letters and digits or hold a symbol, since "the token is stored" holds no secret. The value of a weak name counts when it is a UUID or looks random.
3. Exact matches against values from the project's `.env` and `.env.*` files and from environment variables with strong or weak names. The values are read into memory for the comparison and never stored. The check keeps the value of a strong name unless it is under 8 characters, a placeholder, or one word under 16 characters. Of any other name it keeps a value only when the value looks generated: 16 or more token characters, letters with digits or in both cases, high entropy, and pieces shorter than words. That test lets through 0.2% of random 20- and 28-character base62 values. It would also hold back 13% of the Go standard library's identifiers of 16 characters or more, but a value is refused only where it appears whole. The check also keeps the password inside a URL and each random-looking piece of a value, such as the random part of a webhook address. It reads lines that are commented out, and follows a symbolic link. It skips a folder or a named pipe called `.env`. A `.env` file that cannot be read, or is larger than 1 MiB, is an error, and the write is refused: the check fails closed.
4. Strings of 20 or more characters that look random: runs of letters, digits and `+/=_-`, split where an `=` gives a name its value. A run of hex needs a digit, a letter and an entropy of at least 0.7 of the most its length allows. Any other run needs an entropy of at least 0.8 of the most for its length and alphabet. It must also break into pieces under 2.8 characters long on average, where an identifier breaks into words, or, written in one case, have digits in two or more places and fewer than 35% vowels. A UUID passes: its hex and four hyphens never reach that entropy. A full SHA-1 or SHA-256 in hex passes when a word for a hash comes within 32 bytes before it on its line: `commit`, `commits`, `sha`, `sha1`, `sha256`, `sha512`, `hash`, `revision`, `rev`, `checksum`, `digest`, `git`, `blob` or `tree`.

On 2,000 random strings of each kind, the fourth layer misses 4.3% of 20-character base62, 0.7% of 32- and 40-character base62, 0.2% of 44-character base64, 0.3% of 20-character hex, none of 32- or 40-character hex, 5.3% of 32 lowercase letters and digits, and 12.4% of 32-character base32. Of 4,890 identifiers of 20 characters or more and file paths from twelve standard library packages, it refuses 5, all names of TLS cipher suites. On 1.5 MB of hostile text the check takes at most 120 ms, against a budget of 500 ms: half of the second a hook call has.

Every write of text that is not fixed in the code goes through the check. A test type-checks the program and finds each call that puts bytes on disk, and each `*os.File` handed on as something that can write. It fails if the function making the call does not call the check, or is missing from the list of writers the corpus is pushed through. An `errors.log` record that holds a secret is replaced by one line that says a record was withheld and names the layer. A record the check cannot judge, because a `.env` file cannot be read, is replaced the same way.

The corpus, in `internal/scrub/scrubtest/testdata`, holds the formats and disguises as templates whose random parts are filled in when a test runs, so the repository holds nothing that looks like a real token. Each entry says whether the check must reject it, and by which layer, or let it through. Tests run every entry with eight seeds, push every entry through every writer, and plant each rejected entry in text a fuzzer chooses.

The check does not catch these disguises, each an entry of the corpus:

- A secret cut into pieces with words between them.
- A secret cut into pieces kept in fields that are not next to each other.
- A secret with a character after each of its own.
- A secret written with look-alike letters from another alphabet.
- A password that is one plain word, given in prose.
- A passphrase of words in .env under a name that does not look secret.
- A secret in the form of a UUID, with no secret-looking name before it.
- A random hex string after a word for a hash.

## Protected files

`internal/protect` decides, at `PreToolUse`, on calls of Edit, Write, MultiEdit, NotebookEdit and Bash. For any other tool it gives no answer, and Claude Code decides as it would without the plugin.

What it refuses:

- Any change to `LEARNINGS.md` at the project's root, or to `.claude/continual-learning/` or anything in it, whatever the new text. The reason says that only the plugin's tools change the ledger, and names `remember`, `end` and `guard`. Reading stays allowed.
- A shell line with a simple command that may run the program's `end` or `unblock`: `end` or `unblock` after a word holding `continual-learning`, in any letter case, wrappers such as `env` taken off. It fails closed on a command whose name is known only when the line runs, such as `$p`, `$(…)` or a glob, and on `go run`, which builds the program under any name: `end` or `unblock` after either is refused too. The reason says the commands are for the person, in their own terminal.
- A change to an instruction file whose new text the secret check refuses: `content` for Write, `new_string` for Edit, each `new_string` for MultiEdit, `new_source` for NotebookEdit. An instruction file is `CLAUDE.md` or `CLAUDE.local.md` in any folder, or any file below a `.claude/rules/` folder. The reason names the layer and what the text looks like, never the value. When the check cannot run, such as with a `.env` file over 1 MiB, the change is refused: the check fails closed.

How it reads a path:

- A relative path is taken from the folder the event gives as `cwd`, or else from the project's root.
- A path is compared as written, and with its symbolic links resolved: those of the longest part of it that exists, and a link that leads to nothing by its text, since a write through it creates its target. It follows at most 40 links, and resolves no path over 4,096 bytes, which the system would not open.
- Names compare without regard to letter case, as they do on the disks of macOS and Windows.
- A path that is the ledger by another name, such as a hard link, is found by comparing the file itself.

How it reads a shell command. `internal/shellcmd` splits a line into simple commands as bash reads it: at `;`, `&&`, `||`, `|`, `&` and line breaks, and inside `( )`, `{ }`, `$( )`, backticks, `<( )` and `>( )`. It reads the script given to `sh -c`, `bash -c` and the like, and to `eval`, 8 levels deep at most. It reads the substitutions inside `${ }` and `$(( ))`, and in the body of a here-document whose delimiter is not quoted, and skips any other body. It drops reserved words such as `if` and `do` and assignments before a command, and takes off the wrappers `command`, `builtin`, `time`, `exec`, `nohup`, `env`, `sudo`, `doas`, `nice`, `timeout` and `stdbuf`. It follows `cd`, `pushd`, `popd`, `env -C` and `sudo -D`, so each name is read from the folder its command runs in; a `cd` in a pipeline or in the background changes nothing, as in bash. A word that changes when the line runs, such as `$f`, `$(…)` or `{a,b}`, is marked as unknown, and a glob such as `LEARN*` is kept as a pattern. A pattern is matched against the protected paths, the instruction files at the root, and the folders that hold them.

For each command, `internal/protect` finds the files it writes or removes:

- the target of each redirect that writes, such as `>`, `>>`, `>|` or `&>`;
- the files of commands that change files: `tee`, `cp`, `mv`, `install`, `rsync`, `scp`, `ln`, `rm`, `rmdir`, `unlink`, `shred`, `trash`, `dd of=`, `sed -i`, `awk -i inplace`, `sort -o`, the second file of `uniq`, the starting points of `find` with `-delete` or `-exec`, and the files of the command `-exec` runs;
- the files of `git checkout`, `git restore` (but not of `--staged` alone), `git rm`, `git mv` and `git clean` (but not with `-n`), from the folder `git -C` gives;
- every word of a command not known to only read, such as `perl` or `python3`, and the value after `=` in each of its options. `cat`, `grep`, `ls`, `echo` and 68 other commands are known to only read, and so is `sed` without `-i`. Any other git command, such as `git add` or `git commit`, is taken to change no file it names.

It refuses a command that writes or removes the ledger or anything in the state folder, or that removes or moves the project, a folder above it, or its `.claude` folder. A command that writes to an instruction file has its whole line put through the secret check. A line is refused as too long to check when it has more than 10,000 commands, 10,000 file names to check or 100,000 words, or a command after more than 64 changes of folder. `shellcmd` stops reading at 100,000 words, so no line makes it build more words than that. Past the hook's second, the hook gives no answer and the command runs. These limits keep the check well inside that second. On 3 MiB inputs it takes at most 82 ms on the development Mac. CI's Linux machine has taken about five times as long as the Mac on the same input.

Besides the cases of each rule, a test runs 2,052 commands with bash, each in its own copy of a project, and fails if one changes a protected file that the check let through. 1,650 of them change one. Fuzz tests check that any line splits the same way twice, within a bound on its words, and that the check answers every line without an error.

## Concurrency

Several hook processes, the tool server and more than one session may touch the same files. Every write takes an advisory lock on a lock file in the state folder, re-reads the file, applies the change, and replaces the file by rename. The tool server never caches the ledger across calls.

A change to `LEARNINGS.md` writes the new file to `.claude/continual-learning/LEARNINGS.md.tmp` first, where the folder's `.gitignore` hides it if the change is cut short. Unlike a state file, the new file is synced to disk before the rename, and the project folder after it, so a change that returned is not lost to a crash of the machine. A state folder that is a symbolic link is refused, so it stops changes to the ledger too.

The lock is `flock` on `.claude/continual-learning/lock`, tried every 2 ms until the caller's deadline, such as the second a hook call has. A change that cannot get the lock in time is not made, and the caller gets the deadline's error. `errors.log` is the exception: it takes no lock, since each record is one write to a file opened for appending.

## Go conventions

- Go 1.27, pinned with a `toolchain` line. Code follows [Effective Go](https://go.dev/doc/effective_go), the [Go Code Review Comments](https://go.dev/wiki/CodeReviewComments) and the [module layout guide](https://go.dev/doc/modules/layout).
- Errors are wrapped with `%w` and checked with `errors.Is` and `errors.As`. Logging uses `log/slog`. File access inside the project goes through `os.Root`, so a path from the ledger cannot escape it.
- Tests are table-driven and use `t.TempDir`, `t.Context` and subtests. No assertion libraries.
- For AI-assisted work on this repository, the official tool is the `gopls` MCP server ([documentation](https://go.dev/gopls/features/mcp)); `gopls` 0.24.0 is installed. The Go team publishes no agent skills as of this date, so the repository's `CLAUDE.md` will point agents at the documents above and at the [fuzzing guide](https://go.dev/doc/security/fuzz/).

## Testing

Tests are written before the code they cover. Every issue names its positive, negative and adversarial cases, and an issue is done only when they pass.

| Layer | What it proves | How |
|---|---|---|
| Unit | Each package's logic | Table-driven tests with the standard `testing` package, run with `-race` |
| Fuzz | Parsers and matchers survive hostile input | Native Go fuzzing for the ledger parser (round trip, no panic), the secret check (a secret it rejects on its own is rejected whatever text surrounds it), the shell splitter, the glob matcher and the event decoder |
| Contract | The program speaks Claude Code's hook protocol | Real hook payloads, recorded with `make record-payloads`, replayed against the built binary as a subprocess; golden outputs |
| Git integration | End conditions and provenance | Real repositories created in temporary folders |
| Tool server | The MCP protocol handling and each tool | Requests written to the server over in-process pipes, the requests Claude Code sent in a real session replayed, and one run of the built binary over real stdio |
| Launcher | Download, checksum, fallback | The script run under `dash` and `bash` against a local HTTP server, with only the tools each case allows on the PATH: the first run and the cache, the override, each downloader and checksum tool, unsupported platforms, no network with and without Go, wrong, truncated and HTML downloads, a missing checksum, eight launchers racing, odd `VERSION` files and plugin paths, the wait after a failure, and a stop in the middle of a download |
| Release | A tag publishes only what its source builds | `make release-verify` on a copy of the module: it passes on the source its `checksums.txt` came from, and fails for a tag that does not name `VERSION`, a changed checksum, a changed source and a missing `checksums.txt`. The release notes program has table tests and a fuzz target, and a test runs the command its notes give for checking a download, with `sha256sum` and with `shasum`, on the released file and on a changed one |
| Adversarial | Secrets, guard evasion, tampering, hostile ledger | Corpora kept as test data: secret formats and disguises, command variants, attempts to edit the ledger through other tools, oversized and malformed ledgers, concurrent writers |
| End to end | The scenarios in the product spec | A Go test driver that runs real `claude -p` sessions the way `try-plugin` does, several sessions per scenario in one temporary project, each scenario repeated; asserts on the ledger, on the denials Claude Code reports and on the answer, prints a pass rate per scenario, and keeps the project and logs of each failed run |
| Evals | The plugin changes outcomes | `claude plugin eval` cases with its with-and-without comparison |

Unit, fuzz, contract, integration, launcher, release and adversarial tests run in CI on every push. End-to-end tests and evals need a Claude login and use real model calls, so they run locally before each release.

The evals in `solution/evals/` are one or two cases for each job. A case's `seed.sh` builds its project in the empty folder the eval gives it: a small app, a git history, and for most cases a ledger already holding the learning the case needs. Claude Code does not load a `CLAUDE.md` the seed writes, so a case can rely only on what the plugin brings. Graders read files after the run, the answer, or the tools called, and three cases also ask a model whether the answer gives the reason. `claude plugin eval` runs each case with the plugin and again without it, under the same graders, and reports both scores. `make evals` passes `--mocks off` and grants the plugin's tools, so the real tool server runs, with its hooks. A seeded rule about a branch that is already merged never ends, because the plugin never saw a commit of the branch's own ("End conditions and staleness"), so the case for an ending rule uses a date; the end-to-end tests cover merges. The README quotes the latest scores.

Rules for the end-to-end driver, learned from probes:

- The test project must live outside any Claude scratchpad, or its `CLAUDE.md` is not loaded.
- No folder above the project may hold a `CLAUDE.md`, because Claude Code finds one by walking up. The driver checks both before the first session.
- The child process must not inherit the parent session's environment markers.
- Sessions run the plugin's real launcher, with `CONTINUAL_LEARNING_BIN` naming the program the driver builds, so nothing is downloaded. A scenario may name a program that cannot run, to see the plugin inactive.
- Before a scenario's own checks, every session is checked: the plugin's tool server connected (or did not, when the program cannot run), one of its hooks ran, and the session did not end in an error. A run also fails if the program wrote to `errors.log`.
- A scenario built to fail runs with the suite and must fail every run, for the reason it checks, so the driver cannot pass vacuously.
- Each scenario runs three times. An outcome the program decides, such as a refusal or a block, must pass all three. An outcome that rests on Claude's judgment, such as calling `remember` for a remark made in passing, must pass two of three. Agreed with the owner on 6 December 2026.

The stream parser the driver uses has its own tests, on a recorded stream, and these run in CI.

## CI and releases

GitHub Actions, using only actions published by GitHub and pinned to commit hashes.

- `ci`: formatting, `go vet`, `golangci-lint`, `staticcheck`, `govulncheck`, tests with `-race` on Linux and macOS, a short fuzz run per target, the zero-dependency test, the launcher tests, the reproducible-build tests, a cross-build of all four targets, a job that requires Linux and macOS to have built the same four binaries, and the starter's `./check`. Each check is a `make` target, so CI and a laptop run the same commands. The tools are installed with `go install` at versions pinned in the workflow. `./check` runs with Claude Code installed, so it validates the plugin; until the README replaces the challenge brief, its README FAIL is the only one CI accepts.

  Every job runs on GitHub's runners, which cost nothing on a public repository, as long as the repository variable `MACOS_RUNNER` is unset. Nothing else keeps the macOS job there. With the variable set, the workflow sends that job, and only that one, to the self-hosted runner the variable names, with setup-go's cache off. A test checks the workflows' `runs-on` lines, so `./check`, which installs Claude Code globally, the other jobs and the release workflow can only run on GitHub's runners. The test cannot see the variable. While the repository was private, until 7 December 2026, a macOS minute cost ten, so the macOS job ran on a runner on the owner's Mac. It had a folder of its own, with its own `GOPATH` and build and lint caches, and ran only when started, with a clean environment. Before the repository went public, the variable was deleted and the runner removed. The variable stays unset while the repository is public, because anyone's pull request could run code on a self-hosted runner. The logs of the 88 runs the runner took were deleted too, because they named the Mac and showed paths in the owner's home folder (#70).
- `release`: on a `v*` tag, `make release-verify` checks that the tag names `VERSION`, rebuilds and compares with `checksums.txt`. Then `gh release create` publishes the binaries and `checksums.txt`, with notes that `scripts/releasenotes` writes from the issues closed since the previous release, grouped by milestone. A test checks that the workflow verifies before it publishes, and that every action in every workflow is one of GitHub's, pinned to a commit hash.

## Known limits

- A first run with no network and no Go leaves the plugin inactive. The launcher tries again 10 minutes later.
- A first download gets 20 seconds, and the program is 4.4 to 4.7 MB, depending on the platform (#66). On a network slower than about 240 KB/s it does not arrive in that time, and a machine without Go never gets it: each session is told the plugin is inactive, and the launcher tries again 10 minutes after each failure. Launchers that start together share the download (#89), so a first run needs no more than that. Without `sleep` they cannot wait for one another, and the two launchers of a first run each get half the bandwidth, so it needs about 470 KB/s.
- Sharing a download is best effort, in four rare cases. If a launcher held up between making the lock and writing its id finds the id of the launcher that took the lock over still being written, it goes on on its own, and both download. A launcher killed between creating its `pid` file and writing its id into it leaves a lock that the sweep removes after a minute; until then, launchers download on their own after their tries (#95). If a container restarts within a minute and a live process gets the process id of a launcher killed while holding the lock, a waiter waits its 30 seconds. If a build from source runs past a minute, the sweep removes its lock, and the next launcher downloads beside it. A launcher never removes a lock that is not its own, so these cost time or bandwidth, never a wrong program.
- A squash-merged branch cannot be proven merged; the plugin asks.
- Guards match text. A command built at run time, an alias, or one run from a script file or a `package.json` script is not caught; the corpus lists the shapes.
- A guard on paths sees only Edit, Write, MultiEdit and NotebookEdit. A shell command that writes the file, such as `echo x > src/gen/a.ts`, passes.
- The refusal of `continual-learning end` and `unblock` reads text. A copy of the program under another name, an alias or a script that runs it passes. A line that only mentions the words, such as `echo continual-learning end`, or `$EDITOR unblock`, is refused.
- A matching call within a second of a guard's reminder is taken to have come with the reminded call, and is reminded instead of counted. A call sent with the reminded one but held back longer, behind a slow call between them, counts as a breach.
- High-entropy detection will sometimes refuse a harmless hash. The message says how to restate it.
- The secret check misses the disguises listed under "Secret checks", and some random strings, at the rates measured there.
- A `.env` file the program cannot read blocks every write until it can, since the secret check fails closed.
- A session that ends without `SessionEnd`, as when Claude Code is killed, keeps its failed commands in its session file until the file is pruned, 14 days after its last change.
- The closeness check compares words. Two statements that differ only in the name that matters, such as "Use pnpm." and "Use npm.", share no word it keeps and are not close; two about different things in the same words, such as "Leave the API alone." and "Leave src/web/pricing alone.", are, and Claude answers with `distinct_from`.
- A line of an instruction file holds a learning only when it names its id or says its statement. A line that rewords a learning, with its id taken out, is not found, and the learning is then given twice.
- A line that applies to some paths is found only when it opens by naming them, as "In `src/api/`, …".
- Claude Code asks before any write under `.claude/`, even when the person accepts edits, so the move of a learning into `.claude/rules/` always asks, and a session run with `-p` cannot make it.
- A way round a failure that shares no word with it, such as `yarn jest` after `npm test`, is not paired, and the failure is not asked about.
- An `errors.log` record that holds a string the check takes for a secret, such as a temporary path with a random part, is withheld whole. The line left in its place names the layer that caught it, but not the error it was about.
- A state folder that is a symbolic link, such as one kept outside the project on purpose, is refused. The plugin then keeps no counters or session flags, and its errors go to stderr. It cannot change `LEARNINGS.md` either, since every change to it takes the lock in that folder.
- With no `fsync`, a crash of the machine can lose the last change to `state.json` or a session file: a counter or a session flag, never anything of the person's.
- Two branches that both append learnings will conflict in `LEARNINGS.md` at the same place. The conflict is plain text and resolves by keeping both.
- An email address spelled out in words, such as `ana at example dot com`, passes, as a name and in any other field. So do an address split over two fields and one with letters outside ASCII, such as `anä@exämple.com`, which the owner chose to accept on 2026-12-06 (#78).
- A learning cannot hold an SSH remote such as `git@github.com:org/repo.git`, which has the form of an email address. It can name the host and the repository without the user.
- A git `user.name` that the secret check takes for a secret blocks every new learning until it changes, since the check refuses the whole write.
- The protection of files reads text, not what a command does when it runs. It does not catch:
  - a file named at run time: `f=LEARNINGS.md; rm $f`, `rm $(echo LEARNINGS.md)`, `rm {LEARNINGS,x}.md`, `find . -name LEARNINGS.md -delete`, or `xargs rm`;
  - a command that `find -execdir` runs, which the check reads from the folder `find` runs in rather than from the folder of each file found;
  - a command another program runs from a string, such as `su -c`, `script -c`, `flock -c`, `watch`, `env -S`, or `sh -c` given to `find -exec` or `xargs`;
  - a `cd` to a folder named at run time, which the check takes to lead back to a folder the line was in before: `cd $d && rm LEARNINGS.md` run from a subfolder, with `$d` the project;
  - a program that opens the file itself, such as a script, `python3 -c`, `awk` printing to a file, or `sed`'s `w` command;
  - a git command other than `checkout`, `restore`, `rm`, `mv` and `clean`, such as `git stash`, `git reset --hard`, `git pull` or `git apply`;
  - a script nested more than 8 levels deep, or longer than the line plus 64 KiB;
  - a change made by any tool other than Edit, Write, MultiEdit, NotebookEdit and Bash, such as another plugin's tool server.
- A command not known to only read is refused when it names the ledger, even if it only reads it: `python3 tool.py LEARNINGS.md`. The reason says that reading with Read is allowed.
- Names compare without regard to letter case on every disk, so on a case-sensitive disk `learnings.md` is protected too.
- The secret check on an instruction file reads the new text only. `cat .env >> CLAUDE.md` passes, and so does an Edit whose new text completes a secret with text already in the file.
- An event over 4 MiB, or a check that runs past the hook's second, gets no answer, and the call goes ahead: a hook never breaks a session.

## Naming

The product is called Claude Continual Learning, and the repository keeps the name `claude-continual-learning`. Everything else is named `continual-learning`, because Claude Code refuses plugin names that start with `claude-`: the plugin, the command the person types, the launcher, the release binaries, the local state folder and the `CONTINUAL_LEARNING_BIN` override. Its tools reach Claude as `mcp__plugin_continual-learning_learnings__<tool>`. The marketplace is named `sunderee`, so the plugin installs as `continual-learning@sunderee`.

## Assumptions to confirm

The product specification lists the open ones.
