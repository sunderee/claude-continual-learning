//go:build !race

package ledger_test

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// budget is how long parsing a file of MaxSize bytes may take: a tenth of
// the second a hook call has, though a real ledger is a small part of
// that size. The race detector makes the parser several times slower and
// says nothing about its speed, so this test is built without it, and
// make test runs it on its own.
const budget = 100 * time.Millisecond

// TestParseBudget: the largest file the parser reads, of learnings or of
// lines it cannot read, is parsed within budget.
func TestParseBudget(t *testing.T) {
	var b strings.Builder
	b.WriteString("# Learnings\n\n## Active\n\n")
	n := 0
	for {
		block := fmt.Sprintf("### L-%06d · rule\nKeep learning number %d in the file.\n\n"+
			"- Why: A full ledger must still be quick to read.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-04\n"+
			"- Applies to: paths `src/%d/**`, `test/%d/**`\n- Until: branch `feature-%d` is merged\n- Refs: `src/%d/`\n\n",
			n, n, n, n, n, n)
		if b.Len()+len(block)+len("## Ended\n") > ledger.MaxSize {
			break
		}
		b.WriteString(block)
		n++
	}
	b.WriteString("## Ended\n")
	full := b.String()

	tests := []struct {
		name  string
		input string
		ok    bool
	}{
		{fmt.Sprintf("%d learnings", n), full, true},
		{"a line it cannot read, over and over", strings.Repeat("x\n", ledger.MaxSize/2), false},
		{"broken learnings", strings.Repeat("### L-bad\n- Owner: x\n", ledger.MaxSize/22), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if len(tt.input) > ledger.MaxSize {
				t.Fatalf("the input is %d bytes, over MaxSize", len(tt.input))
			}
			start := time.Now()
			l, err := ledger.Parse([]byte(tt.input))
			d := time.Since(start)
			t.Logf("%d bytes in %v", len(tt.input), d)
			if d > budget {
				t.Errorf("%v for %d bytes, over %v", d, len(tt.input), budget)
			}
			if tt.ok && (err != nil || len(l.Entries) != n) {
				t.Errorf("Parse gave %d learnings and %v, want %d and no error", len(l.Entries), err, n)
			}
			if _, isList := errors.AsType[ledger.ErrorList](err); !tt.ok && !isList {
				t.Errorf("Parse error = %v, want a list", err)
			}
		})
	}
}
