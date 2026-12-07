package instr

import (
	"fmt"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// UnusedAfter is how many sessions a learning may go without coming up
// before the audit asks whether it still matters (#54).
const UnusedAfter = 30

// Counted reports whether the plugin can tell when e comes up: an active
// learning that a hook gives to Claude, when its paths, commands or task
// come up, and recall may return. One that applies everywhere is in every
// session's brief, and one that lives in an instruction file is loaded by
// Claude Code itself. A guarded rule is not given before a command, and
// the person chose to enforce it, so it is not for the audit to question,
// even when a hook gives it for a path or a task.
func Counted(e ledger.Entry) bool {
	return e.Ended.IsZero() && e.AppliesTo.Kind != ledger.Everywhere && e.Guard.Mode == ledger.NoGuard && e.LivesIn.IsZero()
}

// Started counts the start of a session in st: it gives each learning of
// l that is counted, and has no count yet, the new session's number, and
// drops the counts of learnings that are no longer counted, or gone. With
// l nil it counts only the session.
func Started(st *state.State, l *ledger.Ledger) {
	st.Sessions++
	if l == nil {
		return
	}
	if st.Used == nil {
		st.Used = map[string]int{}
	}
	counted := map[string]bool{}
	for _, e := range l.Entries {
		if !Counted(e) {
			continue
		}
		counted[e.ID] = true
		if _, ok := st.Used[e.ID]; !ok {
			st.Used[e.ID] = st.Sessions
		}
	}
	for id := range st.Used {
		if !counted[id] {
			delete(st.Used, id)
		}
	}
}

// Unused returns a finding for each counted learning of l that has not
// come up in the last UnusedAfter sessions that st counted, in the order
// of the ledger.
func Unused(l *ledger.Ledger, st state.State) []Finding {
	if l == nil {
		return nil
	}
	var out []Finding
	for _, e := range l.Entries {
		last, ok := st.Used[e.ID]
		if !Counted(e) || !ok || st.Sessions-last < UnusedAfter {
			continue
		}
		out = append(out, Finding{Kind: NotUsed, File: ledger.File, ID: e.ID, Text: fmt.Sprintf(
			"(%s, applies to %s) has not come up in the last %d sessions on this machine: no hook gave it to Claude and recall did not return it. "+
				"Ask the person whether it still matters, and end it only if they say so, with their reason.",
			e.Kind, e.AppliesTo, st.Sessions-last)})
	}
	return out
}
