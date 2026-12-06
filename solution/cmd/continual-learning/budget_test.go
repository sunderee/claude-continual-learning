//go:build !race

package main

import (
	"strings"
	"testing"
	"time"
)

// TestPromptHookBudget: a prompt of 200 KB, with a cue at its end, is
// answered with the nudge well within the hook's second. The race
// detector slows the program several times over and says nothing about
// its speed, so this test is built without it.
func TestPromptHookBudget(t *testing.T) {
	h := newHooks(t, "Sam")
	prompt := strings.Repeat("rename the function and run the tests ", 200<<10/38) + "From now on, use pnpm."
	start := time.Now()
	_, a := h.prompt(prompt)
	d := time.Since(start)
	t.Logf("a prompt of %d bytes took %v", len(prompt), d)
	if a.HookSpecificOutput.AdditionalContext == "" {
		t.Error("no nudge")
	}
	if d > 250*time.Millisecond {
		t.Errorf("%v, over 250 ms", d)
	}
}
