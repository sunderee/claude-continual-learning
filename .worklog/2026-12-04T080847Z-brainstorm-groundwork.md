# Brainstorm groundwork

**Their words:**

(They also ran `/model` and set the model to Fable 5.2 before this message.)

> Hey there, buddy, how’s it going?
>
> This year, I’m participating in Proxify’s Hackathon, and I chose the task called “Never say it twice.” Here’s in the words of Proxify themselves:
>
> > Build a Claude Code plugin that learns your project as you work, notices when something stops being true, and brings back the right thing at the moment it matters. Every project has its own way of doing things: its names, its rules, the decisions behind them, the mistakes already made. Today your coding agent forgets all of it when the session ends, so it starts from zero every morning. By the end of the hackathon, your agent should need you less than it did at kick-off. Solo, with Claude Code, five days to submit.
>
> We were told the following about what we’re building:
>
> > Your coding agent forgets what you tell it. Rules that outlive their reason, commands that changed, rules in the wrong folder, and rules it breaks anyway. Build the plugin that learns on the job, so you never say it twice. A few pl(a) A memory that keeps who agreed to what, when, and why. (b) A rule that ends by itself once the release ships. (c) A block on the command your agent keeps running against the rules.
>
> Here’s the requirement on the core capabilities:
>
> > Your plugin is scored on these six jobs. How it does them is your design: hooks, prompts, skills, agents, commands, and model calls are all allowed, in any mix.
> * Remember what was agreed, and why: Keep a decision made in passing, with who said it, when, and the reason behind it, and bring it back in a later session.
> * Know when a rule stops applying: End a rule when its condition is met, and notice when an instruction has gone stale because the code moved.
> * Apply a rule only where it belongs: Bring a rule up in the folder, task or moment it's meant for, and leave it out everywhere else.
> * Learn from what went wrong: When something fails, remember how the project really works so the next session doesn't fail the same way.
> * Keep the instructions clean: Replace an outdateline instead of adding one that contradicts it. Keep the files short, with no duplicates.
> * Stop a rule being broken again: When a written rule keeps getting broken, block the action rather than repeat the reminder.
>
> I was thinking in the direction of Cursor’s “Continual Learning” plugin. Cursor is installed on this machine, and you can find the main skill somewhere under ~/.cursor/plugins/cache/cursor-public/continual-learning. I don’t think we should copy the whole plugin, but we can use it as inspiration to see what it does well, what it lacks, and what we can learn from it.
>
> Some of the things I really care about when it comes to code quality are the following: (a) following all the best practices in writing idiomatic code in a given programming language and (b) testing is a critical piece in establishing the correctness of our code. What I mean by that is the following:
> - Programming language: we should always rely on contemporary best practices, ensure that if the language has official AI skilable that we use them, and if not, that we explicitly point the AI agent to the latest documentation. Idiomatic code, with as few dependencies as possible, is the preferred way of working. I’m extremely suspicious of activity that requires adding third-party dependencies; therefore, I’d prefer to keep dependencies to a minimum, preferably zero (if possible/feasible).
> - Testing: We cannot reliably determine whether our codebase works without a thorough, detailed, and ruthless test suite that covers positive, negative, and adversarial cases and includes everything from unit to end-to-end tests. Our confidence is based on the quality of the tests, not necessarily their quantity. Therefore, please ensure that testing is the cornerstone of software development.
>
> Before we begin any coding, I would like to run a brainstorming session with you. I’d like to craft product and technical specifications and a development roadmap before we start coding; we should figure out the best way to approach this problem. Aas many questions as you need.

**What I did:**

- I read the starter kit: `README.md`, `check`, `try-plugin`, both plugin manifests, `.claude/settings.json` and `.worklog/README.md`.
- I read every file of Cursor's continual-learning plugin (README, manifest, stop hook, skill, updater agent).
- A helper agent fetched Proxify's five Agentic Engineering guide pages and reported what they recommend.
- I started a second helper agent to check the current Claude Code hook, plugin, memory and `claude plugin eval` docs. It had not reported back when I wrote this entry.
- I checked which runtimes are on this machine, read `claude plugin eval --help`, and looked at the structure of a session transcript file (field names only).
- I saved two notes to my own memory folder (outside the repo): their code-quality standards, and that specs come before code.
- I wrote no plugin code and asked no questions yet.

**Files changed:** none in the repo, apart from this entry.

**Where it stands:** not finished. The brainstorm reply (analysis and questions) waits for the docs check to come back.
