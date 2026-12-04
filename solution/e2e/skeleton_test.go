//go:build e2e

package e2e

import (
	"crypto/rand"
	"fmt"
	"strings"
	"testing"
)

// markerPrompt asks for the marker a hook gave at session start.
const markerPrompt = "A hook gave you a marker at the start of this session. Reply with that marker only. If you were given none, reply with the word none."

// newMarker returns a marker Claude cannot guess.
func newMarker() string {
	return "MARK-" + strings.ToUpper(rand.Text()[:8])
}

// markerHook is a project settings file whose SessionStart hook tells
// Claude the marker.
func markerHook(marker string) string {
	return fmt.Sprintf(`{"hooks":{"SessionStart":[{"hooks":[{"type":"command","command":"echo 'The marker for this session is %s.'"}]}]}}`, marker)
}

// skeleton is the walking skeleton: two sessions in one project, each with
// its own marker from a session-start hook, and Claude repeats the marker
// of the session it is in. With withHook false, no hook gives a marker, so
// every run must fail.
func skeleton(name string, withHook bool) scenario {
	return scenario{
		name: name,
		play: func(r *run) {
			for i := range 2 {
				marker := newMarker()
				if withHook {
					r.writeFile(".claude/settings.json", markerHook(marker))
				}
				s := r.session(markerPrompt)
				if !strings.Contains(s.answer, marker) {
					r.errorf("session %d: Claude did not repeat the marker %s; it answered %q", i+1, marker, s.answer)
				}
			}
			// Nobody said anything worth recording.
			if ledger := r.ledger(); ledger != "" {
				r.errorf("a ledger appeared:\n%s", ledger)
			}
		},
	}
}

func TestSkeleton(t *testing.T) {
	check(t, skeleton("skeleton: a session-start hook reaches Claude", true))
}

// TestDriverFailsWhatShouldFail runs the skeleton with no hook. Every run
// must fail, and for the reason the scenario checks, not because a session
// could not run, so a scenario can never pass without its checks.
func TestDriverFailsWhatShouldFail(t *testing.T) {
	s := skeleton("control: the skeleton without its hook", false)
	results := play(t, s)
	note(s, results, true)
	for i, res := range results {
		if res.passed {
			t.Errorf("run %d passed with no hook to give the marker", i+1)
			continue
		}
		for _, f := range res.failures {
			if !strings.Contains(f, "did not repeat the marker") {
				t.Errorf("run %d failed for another reason: %s", i+1, f)
			}
		}
		res.discard(t)
	}
}
