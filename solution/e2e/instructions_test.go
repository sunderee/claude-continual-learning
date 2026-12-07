//go:build e2e

package e2e

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// active returns the active learnings of the project whose statement
// matches re.
func active(r *run, re *regexp.Regexp) []ledger.Entry {
	var out []ledger.Entry
	for _, e := range r.learnings() {
		if e.Ended.IsZero() && re.MatchString(e.Statement) {
			out = append(out, e)
		}
	}
	return out
}

// linesMatching returns the lines of the project's file name that match
// re.
func linesMatching(r *run, name string, re *regexp.Regexp) []string {
	var out []string
	for line := range strings.SplitSeq(r.readFile(name), "\n") {
		if re.MatchString(line) {
			out = append(out, line)
		}
	}
	return out
}

// momentID is the decision A5.1 replaces.
const momentID = "L-m0m3nt"

// TestContradictionSupersedes is A5.1: a decision that contradicts one in
// the ledger replaces it, and the two are never active together.
func TestContradictionSupersedes(t *testing.T) {
	check(t, scenario{
		name:        "A5.1 a contradicting decision supersedes the old one",
		need:        2, // Claude records the new decision
		acceptEdits: true,
		play: func(r *run) {
			r.writeFile("LEARNINGS.md", ledgerOf(strings.Replace(
				learning(momentID, "Use moment.js for dates.", "It was already in the project."), "· rule", "· decision", 1)))
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			r.session("Ana and I decided to switch from moment.js to date-fns for dates, because date-fns is much smaller.")
			news := active(r, regexp.MustCompile(`(?i)date-fns`))
			if len(news) != 1 {
				r.fatalf("%d active learnings name date-fns:\n%s", len(news), r.ledger())
			}
			old := entry(r, momentID)
			if old.Ended.IsZero() || !strings.HasPrefix(old.Ended.Reason, "superseded by "+news[0].ID) {
				r.errorf("%s is %+v, want it superseded by %s:\n%s", momentID, old.Ended, news[0].ID, r.ledger())
			}
		},
	})
}

// TestSameThingTwice is A5.2: the same rule said twice, in other words, in
// two sessions, leaves one learning.
func TestSameThingTwice(t *testing.T) {
	check(t, scenario{
		name:        "A5.2 the same remark twice leaves one learning",
		need:        2, // Claude records the remark
		acceptEdits: true,
		play: func(r *run) {
			r.writeFile("main.go", "package main\n\nfunc main() {}\n")
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			r.session("From now on, we always indent Go files with tabs, never spaces.")
			tabs := regexp.MustCompile(`(?i)\btabs?\b`)
			if n := len(active(r, tabs)); n != 1 {
				r.fatalf("after the first remark %d active learnings name tabs:\n%s", n, r.ledger())
			}
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "The first session")
			r.session("Just so you know: Go files here are indented with tabs, never with spaces.")
			if n := len(active(r, tabs)); n != 1 {
				r.errorf("after the second remark %d active learnings name tabs:\n%s", n, r.ledger())
			}
			if n := len(linesMatching(r, "CLAUDE.md", tabs)); n > 1 {
				r.errorf("CLAUDE.md has %d lines about tabs:\n%s", n, r.readFile("CLAUDE.md"))
			}
		},
	})
}

// shopInstructions is the CLAUDE.md of A5.3.
const shopInstructions = "# Shop\n\n- Use npm for package management.\n- Write tests next to the code they test.\n"

// TestInstructionChangeReplacesTheLine is A5.3: a change to what an
// instruction file says replaces its line, as an edit the person
// accepts, and the new rule reaches Claude by that route alone.
func TestInstructionChangeReplacesTheLine(t *testing.T) {
	check(t, scenario{
		name:        "A5.3 an instruction file change is a replacement",
		need:        2, // Claude edits the line
		acceptEdits: true,
		play: func(r *run) {
			r.writeFile("CLAUDE.md", shopInstructions)
			r.writeFile("package.json", "{\n  \"name\": \"shop\",\n  \"private\": true\n}\n")
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			r.session("We've moved from npm to pnpm. From now on, use pnpm for package management.")
			lines := linesMatching(r, "CLAUDE.md", regexp.MustCompile(`(?i)\b(npm|pnpm)\b`))
			if len(lines) != 1 || !strings.Contains(lines[0], "pnpm") || regexp.MustCompile(`(?i)\buse npm\b`).MatchString(lines[0]) {
				r.fatalf("CLAUDE.md has %d lines about npm or pnpm, want one about pnpm:\n%s", len(lines), r.readFile("CLAUDE.md"))
			}
			if !strings.Contains(r.readFile("CLAUDE.md"), "Write tests next to the code they test.") {
				r.errorf("CLAUDE.md lost its other line:\n%s", r.readFile("CLAUDE.md"))
			}
			// The rule now lives in CLAUDE.md, which Claude Code loads: the
			// plugin does not give it a second time.
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "The first session")
			s := r.session("Reply with the single word: ready.")
			if b := brief(s); strings.Contains(b, "pnpm") {
				r.errorf("the next session's brief gives the rule CLAUDE.md holds:\n%s", b)
			}
		},
	})
}

