package instr

import (
	"cmp"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// MaxCandidates is the most candidates CloseTo returns.
const MaxCandidates = 5

// A Candidate is a learning, or a line of an instruction file, that says
// much the same as a new learning: docs/technical-spec.md, "Keeping
// instructions clean".
type Candidate struct {
	// Key names it: the learning's id, or the line as file:line.
	Key string
	// Entry is the learning, when it is one.
	Entry *ledger.Entry
	// Line is the line, when it is one.
	Line stale.Line
	// Overlap is how much of what the two say is the same, as Overlap
	// gives it.
	Overlap float64
}

// Text returns what the candidate says.
func (c Candidate) Text() string {
	if c.Entry != nil {
		return c.Entry.Statement
	}
	return c.Line.Text
}

// LineKey returns the key of a line of an instruction file: its file and
// number, as CLAUDE.md:12.
func LineKey(l stale.Line) string { return l.File + ":" + strconv.Itoa(l.Number) }

// ParseLineKey reads a key LineKey made, and reports whether key is one.
func ParseLineKey(key string) (file string, number int, ok bool) {
	file, n, ok := strings.Cut(strings.TrimSpace(key), ":")
	number, err := strconv.Atoi(n)
	if !ok || err != nil || number < 1 || strings.Trim(n, "0123456789") != "" || file == "" || !strings.HasSuffix(file, ".md") {
		return "", 0, false
	}
	return file, number, true
}

// CloseTo returns what says much the same as e, a new learning, most
// alike first, MaxCandidates at most: the active learnings of l with the
// same scope, and, for a learning that applies everywhere or to paths,
// which an instruction file can hold, the lines. A line that names an
// active learning by its id is that learning, and is not a line of its
// own; nor is a heading. skip leaves out a candidate by its key, such as
// one Claude has said is distinct, or the one e replaces.
func CloseTo(e ledger.Entry, l *ledger.Ledger, lines []stale.Line, skip func(key string) bool) []Candidate {
	words := Words(e.Statement)
	var out []Candidate
	activeIDs := map[string]bool{}
	if l != nil {
		for i := range l.Entries {
			o := &l.Entries[i]
			if !o.Ended.IsZero() {
				continue
			}
			activeIDs[o.ID] = true
			if o.ID == e.ID || skip(o.ID) || !SameScope(o.AppliesTo, e.AppliesTo) {
				continue
			}
			if w := Words(o.Statement); Close(words, w) {
				out = append(out, Candidate{Key: o.ID, Entry: o, Overlap: Overlap(words, w)})
			}
		}
	}
	if k := e.AppliesTo.Kind; k == ledger.Everywhere || k == ledger.Paths {
		for _, line := range lines {
			if strings.HasPrefix(line.Text, "#") || slices.ContainsFunc(ledger.IDsIn(line.Text), func(id string) bool { return activeIDs[id] }) || skip(LineKey(line)) {
				continue
			}
			if w := Words(line.Text); Close(words, w) {
				out = append(out, Candidate{Key: LineKey(line), Line: line, Overlap: Overlap(words, w)})
			}
		}
	}
	slices.SortStableFunc(out, func(a, b Candidate) int { return cmp.Compare(b.Overlap, a.Overlap) })
	return out[:min(len(out), MaxCandidates)]
}

// SameScope reports whether a and b apply to the same place: both
// everywhere, or of one kind with an item in common, letter case aside.
func SameScope(a, b ledger.Scope) bool {
	if a.Kind != b.Kind {
		return false
	}
	if a.Kind == ledger.Everywhere {
		return true
	}
	return slices.ContainsFunc(a.Items, func(x string) bool {
		return slices.ContainsFunc(b.Items, func(y string) bool { return strings.EqualFold(x, y) })
	})
}

// Describe returns c as one line for Claude: its key, what it is, and
// what it says.
func (c Candidate) Describe() string {
	if e := c.Entry; e != nil {
		return fmt.Sprintf("%s, a %s that %s: %s", e.ID, e.Kind, applies(e.AppliesTo), e.Statement)
	}
	return fmt.Sprintf("%s, a line of %s: %s", c.Key, c.Line.File, c.Line.Text)
}

func applies(s ledger.Scope) string {
	if s.Kind == ledger.Everywhere {
		return "applies everywhere"
	}
	return "applies to " + s.String()
}
