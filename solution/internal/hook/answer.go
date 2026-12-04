package hook

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"strings"
)

type answerKind int

const (
	noAnswer answerKind = iota
	contextAnswer
	allowAnswer
	denyAnswer
	continueAnswer
)

func (k answerKind) String() string {
	return [...]string{"no answer", "context", "allow", "deny", "continue"}[k]
}

// Answer is what a handler tells Claude Code about an event. The zero
// Answer says nothing. The dispatcher refuses an answer the event cannot
// take, so a handler's mistake never reaches Claude Code.
type Answer struct {
	kind answerKind
	text string
}

// AddContext adds text to Claude's context. It answers SessionStart,
// UserPromptSubmit, PostToolUse and PostToolUseFailure. Claude Code caps the
// text at 10,000 characters; past that it saves the text to a file and
// shows Claude a preview. Blank text is no answer.
func AddContext(text string) Answer {
	if strings.TrimSpace(text) == "" {
		return Answer{}
	}
	return Answer{kind: contextAnswer, text: valid(text)}
}

// Allow lets a tool call run without asking the person. It answers
// PreToolUse.
func Allow() Answer {
	return Answer{kind: allowAnswer}
}

// Deny stops a tool call before it runs. Claude sees the reason word for
// word, so it should say what to do instead. It answers PreToolUse.
func Deny(reason string) Answer {
	return Answer{kind: denyAnswer, text: valid(reason)}
}

// Continue asks Claude to go on instead of ending its turn, with the reason
// as its instruction. It answers Stop, and is refused when Claude is already
// going on because a Stop hook asked it to, so Claude is asked at most once.
func Continue(reason string) Answer {
	return Answer{kind: continueAnswer, text: valid(reason)}
}

// valid replaces each byte of s that is not valid UTF-8 with U+FFFD, which
// JSON can carry.
func valid(s string) string {
	return strings.ToValidUTF8(s, "�")
}

// output is the JSON a hook prints. Only the fields the answers use are
// here.
type output struct {
	Decision           string    `json:"decision,omitempty"`
	Reason             string    `json:"reason,omitempty"`
	HookSpecificOutput *specific `json:"hookSpecificOutput,omitempty"`
}

type specific struct {
	HookEventName            string `json:"hookEventName"`
	AdditionalContext        string `json:"additionalContext,omitempty"`
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
}

// encode returns a as the line to print in answer to e, or nil for no
// answer.
func (a Answer) encode(e Event) ([]byte, error) {
	name := e.common().HookEventName
	var out output
	switch a.kind {
	case noAnswer:
		return nil, nil
	case contextAnswer:
		switch e.(type) {
		case *SessionStart, *UserPromptSubmit, *PostToolUse, *PostToolUseFailure:
		default:
			return nil, fmt.Errorf("hook: %v is no answer to %s", a.kind, name)
		}
		out.HookSpecificOutput = &specific{HookEventName: name, AdditionalContext: a.text}
	case allowAnswer, denyAnswer:
		if _, ok := e.(*PreToolUse); !ok {
			return nil, fmt.Errorf("hook: %v is no answer to %s", a.kind, name)
		}
		s := &specific{HookEventName: name, PermissionDecision: "allow"}
		if a.kind == denyAnswer {
			if strings.TrimSpace(a.text) == "" {
				return nil, errors.New("hook: a deny needs a reason, which Claude sees")
			}
			s.PermissionDecision, s.PermissionDecisionReason = "deny", a.text
		}
		out.HookSpecificOutput = s
	case continueAnswer:
		stop, ok := e.(*Stop)
		if !ok {
			return nil, fmt.Errorf("hook: %v is no answer to %s", a.kind, name)
		}
		if strings.TrimSpace(a.text) == "" {
			return nil, errors.New("hook: continue needs a reason, which Claude sees")
		}
		if stop.StopHookActive {
			return nil, errors.New("hook: Claude is already going on because of a Stop hook (stop_hook_active), so it is not asked again")
		}
		out.Decision, out.Reason = "block", a.text
	}
	data, err := json.Marshal(out)
	if err != nil {
		return nil, fmt.Errorf("hook: encoding the answer: %w", err)
	}
	return append(data, '\n'), nil
}
