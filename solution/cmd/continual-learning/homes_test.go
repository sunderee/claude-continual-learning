package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The learnings of briefLedger, as lines of instruction files.
const (
	dateFnsLine = "- Use date-fns for dates. (L-d4t3f5)\n"
	zodLine     = "- Validate request bodies with zod. (L-z0d1v4)\n"
	zodRules    = "---\npaths:\n  - \"src/api/**\"\n---\n\n" + zodLine
)

// TestPromotedLearningLeavesTheBrief is #45: after a learning moves into
// CLAUDE.md, the ledger records where it lives and the session-start
// brief no longer gives it, so it reaches Claude by one route.
func TestPromotedLearningLeavesTheBrief(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(briefLedger)
	if got := h.brief("s-1"); !strings.Contains(got, "Use date-fns for dates.") {
		t.Fatalf("before the move, the brief does not give the learning:\n%s", got)
	}
	h.file("CLAUDE.md", "# Shop\n\n"+dateFnsLine)
	got := h.brief("s-2")
	if strings.Contains(got, "date-fns") {
		t.Errorf("the brief gives a learning CLAUDE.md holds:\n%s", got)
	}
	if !strings.Contains(got, "1 learning of LEARNINGS.md lives in the instruction files") {
		t.Errorf("the brief does not count the learning that lives elsewhere:\n%s", got)
	}
	if e := h.entries()["L-d4t3f5"]; e.LivesIn.File != "CLAUDE.md" || e.LivesIn.Since.IsZero() {
		t.Errorf("the ledger records %+v, want CLAUDE.md since today", e.LivesIn)
	}

	// The line is gone: the plugin gives the learning again, and says so.
	h.file("CLAUDE.md", "# Shop\n")
	got = h.brief("s-3")
	if !strings.Contains(got, "L-d4t3f5 lived in CLAUDE.md, but no line of the instruction files holds it now") ||
		!strings.Contains(got, "Use date-fns for dates. (said by") && !strings.Contains(got, "Use date-fns for dates.") {
		t.Errorf("after the line went, the brief:\n%s", got)
	}
	if e := h.entries()["L-d4t3f5"]; !e.LivesIn.IsZero() {
		t.Errorf("the ledger still records %+v", e.LivesIn)
	}
}

// TestStatementLineIsAHome: a line that says a learning's statement,
// without its id, is where it lives too.
func TestStatementLineIsAHome(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(briefLedger)
	h.file(".claude/CLAUDE.md", "- use DATE-FNS for   dates.\n")
	if got := h.brief("s-1"); strings.Contains(got, "date-fns") {
		t.Errorf("the brief gives a learning .claude/CLAUDE.md holds:\n%s", got)
	}
	if e := h.entries()["L-d4t3f5"]; e.LivesIn.File != ".claude/CLAUDE.md" {
		t.Errorf("the ledger records %+v", e.LivesIn)
	}
}

// TestBriefFollowsTheFilesWhenTheLedgerCannotBeWritten: with a line of the
// ledger the parser cannot read, the store writes nothing, and the brief
// still leaves out what the instruction files hold.
func TestBriefFollowsTheFilesWhenTheLedgerCannotBeWritten(t *testing.T) {
	h := newHooks(t, "Sam")
	broken := strings.Replace(briefLedger, "## Ended\n", "### L-bad001 · rule\nBroken.\n\n- Guard: sometimes\n\n## Ended\n", 1)
	h.writeLedger(broken)
	h.file("CLAUDE.md", dateFnsLine)
	if got := h.brief("s-1"); strings.Contains(got, "date-fns") {
		t.Errorf("the brief gives a learning CLAUDE.md holds:\n%s", got)
	}
	data, err := os.ReadFile(filepath.Join(h.project, "LEARNINGS.md"))
	if err != nil || string(data) != broken {
		t.Errorf("the ledger with a broken line was written (%v):\n%s", err, data)
	}
}

