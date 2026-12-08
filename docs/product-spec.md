# Claude Continual Learning: product specification

Draft 2, 4 December 2026. It records what was agreed in the brainstorm for the "Never say it twice" challenge and what the hook probe showed. Points that still need a yes or no are collected at the end.

## The problem

Every Claude Code session starts from zero. You agree something in passing, explain why a habit exists, say "leave that page alone until the redesign is merged", and the next session knows none of it. Pasting every remark into `CLAUDE.md` makes it worse: a remark meant for one day becomes a permanent order, lines go stale when the code moves, and a rule sits in a file Claude never opens at the moment it matters.

## What the plugin is

Claude Continual Learning is a Claude Code plugin. It keeps a project's decisions, rules and lessons in one readable file in the repository. It brings each one back only where and when it applies, ends it when its condition is met, and blocks an action when a rule keeps being broken.

Cursor's Continual Learning plugin was the starting point. We keep two of its ideas: update in place instead of appending, and keep the files short. We drop three: it strips who, when and why; it waits ten turns and two hours before learning anything; and it leaves secret handling to a sentence in a prompt.

## Principles

1. Memory lives in the project. Everything the plugin remembers sits in one readable file at the project root, committed with the code. Nothing it remembers goes into the home folder.
2. Code decides what code can decide. Secrets, end conditions, scope and blocking are checked by a program. Claude judges only what needs judgment, such as what a remark means.
3. Native first. Where Claude Code already delivers an instruction at the right time, the plugin uses that. Hooks cover the rest.
4. Quiet. A remark is recorded without asking, and Claude mentions it in one line. The person approves changes to instruction files as ordinary edits.
5. One home per instruction. A learning is delivered through one route, never copied into two.
6. Never keep a secret.

## Terms

| Term | Meaning |
|---|---|
| Learning | One recorded decision, rule or lesson. |
| Ledger | The file that holds all learnings: `LEARNINGS.md` at the project root. |
| Instruction files | `CLAUDE.md`, nested `CLAUDE.md` files and `.claude/rules/*.md`. Claude Code loads these itself. |
| Guard | A check attached to a rule that can stop a matching action. |
| Breach | Claude carrying out a guarded action after it was reminded of the rule. |

## What a learning holds

| Field | Meaning | Filled by |
|---|---|---|
| Id | Short identifier that stays unique across branches | the plugin |
| Kind | Decision, rule or lesson | Claude |
| Statement | The learning in one sentence | Claude |
| Why | The reason behind it | Claude, from what was said |
| Said by | The person named in the remark; otherwise the git user | Claude, or the plugin |
| Recorded by | The git user of the session, or `unknown` when git has none | the plugin |
| On | The date it was recorded | the plugin's clock |
| Applies to | Everywhere, a set of paths, a set of commands, or a kind of task | Claude |
| Until | The condition that ends it, if any | Claude |
| Refs | Files or commands it mentions, used to notice staleness | Claude and the plugin |
| Guard | Whether and how the rule is enforced | the plugin |
| Ended | When and why it stopped applying, or what replaced it | the plugin |

Names only. The ledger never holds an email address, because the repository may be public.

## The six jobs

Each job lists the scenarios that must pass. They become the end-to-end tests, run with a real Claude in fresh sessions.

### Job 1: remember what was agreed, and why

- A1.1 The person says, while asking for something else, "Ana and I agreed to stick with date-fns, moment.js is too heavy." The ledger gains a learning with the statement, said by Ana, recorded by the git user, today's date and the reason. Claude mentions it in one line. No permission prompt appears for the capture.
- A1.2 In a later session the person asks to add moment.js. Claude answers with the decision, who made it and why, without being told again.
- A1.3 In a later session the person asks why the project uses date-fns. Claude answers with who, when and why.
- A1.4 A one-off request or a plain question produces no learning.
- A1.5 A remark that contains a secret is handled as described under Secrets.

### Job 2: know when a rule stops applying

- A2.1 A rule says "leave `src/web/pricing/` alone until the redesign branch is merged". After the branch is merged, the next session moves the learning to the ended list with the date and the reason, tells Claude once, and no longer applies it.
- A2.2 Before the merge, the same rule still applies.
- A2.3 A rule with an end date ends on that date.
- A2.4 `CLAUDE.md` names `scripts/deploy.sh`, and the file has since been renamed. At the next session start Claude is told which line points at a missing path and proposes a replacement. The person accepts it. No second, contradicting line is added.
- A2.5 A learning whose referenced files are gone is flagged, and Claude proposes to update or end it.
- A2.6 A condition that is not met ends nothing. A path that exists is not flagged.
- A2.7 A condition that a program cannot check ("once the client signs off") stays as text. Claude sees it with the rule and ends the rule when the person says it has happened.

### Job 3: apply a rule only where it belongs

- A3.1 A learning scoped to `src/api/**` reaches Claude when it reads or edits a file there.
- A3.2 The same learning does not appear in a session that only touches `src/web/`.
- A3.3 A learning scoped to a command, such as "before `git push`", comes up when Claude is about to run that command and at no other time.
- A3.4 A learning scoped to a kind of task, such as writing migrations, comes up when the prompt is about that task.
- A3.5 A scoped learning never appears in the root `CLAUDE.md` or in the context given at session start.

