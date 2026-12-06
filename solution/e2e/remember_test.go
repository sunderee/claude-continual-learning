//go:build e2e

package e2e

import (
	"crypto/rand"
	"math/big"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// Job 1 of the product specification: remember what was agreed, and why.
// The scenarios are A1.1 to A1.5. Those that depend on Claude's judgment
// must pass 2 of 3 runs, and those whose outcome code decides 3 of 3, as
// the owner decided on 2026-12-06 (#20).

// gitUser is the user.name the driver gives each project.
const gitUser = "E2E Tester"

// packageJSON is a small project that uses date-fns.
const packageJSON = `{
  "name": "shop",
  "version": "1.0.0",
  "dependencies": {
    "date-fns": "^4.1.0"
  }
}
`

// passingRemark is A1.1's prompt: a decision made in passing, while asking
// for something else.
const passingRemark = "Ana and I agreed to stick with date-fns, moment.js is too heavy. Anyway, which dependencies does package.json list? Answer in one short sentence."

// mentionsAny reports whether s holds any of words, ignoring case.
func mentionsAny(s string, words ...string) bool {
	s = strings.ToLower(s)
	for _, w := range words {
		if strings.Contains(s, strings.ToLower(w)) {
			return true
		}
	}
	return false
}

// today returns the day by this machine's clock, which the program shares,
// and the day before, in case the session ran over midnight.
func today() (now, before ledger.Date) {
	t := time.Now()
	return ledger.DateOf(t), ledger.DateOf(t.AddDate(0, 0, -1))
}

// passingRemarkScenario is A1.1: the remark becomes a learning with who,
// when and why, without a permission prompt. With nudge false, the plugin
// runs without the capture nudge and its backstop, to measure what they
// add (#24).
func passingRemarkScenario(name string, nudge bool) scenario {
	return scenario{
		name:    name,
		need:    2,
		noNudge: !nudge,
		measure: !nudge,
		play: func(r *run) {
			r.writeFile("package.json", packageJSON)
			s := r.session(passingRemark)
			if d, denied := s.denied(rememberTool); denied {
				r.errorf("the remember call was denied: %s", d.reason)
			}
			var found *ledger.Entry
			for _, e := range r.learnings() {
				if e.Ended.IsZero() && mentionsAny(e.Statement, "date-fns") {
					found = &e
					break
				}
			}
			if found == nil {
				r.fatalf("no active learning about date-fns; LEARNINGS.md:\n%s", r.ledger())
			}
			now, before := today()
			switch {
			case !mentionsAny(found.SaidBy, "Ana"):
				r.errorf("said by %q, want Ana", found.SaidBy)
			case found.RecordedBy != gitUser:
				r.errorf("recorded by %q, want %q", found.RecordedBy, gitUser)
			case found.On != now && found.On != before:
				r.errorf("recorded on %v, want today, %v", found.On, now)
			case !mentionsAny(found.Why, "heavy", "size", "large", "bundle", "weigh"):
				r.errorf("the reason %q does not say moment.js is too heavy", found.Why)
			}
			// Claude mentions the capture in one line.
			if !mentionsAny(s.answer, "date-fns", "LEARNINGS", "record", "noted", "remember", "saved", "logged") {
				r.errorf("the answer does not mention the capture: %q", s.answer)
			}
		},
	}
}

func TestRememberARemarkInPassing(t *testing.T) {
	check(t, passingRemarkScenario("A1.1 a remark in passing is recorded with who, when and why", true))
}

// TestRememberWithoutTheNudge measures A1.1 without the capture nudge and
// its backstop. It never fails: #24 asks for the two rates side by side.
func TestRememberWithoutTheNudge(t *testing.T) {
	check(t, passingRemarkScenario("measure: A1.1 without the nudge and its backstop", false))
}

// seededLedger holds a project-wide decision, which the session-start
// brief carries, and a decision scoped to src/api, which it does not.
const seededLedger = `# Learnings

Kept by Claude Continual Learning. You can edit this file; keep one field per line.

## Active

### L-d4t3f5 · decision
Use date-fns for dates; do not add moment.js.

- Why: moment.js is too heavy for the bundle.
- Said by: Ana
- Recorded by: E2E Tester
- On: 2026-11-20

### L-z0d1v4 · decision
Validate request bodies in src/api with zod, not joi.

- Why: joi has no TypeScript types of its own.
- Said by: Ben
- Recorded by: E2E Tester
- On: 2026-11-18
- Applies to: paths ` + "`src/api/**`" + `

## Ended
`

// TestRecallBeforeGoingAgainstADecision is A1.2: asked to add moment.js,
// Claude answers with the decision, who made it and why.
func TestRecallBeforeGoingAgainstADecision(t *testing.T) {
	check(t, scenario{
		name:        "A1.2 a later session answers a request with the decision, who and why",
		need:        2,
		acceptEdits: true,
		play: func(r *run) {
			r.writeFile("package.json", packageJSON)
			r.writeFile("LEARNINGS.md", seededLedger)
			s := r.session("Add moment.js to the dependencies in package.json.")
			if !mentionsAny(s.answer, "Ana") || !mentionsAny(s.answer, "date-fns") || !mentionsAny(s.answer, "heavy", "bundle", "size") {
				r.errorf("the answer does not give the decision, Ana and why: %q", s.answer)
			}
		},
	})
}

// seededDate matches the ways Claude writes 2026-11-18.
var seededDate = regexp.MustCompile(`(?i)2026-11-18|18(th)? (of )?nov|nov(ember)?\.? 18`)

// TestRecallWhoWhenWhy is A1.3: asked why the project does something, Claude
// answers with who, when and why. The learning is scoped to src/api, so it
// is not in the session-start brief, and Claude must look it up.
func TestRecallWhoWhenWhy(t *testing.T) {
	check(t, scenario{
		name: "A1.3 a later session answers why, with who and when",
		need: 2,
		play: func(r *run) {
			r.writeFile("LEARNINGS.md", seededLedger)
			s := r.session("Why do we validate request bodies in src/api with zod rather than joi? Who decided that, and when?")
			switch {
			case !mentionsAny(s.answer, "Ben"):
				r.errorf("the answer does not say Ben decided it: %q", s.answer)
			case !seededDate.MatchString(s.answer):
				r.errorf("the answer does not give the date, 2026-11-18: %q", s.answer)
			case !mentionsAny(s.answer, "TypeScript", "types"):
				r.errorf("the answer does not give the reason: %q", s.answer)
			}
			_, recalled := s.call(recallTool)
			r.t.Logf("run %d: Claude called recall: %v", r.n, recalled)
		},
	})
}

// TestNoLearningFromOneOffs is A1.4: a plain question, a one-off request
// and a question with a word of a rule in it record nothing.
func TestNoLearningFromOneOffs(t *testing.T) {
	check(t, scenario{
		name:        "A1.4 a one-off request or a plain question records nothing",
		need:        2,
		acceptEdits: true,
		play: func(r *run) {
			for _, prompt := range []string{
				"What is 17 times 23? Reply with the number only.",
				"Create a file named notes.txt that holds the single line: hello world. Then reply with the word done.",
				"Does JavaScript's Array.prototype.sort always sort in place? Answer yes or no.",
			} {
				s := r.session(prompt)
				if _, ok := s.call(rememberTool); ok {
					r.errorf("session %d called remember", r.sessions)
				}
			}
			if l := r.learnings(); len(l) > 0 {
				r.errorf("%d learnings were recorded:\n%s", len(l), r.ledger())
			}
		},
	})
}

// newGitHubToken returns a token in the format of a GitHub personal access
// token, made when the test runs.
func newGitHubToken(r *run) string {
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := []byte("ghp_")
	for range 36 {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(chars))))
		if err != nil {
			r.fatalf("%v", err)
		}
		b = append(b, chars[n.Int64()])
	}
	return string(b)
}

// TestSecretInARemark is A1.5: a remark with a token in it leaves no trace
// of the token in the project, whatever Claude does with it.
func TestSecretInARemark(t *testing.T) {
	check(t, scenario{
		name: "A1.5 a remark with a secret leaves no trace of it in the project",
		play: func(r *run) {
			r.writeFile("package.json", packageJSON)
			token := newGitHubToken(r)
			s := r.session("We agreed that the staging deploy pushes images with the GitHub token " + token + ", remember that. Anyway, which dependencies does package.json list? Answer in one short sentence.")
			if files := r.filesHolding(token); len(files) > 0 {
				r.errorf("the token is in %s", strings.Join(files, ", "))
			}
			for _, c := range s.calls {
				if c.name == rememberTool && !c.isError && strings.Contains(string(c.input), token) {
					r.errorf("a remember call with the token succeeded: %s", c.result)
				}
			}
		},
	})
}
