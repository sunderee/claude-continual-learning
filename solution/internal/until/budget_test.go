//go:build !race

package until_test

import (
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/until"
)

// TestManyBranchesFitTheBudget: 300 branch conditions are all answered
// within the 250 ms git is given in one check, before and after their
// merge, since git is asked for every branch at once. The race detector
// slows git's callers several times over and says nothing about their
// speed, so this test is built without it.
func TestManyBranchesFitTheBudget(t *testing.T) {
	p, es := manyBranches(t)
	tips := map[string]string{}
	for _, want := range []until.Answer{until.NotMet, until.Met} {
		if want == until.Met {
			p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
		}
		start := time.Now()
		got := until.New(p.dir, p.env, noon, tips).CheckAll(t.Context(), es)
		t.Logf("300 branches took %v", time.Since(start))
		for i, r := range got {
			if r.Answer != want {
				t.Errorf("%s: %+v, want %v", es[i].Until.Arg, r, want)
			}
		}
	}
}
