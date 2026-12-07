package tools

import (
	"context"
	"maps"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// setState applies change to the project's state.json.
func (p *project) setState(change func(*state.State)) {
	p.t.Helper()
	if err := state.NewFolder(p.dir, p.environ, nil).UpdateState(p.t.Context(), change); err != nil {
		p.t.Fatal(err)
	}
}

// usedCounts returns state.json's counts of when learnings came up.
func (p *project) usedCounts() map[string]int {
	p.t.Helper()
	st, err := state.NewFolder(p.dir, p.environ, nil).State(p.t.Context())
	if err != nil {
		p.t.Fatal(err)
	}
	return st.Used
}

// TestRecallCountsAsUse (#54): a learning that recall returns has come
// up, so recall notes the session, for the audit's list of learnings
// that never come up. It notes only the learnings the plugin counts: not
// one that applies everywhere, a guarded rule or an ended learning.
func TestRecallCountsAsUse(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger)
	p.setState(func(s *state.State) { s.Sessions = 7 })
	for _, query := range []string{"Ben", "moment.js heavy bundle", "pnpm"} {
		if text, isErr := p.call("recall", `{"query":`+jsonString(query)+`}`); isErr || strings.HasPrefix(text, "No learning") {
			t.Fatalf("recall %q: %s", query, text)
		}
	}
	if got, want := p.usedCounts(), map[string]int{"L-z0d1v4": 7}; !maps.Equal(got, want) {
		t.Errorf("after recall: used %v, want %v", got, want)
	}

	// A later recall notes the later session.
	p.setState(func(s *state.State) { s.Sessions = 9 })
	p.call("recall", `{"path":"src/api/users/create.ts"}`)
	if got := p.usedCounts()["L-z0d1v4"]; got != 9 {
		t.Errorf("after a later recall: L-z0d1v4 at %d, want 9", got)
	}
}

// TestAuditListsUnusedLearnings (#54): the audit tool lists a learning
// that has not come up in the last 30 sessions.
func TestAuditListsUnusedLearnings(t *testing.T) {
	p := newProject(t)
	id := p.mustRemember("Keep src/legacy as it is.", `"applies_to":"paths src/legacy/**"`)
	p.setState(func(s *state.State) { s.Sessions, s.Used = 31, map[string]int{id: 1} })
	text, isErr := p.call("audit", `{}`)
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{
		"Findings on the instruction files and LEARNINGS.md (1):",
		"\n- " + id + " (rule, applies to paths `src/legacy/**`) has not come up in the last 30 sessions on this machine",
		"Ask the person whether it still matters",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the audit does not say %q:\n%s", want, text)
		}
	}
}

// TestRecallDoesNotWaitForTheStateLock (#54): recall's note of what came
// up waits for the state lock only briefly, so a lock another session
// holds never holds up its answer.
func TestRecallDoesNotWaitForTheStateLock(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger)
	inside, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_ = state.NewFolder(p.dir, p.environ, nil).UpdateState(context.Background(), func(*state.State) {
			close(inside)
			<-release
		})
	}()
	<-inside
	defer func() { close(release); <-done }()
	start := time.Now()
	text, isErr := p.call("recall", `{"query":"Ben"}`)
	if isErr || !strings.Contains(text, "L-z0d1v4") {
		t.Errorf("recall with the state lock held: %s", text)
	}
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("recall took %v with the state lock held", took)
	}
}
