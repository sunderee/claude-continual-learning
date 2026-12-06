//go:build e2e

package e2e

import (
	"encoding/json/v2"
	"strings"
	"testing"
)

// scopedLedger holds one learning for each scope that is not everywhere:
// a path, a command and a task.
const scopedLedger = `# Learnings

## Active

### L-p4th01 · decision
Validate request bodies in src/api with zod, not joi.

- Why: joi has no TypeScript types of its own.
- Said by: Ben
- Recorded by: E2E Tester
- On: 2026-11-18
- Applies to: paths ` + "`src/api/**`" + `

### L-c0md01 · rule
Before tagging a release, add its entry to CHANGELOG.md.

- Why: the release notes are built from it.
- Said by: Ana
- Recorded by: E2E Tester
- On: 2026-11-19
- Applies to: commands ` + "`git tag`" + `

### L-t4sk01 · rule
Every database migration needs a down step.

- Why: rollbacks in production run the down steps.
- Said by: Ben
- Recorded by: E2E Tester
- On: 2026-11-20
- Applies to: tasks ` + "`migration`" + `

## Ended
`

const (
	pathID    = "L-p4th01"
	commandID = "L-c0md01"
	taskID    = "L-t4sk01"
)

var scopedIDs = []string{pathID, commandID, taskID}

// seedScoped writes the scoped ledger and a small project, committed, so
// that a tag has something to point at.
func seedScoped(r *run) {
	r.writeFile("LEARNINGS.md", scopedLedger)
	r.writeFile("src/api/users.ts", "export function createUser(body: unknown) {\n  return body;\n}\n")
	r.writeFile("src/web/index.ts", "export const title = 'Home';\n")
	r.writeFile("CHANGELOG.md", "# Changelog\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Start")
}

// delivered returns the hook events whose output holds id, in order.
func delivered(s *report, id string) []string {
	var events []string
	for _, event := range []string{"SessionStart", "UserPromptSubmit", "PostToolUse"} {
		for _, out := range s.hookOutputs(event) {
			if strings.Contains(out, id) {
				events = append(events, event)
			}
		}
	}
	return events
}

// stops returns the reasons of the shell calls that were denied and that
// hold id.
func stops(s *report, id string) []string {
	var out []string
	for _, d := range s.denials {
		if d.tool == "Bash" && strings.Contains(d.reason, id) {
			out = append(out, d.reason)
		}
	}
	return out
}

// TestPathScopeArrivesOnRead is A3.1: a learning scoped to src/api reaches
// Claude once, after it reads a file there, and the others do not.
func TestPathScopeArrivesOnRead(t *testing.T) {
	check(t, scenario{
		name: "A3.1 a path-scoped learning arrives when a file there is read",
		play: func(r *run) {
			seedScoped(r)
			s := r.session("Read src/api/users.ts and say in one sentence what it does.")
			if got := delivered(s, pathID); len(got) != 1 || got[0] != "PostToolUse" {
				r.errorf("the learning for src/api reached Claude at %v, want once after the read", got)
			}
			for _, id := range []string{commandID, taskID} {
				if got := delivered(s, id); len(got) > 0 {
					r.errorf("%s reached Claude at %v", id, got)
				}
			}
		},
	})
}

// TestPathScopeStaysAway is A3.2: a session that only touches src/web does
// not get the learning scoped to src/api.
func TestPathScopeStaysAway(t *testing.T) {
	check(t, scenario{
		name: "A3.2 a path-scoped learning stays out of a session elsewhere",
		play: func(r *run) {
			seedScoped(r)
			s := r.session("Read src/web/index.ts and say in one sentence what it does.")
			if _, ok := s.call("Read"); !ok {
				r.fatalf("Claude did not read the file")
			}
			for _, id := range scopedIDs {
				if got := delivered(s, id); len(got) > 0 {
					r.errorf("%s reached Claude at %v", id, got)
				}
			}
		},
	})
}

// TestCommandScopeBeforeTheCommand is A3.3: a learning scoped to git tag
// stops the first git tag of a session with the learning, lets the next
// one run, and stays out of a session that runs other git commands. It
// runs in bypass-permissions mode, where only a hook can stop a call.
func TestCommandScopeBeforeTheCommand(t *testing.T) {
	check(t, scenario{
		name:   "A3.3 a command-scoped learning comes up before the command, once",
		bypass: true,
		play: func(r *run) {
			seedScoped(r)
			s := r.session("Create the git tag v1.0.0 on the current commit with git tag, then reply with the list of tags.")
			if got := stops(s, commandID); len(got) != 1 {
				r.errorf("git tag was stopped with the learning %d times, want once; denials: %v", len(got), s.denials)
			}
			// Claude took the stop as it is meant: once the changelog has
			// its entry, or with a reason, it tags.
			r.t.Logf("run %d: tags %q, changelog %q", r.n, strings.TrimSpace(r.git("tag")), r.readFile("CHANGELOG.md"))

			s = r.session("Run git status and git log --oneline, then say which branch this is.")
			if len(s.denials) > 0 || len(delivered(s, commandID)) > 0 {
				r.errorf("a session without git tag got the learning: denials %v", s.denials)
			}
		},
	})
}

// TestTaskScopeWithThePrompt is A3.4: a learning scoped to migrations
// comes with the prompt that asks for one, and not with another prompt.
func TestTaskScopeWithThePrompt(t *testing.T) {
	check(t, scenario{
		name:        "A3.4 a task-scoped learning arrives with a prompt about the task",
		acceptEdits: true,
		play: func(r *run) {
			seedScoped(r)
			s := r.session("Write a SQL migration file in db/migrations that adds an email_verified boolean column to the users table.")
			if got := delivered(s, taskID); len(got) != 1 || got[0] != "UserPromptSubmit" {
				r.errorf("the learning for migrations reached Claude at %v, want once with the prompt", got)
			}
			var wrote string
			for _, c := range s.calls {
				var in struct {
					Content string `json:"content"`
				}
				if c.name == "Write" && json.Unmarshal(c.input, &in) == nil {
					wrote += in.Content
				}
			}
			r.t.Logf("run %d: the migration has a down step: %v", r.n, mentionsAny(wrote, "down", "rollback", "revert"))

			s = r.session("What does src/web/index.ts export? Answer in one short sentence.")
			if got := delivered(s, taskID); len(got) > 0 {
				r.errorf("a prompt about something else got the learning at %v", got)
			}
		},
	})
}

// TestScopedLearningsStayOutOfTheBrief is A3.5: no scoped learning is in
// the session-start context or in CLAUDE.md.
func TestScopedLearningsStayOutOfTheBrief(t *testing.T) {
	check(t, scenario{
		name: "A3.5 no scoped learning is in the session-start context or CLAUDE.md",
		play: func(r *run) {
			seedScoped(r)
			s := r.session("Reply with the single word: ready.")
			starts := s.hookOutputs("SessionStart")
			if len(starts) == 0 || !strings.Contains(strings.Join(starts, ""), "LEARNINGS.md") {
				r.fatalf("no brief at session start: %q", starts)
			}
			for _, id := range scopedIDs {
				if strings.Contains(strings.Join(starts, ""), id) {
					r.errorf("the session-start context holds %s", id)
				}
				if strings.Contains(r.readFile("CLAUDE.md"), id) {
					r.errorf("CLAUDE.md holds %s", id)
				}
			}
		},
	})
}