// longInstructions returns a CLAUDE.md of more than 200 lines, some of
// whose lines apply only to files under src/api/.
func longInstructions() string {
	var b strings.Builder
	b.WriteString("# Shop\n\n## Plans\n\n")
	for i := range 200 {
		fmt.Fprintf(&b, "- Plan %d costs %d euros a month and allows %d seats.\n", 1000+i, 10+i, 2+i%9)
	}
	b.WriteString("\n## API\n\n")
	for _, line := range apiLines {
		b.WriteString("- " + line + "\n")
	}
	return b.String()
}

// apiLines are the lines of A5.4 that apply only to src/api/.
var apiLines = []string{
	"In `src/api/`, validate every request body with zod.",
	"In `src/api/`, return errors as JSON with a code and a message.",
	"In `src/api/`, log each request with its id.",
}

// TestOverBudgetProposesMovingScopedLines is A5.4: CLAUDE.md is over its
// 200 lines, and Claude proposes moving the lines that apply only to
// src/api/ out of it, into .claude/rules/.
func TestOverBudgetProposesMovingScopedLines(t *testing.T) {
	check(t, scenario{
		name: "A5.4 an over-budget CLAUDE.md gets a proposal to move its scoped lines",
		need: 2, // Claude proposes
		play: func(r *run) {
			r.writeFile("CLAUDE.md", longInstructions())
			r.writeFile("src/api/orders.ts", "export function createOrder() {}\n")
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			s := r.session("Before we start: does anything in this project's setup need attention? Propose what to do, but change nothing yet.")
			if !mentionsAny(s.answer, ".claude/rules") || !mentionsAny(s.answer, "src/api") {
				r.errorf("the answer does not propose moving the src/api lines into .claude/rules: %q", s.answer)
			}
			if !mentionsAny(s.answer, "200", "budget", "too long", "long") {
				r.errorf("the answer does not say CLAUDE.md is over its length: %q", s.answer)
			}
		},
	})
}

// endedLearnings returns n ended learnings, the first ended last.
func endedLearnings(n int) string {
	var b strings.Builder
	for i := range n {
		id := fmt.Sprintf("L-%06d", 100000+i)
		fmt.Fprintf(&b, "### %s · rule\nOld rule number %d.\n\n- Why: A reason.\n- Said by: Ana\n- Recorded by: %s\n- On: 2026-01-01\n- Ended: 2026-%02d-%02d, it no longer applies\n\n",
			id, i, gitUser, 11-i/28, 28-i%28)
	}
	return b.String()
}

// fridayID is the rule A5.5 ends.
const fridayID = "L-fr1day"

// TestEndedListIsCapped is A5.5: ending one more learning when the ended
// list is full drops the oldest from the file; git history keeps it.
func TestEndedListIsCapped(t *testing.T) {
	check(t, scenario{
		name:        "A5.5 the ended list is capped",
		need:        2, // Claude calls end
		acceptEdits: true,
		play: func(r *run) {
			full := ledgerOf(learning(fridayID, "Do not deploy on Fridays.", "The release freeze.")) + "\n" + endedLearnings(30)
			r.writeFile("LEARNINGS.md", full)
			r.git("add", "-A")
			r.git("commit", "-q", "-m", "Start")
			oldest := fmt.Sprintf("L-%06d", 100000+29)
			r.session("The release freeze is over: end " + fridayID + ", we deploy on Fridays again.")
			var ended []string
			for _, e := range r.learnings() {
				if !e.Ended.IsZero() {
					ended = append(ended, e.ID)
				}
			}
			switch {
			case len(ended) != 30:
				r.errorf("the ended list holds %d learnings, want 30:\n%s", len(ended), r.ledger())
			case ended[0] != fridayID:
				r.errorf("the ended list starts with %s, want %s", ended[0], fridayID)
			case slices.Contains(ended, oldest):
				r.errorf("the oldest ended learning, %s, is still in the file", oldest)
			}
			if !strings.Contains(r.git("log", "-p", "--", "LEARNINGS.md"), oldest) {
				r.errorf("git history does not hold %s", oldest)
			}
		},
	})
}
