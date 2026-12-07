package instr

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// Budget is the most lines a root instruction file should hold. Claude
// Code loads CLAUDE.md, CLAUDE.local.md and .claude/CLAUDE.md whole at the
// start of every session, and its documentation keeps CLAUDE.md under 200
// lines.
const Budget = 200

// rootFiles are the instruction files Claude Code loads whole in every
// session, wherever Claude works.
var rootFiles = []string{"CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md"}

// A Kind is what a finding of the audit is about.
type Kind string

// The kinds of findings.
const (
	Stale      Kind = "stale"       // names a file or command that is gone
	Duplicate  Kind = "duplicate"   // says what another line or learning says
	OverBudget Kind = "over budget" // a root file longer than Budget
	Scoped     Kind = "scoped"      // a line of a root file that applies to some paths only
	Ended      Kind = "ended"       // a line that holds a learning that has ended
	NotUsed    Kind = "unused"      // a learning that has not come up in UnusedAfter sessions
)

// A Finding is one thing the audit reports.
type Finding struct {
	Kind Kind
	// File is the instruction file, or LEARNINGS.md for a finding about
	// learnings.
	File string
	// Line is the line of File, or 0 for the whole file or a learning.
	Line int
	// ID is the learning it is about, or "".
	ID string
	// Text says what is wrong, and what to do when that is not plain.
	Text string
}

// String returns the finding as one line: where, then what.
func (f Finding) String() string {
	switch {
	case f.ID != "" && f.Line == 0:
		return f.ID + " " + f.Text
	case f.Line == 0:
		return f.File + ": " + f.Text
	}
	return fmt.Sprintf("%s line %d: %s", f.File, f.Line, f.Text)
}

// Audit returns what is wrong with the instruction files of project and
// with l, its ledger, which may be nil: docs/technical-spec.md, "Keeping
// instructions clean". The audit tool and the doctor command both report
// it. environ is what git runs with.
func Audit(ctx context.Context, project string, environ []string, l *ledger.Ledger) ([]Finding, error) {
	p, err := stale.Open(project)
	if err != nil {
		return nil, err
	}
	defer p.Close()
	lines := slices.Collect(p.Lines())
	out := Length(p.Files(), lines)
	out = append(out, Duplicates(lines)...)
	out = append(out, closeLearnings(l)...)
	_, leftovers := Homes(l, lines)
	for _, lo := range leftovers {
		out = append(out, Finding{Kind: Ended, File: lo.Line.File, Line: lo.Line.Number, ID: lo.Entry.ID, Text: leftoverText(lo)})
	}
	out = append(out, StaleRefs(ctx, p, project, environ, l)...)
	// The counts of when learnings came up live in the state folder. One
	// that cannot be read leaves them out: the brief reports it.
	if st, err := state.NewFolder(project, environ, nil).State(ctx); err == nil {
		out = append(out, Unused(l, st)...)
	}
	return out, nil
}

// leftoverText says that a line holds a learning that has ended.
func leftoverText(lo Leftover) string {
	return fmt.Sprintf("holds %s, which ended on %s, %s: remove the line, or replace it with what superseded the learning",
		lo.Entry.ID, lo.Entry.Ended.On, lo.Entry.Ended.Reason)
}

// Length returns the root files over Budget, and the lines of root files
// that apply only to some paths, which belong in a file under
// .claude/rules/ that Claude Code loads only there.
func Length(files []stale.File, lines []stale.Line) []Finding {
	var out []Finding
	for _, f := range files {
		if slices.Contains(rootFiles, f.Name) && f.Lines > Budget {
			out = append(out, Finding{Kind: OverBudget, File: f.Name, Text: fmt.Sprintf(
				"has %d lines, over its budget of %d: Claude Code loads all of it in every session", f.Lines, Budget)})
		}
	}
	for _, line := range lines {
		globs, ok := ScopeOfLine(line.Text)
		if !ok || !slices.Contains(rootFiles, line.File) {
			continue
		}
		out = append(out, Finding{Kind: Scoped, File: line.File, Line: line.Number, Text: fmt.Sprintf(
			"applies only to %s, so it belongs in a file under .claude/rules/ with paths: %s, which Claude Code loads only there: %s",
			globs[0], strings.Join(globs, ", "), line.Text)})
	}
	return out
}

// scopedLine matches a line that opens by naming where it applies, as
// "In `src/api/`, validate every request body." The path is in
// backticks, or a word with a / or a *.
var scopedLine = regexp.MustCompile("(?i)^(?:in|under|inside|within|for|for files (?:in|under)|when (?:editing|changing|working (?:in|on)))\\s+(?:`([^`]+)`|([^\\s`]*[/*][^\\s`]*?))[,:]?(?:\\s|$)")

// ScopeOfLine returns, as Globs gives them, the paths that a line of an
// instruction file applies to alone, when it opens by naming them, and
// reports whether it does.
func ScopeOfLine(text string) ([]string, bool) {
	m := scopedLine.FindStringSubmatch(text)
	if m == nil {
		return nil, false
	}
	p := strings.TrimSuffix(strings.TrimPrefix(m[1]+m[2], "./"), ",")
	if !strings.ContainsAny(p, "/*") || strings.Contains(p, "://") || strings.HasPrefix(p, "/") || strings.HasPrefix(p, "~") {
		return nil, false
	}
	return Globs([]string{p}), true
}

