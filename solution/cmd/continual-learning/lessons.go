package main

import (
	"context"
	"slices"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/lesson"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// learner keeps a session's failed shell commands, pairs each with a
// later command that worked round it, and asks Claude once, at Stop,
// whether a pair shows how the project works: docs/technical-spec.md,
// "Learning from failures". Nothing of a failure outlives its session:
// the ask forgets the failures it asked about, and SessionEnd the rest.
type learner struct {
	project string
	environ []string
	folder  *state.Folder
}

// failed handles PostToolUseFailure. A shell command that failed, was not
// interrupted, and did more than look around, is kept with an excerpt of
// its error, in place of an earlier failure of the same command. A
// command that may hold a secret is not kept, and an error that may hold
// one is kept without its excerpt.
func (l *learner) failed(ctx context.Context, e *hook.PostToolUseFailure) error {
	if e.ToolName != "Bash" || e.IsInterrupt {
		return nil
	}
	cmd := lesson.Command(inputText(e.ToolInput, "command"))
	if cmd == "" || lesson.OnlyProbes(cmd) {
		return nil
	}
	check, err := scrub.New(l.project, l.environ)
	if err != nil {
		return err // the check fails closed: nothing is kept
	}
	mayHoldSecret := func(text string) bool { return check.Check(text) != nil }
	if mayHoldSecret(cmd) {
		return nil
	}
	f := state.Failure{Command: cmd, Excerpt: lesson.Excerpt(e.Error), At: time.Now()}
	if mayHoldSecret(f.Excerpt) {
		f.Excerpt = ""
	}
	return l.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		s.Failures = append(slices.DeleteFunc(s.Failures, func(x state.Failure) bool { return x.Command == cmd }), f)
		if n := len(s.Failures) - lesson.Kept; n > 0 {
			s.Failures = slices.Delete(s.Failures, 0, n)
		}
	})
}

// succeeded handles the PostToolUse of a shell command, which worked. It
// pairs each failure still waiting with it, when it may be the way round
// the failure. The same command working is a retry: that failure passed
// by itself, and goes.
func (l *learner) succeeded(ctx context.Context, e *hook.PostToolUse) error {
	if e.ToolName != "Bash" {
		return nil
	}
	cmd := lesson.Command(inputText(e.ToolInput, "command"))
	s, err := l.folder.Session(ctx, e.SessionID)
	if err != nil || !slices.ContainsFunc(s.Failures, func(f state.Failure) bool {
		return f.Command == cmd || f.Then == "" && lesson.Follows(f.Command, cmd)
	}) {
		return err
	}
	check, err := scrub.New(l.project, l.environ)
	if err != nil {
		return err
	}
	keep := check.Check(cmd) == nil
	return l.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		s.Failures = slices.DeleteFunc(s.Failures, func(f state.Failure) bool { return f.Command == cmd })
		for i, f := range s.Failures {
			if keep && f.Then == "" && lesson.Follows(f.Command, cmd) {
				s.Failures[i].Then = cmd
			}
		}
	})
}

// ask returns what Stop asks Claude about the session's failures that a
// later command worked round and no learning covers, or "". It forgets
// every paired failure, so each is asked about once. It asks nothing when
// Claude is already going on because of a Stop hook.
func (l *learner) ask(ctx context.Context, e *hook.Stop) (string, error) {
	if e.StopHookActive {
		return "", nil
	}
	s, err := l.folder.Session(ctx, e.SessionID)
	if err != nil || !slices.ContainsFunc(s.Failures, paired) {
		return "", err
	}
	led, _ := ledger.NewStore(l.project, l.environ).Read()
	var asked []state.Failure
	err = l.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		asked = nil
		s.Failures = slices.DeleteFunc(s.Failures, func(f state.Failure) bool {
			if !paired(f) {
				return false
			}
			if !covered(led, f.Command) {
				asked = append(asked, f)
			}
			return true
		})
	})
	// Failures that cannot be forgotten would be asked about at every
	// Stop: ask none.
	if err != nil {
		return "", err
	}
	return lesson.Ask(asked), nil
}

func paired(f state.Failure) bool { return f.Then != "" }

// covered reports whether an active learning of l is scoped to commands
// that match cmd, as a lesson about it is.
func covered(l *ledger.Ledger, cmd string) bool {
	if l == nil {
		return false
	}
	line := scope.SplitLine(cmd)
	return slices.ContainsFunc(l.Entries, func(e ledger.Entry) bool {
		return e.Ended.IsZero() && e.AppliesTo.Kind == ledger.Commands && slices.ContainsFunc(e.AppliesTo.Items, line.Matches)
	})
}

// end handles SessionEnd: the session's failures go with it. A session
// without failures is left as it is.
func (l *learner) end(ctx context.Context, session string) error {
	s, err := l.folder.Session(ctx, session)
	if err != nil || len(s.Failures) == 0 {
		return err
	}
	return l.folder.UpdateSession(ctx, session, func(s *state.Session) { s.Failures = nil })
}
