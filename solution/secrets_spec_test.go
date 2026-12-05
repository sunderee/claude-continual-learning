package solution_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub/scrubtest"
)

// TestSpecListsTheGaps: under "Secret checks", the technical specification
// lists the disguises the check does not catch: each gap entry of the
// corpus, in the corpus's order, and nothing else.
func TestSpecListsTheGaps(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "docs", "technical-spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(data), "\n## Secret checks\n")
	if !ok {
		t.Fatal("the specification has no section \"Secret checks\"")
	}
	section, _, _ = strings.Cut(section, "\n## ")
	const lead = "The check does not catch these disguises, each an entry of the corpus:\n\n"
	_, list, ok := strings.Cut(section, lead)
	if !ok {
		t.Fatalf("the section \"Secret checks\" has no line %q", strings.TrimSpace(lead))
	}
	list, _, _ = strings.Cut(list, "\n\n")
	var got []string
	for line := range strings.Lines(list) {
		got = append(got, strings.TrimSuffix(line, "\n"))
	}

	entries, err := scrubtest.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, e := range entries {
		if e.Expect == scrubtest.Gap {
			want = append(want, "- "+strings.ToUpper(e.Description[:1])+e.Description[1:]+".")
		}
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("the specification lists:\n%s\n\nthe corpus's gap entries are:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
