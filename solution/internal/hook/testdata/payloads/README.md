# Recorded hook events

Each `.json` file here is one hook event as Claude Code sent it to a plugin's hook on stdin, with private values replaced. The hook package's tests decode them, and the program's contract tests replay them against the built binary. `CLAUDE_CODE_VERSION` names the Claude Code release they came from.

## Recording them again

From `solution/`, with Claude Code installed and logged in:

```
make record-payloads
```

This runs `TestRecordPayloads` in `e2e/record_test.go`, behind the build tag `record`. It makes a throwaway git repository in a temporary folder, with a `CLAUDE.md`, a rule scoped to `src/` and a nested `CLAUDE.md`. Then it runs three headless sessions there with the recording plugin in `e2e/testdata/recorder`:

1. A new session that asks for one call each of Bash, Read, Write, Edit and the plugin's `recall` tool, and one shell command that fails.
2. The same session, resumed.
3. `/compact` on it.

The recording plugin has the real plugin's name and tool server name, so recorded tool names are the real ones. Its hook saves every event. At the first `Stop` it asks Claude to go on once, so a second `Stop` is recorded too. Its tool server is a stand-in that answers every call with "No learnings match."

The test picks one event for each file name, replaces private values and writes the files here; make then runs the hook package's checks on them. A run takes about half a minute and a few calls to the sonnet model. Afterwards the test removes the transcripts Claude Code kept and the empty data folder that `--plugin-dir` creates.

After a new recording, read the diff. A field that appeared, went away or changed type is a change in Claude Code that the decoder may have to follow.

## Placeholders

| Placeholder | Stands for |
|---|---|
| `/PROJECT` | The temporary project folder |
| `-PROJECT` | That folder's name in Claude Code's transcript paths |
| `/HOME` | The home folder |
| `/PLUGIN` | The recording plugin's folder |
| `00000000-0000-4000-8000-0000000000NN` | Session and prompt ids, numbered in the order they first appear |

`TestPayloadsArePrivate` fails if a file holds a home folder path, an email address or an id that is not a placeholder. Apart from the placeholders and a final newline, the bytes are the ones Claude Code sent.
