package instr_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

func TestMovable(t *testing.T) {
	ended := learning("L-ended1", "Use tabs.", everywhere)
	ended.Ended = ledger.Ended{On: on, Reason: "done"}
	until := learning("L-until1", "Use tabs.", everywhere)
	until.Until = ledger.Until{Kind: ledger.UntilDate, Date: on}
	guarded := learning("L-guard1", "Do not touch src/billing.", api)
	guarded.Guard = ledger.Guard{Mode: ledger.Remind}
	for _, tc := range []struct {
		e    ledger.Entry
		want bool
	}{
		{learning("L-every1", "Use tabs.", everywhere), true},
		{learning("L-api001", "Validate bodies.", api), true},
		{learning("L-push01", "Never push to main.", pushes), false},
		{learning("L-task01", "Add a down step.", ledger.Scope{Kind: ledger.Tasks, Items: []string{"migration"}}), false},
		{until, false},
		{guarded, false},
		{ended, false},
	} {
		if got := instr.Movable(tc.e); got != tc.want {
			t.Errorf("Movable(%s) = %v, want %v", tc.e.ID, got, tc.want)
		}
	}
}

func TestHomeOf(t *testing.T) {
	for items, want := range map[string]string{
		"":                        "CLAUDE.md",
		"src/api/**":              ".claude/rules/src-api.md",
		"src/API/":                ".claude/rules/src-api.md",
		"src/db/*.sql":            ".claude/rules/src-db-sql.md",
		"**/*.test.ts":            ".claude/rules/test-ts.md",
		"**/*.go":                 ".claude/rules/go.md",
		"**/*":                    ".claude/rules/l-home01.md",
		"docs/README.md":          ".claude/rules/docs-readme-md.md",
		"web/[ab]/x":              ".claude/rules/web-ab-x.md",
		"src/my app/**":           ".claude/rules/src-my-app.md",
		"src/../../etc/x":         ".claude/rules/src-etc-x.md",
		strings.Repeat("ab/", 40): ".claude/rules/" + strings.TrimSuffix(strings.Repeat("ab-", 20), "-") + ".md",
	} {
		sc := everywhere
		if items != "" {
			sc = ledger.Scope{Kind: ledger.Paths, Items: []string{items, "other/**"}}
		}
		e := learning("L-home01", "A rule.", sc)
		got := instr.HomeOf(e)
		if got != want {
			t.Errorf("HomeOf(%q) = %q, want %q", items, got, want)
		}
		if !ledger.IsInstructionFile(got) {
			t.Errorf("HomeOf(%q) = %q, which is no instruction file", items, got)
		}
	}
}

func TestLineOf(t *testing.T) {
	e := learning("L-pnpm01", "Use pnpm for package management.", everywhere)
	line := instr.LineOf(e)
	if line != "- Use pnpm for package management. (L-pnpm01)" {
		t.Errorf("LineOf = %q", line)
	}
	if ids := ledger.IDsIn(line); !slices.Equal(ids, []string{"L-pnpm01"}) {
		t.Errorf("the line names %v, want L-pnpm01", ids)
	}
}

func TestGlobs(t *testing.T) {
	got := instr.Globs([]string{"src/api/", "src/web", "src/db/*.sql", "package.json", "docs/**", "src/web"})
	want := []string{"src/api/**", "src/web", "src/web/**", "src/db/*.sql", "package.json", "docs/**"}
	if !slices.Equal(got, want) {
		t.Errorf("Globs = %q, want %q", got, want)
	}
	if got, want := instr.Frontmatter([]string{"src/api/**", `a"b`}), "---\npaths:\n  - \"src/api/**\"\n  - \"a\\\"b\"\n---\n"; got != want {
		t.Errorf("Frontmatter = %q, want %q", got, want)
	}
}

