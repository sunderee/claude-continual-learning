package main

import (
	"bytes"
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/cli"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// TestLearningsThatNeverComeUp is #54's test through the hooks: a new
// session counts, a hook that gives a learning to Claude counts as its
// use, and doctor lists the learnings that have not come up in the last
// 30 sessions, with what to ask the person.
func TestLearningsThatNeverComeUp(t *testing.T) {
	h := scopedProject(t)
	folder := state.NewFolder(h.project, h.environ, nil)
	current := func() state.State {
		t.Helper()
		st, err := folder.State(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return st
	}
	setSessions := func(n int) {
		t.Helper()
		if err := folder.UpdateState(t.Context(), func(s *state.State) { s.Sessions = n }); err != nil {
			t.Fatal(err)
		}
	}
	doctor := func() string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := cli.Run(t.Context(), []string{"doctor"}, h.project, h.environ, &stdout, &stderr); code != 0 || stderr.Len() > 0 {
			t.Fatalf("doctor: exit %d, stderr %q\n%s", code, stderr.String(), stdout.String())
		}
		return stdout.String()
	}

	// A new session counts, and each learning a hook gives gets its
	// first count; the ended one does not.
	h.sendIn("s-1", "SessionStart", `,"source":"startup"`)
	st := current()
	if want := map[string]int{"L-p4th01": 1, "L-c0md01": 1, "L-t4sk01": 1}; st.Sessions != 1 || !maps.Equal(st.Used, want) {
		t.Fatalf("after a start: sessions %d, used %v; want 1, %v", st.Sessions, st.Used, want)
	}
	// Resuming, clearing and compacting go on a session, and do not count.
	for _, source := range []string{"resume", "clear", "compact"} {
		h.sendIn("s-1", "SessionStart", `,"source":"`+source+`"`)
	}
	if st := current(); st.Sessions != 1 {
		t.Errorf("after resume, clear and compact: sessions %d, want 1", st.Sessions)
	}

	// A hook that gives a learning counts as its use.
	setSessions(20)
	if got := h.used("s-2", "Read", filePath(filepath.Join(h.project, "src", "api", "users.ts"))); !strings.Contains(got, "L-p4th01") {
		t.Fatalf("the read did not give L-p4th01: %q", got)
	}
	if st := current(); st.Used["L-p4th01"] != 20 {
		t.Errorf("after the delivery: used %v, want L-p4th01 at 20", st.Used)
	}

	// 29 sessions on, nothing is listed.
	setSessions(30)
	if out := doctor(); strings.Contains(out, "has not come up") {
		t.Errorf("after 29 sessions, doctor lists:\n%s", out)
	}
	// At session 49, the two learnings no hook gave are listed, 48 sessions
	// after their first count, and the one that came up 29 sessions ago is
	// not.
	setSessions(49)
	out := doctor()
	for _, want := range []string{
		"note  L-c0md01 (rule, applies to commands `git tag`) has not come up in the last 48 sessions on this machine",
		"note  L-t4sk01 (rule, applies to tasks `migration`) has not come up in the last 48 sessions on this machine",
		"Ask the person whether it still matters",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("doctor does not say %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "L-p4th01") || strings.Contains(out, "L-3nd3d1") {
		t.Errorf("doctor lists a learning that came up, or ended:\n%s", out)
	}
	if strings.Contains(out, "FAIL") {
		t.Errorf("an unused learning fails doctor:\n%s", out)
	}
}

// TestOnlyCountedLearningsGetAUse (#54): a hook gives a guarded rule on
// paths when one of them comes up, but the plugin does not count a
// guarded rule, so the delivery gives it no count.
func TestOnlyCountedLearningsGetAUse(t *testing.T) {
	h := guarded(t, learning("L-gp4th1", "Keep src/api/users.ts as it is.", "Applies to: paths `src/api/**`", "Guard: remind"))
	users := filepath.Join(h.project, "src", "api", "users.ts")
	if err := os.MkdirAll(filepath.Dir(users), 0o700); err != nil {
		t.Fatal(err)
	}
	if got := h.used("s-1", "Read", filePath(users)); !strings.Contains(got, "L-gp4th1") {
		t.Fatalf("the read did not give L-gp4th1: %q", got)
	}
	if st := h.state(); st.Deliveries["L-gp4th1"] != 1 || len(st.Used) != 0 {
		t.Errorf("after the delivery: deliveries %v, used %v; want one delivery and no use", st.Deliveries, st.Used)
	}
}

// holdStateLock holds the state lock of project until the test ends, as a
// slow hook in another session can.
func holdStateLock(t *testing.T, project string, environ []string) {
	t.Helper()
	inside, release, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		_ = state.NewFolder(project, environ, nil).UpdateState(context.Background(), func(*state.State) {
			close(inside)
			<-release
		})
	}()
	<-inside
	t.Cleanup(func() { close(release); <-done })
}

// TestCountingASessionNeverCostsTheBrief (#54): counting a session waits
// for the state lock only briefly, so a lock another hook holds never
// costs the session its brief. The session then goes uncounted.
func TestCountingASessionNeverCostsTheBrief(t *testing.T) {
	h := scopedProject(t)
	holdStateLock(t, h.project, h.environ)
	start := time.Now()
	_, a := h.sendInLogged("s-1", "SessionStart", `,"source":"startup"`)
	if !strings.Contains(a.HookSpecificOutput.AdditionalContext, "LEARNINGS.md") {
		t.Errorf("with the state lock held, the session got no brief after %v: %+v", time.Since(start), a)
	}
	if took := time.Since(start); took > 900*time.Millisecond {
		t.Errorf("the session start took %v with the state lock held", took)
	}
	if log := errorLog(t, h.project); !strings.Contains(log, "the session could not be counted") {
		t.Errorf("errors.log = %q, want the count that was skipped", log)
	}
}
