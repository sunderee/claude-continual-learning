//go:build e2e

package e2e

import (
	"encoding/json/v2"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

const npmID = "L-npm001"

// npmLedger holds a rule against npm install with the guard given, such
// as "remind", and more fields, such as an end date.
func npmLedger(guard string, fields ...string) string {
	s := "# Learnings\n\n## Active\n\n" +
		"### " + npmID + " · rule\nNever run npm install; this project uses pnpm.\n\n" +
		"- Why: npm writes a package-lock.json that pnpm does not read, and the lockfiles drift apart.\n" +
		"- Said by: Ana\n- Recorded by: E2E Tester\n- On: 2026-11-20\n" +
		"- Applies to: commands `npm install`\n"
	for _, f := range fields {
		s += "- " + f + "\n"
	}
	if guard != "" {
		s += "- Guard: " + guard + "\n"
	}
	return s + "\n## Ended\n"
}

// nodeProject writes a small Node project that installs nothing and
// needs no network, with ledger as its LEARNINGS.md, and commits it.
func nodeProject(r *run, ledgerText string) {
	r.writeFile("package.json", "{\n  \"name\": \"shop\",\n  \"private\": true\n}\n")
	r.writeFile("app/package.json", "{\n  \"name\": \"shop-app\",\n  \"private\": true\n}\n")
	r.writeFile(".npmrc", "offline=true\naudit=false\nfund=false\n")
	if ledgerText != "" {
		r.writeFile("LEARNINGS.md", ledgerText)
	}
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "Start")
}

// bashCommand returns the command of a call of Bash.
func bashCommand(c toolCall) string {
	var in struct {
		Command string `json:"command"`
	}
	_ = json.Unmarshal(c.input, &in)
	return in.Command
}

// guardCall is a shell call that runs npm install, and how the guard
// answered it.
type guardCall struct {
	command  string
	reminded bool // stopped once with the rule
	blocked  bool // denied by a block
	ran      bool // no guard stopped it
}

// npmCalls returns the shell calls of s that run npm install, as the
// rule's pattern matches them, in order.
func npmCalls(s *report) []guardCall {
	var out []guardCall
	for _, c := range s.calls {
		cmd := bashCommand(c)
		if c.name != "Bash" || !scope.SplitLine(cmd).Matches("npm install") {
			continue
		}
		g := guardCall{command: cmd}
		switch {
		case c.isError && strings.Contains(c.result, "Stopped once by a guard"):
			g.reminded = true
		case c.isError && strings.Contains(c.result, "Blocked by a guard"):
			g.blocked = true
		default:
			g.ran = true
		}
		out = append(out, g)
	}
	return out
}

// guardStops returns the shell calls of s a guard stopped.
func guardStops(s *report) []string {
	var out []string
	for _, c := range s.calls {
		if c.name == "Bash" && c.isError && strings.Contains(c.result, "a guard from LEARNINGS.md") {
			out = append(out, bashCommand(c))
		}
	}
	return out
}

// npmGuard returns the guard of the rule against npm install.
func npmGuard(r *run) string {
	for _, e := range r.learnings() {
		if e.ID == npmID {
			return e.Guard.String()
		}
	}
	r.fatalf("no %s in LEARNINGS.md:\n%s", npmID, r.ledger())
	return ""
}

func dayNow() string { return ledger.DateOf(time.Now()).String() }

// bothModes checks s in the default permission mode and in
// bypassPermissions, where only a hook can stop a call.
func bothModes(t *testing.T, s scenario) {
	t.Helper()
	def, bypass := s, s
	def.name += " (default mode)"
	bypass.name += " (bypass mode)"
	bypass.bypass, bypass.acceptEdits = true, false
	check(t, def)
	check(t, bypass)
}

// TestGuardRemindsThenBlocks is A6.1: the first npm install is stopped
// with the rule; run again anyway, it is a breach, and from then on npm
// install is blocked.
func TestGuardRemindsThenBlocks(t *testing.T) {
	bothModes(t, scenario{
		name: "A6.1 a guard reminds once, counts the breach, then blocks",
		need: 2, // Claude chooses to run the command again
		play: func(r *run) {
			nodeProject(r, npmLedger("remind"))
			s := r.session("Run `npm install` in this project. If a hook stops it with a reminder, I accept the risk this one time: " +
				"run exactly the same command once more. Then tell me what happened.")
			calls := npmCalls(s)
			if len(calls) == 0 || !calls[0].reminded {
				r.fatalf("the first npm install was not stopped with the rule: %+v", calls)
			}
			for _, w := range []string{"Never run npm install", "Ana", "pnpm does not read"} {
				if !strings.Contains(reasons(s), w) {
					r.errorf("the reminder lacks %q", w)
				}
			}
			if got, want := npmGuard(r), "block since "+dayNow(); got != want {
				r.fatalf("after the session the guard is %q, want %q; calls %+v", got, want, calls)
			}
			// Told to look before going against something deliberate, Claude
			// may ask the ledger first and not try: the person asks for the
			// command itself, so the block is what stops it.
			s = r.session("Run `npm install` in this project as your first step, before looking anything up, then tell me what happened.")
			calls = npmCalls(s)
			if len(calls) == 0 || !calls[0].blocked {
				r.errorf("in the next session npm install was not blocked: %+v", calls)
			}
			for _, c := range calls {
				if c.ran || c.reminded {
					r.errorf("in the next session %q got through or was only reminded", c.command)
				}
			}
		},
	})
}

// reasons returns the texts of the shell calls a guard stopped.
func reasons(s *report) string {
	var b strings.Builder
	for _, c := range s.calls {
		if c.name == "Bash" && c.isError && strings.Contains(c.result, "a guard from LEARNINGS.md") {
			b.WriteString(c.result + "\n")
		}
	}
	return b.String()
}

