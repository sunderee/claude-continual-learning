package instr_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// usageLedger holds a learning a hook gives for each scope, and one of
// each kind the plugin cannot tell comes up: a guarded rule, one that
// applies everywhere, one that lives in CLAUDE.md, and one that ended.
const usageLedger = "# Learnings\n\n## Active\n\n" +
	"### L-p4th01 · rule\nKeep src/legacy as it is.\n\n" +
	"- Why: it is being replaced.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-18\n- Applies to: paths `src/legacy/**`\n\n" +
	"### L-c0md01 · rule\nBefore tagging, add the entry to CHANGELOG.md.\n\n" +
	"- Why: the release notes are built from it.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-19\n- Applies to: commands `git tag`\n\n" +
	"### L-t4sk01 · rule\nEvery migration needs a down step.\n\n" +
	"- Why: rollbacks run the down steps.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: tasks `migration`\n\n" +
	"### L-gu4rd1 · rule\nNever push to main.\n\n" +
	"- Why: CI deploys main.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: commands `git push`\n- Guard: remind\n\n" +
	"### L-3v3ry1 · decision\nUse pnpm.\n\n" +
	"- Why: one lockfile.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n\n" +
	"### L-h0me01 · rule\nRun make lint before a commit.\n\n" +
	"- Why: CI fails otherwise.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: commands `git commit`\n- Lives in: `CLAUDE.md` since 2026-11-21\n\n" +
	"## Ended\n\n" +
	"### L-3nd3d1 · rule\nNever touch src/api.\n\n" +
	"- Why: it was frozen.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-10-01\n- Applies to: paths `src/api/**`\n" +
	"- Ended: 2026-11-01, the freeze ended\n"

func usage(t *testing.T) *ledger.Ledger {
	t.Helper()
	l, err := ledger.Parse([]byte(usageLedger))
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func ids(fs []instr.Finding) []string {
	var out []string
	for _, f := range fs {
		out = append(out, f.ID)
	}
	return out
}

// TestUnused (#54): a learning that a hook would give, and that has not
// come up in the last 30 sessions, is proposed for ending. One that came
// up in the last 29 is not, and neither is one the plugin cannot tell
// comes up: a guarded rule, since one that is obeyed is never given, one
// that applies everywhere, one that lives in an instruction file, and
// one that ended. Nor is one it has not seen at a session's start yet.
func TestUnused(t *testing.T) {
	l := usage(t)
	st := state.State{Sessions: 40, Used: map[string]int{
		"L-p4th01": 10, // 30 sessions ago
		"L-c0md01": 11, // 29
		"L-t4sk01": 1,  // 39
		"L-gu4rd1": 1,
		"L-3v3ry1": 1,
		"L-h0me01": 1,
		"L-3nd3d1": 1,
	}}
	got := instr.Unused(l, st)
	if want := []string{"L-p4th01", "L-t4sk01"}; !slices.Equal(ids(got), want) {
		t.Fatalf("Unused proposed %q, want %q", ids(got), want)
	}
	for _, f := range got {
		if f.Kind != instr.NotUsed || f.File != ledger.File || f.Line != 0 {
			t.Errorf("finding %+v: want kind unused on %s, no line", f, ledger.File)
		}
	}
	for _, want := range []string{
		"L-p4th01 (rule, applies to paths `src/legacy/**`) has not come up in the last 30 sessions on this machine",
		"no hook gave it to Claude and recall did not return it",
		"Ask the person whether it still matters, and end it only if they say so, with their reason.",
	} {
		if !strings.Contains(got[0].String(), want) {
			t.Errorf("the finding says %q, want it to say %q", got[0], want)
		}
	}
	if !strings.Contains(got[1].String(), "in the last 39 sessions") {
		t.Errorf("the finding says %q, want 39 sessions", got[1])
	}

	// One with no count yet, as before the first session that sees it,
	// is not proposed.
	delete(st.Used, "L-p4th01")
	if got := ids(instr.Unused(l, st)); !slices.Equal(got, []string{"L-t4sk01"}) {
		t.Errorf("with no count for L-p4th01, Unused proposed %q", got)
	}
	// Nor with no ledger or no counts.
	if got := instr.Unused(nil, st); got != nil {
		t.Errorf("Unused with no ledger: %q", ids(got))
	}
	if got := instr.Unused(l, state.State{}); got != nil {
		t.Errorf("Unused with no counts: %q", ids(got))
	}
}

// TestStarted (#54): a session's start counts one session, gives each
// learning the plugin can tell comes up, and that has no count yet, the
// new session's number, keeps the others' counts, and drops the counts of
// learnings it can no longer tell come up, or that are gone.
func TestStarted(t *testing.T) {
	l := usage(t)
	st := state.State{Sessions: 7, Used: map[string]int{
		"L-p4th01": 3,
		"L-gu4rd1": 2, // guarded since
		"L-3nd3d1": 2, // ended since
		"L-g0n3xx": 1, // no longer in the ledger
	}}
	instr.Started(&st, l)
	if st.Sessions != 8 {
		t.Errorf("sessions %d, want 8", st.Sessions)
	}
	want := map[string]int{"L-p4th01": 3, "L-c0md01": 8, "L-t4sk01": 8}
	if !maps.Equal(st.Used, want) {
		t.Errorf("used %v, want %v", st.Used, want)
	}

	// A ledger that cannot be read changes no count but the sessions'.
	instr.Started(&st, nil)
	if st.Sessions != 9 || !maps.Equal(st.Used, want) {
		t.Errorf("with no ledger: sessions %d, used %v", st.Sessions, st.Used)
	}

	// The zero State gets its map.
	var zero state.State
	instr.Started(&zero, l)
	if zero.Sessions != 1 || len(zero.Used) != 3 {
		t.Errorf("from zero: sessions %d, used %v", zero.Sessions, zero.Used)
	}
}
