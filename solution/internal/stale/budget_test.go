//go:build !race

package stale_test

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// TestInstructionsBudget: a CLAUDE.md of 5,000 lines full of references,
// and binary files under .claude/rules, are scanned well within the
// hook's second.
func TestInstructionsBudget(t *testing.T) {
	dir := project(t)
	var b strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&b, "Line %d: run `scripts/s%d.sh`, `npm run task%d`, `make t%d` and read `docs/d%d.md` or `src/api/`.\n", i, i, i, i, i)
	}
	noisy := make([]byte, 1<<20)
	for i := range noisy {
		noisy[i] = byte(1 + rand.IntN(255)) //nolint:gosec // G404: test input, not a secret; no NUL, so it is read as text
	}
	withNUL := make([]byte, 1<<20)
	for i := range withNUL {
		withNUL[i] = byte(rand.IntN(256)) //nolint:gosec // G404: test input, not a secret
	}
	write(t, dir, map[string]string{
		"CLAUDE.md":               b.String(),
		".claude/rules/noisy.md":  string(noisy),
		".claude/rules/binary.md": string(withNUL),
		".claude/rules/one.md":    strings.Repeat("`a/b.md` ", 100000),
	})
	start := time.Now()
	p, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	found := p.Instructions()
	d := time.Since(start)
	t.Logf("%d findings in %v", len(found), d)
	if len(found) < 20000 {
		t.Errorf("only %d findings", len(found))
	}
	if d > 250*time.Millisecond {
		t.Errorf("took %v, want at most 250ms", d)
	}
}
