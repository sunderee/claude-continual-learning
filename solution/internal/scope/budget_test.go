//go:build !race

package scope_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

// TestMatchCommandBudget: on a shell line of 1 MB, a regular expression
// built to backtrack, a glob and a plain pattern are each matched well
// within the hook's second. Go's regular expressions take time that grows
// with the line, never with the square of it. The race detector slows the
// code several times over, so make test runs this without it.
func TestMatchCommandBudget(t *testing.T) {
	long := "x " + strings.Repeat("a", 1<<20)
	many := strings.Repeat("git status; ", 1<<20/12)
	words := "echo " + strings.Repeat("ab ", 1<<20/3)
	for _, tc := range []struct{ name, pattern, line string }{
		{"a regular expression built to backtrack", "/(a*)*b/", long},
		{"a regular expression over many commands", "/^git (push|tag)( |$)/", many},
		{"a glob first word over many commands", "gi?-* push", many},
		{"a plain pattern over many commands", "git push", many},
		{"a glob over many words", "echo a* *c", words},
	} {
		start := time.Now()
		if scope.MatchCommand(tc.pattern, tc.line) {
			t.Errorf("%s: matched", tc.name)
		}
		d := time.Since(start)
		t.Logf("%s took %v", tc.name, d)
		if d > 250*time.Millisecond {
			t.Errorf("%s took %v, want at most 250ms", tc.name, d)
		}
	}
}
