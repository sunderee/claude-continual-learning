package hook

import (
	"bytes"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"unicode/utf8"
)

// Decode errors. Decode wraps them, so test with errors.Is.
var (
	ErrNoInput      = errors.New("hook: no event on stdin")
	ErrInvalidUTF8  = errors.New("hook: the event is not valid UTF-8")
	ErrNoEventName  = errors.New("hook: the event has no hook_event_name")
	ErrUnknownEvent = errors.New("hook: not an event this program handles")
)

// Event is one decoded hook event: a *SessionStart, *UserPromptSubmit,
// *PreToolUse, *PostToolUse, *PostToolUseFailure, *Stop,
// *InstructionsLoaded or *SessionEnd.
type Event interface {
	common() *Common
}

// Common holds the fields Claude Code sends with every event. Fields an
// event lacks are empty. The transcript path is left out on purpose: the
// transcript's format is internal to Claude Code, and the program never
// reads it.
type Common struct {
	HookEventName  string `json:"hook_event_name"`
	SessionID      string `json:"session_id"`
	PromptID       string `json:"prompt_id"` // empty before the first prompt
	CWD            string `json:"cwd"`
	PermissionMode string `json:"permission_mode"`
	AgentID        string `json:"agent_id"` // set inside a subagent
	AgentType      string `json:"agent_type"`
}

func (c *Common) common() *Common { return c }

// SessionStart is sent when a session starts or resumes, and again after
// /clear and after compaction.
type SessionStart struct {
	Common `json:",inline"`
	Source string `json:"source"` // startup, resume, clear, compact or fork
}

// UserPromptSubmit is sent with each prompt the person submits.
type UserPromptSubmit struct {
	Common `json:",inline"`
	Prompt string `json:"prompt"`
}

// ToolCall is the call a tool event is about. ToolInput's shape depends on
// the tool; for Read, Write and Edit it holds an absolute file_path.
type ToolCall struct {
	ToolName  string         `json:"tool_name"`
	ToolInput jsontext.Value `json:"tool_input"`
	ToolUseID string         `json:"tool_use_id"`
}

// PreToolUse is sent before a tool runs. It is the only event whose answer
// can stop the call.
type PreToolUse struct {
	Common   `json:",inline"`
	ToolCall `json:",inline"`
}

// PostToolUse is sent after a tool call succeeds.
type PostToolUse struct {
	Common       `json:",inline"`
	ToolCall     `json:",inline"`
	ToolResponse jsontext.Value `json:"tool_response"`
}

// PostToolUseFailure is sent after a tool call fails. For a shell command
// that ran, Error starts with "Exit code N".
type PostToolUseFailure struct {
	Common      `json:",inline"`
	ToolCall    `json:",inline"`
	Error       string `json:"error"`
	IsInterrupt bool   `json:"is_interrupt"`
}

// Stop is sent when Claude is about to end its turn. StopHookActive is true
// when Claude is going on because a Stop hook asked it to.
type Stop struct {
	Common         `json:",inline"`
	StopHookActive bool `json:"stop_hook_active"`
}

// InstructionsLoaded is sent when an instruction file, such as a CLAUDE.md
// or a rule in .claude/rules/, is loaded into Claude's context.
type InstructionsLoaded struct {
	Common          `json:",inline"`
	FilePath        string `json:"file_path"`
	MemoryType      string `json:"memory_type"` // User, Project, Local or Managed
	LoadReason      string `json:"load_reason"` // session_start, nested_traversal, path_glob_match, include or compact
	TriggerFilePath string `json:"trigger_file_path"`
}

// SessionEnd is sent when a session ends. Claude Code gives its hooks 1.5
// seconds.
type SessionEnd struct {
	Common `json:",inline"`
	Reason string `json:"reason"`
}

// decoders makes an empty event for each event name the program handles.
var decoders = map[string]func() Event{
	"SessionStart":       func() Event { return new(SessionStart) },
	"UserPromptSubmit":   func() Event { return new(UserPromptSubmit) },
	"PreToolUse":         func() Event { return new(PreToolUse) },
	"PostToolUse":        func() Event { return new(PostToolUse) },
	"PostToolUseFailure": func() Event { return new(PostToolUseFailure) },
	"Stop":               func() Event { return new(Stop) },
	"InstructionsLoaded": func() Event { return new(InstructionsLoaded) },
	"SessionEnd":         func() Event { return new(SessionEnd) },
}

// Decode reads one event, as Claude Code writes it to a hook's stdin, into
// its type. Unknown fields are ignored. Anything else that is not exactly
// one well-formed JSON object is refused: invalid UTF-8, a field given
// twice, a field of the wrong type, trailing data. Field names are matched
// exactly, case included.
func Decode(data []byte) (Event, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, ErrNoInput
	}
	if !utf8.Valid(data) {
		return nil, ErrInvalidUTF8
	}
	var head struct {
		HookEventName string `json:"hook_event_name"`
	}
	if err := json.Unmarshal(data, &head); err != nil {
		return nil, fmt.Errorf("hook: decoding the event: %w", err)
	}
	if head.HookEventName == "" {
		return nil, ErrNoEventName
	}
	newEvent, ok := decoders[head.HookEventName]
	if !ok {
		return nil, fmt.Errorf("%w: %q", ErrUnknownEvent, head.HookEventName)
	}
	e := newEvent()
	if err := json.Unmarshal(data, e); err != nil {
		return nil, fmt.Errorf("hook: decoding %s: %w", head.HookEventName, err)
	}
	return e, nil
}
