package main

import (
	"context"

	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// handlers returns what the program does for each hook event.
func handlers() hook.Handlers {
	return hook.Handlers{PreToolUse: allowOwnTools}
}

// allowOwnTools lets a call of one of the plugin's own tools run without a
// permission prompt. Any other call gets no answer, so Claude Code decides
// as it would without the plugin.
func allowOwnTools(_ context.Context, e *hook.PreToolUse) (hook.Answer, error) {
	if tools.IsOwn(e.ToolName) {
		return hook.Allow(), nil
	}
	return hook.Answer{}, nil
}
