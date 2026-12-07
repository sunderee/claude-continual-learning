package tools

import (
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/instr"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// maxRecall is the most learnings one recall returns.
const maxRecall = 20

// noteBudget is the most recall waits for the state lock to note what came
// up; without the note, the answer still goes to Claude.
const noteBudget = 200 * time.Millisecond

// maxParseErrors is how many unreadable lines a recall names.
const maxParseErrors = 5

// recallArgs are recall's arguments. Each one given narrows the result.
type recallArgs struct {
	Query   string `json:"query"`
	Path    string `json:"path"`
	Command string `json:"command"`
}

// recall finds learnings, ended ones included, with who said each, when
// and why: docs/technical-spec.md, "Tools served to Claude".
//
// The words of the query are matched as plain text, ignoring case,
// against everything a learning holds, and the learnings that hold the
// most of them come first. A path finds the learnings scoped to paths
// whose globs match it, and a command those scoped to commands whose
// patterns match one of its simple commands; the result then counts the
// active learnings that apply everywhere, which apply there too. With
// nothing given, it lists every learning. It returns at most maxRecall,
// and says how many more there are. No match is an empty result, not an
// error.
func (l *learnings) recall(ctx context.Context, args jsontext.Value) (string, error) {
	var a recallArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return "", fmt.Errorf("the arguments do not fit the input schema: %w", err)
	}
	s, err := l.store()
	if err != nil {
		return "", err
	}
	led, err := s.Read()
	unreadable, partial := errors.AsType[ledger.ParseErrors](err)
	if err != nil && !partial {
		return "", fmt.Errorf("reading LEARNINGS.md: %w", err)
	}

	words := strings.Fields(strings.ToLower(a.Query))
	type hit struct {
		e     ledger.Entry
		score int
	}
	var hits []hit
	for _, e := range led.Entries {
		if a.Path != "" && !l.inPaths(e.AppliesTo, a.Path) ||
			a.Command != "" && !inCommands(e.AppliesTo, a.Command) {
			continue
		}
		score := 0
		if len(words) > 0 {
			text := strings.ToLower(strings.Join(searchable(e), "\n"))
			for _, w := range words {
				if strings.Contains(text, w) {
					score++
				}
			}
			if score == 0 {
				continue
			}
		}
		hits = append(hits, hit{e, score})
	}
	// Parse gives the active learnings first, so the stable sort keeps
	// them ahead of the ended ones among equal scores.
	slices.SortStableFunc(hits, func(x, y hit) int { return cmp.Compare(y.score, x.score) })

	var b strings.Builder
	switch n := len(hits); n {
	case 0:
		b.WriteString("No learning matches.")
	case 1:
		b.WriteString("1 learning matches.")
	default:
		fmt.Fprintf(&b, "%d learnings match.", n)
	}
	var used []string
	for _, h := range hits[:min(len(hits), maxRecall)] {
		b.WriteString("\n\n")
		describe(&b, h.e)
		if instr.Counted(h.e) {
			used = append(used, h.e.ID)
		}
	}
	// What recall returns has come up, for the audit's list of learnings
	// that never come up (#54). The count serves the audit; the answer
	// goes to Claude whether or not it is kept.
	if len(used) > 0 {
		ctx, cancel := context.WithTimeout(ctx, noteBudget)
		defer cancel()
		_ = state.NewFolder(l.project, l.environ, nil).UpdateState(ctx, func(s *state.State) { s.Use(used...) })
	}
	if more := len(hits) - maxRecall; more > 0 {
		fmt.Fprintf(&b, "\n\n%d more match and are not shown; narrow the query to see them.", more)
	}
	if a.Path != "" || a.Command != "" {
		everywhere := 0
		for _, e := range led.Entries {
			if e.Ended.IsZero() && e.AppliesTo.Kind == ledger.Everywhere {
				everywhere++
			}
		}
		if everywhere > 0 {
			fmt.Fprintf(&b, "\n\n%d active learnings apply everywhere, so here too. The session-start brief lists them, and recall without a path or a command finds them.", everywhere)
		}
	}
	switch {
	case unreadable.Whole():
		b.WriteString("\n\nLEARNINGS.md cannot be read, so no learning was searched: " + unreadable[0].Msg + ".")
	case partial:
		lines := "lines"
		if len(unreadable) == 1 {
			lines = "line"
		}
		fmt.Fprintf(&b, "\n\nLEARNINGS.md has %d %s the program cannot read, and each learning with such a line was left out:", len(unreadable), lines)
		for _, e := range unreadable[:min(len(unreadable), maxParseErrors)] {
			b.WriteString("\n- " + e.Error())
		}
	}
	return b.String(), nil
}

// inPaths reports whether scope s is a paths scope with a glob that
// matches p, a path relative to the project's root or an absolute one
// inside it.
func (l *learnings) inPaths(s ledger.Scope, p string) bool {
	if s.Kind != ledger.Paths {
		return false
	}
	if filepath.IsAbs(p) {
		rel, err := filepath.Rel(l.project, p)
		if err != nil {
			return false
		}
		p = rel
	}
	p = filepath.ToSlash(p)
	return slices.ContainsFunc(s.Items, func(glob string) bool { return scope.MatchPath(glob, p) })
}

// inCommands reports whether scope s is a commands scope with a pattern
// that matches one of the simple commands of line.
func inCommands(s ledger.Scope, line string) bool {
	return s.Kind == ledger.Commands &&
		slices.ContainsFunc(s.Items, func(pattern string) bool { return scope.MatchCommand(pattern, line) })
}

// searchable returns the text of every field of e that a query reads.
func searchable(e ledger.Entry) []string {
	return slices.Concat([]string{e.ID, e.Statement, e.Why, e.SaidBy, e.RecordedBy, e.AppliesTo.String(), e.Until.String(), e.Ended.Reason}, e.Refs)
}

// describe writes e as recall gives it: its id, kind and status, the
// statement, and one line for each field it has.
func describe(b *strings.Builder, e ledger.Entry) {
	status := "active"
	if !e.Ended.IsZero() {
		status = "ended " + e.Ended.String()
	}
	fmt.Fprintf(b, "%s · %s · %s\n%s\nWhy: %s\nSaid by %s, recorded by %s on %s.\n", e.ID, e.Kind, status, e.Statement, e.Why, e.SaidBy, e.RecordedBy, e.On)
	if e.AppliesTo.Kind == ledger.Everywhere {
		b.WriteString("Applies everywhere.")
	} else {
		b.WriteString("Applies to " + e.AppliesTo.String() + ".")
	}
	if e.Until.Kind != ledger.UntilNone {
		b.WriteString("\nUntil: " + e.Until.String() + ".")
	}
	if e.Guard.Mode != ledger.NoGuard {
		b.WriteString("\nGuard: " + e.Guard.String() + ".")
	}
	if len(e.Refs) > 0 {
		b.WriteString("\nRefs: `" + strings.Join(e.Refs, "`, `") + "`.")
	}
}
