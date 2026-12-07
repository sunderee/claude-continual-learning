//go:build !race

package main

import (
	"fmt"
	"math"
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
// 200 KB and a read each get their answer within half the hook's second.
// The lines stay under what the protect check refuses as too long. A busy
// machine only makes a try slower, so each gets up to three tries, each in
// a new session, and the best counts.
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

	const budget = 500 * time.Millisecond
	var commands strings.Builder
	for i := range 9000 {
		fmt.Fprintf(&commands, "cmd%d %s && ", i, strings.Repeat("a", 100))
	}
	sessions := 0
	for name, send := range map[string]func(session string){
		"9,000 distinct commands in 1 MB": func(session string) {
			if a := h.bash(session, "default", commands.String()); a.HookSpecificOutput.PermissionDecision != "" {
				t.Errorf("the line got %+v", a)
			}
		},
		"one command of 9,000 words in 1 MB": func(session string) {
			if a := h.bash(session, "default", "tool2 "+strings.Repeat(strings.Repeat("a", 110)+" ", 9000)); a.HookSpecificOutput.PermissionDecision != "" {
				t.Errorf("the line got %+v", a)
			}
		},
		"a prompt of 200 KB": func(string) { h.prompt(strings.Repeat("rename the function and run the tests ", 200<<10/38)) },
		"a read":             func(session string) { h.used(session, "Read", filePath(h.project+"/src/area299/x.go")) },
	} {
		best := time.Duration(math.MaxInt64)
		for range 3 {
			start := time.Now()
			sessions++
			send(fmt.Sprintf("b-%d", sessions))
			best = min(best, time.Since(start))
			if best <= budget {
				break
			}
		}
		t.Logf("%s took %v at best", name, best)
		if best > budget {
			t.Errorf("%s: %v at best of three tries, over %v", name, best, budget)
		}
	}
}

// TestSessionStartBudget: in a repository, with a ledger of 900
// learnings that each end on a condition, 300 of them met at once, 300
// waiting for branches and 300 for paths, and a CLAUDE.md of 5,000 lines
// full of references, the session's brief comes well within the hook's
// second, and every met condition ends, in one change of the ledger.
func TestSessionStartBudget(t *testing.T) {
	realBudget(t)
	h := newHooks(t, "Sam")
	h.repoWithMergedBranch()
	var b strings.Builder
	b.WriteString("# Learnings\n\n## Active\n\n")
	for i := range 300 {
		for j, until := range []string{
			"date 2026-01-01",
			fmt.Sprintf("branch `feature-%d` is merged", i),
			fmt.Sprintf("path `generated/%d.md` exists", i),
		} {
			fmt.Fprintf(&b, "### L-%06d · rule\nRule %d, %d.\n\n- Why: because.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Until: %s\n- Refs: `src/gone%d.ts`\n\n",
				3*i+j, i, j, until, i)
		}
	}
	b.WriteString("## Ended\n")
	h.writeLedger(b.String())
	var md strings.Builder
	for i := range 5000 {
		fmt.Fprintf(&md, "Line %d: run `scripts/s%d.sh`, `npm run task%d` and `make t%d`.\n", i, i, i, i)
	}
	h.file("CLAUDE.md", md.String())

	start := time.Now()
	got := h.brief("s-1")
	d := time.Since(start)
	t.Logf("the session start took %v", d)
	if !strings.Contains(got, "ended today") || !strings.Contains(got, "more notices") {
		t.Errorf("the brief:\n%s", got)
	}
	// The ended list keeps the last 30; git history has the rest.
	active := 0
	for _, e := range h.entries() {
		if e.Ended.IsZero() {
			if e.Until.Kind == ledger.UntilDate {
				t.Errorf("%s did not end", e.ID)
			}
			active++
		}
	}
	if active != 600 {
		t.Errorf("%d learnings are active, want 600", active)
	}
	if d > 500*time.Millisecond {
		t.Errorf("%v, over 500 ms", d)
	}
}

// TestEveryBranchInTheSessionStartBudget: with more branch conditions than
// git has time for in one check, each session start checks another
// share, so after a few every merged branch has ended its learning, even
// those after many that are not met, and no start takes long.
func TestEveryBranchInTheSessionStartBudget(t *testing.T) {
	realBudget(t)
	h := newHooks(t, "Sam")
	h.repoWithMergedBranch()
	h.git("switch", "-q", "-c", "wip")
	h.git("commit", "-q", "--allow-empty", "-m", "wip")
	h.git("switch", "-q", "main")
	var b strings.Builder
	b.WriteString("# Learnings\n\n## Active\n\n")
	for i := range 150 {
		branch := "wip"
		if i >= 100 {
			branch = "redesign"
		}
		fmt.Fprintf(&b, "### L-%06d · rule\nRule %d.\n\n- Why: because.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Until: branch `%s` is merged\n\n", i, i, branch)
	}
	b.WriteString("## Ended\n")
	h.writeLedger(b.String())
	active := func() int {
		n := 0
		for _, e := range h.entries() {
			if e.Ended.IsZero() {
				n++
			}
		}
		return n
	}
	// A session before the merge sees each branch's own commit.
	h.brief("s-before")
	h.git("merge", "-q", "--no-ff", "-m", "merge redesign", "redesign")
	starts := 0
	for ; active() > 100 && starts < 30; starts++ {
		start := time.Now()
		h.brief(fmt.Sprintf("s-%d", starts))
		if d := time.Since(start); d > 500*time.Millisecond {
			t.Errorf("session start %d took %v, over 500 ms", starts, d)
		}
	}
	t.Logf("%d session starts ended the 50 merged", starts)
	if n := active(); n != 100 {
		t.Errorf("after %d session starts, %d learnings are active, want the 100 not merged", starts, n)
	}
}

// realBudget gives the check of end conditions until's own time for git,
// for the rest of the test.
func realBudget(t *testing.T) {
	t.Helper()
	old := checkBudget
	checkBudget = 0
	t.Cleanup(func() { checkBudget = old })
}
