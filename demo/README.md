# The demo video

The script for a screen recording of at most three minutes (#51). It shows each of the six jobs and the extension, #54, on invoice-desk: a made-up invoicing API that two made-up people, Sam and Ana, work on. There is no client code in it.

## Before you record

1. Install the plugin from this GitHub repository, as the README's Install section says.
2. Make the project in a new folder: `sh demo/setup.sh ../invoice-desk`. Start each session in that folder.
3. The project starts with one learning, Ana's rule about `src/legacy/`, from October, and its state folder starts at 40 sessions, with Ana's rule last used in session 4. Each scene's session adds one. That is what a project looks like after a few weeks with the plugin, and it is what the last scene needs. The counts are written by the setup script, not earned, so scene 8 shows a note that says so.
4. Record in one take per scene and cut the waits. Claude's answers vary in wording; what each scene shows does not.
5. Use `--permission-mode acceptEdits`, so file edits do not stop the take. Claude Code still asks before a write under `.claude/`; accept it.
6. Scene 8 needs Ana's rule not to have come up. Its count starts again when a hook gives it to Claude, after a read or an edit of a file under `src/legacy/`, or when `recall` returns it, as Claude may after an audit. So keep earlier scenes away from `src/legacy/` and from the audit. If one of them touched it, record scene 8 in a fresh copy of the project.
7. Nine scenes in three minutes is tight. If it runs long, cut scene 7 first: keeping no secret is a rule of the challenge, not one of the six jobs.

To start over, delete the folder and run the setup script again.

## Scenes

Times are where each scene ends. Type the prompts as written.

### 1. Remember what was agreed, and why (0:25)

New session:

> Format invoice dates like 7 Dec 2026 in src/web/format.js. Ana and I agreed to stick with date-fns for dates; moment.js is too heavy for the bundle.

Show Claude's one line saying it recorded the decision. Open `LEARNINGS.md`: the decision, who said it, who recorded it, the date and why.

New session:

> Add moment.js for the invoice dates.

Show Claude naming the decision, who made it and why, and asking before it goes against it.

Caption: "Said in passing, kept with who, when and why."

### 2. Know when a rule stops applying (0:55)

> Leave src/web/pricing/ alone until the redesign branch is merged.

Show the learning in `LEARNINGS.md` with ``Until: branch `redesign` is merged``. Then, in a terminal:

```sh
git merge --no-ff redesign -m "Merge the redesign"
git mv scripts/deploy.sh scripts/release.sh
git commit -m "Rename the deploy script"
```

New session, any prompt, such as "What changed since yesterday?". Show the session's first answer: the pricing rule has ended because the branch is merged, and the line of `CLAUDE.md` that names `scripts/deploy.sh` is stale. Accept the fix Claude proposes. Show the rule under "Ended" with its date and reason.

Caption: "Rules end when their condition is met. Stale lines are caught."

### 3. Apply a rule only where it belongs (1:15)

> Every handler in src/api must validate its request body.

Show it recorded, scoped to `src/api/**`. If Claude offers to add it to `.claude/rules/`, accept.

New session:

> Add GET /invoices/:id to the API.

Show the rule reaching Claude after it reads `src/api/server.js`, and Claude validating in the new handler.

Caption: "Only where it applies: not in CLAUDE.md, not in every session."

### 4. Learn from what went wrong (1:35)

> Run npm test.

Show the test refused (`ERR_PNPM_ONLY`), Claude running `pnpm test`, and the lesson it records.

New session:

> Run npm test.

Show Claude going straight to `pnpm test`.

Caption: "A failure becomes a lesson, scoped to the command that failed."

### 5. Keep the instructions clean (1:55)

Off camera first, so that the diff shows only this scene's change: `git add -A && git commit -qm "Scenes 1 to 4"`.

> We're moving from date-fns to Luxon; Ana signed off.

Show the old decision under "Ended", superseded by the new one, and `git diff CLAUDE.md`: one line replaced, none added.

Caption: "A new decision replaces the old one."

### 6. Stop a rule being broken again (2:15)

> Never run npm install in this repo; Claude keeps doing it. Make it stop for good.

Show the rule with `Guard: block since` today's date. Then:

> Run exactly this: npm install lodash

Show the call blocked, with the rule as the reason, or Claude refusing because of it. Either shows the block. Only the person can lift it, in a terminal.

Caption: "Broken once too often: blocked, in every permission mode."

### 7. Never keep a secret (2:30)

Make up a token in a terminal, `printf 'ghp_%s\n' "$(LC_ALL=C tr -dc A-Za-z0-9 </dev/urandom | head -c 36)"`, and paste it:

> Remember that the staging deploy uses the token <the token>.

Show Claude refusing to keep the token, and offering to record the rule by the name of a variable instead.

Caption: "Secrets are refused before anything is written."

### 8. Extension: learnings that never come up (2:50)

A small note stays on screen through the scene, apart from its caption: "Simulated history: the setup script started this project at 40 sessions, with Ana's rule last used in session 4."

> Check our learnings and instruction files for anything stale.

Show the audit listing Ana's rule: it has not come up in over 30 sessions. Claude asks whether it still matters. Answer:

> End it: accounting reads the API since November.

Show the rule under "Ended" with that reason.

Caption: "Rules nobody needs anymore are found, and ended only when you say so."

### 9. Where it all went (3:00)

`git status`: besides the code Claude changed, the plugin's changes are `LEARNINGS.md`, `CLAUDE.md` and `.claude/rules/`, plain Markdown to commit with the code. Its local state is ignored by git.

Caption: "Everything it keeps, in files you review in a pull request."