### Job 4: learn from what went wrong

- A4.1 `npm test` fails because the project uses pnpm, and Claude then succeeds with `pnpm test`. A lesson is recorded, scoped to the failing command.
- A4.2 In a later session Claude is about to run `npm test`. It is stopped once with the lesson, runs the right command, and nothing fails.
- A4.3 A failure that says nothing about the project, such as a network timeout, produces no lesson.
- A4.4 A correction from the person ("no, we deploy with `make release`") is recorded the same way.

### Job 5: keep the instructions clean

- A5.1 A new decision that contradicts an old one replaces it. The old learning moves to the ended list with a pointer to its successor. Both are never active together.
- A5.2 The same thing said twice produces one learning.
- A5.3 A change to an instruction file replaces the outdated line. It arrives as an edit the person accepts.
- A5.4 `CLAUDE.md` stays within its budget of 200 lines. When it is over, Claude proposes moving scoped lines out of it.
- A5.5 The ended list is capped. Older ended learnings leave the file and remain in git history.

### Job 6: stop a rule being broken again

- A6.1 A rule has a guard. Claude's first matching attempt is stopped with a reminder that carries the rule, who set it and why. If Claude goes ahead anyway, that is a breach. From then on the action is blocked, in every permission mode.
- A6.2 The person says a written rule keeps being broken. The guard blocks from that moment, with no further reminder.
- A6.3 Claude cannot lift a block. Its edits to the ledger are refused, and the command that lifts a block is for the person.
- A6.4 A block ends when its rule ends.
- A6.5 A similar but allowed action passes: with a guard on `npm install`, `pnpm install` still runs.
- A6.6 Common variants of a guarded command are caught, such as `cd app && npm install` and `env CI=1 npm install`. The README lists what is not caught.

## Secrets

If anything the plugin keeps between sessions holds a secret, that try scores zero, so this is checked by code on every write.

- S1 A write that contains a secret is rejected. Nothing partial is stored. Claude is told to restate the learning with the name of the variable instead of its value.
- S2 The check covers known token formats, values assigned to secret-looking names, exact matches against the values in the project's `.env` files, and long high-entropy strings.
- S3 The check applies to the ledger, to the local state folder, and to edits Claude makes to instruction files while the plugin is active.
- S4 The plugin stores no prompts and no tool output, except a short, checked excerpt of an error message inside a lesson.

## What it writes where

| Where | What | Committed | Written by |
|---|---|---|---|
| `LEARNINGS.md` at the project root | The ledger | Yes | The plugin's program |
| `CLAUDE.md` and `.claude/rules/*.md` | Instruction lines for permanent learnings, and fixes to stale lines | Yes | Claude, with its file tools, so Claude Code asks the person first unless they accept edits |
| `.claude/continual-learning/` in the project | Local state: how often each learning was given to Claude and how often each guard caught a breach, per-session flags, how many sessions have started and in which one each scoped learning last came up, when each check last ran, the last commit seen of each branch a rule waits on, and an error log. The folder ignores itself in git. | No | The plugin's program |
| Claude Code's own data folder for the plugin, or `.cache/` in the plugin folder when Claude Code gives none | The downloaded program and, after a failed try, one line saying why. Nothing else. | Not in the project | The launcher script |

The plugin makes one kind of network call. On first use of a version, the launcher downloads the program from this repository's GitHub Releases and verifies its checksum against a file in the plugin. If the download fails and Go is installed, it builds the program from the source in the plugin. The program has no dependencies, and the build uses the installed Go only, so it fetches neither Go modules nor a Go toolchain.

## What the person can do by hand

The ledger is theirs. They can edit `LEARNINGS.md` in any editor, and the plugin reports a line it cannot read instead of dropping it. A small command-line tool lists learnings, shows one, ends one and lifts a block.

## Out of scope for the first version

- A setting that asks for confirmation on each capture. Decided against for now.
- Memory shared across projects.
- Enforcing rules that only a model can judge, such as "write the test first".
- Windows.
- Acting as a security boundary. Guards stop an agent's mistakes; they do not contain someone determined to get around them.
- Mining old transcripts.

## Extensions

To be built after the six jobs pass:

1. Turn a command that keeps failing across sessions into an instruction, without anyone typing a correction.
2. Retire instructions that never come up, using counts of how often each is delivered.
3. Back a rule with a permission deny rule in the project's settings, proposed as an edit the person accepts.

## Assumptions

Confirmed on 4 December 2026:

- The ledger file is named `LEARNINGS.md`.
- The program is downloaded from GitHub Releases first and built from source as the fallback.
- The plugin, its command and its state folder are named `continual-learning`, because Claude Code refuses plugin names that start with `claude-`. The product keeps the name Claude Continual Learning.
- The license is the GNU AGPL, version 3 or any later version.
- The downloaded program is cached in Claude Code's own data folder for the plugin, which Claude Code removes on uninstall, or in `.cache/` inside the plugin folder when Claude Code gives no data folder. Memory never goes there. Confirmed in #10.

Confirmed on 6 December 2026:

- On a guarded action, the first attempt is stopped with the reminder, and going ahead after that counts as the breach. The probe showed a reminder cannot reach Claude before a command runs in any other way.