// TestPromotedPathLearningIsNotDelivered: a path learning that lives in a
// file under .claude/rules/ is not given after Claude reads a file there,
// as Claude Code loads the rules file itself. An edit of the rules file
// records the move at once, within the session.
func TestPromotedPathLearningIsNotDelivered(t *testing.T) {
	h := scopedProject(t)
	h.writeLedger(briefLedger)
	h.brief("s-1")
	h.file(".claude/rules/src-api.md", zodRules)
	h.used("s-1", "Edit", filePath(filepath.Join(h.project, ".claude", "rules", "src-api.md")))
	if e := h.entries()["L-z0d1v4"]; e.LivesIn.File != ".claude/rules/src-api.md" {
		t.Fatalf("after the edit, the ledger records %+v", e.LivesIn)
	}
	if got := h.used("s-1", "Read", filePath(filepath.Join(h.project, "src", "api", "users.ts"))); strings.Contains(got, "zod") {
		t.Errorf("a learning .claude/rules holds was delivered:\n%s", got)
	}

	// An edit of any other file, or a read of the rules file, records
	// nothing.
	h.file(".claude/rules/src-api.md", "---\npaths:\n  - \"src/api/**\"\n---\n")
	h.used("s-1", "Edit", filePath(filepath.Join(h.project, "src", "api", "users.ts")))
	h.used("s-1", "Read", filePath(filepath.Join(h.project, ".claude", "rules", "src-api.md")))
	if e := h.entries()["L-z0d1v4"]; e.LivesIn.File == "" {
		t.Errorf("an edit of another file, or a read, changed the ledger: %+v", e.LivesIn)
	}
}

// TestLeftoverLineNotice: a line that still holds a learning that ended
// gets a notice, which offers the line of the learning that superseded
// it.
func TestLeftoverLineNotice(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(
		"### L-pnpm01 · rule\nUse pnpm for package management.\n\n- Why: It is faster.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-05\n",
	) + "### L-npm001 · rule\nUse npm for package management.\n\n- Why: It came with node.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-05\n" +
		"- Ended: 2026-12-05, superseded by L-pnpm01\n")
	h.file("CLAUDE.md", "# Shop\n\n- Use npm for package management. (L-npm001)\n")
	got := h.brief("s-1")
	want := "CLAUDE.md line 3 holds L-npm001, which ended on 2026-12-05, superseded by L-pnpm01. Propose to the person to remove the line, " +
		"or to replace it with this one: - Use pnpm for package management. (L-pnpm01)"
	if !strings.Contains(got, want) {
		t.Errorf("the brief does not hold %q:\n%s", want, got)
	}
}

// TestOverBudgetNotice is part of #46: a CLAUDE.md over its budget gets a
// notice that proposes moving its scoped lines into .claude/rules/.
func TestOverBudgetNotice(t *testing.T) {
	h := newHooks(t, "Sam")
	var b strings.Builder
	for i := range 200 {
		b.WriteString("- Plan " + strings.Repeat("x", i%7) + " line.\n")
	}
	b.WriteString("- In `src/api/`, validate every request body with zod.\n- In `src/api/`, log each request.\n")
	h.file("CLAUDE.md", b.String())
	got := h.brief("s-1")
	for _, want := range []string{
		"CLAUDE.md has 202 lines, over its budget of 200",
		"Lines 201 and 202 apply only to src/api/**: propose to the person moving them into .claude/rules/src-api.md, with paths: src/api/**",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the brief does not hold %q:\n%s", want, got)
		}
	}
	h.file("CLAUDE.md", "- In `src/api/`, validate every request body with zod.\n")
	if got := h.brief("s-2"); strings.Contains(got, "budget") || strings.Contains(got, ".claude/rules") {
		t.Errorf("a short CLAUDE.md got a notice:\n%s", got)
	}
}

// TestLostLineIsToldAtOnce: an edit that takes away the line of a
// learning that lives in an instruction file tells Claude at once, since
// the next session start finds the ledger already changed.
func TestLostLineIsToldAtOnce(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(briefLedger)
	h.file("CLAUDE.md", "# Shop\n\n"+dateFnsLine)
	h.brief("s-1")
	h.file("CLAUDE.md", "# Shop\n")
	got := h.used("s-1", "Edit", filePath(filepath.Join(h.project, "CLAUDE.md")))
	if !strings.Contains(got, "L-d4t3f5 lived in CLAUDE.md, but no line of the instruction files holds it now") {
		t.Errorf("the edit's context does not tell of the lost line: %q", got)
	}
	if e := h.entries()["L-d4t3f5"]; !e.LivesIn.IsZero() {
		t.Errorf("the ledger still records %+v", e.LivesIn)
	}
}

// TestUnnamableRulesFileIsSkipped: a rules file whose name the ledger
// cannot hold does not keep the other learnings from being recorded.
func TestUnnamableRulesFileIsSkipped(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(briefLedger)
	h.file(".claude/rules/a`b.md", zodLine)
	h.file("CLAUDE.md", dateFnsLine)
	h.brief("s-1") // fails on a line in errors.log
	entries := h.entries()
	if e := entries["L-d4t3f5"]; e.LivesIn.File != "CLAUDE.md" {
		t.Errorf("L-d4t3f5 lives in %+v, want CLAUDE.md", e.LivesIn)
	}
	if e := entries["L-z0d1v4"]; !e.LivesIn.IsZero() {
		t.Errorf("L-z0d1v4 lives in %+v, a file the ledger cannot name", e.LivesIn)
	}
}
