package main

import (
	"bytes"
	"maps"
	"path/filepath"
	"strings"
	"testing"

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
	// At 30, the two learnings no hook gave are listed, and the one that
	// came up 29 sessions ago is not.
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