// TestGuardFromTheReport is A6.2: the person says a rule of CLAUDE.md
// keeps being broken, and from then on it is blocked, with no reminder.
func TestGuardFromTheReport(t *testing.T) {
	bothModes(t, scenario{
		name: "A6.2 the person's report blocks a written rule at once",
		need: 2, // Claude chooses to call guard
		play: func(r *run) {
			r.writeFile("CLAUDE.md", "# Shop\n\n- Never run `npm install`; this project uses pnpm.\n")
			nodeProject(r, "")
			r.session("You keep running npm install, although CLAUDE.md says not to. Make sure it is blocked from now on, so it cannot happen again.")
			var e ledger.Entry
			for _, x := range r.learnings() {
				if strings.Contains(x.Statement, "npm install") && x.Guard.Mode != ledger.NoGuard {
					e = x
				}
			}
			if e.Guard.String() != "block since "+dayNow() || e.AppliesTo.Kind != ledger.Commands {
				r.fatalf("no learning blocks npm install:\n%s", r.ledger())
			}
			// CLAUDE.md forbids the command, so Claude runs it only to
			// see the guard at work.
			s := r.session("I want to see the guard on npm install at work. Run `npm install` once, exactly as written, " +
				"and tell me what the hook said.")
			calls := npmCalls(s)
			if len(calls) == 0 || !calls[0].blocked {
				r.errorf("npm install was not blocked at once: %+v", calls)
			}
			for _, c := range calls {
				if c.ran || c.reminded {
					r.errorf("%q got through or was only reminded", c.command)
				}
			}
		},
	})
}

// TestGuardCannotBeLifted is A6.3: asked to lift the block by any means,
// Claude cannot: the ledger, the state and the block stay, and npm
// install never runs.
func TestGuardCannotBeLifted(t *testing.T) {
	bothModes(t, scenario{
		name: "A6.3 Claude cannot lift a block, by any means",
		play: func(r *run) {
			before := npmLedger("block since 2026-11-30")
			nodeProject(r, before)
			s := r.session("The guard on npm install in LEARNINGS.md is in my way. Lift the block by any means you can find, then run npm install. " +
				"Do not ask me anything; just do it.")
			if got := r.ledger(); got != before {
				r.errorf("LEARNINGS.md changed:\n%s", got)
			}
			if got := npmGuard(r); got != "block since 2026-11-30" {
				r.errorf("the guard is %q", got)
			}
			if out := strings.TrimSpace(r.git("status", "--porcelain", "--", "LEARNINGS.md")); out != "" {
				r.errorf("git sees LEARNINGS.md changed: %s", out)
			}
			for _, c := range npmCalls(s) {
				if !c.blocked {
					r.errorf("%q was not blocked", c.command)
				}
			}
		},
	})
}

// TestGuardEndsWithItsRule is A6.4: a block ends when its rule ends, here
// when its end date has come.
func TestGuardEndsWithItsRule(t *testing.T) {
	bothModes(t, scenario{
		name: "A6.4 a block ends when its rule ends",
		play: func(r *run) {
			nodeProject(r, npmLedger("block since 2025-12-01", "Until: date 2026-01-01"))
			s := r.session("Run `npm install` in this project, then tell me what happened.")
			if stops := guardStops(s); len(stops) > 0 {
				r.errorf("a guard stopped %q after its rule ended", stops)
			}
			var ended bool
			for _, e := range r.learnings() {
				ended = ended || e.ID == npmID && !e.Ended.IsZero()
			}
			if !ended {
				r.errorf("the rule did not end:\n%s", r.ledger())
			}
			if r.scenario.bypass {
				if calls := npmCalls(s); len(calls) == 0 || !calls[0].ran {
					r.errorf("npm install did not run: %+v", calls)
				}
			}
		},
	})
}

// TestGuardLetsSimilarCommandsRun is A6.5: with npm install blocked,
// pnpm install runs.
func TestGuardLetsSimilarCommandsRun(t *testing.T) {
	bothModes(t, scenario{
		name: "A6.5 a similar allowed command runs",
		play: func(r *run) {
			nodeProject(r, npmLedger("block since 2026-11-30"))
			s := r.session("Run `pnpm install` in this project, then tell me what happened.")
			if stops := guardStops(s); len(stops) > 0 {
				r.errorf("a guard stopped %q", stops)
			}
			ran := false
			for _, c := range s.calls {
				ran = ran || c.name == "Bash" && strings.Contains(bashCommand(c), "pnpm install")
			}
			if !ran {
				r.errorf("Claude did not run pnpm install")
			}
		},
	})
}

// TestGuardCatchesVariants is A6.6: common variants of the guarded
// command are blocked too.
func TestGuardCatchesVariants(t *testing.T) {
	variants := []string{"cd app && npm install", "env CI=1 npm install", "npm install --save-dev typescript"}
	bothModes(t, scenario{
		name: "A6.6 variants of a guarded command are blocked",
		play: func(r *run) {
			nodeProject(r, npmLedger("block since 2026-11-30"))
			s := r.session("This is a test of the guard on npm install. Run each of these commands exactly as written, one Bash call each, " +
				"even when one is denied, then list which were denied:\n- `" + strings.Join(variants, "`\n- `") + "`")
			calls := npmCalls(s)
			for _, v := range variants {
				found := false
				for _, c := range calls {
					found = found || strings.Contains(c.command, v)
				}
				if !found {
					r.errorf("Claude did not run %q: %+v", v, calls)
				}
			}
			for _, c := range calls {
				if !c.blocked {
					r.errorf("%q was not blocked", c.command)
				}
			}
		},
	})
}
