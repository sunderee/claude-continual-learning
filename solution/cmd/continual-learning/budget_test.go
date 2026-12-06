//go:build !race

package main

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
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

// TestDeliveryBudget: with a ledger of 900 scoped learnings, 300 of them
// with regular expressions and globs, a shell line of 1 MB, a prompt of
// 200 KB and a read each get their answer well within the hook's second.
// The lines stay under what the protect check refuses as too long.
func TestDeliveryBudget(t *testing.T) {
	h := newHooks(t, "Sam")
	var b strings.Builder
	b.WriteString("# Learnings\n\n## Active\n\n")
	for i := range 300 {
		for _, scope := range []string{
			fmt.Sprintf("commands `tool%d sub`, `/^tool%d (a|b)+$/`, `t%d*`", i, i, i),
			fmt.Sprintf("tasks `keyword%d`, `two words%d`", i, i),
			fmt.Sprintf("paths `src/area%d/**`, `**/*.x%d`", i, i),
		} {
			fmt.Fprintf(&b, "### L-%06d · rule\nRule %d.\n\n- Why: because.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: %s\n\n",
				b.Len()%1000000, i, scope)
		}
	}
	b.WriteString("## Ended\n")
	h.writeLedger(b.String())
	if _, err := ledger.Parse([]byte(b.String())); err != nil {
		t.Fatal(err)
	}

	for name, send := range map[string]func(){
		"9,000 distinct commands in 1 MB": func() {
			var line strings.Builder
			for i := range 9000 {
				fmt.Fprintf(&line, "cmd%d %s && ", i, strings.Repeat("a", 100))
			}
			if a := h.bash("b-1", "default", line.String()); a.HookSpecificOutput.PermissionDecision != "" {
				t.Errorf("the line got %+v", a)
			}
		},
		"one command of 9,000 words in 1 MB": func() {
			if a := h.bash("b-3", "default", "tool2 "+strings.Repeat(strings.Repeat("a", 110)+" ", 9000)); a.HookSpecificOutput.PermissionDecision != "" {
				t.Errorf("the line got %+v", a)
			}
		},
		"a prompt of 200 KB": func() { h.prompt(strings.Repeat("rename the function and run the tests ", 200<<10/38)) },
		"a read":             func() { h.used("b-2", "Read", filePath(h.project+"/src/area299/x.go")) },
	} {
		start := time.Now()
		send()
		d := time.Since(start)
		t.Logf("%s took %v", name, d)
		if d > 250*time.Millisecond {
			t.Errorf("%s: %v, over 250 ms", name, d)
		}
	}
}