func TestHomes(t *testing.T) {
	ended := learning("L-ended1", "Use npm for package management.", everywhere)
	ended.Ended = ledger.Ended{On: on, Reason: "superseded by L-pnpm01"}
	gone := learning("L-gone01", "Use yarn.", everywhere)
	gone.Ended = ledger.Ended{On: on, Reason: "no longer used"}
	l := &ledger.Ledger{Entries: []ledger.Entry{
		learning("L-pnpm01", "Use pnpm for package management.", everywhere),
		learning("L-tabs01", "Indent Go files with tabs.", everywhere),
		learning("L-api001", "Validate request bodies with zod.", api),
		learning("L-none01", "Keep the changelog up to date.", everywhere),
		ended, gone,
	}}
	lines := []stale.Line{
		{File: "CLAUDE.md", Number: 3, Text: "Use pnpm for package management. (L-pnpm01)"},
		{File: "CLAUDE.md", Number: 4, Text: "indent go files   with TABS."}, // its statement, without the id
		{File: "CLAUDE.md", Number: 5, Text: "Use pnpm, not npm (L-pnpm01, replaces L-ended1)."},
		{File: "CLAUDE.md", Number: 6, Text: "Use yarn. (L-gone01)"},
		{File: "CLAUDE.md", Number: 7, Text: "L-zzzzzz is no learning."},
		{File: ".claude/rules/src-api.md", Number: 6, Text: "Validate request bodies with zod. (L-api001)"},
	}
	homes, leftovers := instr.Homes(l, lines)
	want := map[string]stale.Line{"L-pnpm01": lines[0], "L-tabs01": lines[1], "L-api001": lines[5]}
	if !maps.Equal(homes, want) {
		t.Errorf("Homes = %v, want %v", homes, want)
	}
	if len(leftovers) != 1 || leftovers[0].Entry.ID != "L-gone01" || leftovers[0].Line != lines[3] {
		t.Errorf("leftovers = %+v, want L-gone01 on CLAUDE.md line 6", leftovers)
	}
	// A line that says a statement is a home only in a file that loads
	// wherever the learning applies: a root file, or for a learning scoped
	// to paths the rules file HomeOf names.
	other := []stale.Line{
		{File: ".claude/rules/web.md", Number: 2, Text: "Indent Go files with tabs."},
		{File: ".claude/rules/web.md", Number: 3, Text: "Validate request bodies with zod."},
		{File: ".claude/rules/src-api.md", Number: 8, Text: "Keep the changelog up to date."},
	}
	if homes, _ := instr.Homes(l, other); len(homes) != 0 {
		t.Errorf("Homes in files that do not load where the learnings apply = %v", homes)
	}
	if homes, leftovers := instr.Homes(nil, lines); len(homes) != 0 || leftovers != nil {
		t.Errorf("Homes with no ledger = %v, %v", homes, leftovers)
	}
}

// FuzzMove: whatever the glob, the file a learning moves to is an
// instruction file, its line names it by its id, and its frontmatter
// lists each glob on a line of its own; whatever the line, a path it is
// scoped to is relative to the project.
func FuzzMove(f *testing.F) {
	f.Add("src/api/**", "Use pnpm.", "In `src/api/`, validate bodies.")
	f.Add("**/*.go", "a\nb", "In ../x/, do it.")
	f.Add("../../etc", "(L-other1)", "Under ~/x: no.")
	f.Fuzz(func(t *testing.T, glob, statement, line string) {
		e := learning("L-fuzz01", statement, ledger.Scope{Kind: ledger.Paths, Items: []string{glob}})
		if home := instr.HomeOf(e); !ledger.IsInstructionFile(home) {
			t.Fatalf("HomeOf(%q) = %q, no instruction file", glob, home)
		}
		if !slices.Contains(ledger.IDsIn(instr.LineOf(e)), "L-fuzz01") {
			t.Fatalf("LineOf(%q) = %q does not name its id", statement, instr.LineOf(e))
		}
		globs := instr.Globs([]string{glob})
		if fm := instr.Frontmatter(globs); strings.Count(fm, "\n") != 3+len(globs) {
			t.Fatalf("Frontmatter(%q) = %q has lines of its own in a glob", globs, fm)
		}
		if globs, ok := instr.ScopeOfLine(line); ok {
			for _, g := range globs {
				if g == "" || strings.HasPrefix(g, "/") || strings.HasPrefix(g, "~") || strings.Contains(g, "://") {
					t.Fatalf("ScopeOfLine(%q) gave the glob %q", line, g)
				}
			}
		}
	})
}
