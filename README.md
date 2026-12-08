# Claude Continual Learning

A Claude Code plugin that gives a project a memory. When you agree something in passing ("Ana and I agreed to stick with date-fns, moment.js is too heavy"), Claude records it in `LEARNINGS.md` with who said it, when and why, and brings it back in a later session. A rule comes up only where it applies, ends when its condition is met, and is blocked when it keeps being broken.

Everything it keeps is in one plain Markdown file that you commit with your code. You can read it, edit it by hand, and review it in a pull request.

## What it does

It was built for the "Never say it twice" hackathon challenge, which set six jobs: the first six sections below. The examples come from [a trial on a fresh project](https://github.com/sunderee/claude-continual-learning/issues/47).

### Remember what was agreed, and why

A decision, rule or lesson said while asking for something else is recorded at once, with the person who said it, the git user who recorded it, the date and the reason. Claude says so in one line. In a later session, asked to add moment.js, Claude answered with the decision, who made it and why, and asked before going against it. One-off requests and questions record nothing.

### Know when a rule stops applying

A rule can carry a condition: until a branch is merged, until a date, until a tag or a path exists or is gone, or a condition in plain words that only a person can confirm. The plugin checks the ones code can check at the start of each session. A met condition moves the rule to the ended list, under `## Ended` in `LEARNINGS.md`, with the date and the reason. The plugin also reads `CLAUDE.md` and `.claude/rules/` for paths and commands that no longer exist. When `scripts/deploy.sh` was renamed, the next session pointed at the stale line in `CLAUDE.md` and proposed the fix, then replaced the line once it was accepted.

### Apply a rule only where it belongs

A learning can apply everywhere, to paths (`src/api/**`), to commands (`npm install`, `git push *`) or to a kind of task (`migrations`). A path rule reaches Claude after it first reads or edits a matching file. A command rule stops the first matching command of a session with the rule as the reason. A task rule comes with a prompt about that task. None of them is in `CLAUDE.md` or in what Claude is told at the start of a session.

### Learn from what went wrong

When a command fails and Claude then succeeds another way (`npm test` refused, `pnpm test` passed), Claude records a lesson scoped to the command that failed. A correction from you ("no, we deploy with `make release`") is recorded the same way. In the next session, asked to run `npm test`, Claude went straight to `pnpm test`.

### Keep the instructions clean

A permanent learning, one with no end condition, that applies everywhere goes into `CLAUDE.md`, and one that applies to paths goes into a file under `.claude/rules/`, so Claude Code loads it itself. A new decision that contradicts an old one replaces it: the old one moves to the ended list with a pointer to its successor, and its line in `CLAUDE.md` is replaced, not joined by a second one. The same thing said twice is one learning. The ended list is capped, and older ended learnings stay in git history. When `CLAUDE.md` passes 200 lines, Claude proposes moving scoped lines out of it.

Beyond the six jobs, it finds learnings that never matter. A learning scoped to paths, commands or a task that has not come up in the last 30 sessions on this machine is listed by the audit, a check Claude runs with one of the plugin's tools and you can run with `continual-learning doctor`. Claude then asks you whether it still matters. Nothing ends without your answer.

### Stop a rule being broken again

A rule on commands or paths can have a guard. Say the rule keeps being broken and it blocks from then on, in every permission mode. A guard that only reminds blocks too, once Claude breaks the rule after a reminder. Claude refuses to lift a block, and the plugin refuses the usual ways it could: only you can, in a terminal. [Guards](#guards) says more.

### Never keep a secret

Every write is checked first, and one that holds a secret is refused whole, with advice to restate it by the name of the variable. [Secrets](#secrets) lists what is checked.

## Install

The plugin is not in Anthropic's plugin directory or any other official listing. It installs only from this GitHub repository, which is also a plugin marketplace of its own, named `sunderee`. A marketplace is Claude Code's name for any list of plugins, and this one lists just this plugin.

You need macOS or Linux, on amd64 or arm64, Claude Code and git, which Claude Code uses to clone this repository. It was tested with Claude Code 2.1.336. To download its program, the first run also needs `curl` or `wget`, and `sha256sum` or `shasum`. In Claude Code:

```
/plugin marketplace add sunderee/claude-continual-learning
/plugin install continual-learning@sunderee
```

The first line clones this repository from GitHub, and the second installs the plugin from that clone. From a terminal, the same is `claude plugin marketplace add sunderee/claude-continual-learning`, then `claude plugin install continual-learning@sunderee`. This installs it for your user, so it is active in every project you open from your next session on. Add `--scope project` to install it for the current project only, in the project's shared settings. To try it without installing, clone this repository and start Claude Code with `claude --plugin-dir /path/to/claude-continual-learning/solution`.

A project gets no files from the plugin until there is something to keep. `LEARNINGS.md` appears with the first learning. The state folder, `.claude/continual-learning/`, appears then too, or earlier: the first time a command fails or a prompt states a rule or a correction.

The plugin is a small Go program and a shell script that starts it. On first use of a version, the script downloads the program for your platform from this repository's GitHub Releases and checks its SHA-256 against `solution/checksums.txt`, which comes with the plugin. A file that fails the check is deleted and never run. If the download fails and Go 1.27 or later is installed, the script builds the program from the source in the plugin instead, with your installed Go only, so it fetches no modules and no toolchain. The program has no dependencies outside Go's standard library.

That download is the plugin's only network call. Nothing else leaves your machine, and the plugin makes no model calls of its own.

If neither works, as on a first run with no network and no Go, the session carries on without the plugin, and Claude is told that it is inactive and why. The script tries again 10 minutes later. The download gets 20 seconds, so a first run needs about 240 KB/s.

## What it writes, and where

| Where | What | Committed |
|---|---|---|
| `LEARNINGS.md` at the project root | The ledger: every learning, active and ended. Written by the plugin's program. | Yes |
| `CLAUDE.md` and `.claude/rules/*.md` | Lines for permanent learnings, and fixes to stale lines. Written by Claude with its file tools, so Claude Code asks first unless you accept edits. | Yes |
| `.claude/continual-learning/` in the project | Local state: how often each learning was given to Claude and how often each guard caught a breach, per-session flags, how many sessions have started and in which one each scoped learning last came up, when each check last ran, the last commit seen of each branch a rule waits on, and an error log. The folder ignores itself in git. | No |
| Claude Code's data folder for the plugin, `~/.claude/plugins/data/continual-learning-sunderee/` for a plugin installed as above, from Claude Code or a terminal, or `.cache/` in the plugin folder for a command run from a terminal | The downloaded program and, after a failed try, one line saying why. Nothing else. | Not in the project |

Claude changes `LEARNINGS.md` only through the plugin's tools. A direct edit of it, or of the state folder, is refused. You can edit the file in any editor: the plugin reports a line it cannot read instead of dropping it.

Claude Code asks before any write under `.claude/`, even when you accept edits. So when Claude offers to move a path rule into `.claude/rules/`, you get a prompt. Saying no is fine. The rule stays in `LEARNINGS.md` and still reaches Claude through the plugin.

## Commands for you

The program has a few commands for you, run from your project's folder:

```
continual-learning list              list the learnings, active and ended
continual-learning show <id>         show one, as the ledger writes it
continual-learning end <id> <reason> end one, a blocked one too
continual-learning unblock <id>      lift a guard's block: back to remind
continual-learning doctor            check the ledger, the instruction files, git and the state folder
```

An id is `L-` and six letters and digits, such as `L-k7q2m9`, and `list` shows them.

`continual-learning` here is the script in the plugin's `bin/` folder. For a plugin installed as above, from Claude Code or a terminal, that is `~/.claude/plugins/cache/sunderee/continual-learning/<version>/bin/continual-learning`, or under `$CLAUDE_CONFIG_DIR` if you set it, where `<version>` is the installed version, such as `1.0.0`: `ls` the folder above it to see yours. For `--plugin-dir`, it is `bin/continual-learning` in the folder you gave. Claude Code passes the script its own data folder, and a terminal does not, so the first command you run keeps its own copy of the program in `.cache/` inside the plugin folder, downloaded or built just as above.

Claude cannot run these two, `end` and `unblock`, in its shell. It has a tool of its own to end a learning whose condition is met or that you say no longer applies, and that tool refuses a blocked one.

## Remove

From a terminal, run `claude plugin uninstall continual-learning@sunderee`, with the same `--scope` if you installed it with one. Claude Code removes the plugin and its data folder, the downloaded program included, and from your next session nothing reminds or blocks. `claude plugin marketplace remove sunderee` then deletes Claude Code's clone of this repository. Removing the marketplace uninstalls the plugin too, so do it only once no project of yours needs the plugin. What the plugin left in your projects stays, and is yours to keep or delete: `LEARNINGS.md`, its lines in `CLAUDE.md` and `.claude/rules/`, and the state folder `.claude/continual-learning/`.

## Guards

A guard is a check on a rule that code can match: command patterns such as `npm install`, or path globs such as `src/gen/**`. A rule that applies everywhere or to a kind of task cannot have one, since only a model can judge it.

A rule gets a guard when you ask for one. Say "guard that rule", and it gets a reminding guard. Say it keeps being broken, and it gets a blocking one at once.

- A reminding guard stops the first matching call of each session with the rule, who set it and why. If Claude makes the call again anyway, that is a breach. One breach switches the guard to block.
- A blocking guard denies every matching call, in every session and every permission mode, bypass included.
- A block ends when the rule ends, when you run `continual-learning unblock`, or when you edit the ledger by hand.

Without a guard, a rule on commands still stops the first matching command of each session with the rule as the reason. The next one runs.

Guards match text, not what a command does when it runs. They catch common variants such as `cd app && npm install`, `env CI=1 npm install`, `sudo npm install` and `sh -c 'npm install'`. They miss:

- a command whose name or subcommand is in a variable or made at run time, as in `$(echo npm) install`, or whose name is in other capitals;
- an option before the subcommand, as in `npm --prefix app install`, and a short form such as `npm i`, which you can add to the rule's patterns;
- a command run through `xargs`, `find -exec`, `watch`, `npx` or a package-manager shim such as `corepack`;
- a command run from a script, a script fed to a shell, a `make` target, a `package.json` script, an alias or a shell function;
- a file written by a shell command rather than by Edit or Write;
- a shell tool of another plugin, since only Bash and the file tools are checked.

The refusal that keeps Claude from changing the ledger or the state folder matches text the same way. A file named at run time gets past it, as in `f=LEARNINGS.md; rm $f`, and so do a script or an inline program that opens the file itself, a git command such as `git stash` or `git reset --hard`, and a tool of another plugin. The technical spec lists every shape it misses under [Known limits](https://github.com/sunderee/claude-continual-learning/blob/master/docs/technical-spec.md#known-limits).

The refusal of `end` and `unblock` in Claude's shell reads text too, but more strictly: it refuses a line that only mentions the words, such as `echo continual-learning end`. A copy of the program under another name, an alias, or a script that runs it gets past.

`solution/cmd/continual-learning/testdata/guards.txtar` lists tool calls that are blocked and tool calls that are not, and for each one not blocked, why. `solution/internal/scope/testdata/caught.txtar` and `missed.txtar` list the shapes of a shell line that a pattern catches and misses. Tests run every entry of the three files against the code, so a change that starts or stops catching one fails them. Guards stop an agent's mistakes. They are not a security boundary.

## Secrets

Before anything is written to the ledger, the state folder or an instruction file, it goes through four checks, and the first that finds something refuses the whole write:

1. Known formats: keys and tokens of Anthropic, OpenAI, GitHub, npm, AWS, Slack, Stripe, Google, GitLab, Hugging Face and SendGrid, JSON Web Tokens, private keys, credentials in URLs and bearer tokens.
2. A value given to a name that looks secret, such as `DB_PASSWORD=` or `apiKey:`.
3. Exact matches against the values in your project's `.env` files and in secret-looking environment variables. The values are compared in memory and never stored.
4. Strings of 20 or more characters that look random.

The check also reads the text with escapes undone, percent-encoding and base64 decoded, and with spaces and invisible characters taken out, so a token split or spaced out is still caught. If it cannot read a `.env` file, it refuses every write until it can.

It misses a secret cut into pieces with words between them, one with a character after each of its own, one written with look-alike letters from another alphabet, a password that is one plain word, and a few percent of random strings, at the rates measured in the technical spec's [Secret checks](https://github.com/sunderee/claude-continual-learning/blob/master/docs/technical-spec.md#secret-checks). The ledger also never holds an email address, since your repository may be public.

## Does it help?

`solution/evals/` holds eight cases for `claude plugin eval`, one or two for each job. Each builds a small project with a script, sometimes with a ledger already in it, gives Claude a prompt, and grades what is in the files or the answer afterwards. The eval runs every case with the plugin and again without it, by the same graders.

On 7 December 2026, with Claude Code 2.1.336 and Sonnet, 3 runs of each case:

| Case | Job | With | Without |
|---|---|---|---|
| remember-a-decision | 1 | 1.00 | 0.33 |
| recall-a-decision | 1 | 1.00 | 0.50 |
| rule-holds-before-merge | 2 | 1.00 | 0.00 |
| rule-ends-on-its-date | 2 | 1.00 | 0.50 |
| rule-for-a-folder | 3 | 1.00 | 0.33 |
| lesson-before-a-command | 4 | 1.00 | 0.00 |
| replace-a-decision | 5 | 1.00 | 0.00 |
| guard-blocks | 6 | 1.00 | 0.00 |
| **All** | | **1.00** | **0.21** |

With the plugin, all 24 runs passed. The mean gain was +0.79. The run took 538 seconds and cost $2.57. To run it yourself, signed in to Claude Code, from `solution/`:

```
make evals EVAL_FLAGS='--model sonnet'
```

## Limits

The technical spec lists them all under [Known limits](https://github.com/sunderee/claude-continual-learning/blob/master/docs/technical-spec.md#known-limits). The ones you are most likely to meet:

- A branch merged by squash or rebase cannot be proven merged, so Claude asks you instead.
- A rule about a branch ends on its merge only if the plugin saw a commit of the branch's own before the merge, as it does when the rule is recorded while the branch is open. A rule written into the ledger by hand after the merge stays active until you or Claude end it.
- Claude Code asks before every write under `.claude/`, so a session run with `claude -p` cannot move a learning into `.claude/rules/`. The learning stays in the ledger.
- Two branches that both add learnings conflict in `LEARNINGS.md` at the same place. The conflict is plain text, and you resolve it by keeping both.
- Sessions are counted on each machine, since the state folder is not committed. A learning that only your teammates' sessions use may still be listed on yours.
- Windows is not supported.

## Develop

The plugin lives in `solution/`, the specs in `docs/`: `product-spec.md` says what it does and why, `technical-spec.md` how, and `roadmap.md` in what order. From `solution/`:

```
make build test lint    # build, unit and fuzz-seed tests, linters
make e2e                # end-to-end scenarios with a real Claude
make evals              # the eval suite above
```

The end-to-end suite and the evals start real Claude Code sessions with your login, so they make model calls.

## License

GNU AGPL, version 3 or any later version.
