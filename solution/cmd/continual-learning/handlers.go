package main

import (
	"context"
	"log/slog"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// handlers returns what the program does for each hook event in project,
// the root folder Claude Code names, "" when it names none. environ is the
// environment the secret check takes values from, and log gets the state
// folder's own records.
func handlers(project string, environ []string, log *slog.Logger) hook.Handlers {
	h := hook.Handlers{PreToolUse: func(_ context.Context, e *hook.PreToolUse) (hook.Answer, error) {
		return preToolUse(protect.New(project, environ), e)
	}}
	if project != "" {
		folder := state.NewFolder(project, environ, log)
		h.SessionEnd = func(context.Context, *hook.SessionEnd) error {
			_, err := folder.PruneSessions(time.Now())
			return err
		}
	}
	return h
}

// preToolUse lets a call of one of the plugin's own tools run without a
// permission prompt, and refuses a call the checker refuses. Any other
// call gets no answer, so Claude Code decides as it would without the
// plugin.
func preToolUse(c *protect.Checker, e *hook.PreToolUse) (hook.Answer, error) {
	if tools.IsOwn(e.ToolName) {
		return hook.Allow(), nil
	}
	reason, err := c.Check(e.ToolName, e.ToolInput, e.CWD)
	if err != nil || reason == "" {
		return hook.Answer{}, err
	}
	return hook.Deny(reason), nil
}
