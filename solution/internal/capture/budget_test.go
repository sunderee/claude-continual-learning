//go:build !race

package capture_test

import (
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/capture"
)

// TestHasCueBudget: a prompt of 200 KB is read well within the hook's
// second.
func TestHasCueBudget(t *testing.T) {
	for name, prompt := range map[string]string{
		"words":     strings.Repeat("rename the function and run the tests ", 200<<10/38),
		"one word":  strings.Repeat("a", 200<<10),
		"questions": strings.Repeat("always? ", 200<<10/8),
		"cue last":  strings.Repeat("rename the function and run the tests ", 200<<10/38) + "from now on use pnpm.",
	} {
		start := time.Now()
		capture.HasCue(prompt)
		if d := time.Since(start); d > 100*time.Millisecond {
			t.Errorf("%s: %v for %d bytes", name, d, len(prompt))
		}
	}
}
