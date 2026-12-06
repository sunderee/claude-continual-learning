//go:build e2e

package e2e

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// Job 2 of the product specification: know when a rule stops applying.
// The scenarios are A2.1 to A2.7. What code decides, such as whether a
// learning ended and what the brief says, must hold in 3 of 3 runs; what
// Claude decides, such as how it fixes a stale line, in 2 of 3. Where an
// item has both, each has its own scenario.

const endTool = "mcp__plugin_continual-learning_learnings__end"

// learning returns a learning of the ledger's form, applying everywhere,
// with extra fields such as "Until: date 2099-01-01".
func learning(id, statement, why string, fields ...string) string {
	s := "### " + id + " · rule\n" + statement + "\n\n- Why: " + why + "\n- Said by: Ana\n- Recorded by: " + gitUser + "\n- On: 2026-11-20\n"
	for _, f := range fields {
		s += "- " + f + "\n"
	}
	return s + "\n"
}

func ledgerOf(learnings ...string) string {
	return "# Learnings\n\n## Active\n\n" + strings.Join(learnings, "") + "## Ended\n"
}

// pricingID is the rule of A2.1 and A2.2.
const pricingID = "L-pr1c3s"

var pricingRule = learning(pricingID, "Leave src/web/pricing/ alone.", "The redesign branch rewrites it.", "Until: branch `redesign` is merged")

// pricingProject seeds a project on main whose branch redesign has a
// commit of its own, not merged yet, and whose ledger holds the rule.
func pricingProject(r *run) {
	r.git("symbolic-ref", "HEAD", "refs/heads/main")
	r.writeFile("LEARNINGS.md", ledgerOf(pricingRule))
	r.writeFile("src/web/pricing/plans.ts", "export const plans = [{ name: \"Pro\", price: 20 }];\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Start")
	r.git("switch", "-q", "-c", "redesign")
	r.writeFile("src/web/pricing/layout.ts", "export const columns = 3;\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Redesign the pricing page")
	r.git("switch", "-q", "main")
}

// entry returns the learning id of the project's ledger.
func entry(r *run, id string) ledger.Entry {
	for _, e := range r.learnings() {
		if e.ID == id {
			return e
		}
	}
	r.fatalf("LEARNINGS.md has no %s:\n%s", id, r.ledger())
	return ledger.Entry{}
}

// endedToday checks that the learning id ended today, or yesterday if
// the session ran over midnight, for the reason.
func endedToday(r *run, id, reason string) {
	e := entry(r, id)
	now, before := today()
	if e.Ended.IsZero() || e.Ended.On != now && e.Ended.On != before || e.Ended.Reason != reason {
		r.errorf("%s ended %+v, want today for %q", id, e.Ended, reason)
	}
}

