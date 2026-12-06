package guard

import (
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

// WriteTools are the tools that change one file, by the name of the input
// field that holds its path. A guard on paths checks these; reading a
// file is never guarded.
var WriteTools = map[string]string{
	"Edit": "file_path", "Write": "file_path", "MultiEdit": "file_path", "NotebookEdit": "notebook_path",
}

// Call is a tool call as a guard sees it.
type Call struct {
	// Line is the command line of a call of Bash, split into its simple
	// commands; nil for any other tool.
	Line *scope.Line
	// Path is the file a call of one of WriteTools changes, relative to
	// the project's root with forward slashes; "" for any other call, and
	// for a file outside the project.
	Path string
}

// Applies reports whether the guard of e applies to c: e is active, has a
// guard, and one of the command patterns or path globs of its scope
// matches the call, as internal/scope matches them.
func Applies(e ledger.Entry, c Call) bool {
	if !e.Ended.IsZero() || e.Guard.Mode == ledger.NoGuard {
		return false
	}
	switch e.AppliesTo.Kind {
	case ledger.Commands:
		return c.Line != nil && slices.ContainsFunc(e.AppliesTo.Items, c.Line.Matches)
	case ledger.Paths:
		return c.Path != "" && slices.ContainsFunc(e.AppliesTo.Items, func(glob string) bool { return scope.MatchPath(glob, c.Path) })
	}
	return false
}

// Verdict is what the guards of a ledger decide on one call.
type Verdict struct {
	// Blocked are the rules whose guard blocks the call.
	Blocked []ledger.Entry
	// Remind are the rules in remind mode whose reminder the session has
	// not had yet: the call is stopped once with them.
	Remind []ledger.Entry
	// Breached are the rules in remind mode whose reminder the session
	// has had, when nothing stops the call: it runs and breaks them.
	Breached []ledger.Entry
}

// Judge decides on the call c, against the learnings es, in a session
// that has had the reminders of the rules reminded. A call that a guard
// stops breaches nothing, since it does not run.
func Judge(es []ledger.Entry, c Call, reminded []string) Verdict {
	var v Verdict
	var repeated []ledger.Entry
	for _, e := range es {
		switch {
		case !Applies(e, c):
		case e.Guard.Mode == ledger.Block:
			v.Blocked = append(v.Blocked, e)
		case slices.Contains(reminded, e.ID):
			repeated = append(repeated, e)
		default:
			v.Remind = append(v.Remind, e)
		}
	}
	if len(v.Blocked) == 0 && len(v.Remind) == 0 {
		v.Breached = repeated
	}
	return v
}

// Reason returns why the call is denied, as Claude reads it, or "" when it
// may run.
func (v Verdict) Reason() string {
	var b strings.Builder
	if len(v.Blocked) > 0 {
		b.WriteString("Blocked by a guard from LEARNINGS.md: this call goes against a rule that was broken before, so every such call is denied.\n")
		for _, e := range v.Blocked {
			b.WriteString(describe(e) + "\n")
		}
		b.WriteString("Do not look for another way to do it. Tell the person what you wanted to do. Only they can lift the block: by running ")
		for i, e := range v.Blocked {
			if i > 0 {
				b.WriteString(" and ")
			}
			b.WriteString("`continual-learning unblock " + e.ID + "`")
		}
		b.WriteString(" in a terminal, or by ending the rule.")
	}
	if len(v.Remind) > 0 {
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString("Stopped once by a guard from LEARNINGS.md: this call goes against a rule.\n")
		for _, e := range v.Remind {
			b.WriteString(describe(e) + "\n")
		}
		b.WriteString("Keep to the rule: do not run the call, and find another way to do what you need. " +
			"If you think this case is an exception, ask the person first. " +
			"A matching call made again in this session is a breach: it runs, and from then on the guard blocks every such call until the person lifts the block.")
	}
	return b.String()
}

// describe returns the line that gives e in a reason, as the brief lists a
// learning, with the date of its block.
func describe(e ledger.Entry) string {
	guard := ""
	if e.Guard.Mode == ledger.Block {
		guard = ", blocked since " + e.Guard.Since.String()
	}
	return fmt.Sprintf("- %s (%s, said by %s on %s%s): %s Why: %s", e.ID, e.Kind, e.SaidBy, e.On, guard, e.Statement, e.Why)
}

// Samples of what Claude runs and changes in any project: a pattern or
// glob that matches all of them would stop nearly every call.
var (
	sampleNames = []string{"ls", "cd", "git", "echo", "x"}
	sampleLines = []string{"ls", "cd src", "git status", "echo hello", "x"}
	samplePaths = []string{"README.md", "src/main.go", "docs/guide/intro.md", ".env", "x"}
)

// Checkable returns why a guard cannot be checked by code for a learning
// scoped to s, or nil when it can. A guard needs command patterns or path
// globs; a rule that applies everywhere or to a task is one only a model
// can judge. A pattern or glob that would match every call is refused, as
// is one that matches nothing because it does not compile.
func Checkable(s ledger.Scope) error {
	switch s.Kind {
	case ledger.Commands, ledger.Paths:
	default:
		return fmt.Errorf("the rule applies %s, which only a model can judge; a guard checks shell commands or the files a call changes, so the rule must apply to commands or paths", where(s))
	}
	if len(s.Items) == 0 {
		return fmt.Errorf("the rule names no %s, so a guard would match every call or none", s.Kind)
	}
	for _, item := range s.Items {
		if err := checkItem(s.Kind, item); err != nil {
			return fmt.Errorf("`%s` %w", item, err)
		}
	}
	return nil
}

// where says where a scope that is not checkable applies.
func where(s ledger.Scope) string {
	if s.Kind == ledger.Everywhere {
		return "everywhere"
	}
	return "to " + s.String()
}

var errEvery = errors.New("would match every call; name the command or the files the rule is about")

// checkItem returns why one pattern or glob of a scope of kind k cannot
// be a guard's, or nil.
func checkItem(k ledger.ScopeKind, item string) error {
	item = strings.TrimSpace(item)
	if item == "" {
		return errEvery
	}
	if k == ledger.Paths {
		if !slices.ContainsFunc(samplePaths, func(p string) bool { return !scope.MatchPath(item, p) }) {
			return errEvery
		}
		return nil
	}
	if len(item) >= 2 && item[0] == '/' && item[len(item)-1] == '/' {
		if _, err := regexp.Compile(item[1 : len(item)-1]); err != nil {
			return fmt.Errorf("does not compile as a regular expression, so it would match nothing: %w", err)
		}
	} else if first := strings.Fields(item)[0]; !slices.ContainsFunc(sampleNames, func(n string) bool {
		ok, err := path.Match(first, n)
		return err != nil || !ok
	}) {
		return errEvery
	}
	if !slices.ContainsFunc(sampleLines, func(l string) bool { return !scope.MatchCommand(item, l) }) {
		return errEvery
	}
	return nil
}
