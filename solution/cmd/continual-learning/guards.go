package main

import (
	"context"
	"errors"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/guard"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// guarder enforces the guards of the ledger's rules before a tool call:
// docs/technical-spec.md, "Guards". A rule in remind mode stops the first
// matching call of a session with a reminder. A matching call after that
// runs, and is a breach: it is counted in state.json, and the guard
// switches to block in the ledger, so that every matching call from then
// on is denied, in every session.
type guarder struct {
	project string
	environ []string
	folder  *state.Folder
	d       *deliverer // tells where a file is
}

// check returns why the call e must not run, or "" when no guard stops
// it. The error is about what could not be kept; the reason stands
// either way.
func (g *guarder) check(ctx context.Context, e *hook.PreToolUse) (string, error) {
	c, ok := g.call(e)
	if !ok {
		return "", nil
	}
	l, _ := ledger.NewStore(g.project, g.environ).Read()
	if l == nil {
		// The brief tells Claude about a ledger that cannot be read; lines
		// that cannot be read leave out only their learnings.
		return "", nil
	}
	es := slices.DeleteFunc(slices.Clone(l.Entries), func(x ledger.Entry) bool { return !guard.Applies(x, c) })
	if len(es) == 0 {
		return "", nil
	}
	var v guard.Verdict
	err := g.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		v = guard.Judge(es, c, s.Reminded)
		for _, x := range v.Remind {
			s.Reminded = append(s.Reminded, x.ID)
		}
	})
	if err != nil {
		// With no session file to remember a reminder in, every matching
		// call is reminded, and none is taken for a breach.
		return guard.Judge(es, c, nil).Reason(), err
	}
	if len(v.Breached) > 0 {
		return "", g.breach(ctx, v.Breached)
	}
	return v.Reason(), nil
}

// call returns the call e as a guard sees it, and false when no guard can
// apply to it: a shell command, or a change to a file inside the project.
func (g *guarder) call(e *hook.PreToolUse) (guard.Call, bool) {
	if e.ToolName == "Bash" {
		cmd := inputText(e.ToolInput, "command")
		if strings.TrimSpace(cmd) == "" {
			return guard.Call{}, false
		}
		return guard.Call{Line: scope.SplitLine(cmd)}, true
	}
	field, ok := guard.WriteTools[e.ToolName]
	if !ok {
		return guard.Call{}, false
	}
	rel, ok := g.d.relative(inputText(e.ToolInput, field), e.CWD)
	return guard.Call{Path: rel}, ok
}

// breach counts a breach of each rule of es, and switches its guard to
// block. Two sessions that breach at once count two, and the second
// switch changes nothing, so the block keeps the first date.
func (g *guarder) breach(ctx context.Context, es []ledger.Entry) error {
	errs := []error{g.folder.UpdateState(ctx, func(s *state.State) {
		for _, e := range es {
			s.Breaches[e.ID]++
		}
	})}
	store := ledger.NewStore(g.project, g.environ)
	for _, e := range es {
		errs = append(errs, store.SetGuard(ctx, e.ID, ledger.Block))
	}
	return errors.Join(errs...)
}
