package instr

import (
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// Movable reports whether e can live in an instruction file, which Claude
// Code loads itself: docs/technical-spec.md, "Scope and delivery". It is
// active and permanent, with no end condition, carries no guard, and
// applies everywhere or to paths. A learning with an end condition or a
// guard, or scoped to commands or tasks, needs the plugin's hooks.
func Movable(e ledger.Entry) bool {
	k := e.AppliesTo.Kind
	return e.Ended.IsZero() && e.Until.Kind == ledger.UntilNone && e.Guard.Mode == ledger.NoGuard &&
		(k == ledger.Everywhere || k == ledger.Paths)
}

// HomeOf returns the instruction file a learning Movable allows belongs
// in: CLAUDE.md for one that applies everywhere, and for one scoped to
// paths a file under .claude/rules/ named for the letters and digits of
// its first glob, as .claude/rules/src-api.md for src/api/** and
// .claude/rules/go.md for **/*.go.
func HomeOf(e ledger.Entry) string {
	if e.AppliesTo.Kind == ledger.Everywhere || len(e.AppliesTo.Items) == 0 {
		return "CLAUDE.md"
	}
	var parts []string
	for part := range strings.SplitSeq(e.AppliesTo.Items[0], "/") {
		if s := slug(part); s != "" {
			parts = append(parts, s)
		}
	}
	name := strings.Join(parts, "-")
	if len(name) > maxName {
		name = strings.TrimRight(name[:maxName], "-")
	}
	if name == "" {
		name = strings.ToLower(e.ID)
	}
	return ".claude/rules/" + name + ".md"
}

// maxName is the most characters of a rules file's name before .md; the
// characters slug keeps are each one byte.
const maxName = 60

// slug returns s in lower case with each run of characters other than
// letters and digits made one -, and none at either end.
func slug(s string) string {
	return strings.Join(strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}), "-")
}

// LineOf returns the line of an instruction file that holds e: its
// statement and, in brackets, its id, as an item of a list. The id is how
// the plugin knows where the learning lives.
func LineOf(e ledger.Entry) string {
	return fmt.Sprintf("- %s (%s)", e.Statement, e.ID)
}

// Globs returns the globs of scope's paths as the paths: of a file under
// .claude/rules/ takes them. A glob that names a folder, which in the
// ledger holds everything under it, gets /** for Claude Code: src/api/
// becomes src/api/**, and so does src/api, which may be a folder or a
// file, so it is kept too.
func Globs(paths []string) []string {
	var out []string
	add := func(gs ...string) {
		for _, g := range gs {
			if !slices.Contains(out, g) {
				out = append(out, g)
			}
		}
	}
	for _, g := range paths {
		switch {
		case strings.HasSuffix(g, "/"):
			add(g + "**")
		case !strings.ContainsAny(g, "*?[") && !strings.Contains(path.Base(g), "."):
			add(g, g+"/**")
		default:
			add(g)
		}
	}
	return out
}

// Frontmatter returns the frontmatter a new file under .claude/rules/
// starts with, so that Claude Code loads it only for files that globs
// match.
func Frontmatter(globs []string) string {
	var b strings.Builder
	b.WriteString("---\npaths:\n")
	for _, g := range globs {
		fmt.Fprintf(&b, "  - %q\n", g)
	}
	b.WriteString("---\n")
	return b.String()
}

// A Leftover is a line of an instruction file that holds a learning that
// has ended, and no active one.
type Leftover struct {
	Entry ledger.Entry
	Line  stale.Line
}

// Homes returns, by id, the line of an instruction file that holds each
// active learning of l that one holds: the first line that names its id,
// or else one that says its statement, letter case and spacing aside, in
// a file Claude Code loads wherever the learning applies. It also returns
// the lines that name an ended learning and no active one.
func Homes(l *ledger.Ledger, lines []stale.Line) (map[string]stale.Line, []Leftover) {
	homes := map[string]stale.Line{}
	if l == nil {
		return homes, nil
	}
	byID := map[string]*ledger.Entry{}
	for i := range l.Entries {
		byID[l.Entries[i].ID] = &l.Entries[i]
	}
	var leftovers []Leftover
	said := map[string][]stale.Line{} // by what the line says, as key gives it
	for _, line := range lines {
		if k := key(line.Text); k != "" {
			said[k] = append(said[k], line)
		}
		if !strings.Contains(line.Text, "L-") {
			continue
		}
		var ended []*ledger.Entry
		holdsActive := false
		for _, id := range ledger.IDsIn(line.Text) {
			e := byID[id]
			switch {
			case e == nil:
			case e.Ended.IsZero():
				holdsActive = true
				if _, ok := homes[id]; !ok {
					homes[id] = line
				}
			default:
				ended = append(ended, e)
			}
		}
		if !holdsActive {
			for _, e := range ended {
				leftovers = append(leftovers, Leftover{Entry: *e, Line: line})
			}
		}
	}
	for _, e := range l.Entries {
		if _, ok := homes[e.ID]; ok || !e.Ended.IsZero() {
			continue
		}
		for _, line := range said[key(e.Statement)] {
			if loadsFor(e, line.File) {
				homes[e.ID] = line
				break
			}
		}
	}
	return homes, leftovers
}

// loadsFor reports whether Claude Code loads file wherever e applies: a
// root instruction file loads in every session, and of the files under
// .claude/rules/, which load for their paths alone, only the one HomeOf
// names for a learning scoped to paths is taken to.
func loadsFor(e ledger.Entry, file string) bool {
	return slices.Contains(rootFiles, file) || e.AppliesTo.Kind == ledger.Paths && file == HomeOf(e)
}

// Held returns, by key as LineKey gives it, the active learning of l that
// each line of an instruction file holds: a line that names it by its id,
// or one that says its statement in a file that loads wherever it
// applies, as Homes finds them. Such a line is that learning, not a line
// of its own.
func Held(l *ledger.Ledger, lines []stale.Line) map[string]string {
	held := map[string]string{}
	if l == nil {
		return held
	}
	active := map[string]*ledger.Entry{}
	stated := map[string][]*ledger.Entry{}
	for i := range l.Entries {
		if e := &l.Entries[i]; e.Ended.IsZero() {
			active[e.ID] = e
			stated[key(e.Statement)] = append(stated[key(e.Statement)], e)
		}
	}
	for _, line := range lines {
		k := LineKey(line)
		for _, id := range ledger.IDsIn(line.Text) {
			if active[id] != nil {
				held[k] = id
				break
			}
		}
		if held[k] != "" {
			continue
		}
		for _, e := range stated[key(line.Text)] {
			if loadsFor(*e, line.File) {
				held[k] = e.ID
				break
			}
		}
	}
	return held
}

// key returns what s says, for comparing a line with a statement: in lower
// case, with each run of white space made one space, and none at either
// end.
func key(s string) string { return strings.ToLower(strings.Join(strings.Fields(s), " ")) }
