package main

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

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

// alongside is how soon after a reminder a matching call is taken to
// have come with the call that got it: Claude sends several calls at
// once, and their hooks run one after the other, before Claude has read
// the reminder. Such a call is reminded too, and breaks nothing. A call
// Claude makes after reading the reminder takes a turn of the model,
// well over this.
var alongside = time.Second

// check returns why the call e must not run, or "" when no guard stops
// it, and the rules it breaks if it runs. The error is about what could
// not be kept; the reason stands either way.
func (g *guarder) check(ctx context.Context, e *hook.PreToolUse) (string, []ledger.Entry, error) {
	c, ok := g.call(e)
	if !ok {
		return "", nil, nil
	}
	l, _ := ledger.NewStore(g.project, g.environ).Read()
	if l == nil {
		// The brief tells Claude about a ledger that cannot be read; lines
		// that cannot be read leave out only their learnings.
		return "", nil, nil
	}
	es := slices.DeleteFunc(slices.Clone(l.Entries), func(x ledger.Entry) bool { return !guard.Applies(x, c) })
	if len(es) == 0 {
		return "", nil, nil
	}
	var v guard.Verdict
	now := time.Now()
	err := g.folder.UpdateSession(ctx, e.SessionID, func(s *state.Session) {
		reminded := s.Reminded
		if now.Sub(s.RemindedAt) < alongside {
			reminded = nil
		}
		v = guard.Judge(es, c, reminded)
		for _, x := range v.Remind {
			if !slices.Contains(s.Reminded, x.ID) {
				s.Reminded = append(s.Reminded, x.ID)
			}
			s.RemindedAt = now
		}
	})
	if err != nil {
		// With no session file to remember a reminder in, every matching
		// call is reminded, and none is taken for a breach.
		return guard.Judge(es, c, nil).Reason(), nil, err
	}
	return v.Reason(), v.Breached, nil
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
