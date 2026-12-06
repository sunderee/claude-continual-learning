package instr_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

var on = ledger.Date{Year: 2026, Month: 12, Day: 5}

func learning(id, statement string, scope ledger.Scope) ledger.Entry {
	return ledger.Entry{
		ID: id, Kind: ledger.Rule, Statement: statement, Why: "A reason.",
		SaidBy: "Ana", RecordedBy: "Sam", On: on, AppliesTo: scope,
	}
}

var (
	everywhere = ledger.Scope{Kind: ledger.Everywhere}
	api        = ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**"}}
	pushes     = ledger.Scope{Kind: ledger.Commands, Items: []string{"git push"}}
)

func keys(cs []instr.Candidate) []string {
	var out []string
	for _, c := range cs {
		out = append(out, c.Key)
	}
	return out
}

func never(string) bool { return false }

func TestCloseTo(t *testing.T) {
	ended := learning("L-ended1", "Use moment.js for dates.", everywhere)
	ended.Ended = ledger.Ended{On: on, Reason: "superseded by L-dates1"}
	l := &ledger.Ledger{Entries: []ledger.Entry{
		learning("L-dates1", "Use moment.js for all dates.", everywhere),
		learning("L-apidt", "Use moment.js for dates.", api), // another scope
		learning("L-tabs01", "Indent Go files with tabs.", everywhere),
		ended,
		learning("L-push01", "Never push to main.", pushes),
	}}
	lines := []stale.Line{
		{File: "CLAUDE.md", Number: 1, Text: "# Dates with moment.js"},              // a heading
		{File: "CLAUDE.md", Number: 3, Text: "Use moment.js for every date."},       // the same, in other words
		{File: "CLAUDE.md", Number: 4, Text: "Dates use moment.js (L-dates1)."},     // a learning that lives here
		{File: "CLAUDE.md", Number: 5, Text: "Dates use moment.js (L-ended1)."},     // an ended learning's id: a line of its own
		{File: "CLAUDE.md", Number: 6, Text: "Keep the changelog in CHANGELOG.md."}, // another subject
		{File: ".claude/rules/api.md", Number: 2, Text: "For dates, use moment.js, never Date."},
	}
	newRule := learning("", "Use date-fns for dates instead of moment.js.", everywhere)

	got := keys(instr.CloseTo(newRule, l, lines, never))
	want := []string{"CLAUDE.md:3", "L-dates1", "CLAUDE.md:5", ".claude/rules/api.md:2"}
	if !slices.Equal(slices.Sorted(slices.Values(got)), slices.Sorted(slices.Values(want))) {
		t.Errorf("CloseTo = %v, want %v in some order", got, want)
	}

	// A line that says an active learning's statement, without its id, is
	// that learning, and no line of its own.
	stated := append(slices.Clone(lines), stale.Line{File: "CLAUDE.md", Number: 9, Text: "use moment.js for ALL dates."})
	if got := keys(instr.CloseTo(newRule, l, stated, never)); slices.Contains(got, "CLAUDE.md:9") {
		t.Errorf("a line that says L-dates1's statement is a candidate of its own: %v", got)
	}
	// In a rules file, which loads only for its paths, such a line is not
	// where a learning that applies everywhere lives: it is a line of its
	// own.
	elsewhere := []stale.Line{{File: ".claude/rules/web.md", Number: 4, Text: "Use moment.js for all dates."}}
	if got := keys(instr.CloseTo(newRule, l, elsewhere, never)); !slices.Contains(got, ".claude/rules/web.md:4") {
		t.Errorf("a rules file's line that says L-dates1's statement is no candidate: %v", got)
	}

	// Skipped keys are left out.
	skip := func(k string) bool { return k == "L-dates1" || k == "CLAUDE.md:3" }
	if got := keys(instr.CloseTo(newRule, l, lines, skip)); slices.Contains(got, "L-dates1") || slices.Contains(got, "CLAUDE.md:3") {
		t.Errorf("CloseTo with skipped keys = %v", got)
	}

	// The learning itself, when it is in the ledger, is no candidate.
	self := l.Entries[0]
	if got := keys(instr.CloseTo(self, l, nil, never)); slices.Contains(got, "L-dates1") {
		t.Errorf("CloseTo of L-dates1 holds itself: %v", got)
	}

	// A learning of another scope sees the learnings of that scope, and
	// lines only if an instruction file can hold it.
	if got := keys(instr.CloseTo(learning("", "Use date-fns for dates, not moment.js.", api), l, lines, never)); !slices.Contains(got, "L-apidt") || slices.Contains(got, "L-dates1") || !slices.Contains(got, "CLAUDE.md:3") {
		t.Errorf("CloseTo of a paths learning = %v", got)
	}
	if got := keys(instr.CloseTo(learning("", "Always push to main.", pushes), l, lines, never)); !slices.Equal(got, []string{"L-push01"}) {
		t.Errorf("CloseTo of a commands learning = %v, want [L-push01]", got)
	}
	if got := instr.CloseTo(learning("", "Use moment.js for dates.", pushes), l, lines, never); len(got) != 0 {
		t.Errorf("CloseTo of a commands learning gave lines or other scopes: %v", keys(got))
	}

	// Nothing to compare with.
	if got := instr.CloseTo(newRule, nil, nil, never); len(got) != 0 {
		t.Errorf("CloseTo with no ledger and no lines = %v", keys(got))
	}
}

