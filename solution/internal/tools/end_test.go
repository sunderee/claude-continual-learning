package tools

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// confirmLedger holds a rule that ends when the client signs off, and one
// that has ended.
const confirmLedger = "# Learnings\n\n## Active\n\n" +
	"### L-c0nf1r · rule\nKeep the old checkout page.\n\n" +
	"- Why: The client has not signed off the new one.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n" +
	"- Until: \"once the client signs off\"\n\n" +
	"## Ended\n\n" +
	"### L-0ld001 · rule\nUse joi.\n\n" +
	"- Why: It was there.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-10-01\n- Ended: 2026-11-01, superseded by L-zzzzzz\n"

func TestEnd(t *testing.T) {
	p := newProject(t)
	p.write(confirmLedger)
	text, isErr := p.call("end", `{"id":"L-c0nf1r","reason":"  The client signed off\nthe new checkout. "}`)
	if isErr || !strings.Contains(text, "L-c0nf1r") || !strings.Contains(text, "The client signed off the new checkout.") {
		t.Fatalf("end gave %q, %v", text, isErr)
	}
	var e ledger.Entry
	for _, x := range p.entries() {
		if x.ID == "L-c0nf1r" {
			e = x
		}
	}
	want := ledger.Ended{On: ledger.DateOf(time.Now()), Reason: "The client signed off the new checkout."}
	if e.Ended != want {
		t.Errorf("the learning ended %+v, want %+v", e.Ended, want)
	}
}

func TestEndRefused(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		want       []string // in the error
	}{
		{"no reason", `{"id":"L-c0nf1r"}`, []string{"reason"}},
		{"an empty reason", `{"id":"L-c0nf1r","reason":"  "}`, []string{"reason"}},
		{"no id", `{"reason":"done"}`, []string{"id"}},
		{"an unknown id", `{"id":"L-zzzzzz","reason":"done"}`, []string{"L-zzzzzz", "recall"}},
		{"an ended learning", `{"id":"L-0ld001","reason":"done"}`, []string{"L-0ld001", "already ended"}},
		{"an email address", `{"id":"L-c0nf1r","reason":"ana@example.com said so"}`, []string{"email"}},
		{"a secret", `{"id":"L-c0nf1r","reason":"signed off with token ghp_` + strings.Repeat("aB3dE5", 6) + `"}`, []string{"secret"}},
		{"not an object", `[1]`, []string{"arguments"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t)
			p.write(confirmLedger)
			text, isErr := p.call("end", tc.args)
			if !isErr {
				t.Fatalf("end gave %q, want an error", text)
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("the error %q lacks %q", text, w)
				}
			}
			if strings.Contains(text, "ghp_") {
				t.Errorf("the error repeats the secret: %q", text)
			}
			if p.ledger() != confirmLedger {
				t.Errorf("the ledger changed:\n%s", p.ledger())
			}
		})
	}
}

// TestRememberRecordsTheBranchTip: a learning that ends when a branch is
// merged keeps the commit the branch was at when it was captured, so a
// branch merged and deleted before the next check still ends it.
func TestRememberRecordsTheBranchTip(t *testing.T) {
	p := newProject(t)
	env := append(slices.Clone(p.environ), "GIT_AUTHOR_NAME=Sam", "GIT_AUTHOR_EMAIL=", "GIT_COMMITTER_NAME=Sam", "GIT_COMMITTER_EMAIL=")
	git := func(args ...string) string { return strings.TrimSpace(gittest.Run(t, p.dir, env, args...)) }
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "start")
	git("switch", "-q", "-c", "redesign")
	git("commit", "-q", "--allow-empty", "-m", "redesign")
	tip := git("rev-parse", "HEAD")
	git("switch", "-q", "main")

	text, isErr := p.call("remember", `{"kind":"rule","statement":"Leave src/web/pricing alone.","why":"It is being redesigned.","said_by":"Ana","until":"branch redesign is merged"}`)
	if isErr {
		t.Fatal(text)
	}
	id := p.only().ID
	s, err := state.NewFolder(p.dir, p.environ, nil).State(t.Context())
	if err != nil || s.Tips[id] != tip {
		t.Errorf("the tip recorded for %s is %q (%v), want %s", id, s.Tips[id], err, tip)
	}
	// A branch with no commit of its own keeps no tip: nothing on it can
	// be merged yet.
	git("branch", "fresh")
	if text, isErr := p.call("remember", `{"kind":"rule","statement":"Keep the API frozen.","why":"Clients depend on it.","said_by":"Ana","until":"branch fresh is merged"}`); isErr {
		t.Fatal(text)
	}
	if s, err := state.NewFolder(p.dir, p.environ, nil).State(t.Context()); err != nil || len(s.Tips) != 1 {
		t.Errorf("tips %v (%v), want only %s's", s.Tips, err, id)
	}

	// A branch not there yet, in a project outside a repository, and a
	// condition of another kind record nothing, and the learning is
	// recorded.
	for _, until := range []string{"branch later is merged", "date 2099-01-01"} {
		q := newProject(t)
		if text, isErr := q.call("remember", `{"kind":"rule","statement":"Wait.","why":"Because.","said_by":"Ana","until":`+jsonString(until)+`}`); isErr {
			t.Fatalf("%s: %s", until, text)
		}
		if s, err := state.NewFolder(q.dir, q.environ, nil).State(t.Context()); err != nil || len(s.Tips) != 0 {
			t.Errorf("%s: tips %v (%v), want none", until, s.Tips, err)
		}
	}
}
