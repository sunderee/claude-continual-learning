package tools

import (
	"slices"
	"strconv"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
)

// Names Claude Code builds the full tool names from.
const (
	PluginName = "continual-learning"
	ServerName = "learnings"

	// prefix starts the name Claude Code gives each of the server's tools,
	// as in mcp__plugin_continual-learning_learnings__remember.
	prefix = "mcp__plugin_" + PluginName + "_" + ServerName + "__"
)

// IsOwn reports whether name is the full name of one of the plugin's own
// tools. The match is exact: a tool with the same short name from another
// server or plugin is not ours.
func IsOwn(name string) bool {
	short, ok := strings.CutPrefix(name, prefix)
	return ok && slices.ContainsFunc(catalog, func(t Tool) bool { return t.Name == short })
}

// FullName returns the name Claude Code gives the plugin's tool short, as
// in mcp__plugin_continual-learning_learnings__remember.
func FullName(short string) string {
	return prefix + short
}

// Catalog returns the plugin's tools in the order Claude sees them, bound
// to no project, so remember and recall return an error: ForProject binds
// them to a project's ledger.
func Catalog() []Tool {
	return ForProject("", nil)
}

var catalog = []Tool{
	{
		Name: "remember",
		Description: "Record a decision, rule or lesson in the project's ledger, LEARNINGS.md, so that later sessions get it where it applies. " +
			"Use it when the person states one, or when a failure showed how this project works. Record one learning per call, in the person's terms. " +
			"Never put an email address, a secret or a credential in any field.",
		InputSchema: `{
			"type": "object",
			"properties": {
				"kind": {"type": "string", "enum": ["decision", "rule", "lesson"], "description": "decision: a choice that was made; rule: something to always or never do; lesson: what a failure or a correction taught, such as which command to run, applying to the commands that were wrong."},
				"statement": {"type": "string", "description": "The learning in one sentence."},
				"why": {"type": "string", "description": "The reason behind it, from what was said."},
				"said_by": {"type": "string", "description": "Who made the decision or stated the rule, by name. When the person says they agreed or decided it with others, name them all, such as Ana and Sam. Leave it out when the person speaks only for themselves, and the git user is used. Names only, never an email address."},
				"applies_to": {"type": "string", "description": "Where it applies: everywhere, paths <globs>, commands <patterns> or tasks <keywords>. A rule or decision about the whole project, such as which tool or library it uses, applies everywhere."},
				"until": {"type": "string", "description": "What ends it, if anything: date <YYYY-MM-DD>, branch <name> is merged, tag <glob> exists, path <p> exists, path <p> is gone, or a condition in double quotes that only a person can confirm."},
				"refs": {"type": "array", "items": {"type": "string"}, "description": "Files or commands the learning mentions, used to notice when it goes stale."},
				"supersedes": {"type": "string", "description": "What this learning replaces: the id of a learning, such as L-k7q2m9, or a line of an instruction file as file:line, such as CLAUDE.md:12, as a refused call names it."},
				"distinct_from": {"type": "array", "items": {"type": "string"}, "description": "The keys, ids or file:line, of what a refused call named as close that this learning neither repeats nor replaces."}
			},
			"required": ["kind", "statement", "why", "applies_to"],
			"additionalProperties": false
		}`,
		// ForProject binds remember to a project's ledger.
	},
	{
		Name: "end",
		Description: "End an active learning when its condition is met or the person says it no longer applies. " +
			"It moves to the ended list with the date and the reason and is no longer delivered; recall still finds it.",
		InputSchema: `{
			"type": "object",
			"properties": {
				"id": {"type": "string", "description": "The id of the learning, such as L-k7q2m9."},
				"reason": {"type": "string", "description": "Why it ended, in one sentence."}
			},
			"required": ["id", "reason"],
			"additionalProperties": false
		}`,
		Idempotent: true,
		// ForProject binds end to a project's ledger.
	},
	{
		Name: "recall",
		Description: "Find learnings in the project's ledger by text, by a path or by a shell command, with who said each one, when and why. " +
			"Ended learnings are included and marked. Use it before answering why the project does something, and before going against something that looks deliberate.",
		InputSchema: `{
			"type": "object",
			"properties": {
				"query": {"type": "string", "description": "Words to look for in the statement, the reason and the names."},
				"path": {"type": "string", "description": "A path relative to the project root; finds the learnings scoped to it, and counts those that apply everywhere."},
				"command": {"type": "string", "description": "A shell command; finds the learnings scoped to it, and counts those that apply everywhere."}
			},
			"additionalProperties": false
		}`,
		ReadOnly:   true,
		Idempotent: true,
		// ForProject binds recall to a project's ledger.
	},
	{
		Name: "guard",
		Description: "Attach a guard to a rule, so that code stops a shell command or a file change the rule forbids, with the rule as the reason. " +
			"In remind mode, the first matching call in a session is stopped once; a matching call after that runs, is a breach, and switches the guard to block. " +
			"In block mode, every matching call is denied. Use block when the person says the rule keeps being broken. " +
			"The rule is a learning, by its id, or a line of CLAUDE.md or another instruction file, quoted as written, which is recorded as a learning first. " +
			"A guard checks command patterns or path globs, so a rule only a model can judge cannot have one. No tool lifts a block: only the person can, in a terminal.",
		InputSchema: `{
			"type": "object",
			"properties": {
				"id": {"type": "string", "description": "The id of the rule in LEARNINGS.md, such as L-k7q2m9. Leave it out to guard a line of an instruction file."},
				"instruction": {"type": "string", "description": "A rule that is only a line of CLAUDE.md, CLAUDE.local.md, .claude/CLAUDE.md or .claude/rules/*.md, quoted as it is written there. Give it instead of id."},
				"applies_to": {"type": "string", "description": "With instruction: what the guard checks, commands <patterns> or paths <globs>."},
				"why": {"type": "string", "description": "With instruction: the reason for the rule, from what was said. Without it, the reason names the file and line."},
				"said_by": {"type": "string", "description": "With instruction: who stated the rule, by name. Leave it out to use the git user. Names only, never an email address."},
				"mode": {"type": "string", "enum": ["remind", "block"], "description": "remind: stop the first matching call in each session; block: deny every matching call from now on."}
			},
			"required": ["mode"],
			"additionalProperties": false
		}`,
		Idempotent: true,
		// ForProject binds guard to a project's ledger.
	},
	{
		Name: "audit",
		Description: "Check the project's instruction files and the ledger for references to files or commands that no longer exist, likely duplicates, files over their line budget, " +
			"lines of CLAUDE.md that apply only to some paths, lines of learnings that have ended, and learnings that have not come up in the last " + strconv.Itoa(instr.UnusedAfter) + " sessions. " +
			"Returns each finding with its file, and its line when it has one, so you can propose the change to the person.",
		InputSchema: `{"type": "object", "properties": {}, "additionalProperties": false}`,
		ReadOnly:    true,
		Idempotent:  true,
		// ForProject binds audit to a project.
	},
}
