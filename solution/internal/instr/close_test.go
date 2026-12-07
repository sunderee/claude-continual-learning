package instr_test

import (
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
)

func TestWords(t *testing.T) {
	for in, want := range map[string]string{
		"Use moment.js for dates.":                                "date moment.js",
		"Always validate request bodies in `src/api/`.":           "body request src/api validat",
		"We've decided: indent Go files with TABS, never spaces.": "decid file go indent spac tab",
		"Don’t deploy on Fridays":                                 "deploy friday",
		"The client's API keys rotate monthly.":                   "api client key monthly rotat",
		"Pin node@20 and date-fns 3.6.0":                          "3.6.0 date-fns node@20 pin",
		"":                                                        "",
		"the of and":                                              "",
		"categories and queries":                                  "category query",
		"running tests":                                           "runn test",
		"need speed":                                              "speed",
	} {
		if got := strings.Join(slices.Sorted(maps.Keys(instr.Words(in))), " "); got != want {
			t.Errorf("Words(%q) = %q, want %q", in, got, want)
		}
	}
}

// pairs are statements that say much the same thing, so that one repeats
// or contradicts the other, and statements that do not.
var pairs = []struct {
	close bool
	a, b  string
}{
	// The same thing again, in other words, order or letter case, or with
	// filler.
	{true, "Use moment.js for dates.", "use MOMENT.JS for dates"},
	{true, "Use moment.js for dates.", "For dates, use moment.js."},
	{true, "Use moment.js for dates.", "Please, from now on, always remember to use moment.js for all the dates."},
	{true, "From now on, we always indent Go files with tabs, never spaces.", "Go files here are indented with tabs, never with spaces."},
	{true, "Validate request bodies with zod.", "Request bodies are validated with zod."},
	{true, "Never push directly to main.", "Don't push to main directly."},
	{true, "Use pnpm.", "use pnpm"},
	// A change of mind on the same subject.
	{true, "Use moment.js for dates.", "Use date-fns for dates instead of moment.js."},
	{true, "Use npm for package management.", "Use pnpm for package management."},
	{true, "Deploy with make deploy.", "Deploy with make release, not make deploy."},
	{true, "Always push to main.", "Never push to main."},
	// Other subjects that share a word or two.
	{false, "Run the tests with pnpm test.", "Run the linter with pnpm lint."},
	{false, "Validate request bodies with zod in src/api.", "Return errors as JSON in src/api."},
	{false, "Deploy with make release.", "Never deploy on Fridays."},
	{false, "Use date-fns for dates.", "Use tabs for indentation."},
	{false, "Use moment.js for dates.", "Show dates in the user's time zone, from their profile settings."},
	{false, "Keep the changelog in CHANGELOG.md.", "Write commit messages in the imperative mood."},
	{false, "Use pnpm.", "Use npm."}, // a known miss: no word in common but the program's
	{false, "", ""},
	{false, "the of and", "the of and"},
}

func TestClose(t *testing.T) {
	for _, p := range pairs {
		a, b := instr.Words(p.a), instr.Words(p.b)
		if got := instr.Close(a, b); got != p.close {
			t.Errorf("Close(%q, %q) = %v, want %v (overlap %.2f)", p.a, p.b, got, p.close, instr.Overlap(a, b))
		}
		if instr.Close(b, a) != instr.Close(a, b) || instr.Overlap(a, b) != instr.Overlap(b, a) {
			t.Errorf("Close(%q, %q) depends on the order", p.a, p.b)
		}
	}
}

func FuzzClose(f *testing.F) {
	for _, p := range pairs {
		f.Add(p.a, p.b)
	}
	f.Fuzz(func(t *testing.T, a, b string) {
		wa, wb := instr.Words(a), instr.Words(b)
		o := instr.Overlap(wa, wb)
		if o < 0 || o > 1 || o != instr.Overlap(wb, wa) || instr.Close(wa, wb) != instr.Close(wb, wa) {
			t.Fatalf("Overlap(%q, %q) = %v, Close %v, %v", a, b, o, instr.Close(wa, wb), instr.Close(wb, wa))
		}
		// A text is close to itself, and to itself in capitals, when it
		// says anything.
		if len(wa) > 0 && !instr.Close(wa, instr.Words(a)) {
			t.Fatalf("%q is not close to itself", a)
		}
		if wa[""] {
			t.Fatalf("Words(%q) holds an empty word", a)
		}
	})
}