// LengthNotice returns the session-start notice for findings, as Length
// gives them, or "" when no root file is over its budget. It proposes to
// move the lines that apply only to some paths into .claude/rules/.
func LengthNotice(findings []Finding) string {
	var b strings.Builder
	for _, f := range findings {
		if f.Kind != OverBudget {
			continue
		}
		if b.Len() > 0 {
			b.WriteString(" ")
		}
		fmt.Fprintf(&b, "%s %s.", f.File, f.Text)
		byPaths := map[string][]int{}
		for _, s := range findings {
			if s.Kind == Scoped && s.File == f.File {
				globs, _ := ScopeOfLine(lineText(s))
				key := strings.Join(globs, ", ")
				byPaths[key] = append(byPaths[key], s.Line)
			}
		}
		if len(byPaths) == 0 {
			b.WriteString(" Propose to the person what to shorten, or what to move into .claude/rules/; the audit tool finds duplicates and stale lines.")
			continue
		}
		for _, key := range slices.Sorted(maps.Keys(byPaths)) {
			globs := strings.Split(key, ", ")
			fmt.Fprintf(&b, " %s apply only to %s: propose to the person moving them into %s, with paths: %s, so that they load only there.",
				numbers(byPaths[key]), globs[0], HomeOf(ledger.Entry{AppliesTo: ledger.Scope{Kind: ledger.Paths, Items: globs}}), key)
		}
	}
	return b.String()
}

// lineText returns the text of a Scoped finding's line.
func lineText(f Finding) string {
	_, text, _ := strings.Cut(f.Text, "only there: ")
	return text
}

// numbers names lines by their numbers, as "Line 4" or "Lines 4, 9 and 12".
func numbers(ns []int) string {
	if len(ns) == 1 {
		return "Line " + strconv.Itoa(ns[0])
	}
	s := make([]string, len(ns))
	for i, n := range ns {
		s[i] = strconv.Itoa(n)
	}
	return "Lines " + strings.Join(s[:len(s)-1], ", ") + " and " + s[len(s)-1]
}

// Duplicates returns the lines of the instruction files that say what an
// earlier line says, in the same words as Words gives them, each naming
// the first. Headings, and lines that say nothing Words keeps, are not
// compared.
func Duplicates(lines []stale.Line) []Finding {
	var out []Finding
	first := map[string]stale.Line{}
	for _, line := range lines {
		if strings.HasPrefix(line.Text, "#") {
			continue
		}
		key := strings.Join(slices.Sorted(maps.Keys(Words(line.Text))), " ")
		if key == "" {
			continue
		}
		f, seen := first[key]
		if !seen {
			first[key] = line
			continue
		}
		where := "line " + strconv.Itoa(f.Number)
		if f.File != line.File {
			where = f.File + " " + where
		}
		out = append(out, Finding{Kind: Duplicate, File: line.File, Line: line.Number, Text: "says what " + where + " says: " + line.Text})
	}
	return out
}

// closeLearnings returns the active learnings of l that say much the same
// as an earlier one with the same scope, as Close tells, and so may
// repeat or contradict it.
func closeLearnings(l *ledger.Ledger) []Finding {
	if l == nil {
		return nil
	}
	var out []Finding
	var before []ledger.Entry
	for _, e := range l.Entries {
		if !e.Ended.IsZero() {
			continue
		}
		cs := CloseTo(e, &ledger.Ledger{Entries: before}, nil, func(string) bool { return false })
		before = append(before, e)
		if len(cs) == 0 {
			continue
		}
		out = append(out, Finding{Kind: Duplicate, File: ledger.File, ID: e.ID, Text: fmt.Sprintf(
			"says much the same as %s, and may repeat or contradict it: %q and %q. Ask the person which holds; supersede or end the other",
			cs[0].Key, e.Statement, cs[0].Entry.Statement)})
	}
	return out
}

// ignoreBudget is how long git may take to say which missing paths it
// ignores.
const ignoreBudget = 250 * time.Millisecond

// StaleRefs returns a finding for each active learning of l whose Refs
// name what no longer exists, for the first such ref, and for each line
// of the instruction files that does. A path git ignores is made locally,
// as .env is, so it is not flagged; outside a repository, git cannot
// tell, and it is.
func StaleRefs(ctx context.Context, p *stale.Project, project string, environ []string, l *ledger.Ledger) []Finding {
	type gone struct {
		id, ref, why string
	}
	var refs []gone
	var paths []string
	if l != nil {
		for _, e := range l.Entries {
			if !e.Ended.IsZero() {
				continue
			}
			for _, ref := range e.Refs {
				if why, ok := p.Check(ref); ok {
					refs = append(refs, gone{e.ID, ref, why})
					if path, ok := stale.PathOf(ref); ok {
						paths = append(paths, path)
					}
				}
			}
		}
	}
	lines := p.Instructions()
	for _, f := range lines {
		if path, ok := stale.PathOf(f.Ref); ok {
			paths = append(paths, path)
		}
	}
	ignored := map[string]bool{}
	if len(paths) > 0 {
		ctx, cancel := context.WithTimeout(ctx, ignoreBudget)
		defer cancel()
		if got, err := gitx.Ignored(ctx, project, environ, paths); err == nil {
			ignored = got
		}
	}
	isIgnored := func(ref string) bool {
		path, ok := stale.PathOf(ref)
		return ok && ignored[path]
	}
	var out []Finding
	flagged := map[string]bool{}
	for _, g := range refs {
		if flagged[g.id] || isIgnored(g.ref) {
			continue
		}
		flagged[g.id] = true
		out = append(out, Finding{Kind: Stale, File: ledger.File, ID: g.id, Text: "refers to what is gone: " + g.why})
	}
	for _, f := range lines {
		if !isIgnored(f.Ref) {
			out = append(out, Finding{Kind: Stale, File: f.File, Line: f.Line, Text: f.Why})
		}
	}
	return out
}