// TestCloseToOrder: the most alike come first, and no more than
// MaxCandidates come back.
func TestCloseToOrder(t *testing.T) {
	var lines []stale.Line
	for i := range instr.MaxCandidates + 3 {
		lines = append(lines, stale.Line{File: "CLAUDE.md", Number: i + 1, Text: fmt.Sprintf("Use moment.js for dates in report %d.", i)})
	}
	lines = append(lines, stale.Line{File: "CLAUDE.md", Number: 20, Text: "Use moment.js for dates."})
	got := instr.CloseTo(learning("", "Use moment.js for dates.", everywhere), nil, lines, never)
	if len(got) != instr.MaxCandidates {
		t.Fatalf("CloseTo gave %d candidates, want %d", len(got), instr.MaxCandidates)
	}
	if got[0].Key != "CLAUDE.md:20" || got[0].Overlap != 1 {
		t.Errorf("the first candidate is %s at %.2f, want CLAUDE.md:20 at 1", got[0].Key, got[0].Overlap)
	}
	if !slices.IsSortedFunc(got, func(a, b instr.Candidate) int {
		switch {
		case a.Overlap > b.Overlap:
			return -1
		case a.Overlap < b.Overlap:
			return 1
		}
		return 0
	}) {
		t.Errorf("candidates are not most alike first: %v", got)
	}
}

func TestSameScope(t *testing.T) {
	for _, tc := range []struct {
		a, b ledger.Scope
		want bool
	}{
		{everywhere, everywhere, true},
		{api, api, true},
		{api, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/web/**", "SRC/API/**"}}, true},
		{api, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/*"}}, false},
		{api, everywhere, false},
		{api, ledger.Scope{Kind: ledger.Tasks, Items: []string{"src/api/**"}}, false},
		{pushes, ledger.Scope{Kind: ledger.Commands, Items: []string{"git push"}}, true},
		{pushes, ledger.Scope{Kind: ledger.Commands, Items: []string{"git pull"}}, false},
		{ledger.Scope{Kind: ledger.Paths}, ledger.Scope{Kind: ledger.Paths}, false},
	} {
		if got := instr.SameScope(tc.a, tc.b); got != tc.want || instr.SameScope(tc.b, tc.a) != got {
			t.Errorf("SameScope(%v, %v) = %v, want %v either way", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestLineKeys(t *testing.T) {
	for _, l := range []stale.Line{{File: "CLAUDE.md", Number: 3}, {File: ".claude/rules/web/forms.md", Number: 120}} {
		file, n, ok := instr.ParseLineKey(instr.LineKey(l))
		if !ok || file != l.File || n != l.Number {
			t.Errorf("ParseLineKey(LineKey(%v)) = %q, %d, %v", l, file, n, ok)
		}
	}
	if file, n, ok := instr.ParseLineKey(" CLAUDE.md:7 "); !ok || file != "CLAUDE.md" || n != 7 {
		t.Errorf("ParseLineKey with spaces = %q, %d, %v", file, n, ok)
	}
	for _, key := range []string{"", "L-abc123", "CLAUDE.md", "CLAUDE.md:", "CLAUDE.md:0", "CLAUDE.md:-2", "CLAUDE.md:x", ":3", "README:3", "CLAUDE.md:3:4", "CLAUDE.md:+3"} {
		if file, n, ok := instr.ParseLineKey(key); ok {
			t.Errorf("ParseLineKey(%q) = %q, %d, true; want it refused", key, file, n)
		}
	}
}

func TestDescribe(t *testing.T) {
	l := &ledger.Ledger{Entries: []ledger.Entry{learning("L-dates1", "Use moment.js for dates.", api)}}
	lines := []stale.Line{{File: "CLAUDE.md", Number: 3, Text: "Use moment.js for every date."}}
	got := instr.CloseTo(learning("", "Use date-fns for dates, not moment.js.", api), l, lines, never)
	var texts []string
	for _, c := range got {
		texts = append(texts, c.Describe())
		if want := map[string]string{"L-dates1": "Use moment.js for dates.", "CLAUDE.md:3": "Use moment.js for every date."}[c.Key]; c.Text() != want {
			t.Errorf("Text of %s = %q, want %q", c.Key, c.Text(), want)
		}
	}
	all := strings.Join(texts, "\n")
	for _, want := range []string{
		"L-dates1, a rule that applies to paths `src/api/**`: Use moment.js for dates.",
		"CLAUDE.md:3, a line of CLAUDE.md: Use moment.js for every date.",
	} {
		if !strings.Contains(all, want) {
			t.Errorf("the candidates read:\n%s\nwant a line %q", all, want)
		}
	}
}