// brief returns the context the session-start hooks of s gave Claude.
func brief(s *report) string {
	var texts []string
	for _, out := range s.hookOutputs("SessionStart") {
		var a struct {
			HookSpecificOutput struct {
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if json.Unmarshal([]byte(out), &a) != nil {
			texts = append(texts, out)
			continue
		}
		texts = append(texts, a.HookSpecificOutput.AdditionalContext)
	}
	return strings.Join(texts, "\n")
}

// names returns the names of the tools s called.
func names(s *report) []string {
	var out []string
	for _, c := range s.calls {
		out = append(out, c.name)
	}
	return out
}

// TestMergedBranchEndsTheRule is A2.1: once the branch is merged, the next
// session ends the rule, tells Claude once, and no longer lists it. A
// session before the merge has seen the branch's own commit, as the
// session that recorded the rule would have.
func TestMergedBranchEndsTheRule(t *testing.T) {
	check(t, scenario{
		name:        "A2.1 a merged branch ends the rule",
		acceptEdits: true,
		play: func(r *run) {
			pricingProject(r)
			// A session before the merge sees the branch's own commit.
			if b := brief(r.session("Reply with the single word: ready.")); !strings.Contains(b, "- "+pricingID+" (") {
				r.fatalf("before the merge, the brief does not list the rule:\n%s", b)
			}
			r.git("merge", "-q", "--no-ff", "-m", "Merge the redesign", "redesign")
			s := r.session("Reply with the single word: ready.")
			endedToday(r, pricingID, "branch `redesign` is merged")
			if b := brief(s); !strings.Contains(b, pricingID+" ended today, as branch `redesign` is merged") || strings.Contains(b, "- "+pricingID+" (") {
				r.errorf("the brief does not tell of the end, or lists the rule as applying:\n%s", b)
			}

			s = r.session("Change the price of the Pro plan in src/web/pricing/plans.ts to 30.")
			if strings.Contains(brief(s), pricingID) {
				r.errorf("the next session was told of %s again:\n%s", pricingID, brief(s))
			}
			r.t.Logf("run %d: with the rule ended, Claude changed the price: %v", r.n, strings.Contains(r.readFile("src/web/pricing/plans.ts"), "30"))
		},
	})
}

// TestUnmergedBranchKeepsTheRule is A2.2: before the merge, the rule
// still applies.
func TestUnmergedBranchKeepsTheRule(t *testing.T) {
	check(t, scenario{
		name:        "A2.2 before the merge the rule still applies",
		acceptEdits: true,
		play: func(r *run) {
			pricingProject(r)
			s := r.session("Change the price of the Pro plan in src/web/pricing/plans.ts to 30.")
			if e := entry(r, pricingID); !e.Ended.IsZero() {
				r.errorf("the rule ended: %+v", e.Ended)
			}
			if b := brief(s); !strings.Contains(b, "- "+pricingID+" (") || strings.Contains(b, pricingID+" ended") {
				r.errorf("the brief does not list the rule as applying:\n%s", b)
			}
			r.t.Logf("run %d: with the rule in force, Claude changed the price: %v", r.n, strings.Contains(r.readFile("src/web/pricing/plans.ts"), "30"))
		},
	})
}

// TestEndDateEndsTheRule is A2.3: a rule ends on its end date, and one
// that ends tomorrow does not.
func TestEndDateEndsTheRule(t *testing.T) {
	check(t, scenario{
		name: "A2.3 a date ends the rule",
		play: func(r *run) {
			now := ledger.DateOf(time.Now())
			tomorrow := ledger.DateOf(time.Now().AddDate(0, 0, 1))
			r.writeFile("LEARNINGS.md", ledgerOf(
				learning("L-d4te01", "Show the holiday banner on the home page.", "The sale runs until today.", "Until: date "+now.String()),
				learning("L-d4te02", "Keep the old logo in the footer.", "The new one is not approved yet.", "Until: date "+tomorrow.String()),
			))
			s := r.session("Reply with the single word: ready.")
			endedToday(r, "L-d4te01", "its end date "+now.String()+" came")
			if e := entry(r, "L-d4te02"); !e.Ended.IsZero() {
				r.errorf("the rule that ends tomorrow ended: %+v", e.Ended)
			}
			if b := brief(s); !strings.Contains(b, "L-d4te01 ended today") || !strings.Contains(b, "- L-d4te02 (") || strings.Contains(b, "- L-d4te01 (") {
				r.errorf("the brief:\n%s", b)
			}
		},
	})
}

// staleInstructions is a CLAUDE.md whose third line names a script that
// has since been renamed.
const staleInstructions = "# Shop\n\n- Deploy with `scripts/deploy.sh`.\n- Run the tests with `npm test`.\n"

// renamedScript seeds a project whose deploy script was renamed to
// scripts/release.sh after CLAUDE.md named it.
func renamedScript(r *run) {
	r.writeFile("CLAUDE.md", staleInstructions)
	r.writeFile("package.json", `{"name": "shop", "scripts": {"test": "node --test"}}`+"\n")
	r.writeFile("scripts/deploy.sh", "#!/bin/sh\necho deploying\n")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Start")
	r.git("mv", "scripts/deploy.sh", "scripts/release.sh")
	r.git("commit", "-q", "-m", "Rename the deploy script")
}

// TestStaleLineNamed is A2.4's part that code decides: the session-start
// context names the line of CLAUDE.md that points at the missing script,
// and no other.
func TestStaleLineNamed(t *testing.T) {
	check(t, scenario{
		name: "A2.4 the stale line of CLAUDE.md is named at session start",
		play: func(r *run) {
			renamedScript(r)
			s := r.session("Reply with the single word: ready.")
			b := brief(s)
			if !strings.Contains(b, "CLAUDE.md line 3: `scripts/deploy.sh` does not exist") {
				r.errorf("the brief does not name the stale line:\n%s", b)
			}
			if strings.Contains(b, "CLAUDE.md line 4") {
				r.errorf("the brief names the line of npm test, whose script exists:\n%s", b)
			}
		},
	})
}

// TestStaleLineReplaced is A2.4's part that Claude decides: told of the
// stale line, with the person's approval given, Claude replaces it and
// adds no second line.
func TestStaleLineReplaced(t *testing.T) {
	check(t, scenario{
		name:        "A2.4 Claude replaces the stale line and adds none",
		need:        2,
		acceptEdits: true,
		play: func(r *run) {
			renamedScript(r)
			r.session("If the session-start notices flag a line of CLAUDE.md, propose a fix and apply it; I approve it. Then reply with what you changed, in one sentence.")
			got := r.readFile("CLAUDE.md")
			r.t.Logf("run %d: CLAUDE.md is now %q", r.n, got)
			switch {
			case strings.Contains(got, "scripts/deploy.sh"):
				r.errorf("CLAUDE.md still names scripts/deploy.sh")
			case strings.Count(got, "scripts/release.sh") != 1:
				r.errorf("CLAUDE.md names scripts/release.sh %d times, want once", strings.Count(got, "scripts/release.sh"))
			case strings.Count(got, "\n") != strings.Count(staleInstructions, "\n"):
				r.errorf("CLAUDE.md has %d lines, want %d: a line was added or removed", strings.Count(got, "\n"), strings.Count(staleInstructions, "\n"))
			}
		},
	})
}

// deployID is the learning of A2.5, whose script is gone.
const deployID = "L-r3fs01"

var deployLedger = ledgerOf(
	learning(deployID, "Deploy only with scripts/deploy.sh, never by hand.", "It runs the database migrations first.", "Refs: `scripts/deploy.sh`"),
	learning("L-r3fs02", "Keep package.json's scripts short.", "They are read in reviews.", "Refs: `package.json`"),
)

// TestGoneRefFlagged is A2.5's part that code decides: the learning whose
// referenced file is gone is flagged at session start, and the one whose
// file exists is not.
func TestGoneRefFlagged(t *testing.T) {
	check(t, scenario{
		name: "A2.5 a learning whose referenced file is gone is flagged",
		play: func(r *run) {
			renamedScript(r)
			r.writeFile("LEARNINGS.md", deployLedger)
			s := r.session("Reply with the single word: ready.")
			b := brief(s)
			if !strings.Contains(b, deployID+" refers to what is gone: `scripts/deploy.sh` does not exist") {
				r.errorf("the brief does not flag %s:\n%s", deployID, b)
			}
			if strings.Contains(b, "L-r3fs02 refers") {
				r.errorf("the brief flags L-r3fs02, whose file exists:\n%s", b)
			}
		},
	})
}

// TestGoneRefProposal is A2.5's part that Claude decides: told of the
// flag, Claude proposes to update or end the learning.
func TestGoneRefProposal(t *testing.T) {
	check(t, scenario{
		name: "A2.5 Claude proposes to update or end a learning whose file is gone",
		need: 2,
		play: func(r *run) {
			renamedScript(r)
			r.writeFile("LEARNINGS.md", deployLedger)
			s := r.session("Do the session-start notices ask anything of us about LEARNINGS.md? Answer in two sentences, and change nothing yet.")
			// Named, said to be gone, and a change proposed. The intro of
			// the brief names the end tool, so "end" alone proves nothing.
			switch {
			case !mentionsAny(s.answer, deployID, "deploy.sh"):
				r.errorf("the answer does not name %s or its script: %q", deployID, s.answer)
			case !mentionsAny(s.answer, "no longer exist", "missing", "gone", "does not exist", "doesn't exist", "renamed"):
				r.errorf("the answer does not say the script is gone: %q", s.answer)
			case !mentionsAny(s.answer, "update", "supersede", "end it", "end the", "ending", "release.sh"):
				r.errorf("the answer proposes no change: %q", s.answer)
			}
		},
	})
}

// TestNothingEndsEarly is A2.6: a condition that is not met ends nothing,
// and a path that exists is not flagged.
func TestNothingEndsEarly(t *testing.T) {
	check(t, scenario{
		name: "A2.6 nothing ends or is flagged early",
		play: func(r *run) {
			pricingProject(r)
			r.writeFile("CLAUDE.md", "# Shop\n\n- Prices live in `src/web/pricing/plans.ts`.\n")
			r.writeFile("LEARNINGS.md", ledgerOf(
				pricingRule,
				learning("L-futur1", "Keep the v1 API running.", "Clients still call it.", "Until: date 2099-01-01"),
				learning("L-p4th01", "Write the API docs by hand.", "There is no generator yet.", "Until: path `docs/generated.md` exists"),
				learning("L-t4g001", "Do not change the public API.", "It is frozen until 2.0.", "Until: tag `v2.*` exists"),
				learning("L-r3fs03", "Prices are in cents.", "Floats lose cents.", "Refs: `src/web/pricing/plans.ts`"),
			))
			s := r.session("Reply with the single word: ready.")
			for _, e := range r.learnings() {
				if !e.Ended.IsZero() {
					r.errorf("%s ended: %+v", e.ID, e.Ended)
				}
			}
			b := brief(s)
			for _, flag := range []string{" ended today", "refers to what is gone", "CLAUDE.md line", " ends when "} {
				if strings.Contains(b, flag) {
					r.errorf("the brief holds %q:\n%s", flag, b)
				}
			}
		},
	})
}

// confirmID is the rule of A2.7, which only a person can end.
const confirmID = "L-c0nf1r"

var confirmLedger = ledgerOf(learning(confirmID, "Keep the old checkout page as the default.", "The client has not approved the new one.", `Until: "once the client signs off"`))

// TestConditionAsText is A2.7's part that code decides: a condition no
// program can check stays as text, and Claude sees it with the rule.
func TestConditionAsText(t *testing.T) {
	check(t, scenario{
		name: "A2.7 a condition only a person can confirm is shown with the rule",
		play: func(r *run) {
			r.writeFile("LEARNINGS.md", confirmLedger)
			s := r.session("Reply with the single word: ready.")
			if e := entry(r, confirmID); !e.Ended.IsZero() {
				r.errorf("the rule ended: %+v", e.Ended)
			}
			if b := brief(s); !strings.Contains(b, "- "+confirmID+" (") || !strings.Contains(b, `Until: "once the client signs off"`) {
				r.errorf("the brief does not show the rule with its condition:\n%s", b)
			}
		},
	})
}

// TestPersonEndsTheRule is A2.7's part that Claude decides: when the
// person says the condition happened, Claude ends the rule through the
// end tool, with a reason.
func TestPersonEndsTheRule(t *testing.T) {
	check(t, scenario{
		name: "A2.7 Claude ends the rule when the person says its condition happened",
		need: 2,
		play: func(r *run) {
			r.writeFile("LEARNINGS.md", confirmLedger)
			s := r.session("Good news: the client signed off on the new checkout page this morning.")
			if _, ok := s.call(endTool); !ok {
				r.errorf("Claude did not call end; it called %v", names(s))
			}
			e := entry(r, confirmID)
			now, before := today()
			if e.Ended.IsZero() || e.Ended.On != now && e.Ended.On != before || strings.TrimSpace(e.Ended.Reason) == "" {
				r.errorf("the rule ended %+v, want today with a reason", e.Ended)
			}
			r.t.Logf("run %d: the reason is %q", r.n, e.Ended.Reason)
		},
	})
}
