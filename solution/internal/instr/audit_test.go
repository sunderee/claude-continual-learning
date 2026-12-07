package instr_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// project writes files into a new folder and returns it.
func project(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func audit(t *testing.T, dir string, l *ledger.Ledger) []string {
	t.Helper()
	fs, err := instr.Audit(t.Context(), dir, nil, l)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, f := range fs {
		out = append(out, f.String())
	}
	return out
}

// long returns n lines of a plan list.
func long(n int) string {
	var b strings.Builder
	b.WriteString("# Shop\n\n")
	for i := range n - 2 {
		fmt.Fprintf(&b, "- Plan %d costs %d euros a month and allows %d seats.\n", 1000+i, 10+i, 2+i%9)
	}
	return b.String()
}

// TestAuditClean: a project in order, at its budget, gives no finding.
func TestAuditClean(t *testing.T) {
	dir := project(t, map[string]string{
		"CLAUDE.md":                long(instr.Budget),
		".claude/rules/src-api.md": "---\npaths:\n  - \"src/api/**\"\n---\n\n- Validate request bodies with zod. (L-api001)\n",
		".claude/rules/src-web.md": "---\npaths:\n  - \"src/web/**\"\n---\n\n## Notes\n\n- Use the design tokens.\n\n---\n\n## Notes\n\n- Always.\n\n---\n\n- Never.\n",
		// A rules file loads only where it applies, and has no budget.
		".claude/rules/big.md": strings.ReplaceAll(long(instr.Budget+50), "Plan", "Tier"),
		"src/api/orders.ts":    "export {}\n",
	})
	moment := learning("L-dates1", "Use moment.js for dates.", everywhere)
	moment.Ended = ledger.Ended{On: on, Reason: "superseded by L-dates2"}
	l := &ledger.Ledger{Entries: []ledger.Entry{
		learning("L-api001", "Validate request bodies with zod.", api),
		learning("L-push01", "Never push to main.", pushes),
		learning("L-dates2", "Use date-fns for dates, not moment.js.", everywhere),
		moment,
	}}
	if got := audit(t, dir, l); len(got) != 0 {
		t.Errorf("a clean project gave findings:\n%s", strings.Join(got, "\n"))
	}
	if got := audit(t, t.TempDir(), nil); len(got) != 0 {
		t.Errorf("an empty project gave findings:\n%s", strings.Join(got, "\n"))
	}
}

// TestAuditFindings: each kind of finding, with its file and line.
func TestAuditFindings(t *testing.T) {
	body := long(instr.Budget) +
		"\n## API\n\n" +
		"- In `src/api/`, validate every request body with zod.\n" +
		"- Under src/web: use the design tokens.\n" +
		"- Run the tests with `make check` before you push.\n" +
		"- Use yarn. (L-gone01)\n" +
		"- Before you push, run the tests with `make check`.\n"
	dir := project(t, map[string]string{
		"CLAUDE.md":          body,
		".claude/CLAUDE.md":  "- Plan 1000 costs 10 euros a month and allows 2 seats.\n",
		"CLAUDE.local.md":    "- In src/api/, never log a token.\n",
		".claude/rules/x.md": "- In `src/x/`, keep it short.\n",
		"Makefile":           "test:\n\tgo test ./...\n",
	})
	gone := learning("L-gone01", "Use yarn.", everywhere)
	gone.Ended = ledger.Ended{On: on, Reason: "superseded by L-pnpm01"}
	refs := learning("L-refs01", "Deploy with the script.", everywhere)
	refs.Refs = []string{"scripts/deploy.sh"}
	l := &ledger.Ledger{Entries: []ledger.Entry{
		learning("L-dates1", "Use moment.js for dates.", everywhere),
		refs,
		learning("L-dates2", "Use date-fns for dates, not moment.js.", everywhere),
		learning("L-dates3", "Use date-fns for dates, not moment.js.", api), // another scope
		gone,
	}}
	got := audit(t, dir, l)
	// long gives lines 1 to 200; then come a blank line, the heading and a
	// blank line, so the API lines start at 204.
	n := instr.Budget + 8
	for _, want := range []string{
		fmt.Sprintf("CLAUDE.md: has %d lines, over its budget of 200: Claude Code loads all of it in every session", n),
		fmt.Sprintf("CLAUDE.md line %d: applies only to src/api/**, so it belongs in a file under .claude/rules/ with paths: src/api/**, which Claude Code loads only there: In `src/api/`, validate every request body with zod.", instr.Budget+4),
		fmt.Sprintf("CLAUDE.md line %d: applies only to src/web, so it belongs in a file under .claude/rules/ with paths: src/web, src/web/**, which Claude Code loads only there: Under src/web: use the design tokens.", instr.Budget+5),
		"CLAUDE.local.md line 1: applies only to src/api/**",
		fmt.Sprintf("CLAUDE.md line %d: says what line %d says: Before you push, run the tests with `make check`.", instr.Budget+8, instr.Budget+6),
		// The files are read in order, so .claude/CLAUDE.md comes first.
		"CLAUDE.md line 3: says what .claude/CLAUDE.md line 1 says: Plan 1000 costs 10 euros a month and allows 2 seats.",
		fmt.Sprintf("CLAUDE.md line %d: holds L-gone01, which ended on 2026-12-05, superseded by L-pnpm01: remove the line", instr.Budget+7),
		"L-dates2 says much the same as L-dates1, and may repeat or contradict it:",
		"L-refs01 refers to what is gone: `scripts/deploy.sh` does not exist",
		fmt.Sprintf("CLAUDE.md line %d: `make check` runs the target check, which the Makefile does not have", instr.Budget+6),
	} {
		if !slices.ContainsFunc(got, func(f string) bool { return strings.HasPrefix(f, want) }) {
			t.Errorf("no finding starts %q; the findings:\n%s", want, strings.Join(got, "\n"))
		}
	}
	for _, f := range got {
		switch {
		case strings.HasPrefix(f, ".claude/rules/x.md"):
			t.Errorf("a line of a rules file is reported: %s", f)
		case strings.HasPrefix(f, ".claude/CLAUDE.md:") || strings.HasPrefix(f, "CLAUDE.local.md:"):
			t.Errorf("a file under its budget is reported: %s", f)
		case strings.HasPrefix(f, "L-dates3"):
			t.Errorf("a learning of another scope is reported: %s", f)
		}
	}
}

func TestScopeOfLine(t *testing.T) {
	for text, want := range map[string]string{
		"In `src/api/`, validate every request body with zod.": "src/api/**",
		"in src/api/, validate bodies.":                        "src/api/**",
		"Under `src/web`: use the design system.":              "src/web src/web/**",
		"For files in `src/db/*.sql`, use snake case.":         "src/db/*.sql",
		"When editing ./scripts/ keep them POSIX.":             "scripts/**",
		"Within **/*.test.ts, prefer table tests.":             "**/*.test.ts",
		"In src/api validate bodies.":                          "src/api src/api/**",
	} {
		got, ok := instr.ScopeOfLine(text)
		if !ok || strings.Join(got, " ") != want {
			t.Errorf("ScopeOfLine(%q) = %q, %v; want %q", text, got, ok, want)
		}
	}
	for _, text := range []string{
		"Validate every request body in `src/api/` with zod.",
		"In general, keep functions short.",
		"In `package.json`, keep the scripts sorted.",
		"In https://example.com/docs, read the guide.",
		"In /etc/hosts, add the name.",
		"In ~/.config, keep nothing.",
		"For now, use npm.",
		"Information in src/api/ is private.",
		"",
	} {
		if got, ok := instr.ScopeOfLine(text); ok {
			t.Errorf("ScopeOfLine(%q) = %q, true; want false", text, got)
		}
	}
}

func TestLengthNotice(t *testing.T) {
	lines := []stale.Line{
		{File: "CLAUDE.md", Number: 3, Text: "Use pnpm."},
		{File: "CLAUDE.md", Number: 205, Text: "In `src/api/`, validate every request body with zod."},
		{File: "CLAUDE.md", Number: 206, Text: "In `src/api/`, return errors as JSON."},
		{File: "CLAUDE.md", Number: 207, Text: "In src/web/, use the tokens."},
	}
	over := []stale.File{{Name: "CLAUDE.md", Lines: 207}}
	got := instr.LengthNotice(instr.Length(over, lines))
	for _, want := range []string{
		"CLAUDE.md has 207 lines, over its budget of 200",
		"Lines 205 and 206 apply only to src/api/**: propose to the person moving them into .claude/rules/src-api.md, with paths: src/api/**",
		"Line 207 apply only to src/web/**",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the notice reads %q, want it to hold %q", got, want)
		}
	}
	if got := instr.LengthNotice(instr.Length(over, lines[:1])); !strings.Contains(got, "Propose to the person what to shorten") {
		t.Errorf("the notice without scoped lines reads %q", got)
	}
	if got := instr.LengthNotice(instr.Length([]stale.File{{Name: "CLAUDE.md", Lines: 200}}, lines)); got != "" {
		t.Errorf("a file at its budget gave the notice %q", got)
	}
}
