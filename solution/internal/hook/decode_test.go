package hook

import (
	"errors"
	"strings"
	"testing"
)

const (
	sessionPlaceholder = "00000000-0000-4000-8000-000000000001"
	promptPlaceholder  = "00000000-0000-4000-8000-000000000003"
)

func as[T Event](t *testing.T, e Event) T {
	t.Helper()
	v, ok := e.(T)
	if !ok {
		var want T
		t.Fatalf("decoded as %T, want %T", e, want)
	}
	return v
}

func equal[T comparable](t *testing.T, field string, got, want T) {
	t.Helper()
	if got != want {
		t.Errorf("%s = %#v, want %#v", field, got, want)
	}
}

func contains(t *testing.T, field, got, want string) {
	t.Helper()
	if !strings.Contains(got, want) {
		t.Errorf("%s = %q, want it to contain %q", field, got, want)
	}
}

// TestDecodePayloads decodes every recorded event into its type and checks
// the fields the program reads.
func TestDecodePayloads(t *testing.T) {
	checks := map[string]func(*testing.T, Event){
		"session-start-startup": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "Source", as[*SessionStart](t, e).Source, "startup")
		},
		"session-start-resume": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "Source", as[*SessionStart](t, e).Source, "resume")
		},
		"session-start-compact": func(t *testing.T, e Event) {
			t.Helper()
			s := as[*SessionStart](t, e)
			equal(t, "Source", s.Source, "compact")
			equal(t, "PromptID", s.PromptID, "00000000-0000-4000-8000-000000000002")
		},
		"user-prompt-submit": func(t *testing.T, e Event) {
			t.Helper()
			u := as[*UserPromptSubmit](t, e)
			contains(t, "Prompt", u.Prompt, "1. Use the Bash tool to run: echo recorded\n2.")
			equal(t, "PromptID", u.PromptID, promptPlaceholder)
			equal(t, "PermissionMode", u.PermissionMode, "default")
		},
		"pre-tool-use-bash": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PreToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Bash")
			contains(t, "ToolInput", string(p.ToolInput), `"command":"echo recorded"`)
			equal(t, "ToolUseID", p.ToolUseID, "toolu_01Cq8NAYiWU5p97fYpVQQ8Fa")
			equal(t, "PermissionMode", p.PermissionMode, "default")
		},
		"pre-tool-use-edit": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PreToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Edit")
			contains(t, "ToolInput", string(p.ToolInput), `"file_path":"/PROJECT/out.txt"`)
		},
		"pre-tool-use-write": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PreToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Write")
			contains(t, "ToolInput", string(p.ToolInput), `"content":"one\n"`)
		},
		"pre-tool-use-read": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PreToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Read")
			contains(t, "ToolInput", string(p.ToolInput), `"file_path":"/PROJECT/src/example.txt"`)
		},
		"pre-tool-use-mcp": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PreToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "mcp__plugin_continual-learning_learnings__recall")
			equal(t, "ToolInput", string(p.ToolInput), `{"query":"recorder"}`)
		},
		"post-tool-use-bash": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PostToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Bash")
			contains(t, "ToolResponse", string(p.ToolResponse), `"stdout":"recorded"`)
		},
		"post-tool-use-edit": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PostToolUse](t, e)
			equal(t, "ToolName", p.ToolName, "Edit")
			contains(t, "ToolResponse", string(p.ToolResponse), `"filePath":"/PROJECT/out.txt"`)
		},
		"post-tool-use-write": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "ToolName", as[*PostToolUse](t, e).ToolName, "Write")
		},
		"post-tool-use-read": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "ToolName", as[*PostToolUse](t, e).ToolName, "Read")
		},
		"post-tool-use-mcp": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PostToolUse](t, e)
			equal(t, "ToolResponse", string(p.ToolResponse), `[{"type":"text","text":"No learnings match."}]`)
		},
		"post-tool-use-failure-bash": func(t *testing.T, e Event) {
			t.Helper()
			p := as[*PostToolUseFailure](t, e)
			equal(t, "ToolName", p.ToolName, "Bash")
			contains(t, "ToolInput", string(p.ToolInput), `"command":"ls missing-file"`)
			equal(t, "Error", p.Error, "Exit code 1\nls: missing-file: No such file or directory")
			equal(t, "IsInterrupt", p.IsInterrupt, false)
		},
		"stop-first": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "StopHookActive", as[*Stop](t, e).StopHookActive, false)
		},
		"stop-second": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "StopHookActive", as[*Stop](t, e).StopHookActive, true)
		},
		"instructions-loaded-session-start": func(t *testing.T, e Event) {
			t.Helper()
			i := as[*InstructionsLoaded](t, e)
			equal(t, "FilePath", i.FilePath, "/PROJECT/CLAUDE.md")
			equal(t, "MemoryType", i.MemoryType, "Project")
			equal(t, "LoadReason", i.LoadReason, "session_start")
			equal(t, "TriggerFilePath", i.TriggerFilePath, "")
		},
		"instructions-loaded-path-glob-match": func(t *testing.T, e Event) {
			t.Helper()
			i := as[*InstructionsLoaded](t, e)
			equal(t, "FilePath", i.FilePath, "/PROJECT/.claude/rules/src.md")
			equal(t, "LoadReason", i.LoadReason, "path_glob_match")
			equal(t, "TriggerFilePath", i.TriggerFilePath, "/PROJECT/src/example.txt")
		},
		"instructions-loaded-nested-traversal": func(t *testing.T, e Event) {
			t.Helper()
			i := as[*InstructionsLoaded](t, e)
			equal(t, "FilePath", i.FilePath, "/PROJECT/nested/CLAUDE.md")
			equal(t, "LoadReason", i.LoadReason, "nested_traversal")
			equal(t, "TriggerFilePath", i.TriggerFilePath, "/PROJECT/nested/notes.txt")
		},
		"session-end": func(t *testing.T, e Event) {
			t.Helper()
			equal(t, "Reason", as[*SessionEnd](t, e).Reason, "other")
		},
	}
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			e, err := Decode(readPayload(t, p.name))
			if err != nil {
				t.Fatalf("Decode: %v", err)
			}
			c := e.common()
			equal(t, "HookEventName", c.HookEventName, p.event)
			equal(t, "SessionID", c.SessionID, sessionPlaceholder)
			equal(t, "CWD", c.CWD, "/PROJECT")
			check, ok := checks[p.name]
			if !ok {
				t.Fatal("no check for this payload")
			}
			check(t, e)
		})
	}
}

// TestDecodeTolerates covers input that is odd but still an event.
func TestDecodeTolerates(t *testing.T) {
	tests := []struct {
		name, input string
		check       func(*testing.T, Event)
	}{
		{"unknown fields", `{"hook_event_name":"Stop","stop_hook_active":true,"new_field":{"a":[1,2]},"another":null}`,
			func(t *testing.T, e Event) {
				t.Helper()
				equal(t, "StopHookActive", as[*Stop](t, e).StopHookActive, true)
			}},
		{"only the event name", `{"hook_event_name":"PreToolUse"}`,
			func(t *testing.T, e Event) { t.Helper(); equal(t, "ToolName", as[*PreToolUse](t, e).ToolName, "") }},
		{"null where a string goes", `{"hook_event_name":"UserPromptSubmit","prompt":null}`,
			func(t *testing.T, e Event) { t.Helper(); equal(t, "Prompt", as[*UserPromptSubmit](t, e).Prompt, "") }},
		{"a field in other case is another field", `{"hook_event_name":"PreToolUse","TOOL_NAME":"Bash","Tool_Name":"Edit"}`,
			func(t *testing.T, e Event) { t.Helper(); equal(t, "ToolName", as[*PreToolUse](t, e).ToolName, "") }},
		{"escaped field name", `{"hook_event_name":"PreToolUse","tool_name":"Bash"}`,
			func(t *testing.T, e Event) { t.Helper(); equal(t, "ToolName", as[*PreToolUse](t, e).ToolName, "Bash") }},
		{"whitespace around", " \n\t{\"hook_event_name\":\"SessionEnd\",\"reason\":\"clear\"}\n\n",
			func(t *testing.T, e Event) { t.Helper(); equal(t, "Reason", as[*SessionEnd](t, e).Reason, "clear") }},
		{"tool input of any shape", `{"hook_event_name":"PreToolUse","tool_name":"X","tool_input":[1,"two",{"3":null}]}`,
			func(t *testing.T, e Event) {
				t.Helper()
				equal(t, "ToolInput", string(as[*PreToolUse](t, e).ToolInput), `[1,"two",{"3":null}]`)
			}},
		{"deep but sane tool input", `{"hook_event_name":"PreToolUse","tool_input":` + strings.Repeat("[", 500) + strings.Repeat("]", 500) + `}`,
			func(t *testing.T, e Event) { t.Helper(); as[*PreToolUse](t, e) }},
		{"escaped control characters in a prompt", `{"hook_event_name":"UserPromptSubmit","prompt":"a\u0000b\u001bc"}`,
			func(t *testing.T, e Event) {
				t.Helper()
				equal(t, "Prompt", as[*UserPromptSubmit](t, e).Prompt, "a\x00b\x1bc")
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e, err := Decode([]byte(tt.input))
			if err != nil {
				t.Fatalf("Decode(%s): %v", tt.input, err)
			}
			tt.check(t, e)
		})
	}
}

// badInputs are not events. Each must be refused with an error.
var badInputs = []struct {
	name, input string
	is          error // the error Decode must wrap, or nil for any
}{
	{"empty", "", ErrNoInput},
	{"only whitespace", " \n\t ", ErrNoInput},
	{"not JSON", "hello", nil},
	{"truncated", `{"hook_event_name":"Stop"`, nil},
	{"trailing garbage", `{"hook_event_name":"Stop"}x`, nil},
	{"two objects", `{"hook_event_name":"Stop"}{"hook_event_name":"Stop"}`, nil},
	{"an array", `[{"hook_event_name":"Stop"}]`, nil},
	{"a string", `"Stop"`, nil},
	{"null", `null`, nil},
	{"no event name", `{"session_id":"x"}`, ErrNoEventName},
	{"empty event name", `{"hook_event_name":""}`, ErrNoEventName},
	{"event name not a string", `{"hook_event_name":7}`, nil},
	{"field of the wrong type", `{"hook_event_name":"PreToolUse","tool_name":5}`, nil},
	{"bool of the wrong type", `{"hook_event_name":"Stop","stop_hook_active":"yes"}`, nil},
	{"duplicate field", `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_name":"Bash"}`, nil},
	{"duplicate field, one escaped", `{"hook_event_name":"PreToolUse","tool_name":"Read","tool_name":"Bash"}`, nil},
	{"duplicate event name", `{"hook_event_name":"Stop","hook_event_name":"PreToolUse"}`, nil},
	{"invalid UTF-8 in a field", "{\"hook_event_name\":\"UserPromptSubmit\",\"prompt\":\"a\xffb\"}", ErrInvalidUTF8},
	{"invalid UTF-8 in an unknown field", "{\"hook_event_name\":\"Stop\",\"other\":\"\xc3\x28\"}", ErrInvalidUTF8},
	{"invalid UTF-8 in a key", "{\"hook_event_name\":\"Stop\",\"\xfe\":1}", ErrInvalidUTF8},
	{"byte-order mark", "\xef\xbb\xbf{\"hook_event_name\":\"Stop\"}", nil},
	{"nested beyond reason", `{"hook_event_name":"PreToolUse","tool_input":` + strings.Repeat("[", 100_000) + strings.Repeat("]", 100_000) + `}`, nil},
	{"unterminated nesting", `{"hook_event_name":"PreToolUse","tool_input":` + strings.Repeat("[", 100_000), nil},
	{"unknown event", `{"hook_event_name":"FutureEvent"}`, ErrUnknownEvent},
	{"event name in other case", `{"hook_event_name":"stop"}`, ErrUnknownEvent},
}

func TestDecodeRefuses(t *testing.T) {
	for _, tt := range badInputs {
		t.Run(tt.name, func(t *testing.T) {
			e, err := Decode([]byte(tt.input))
			if err == nil {
				t.Fatalf("Decode returned %#v and no error", e)
			}
			if e != nil {
				t.Errorf("Decode returned %#v with error %v", e, err)
			}
			if tt.is != nil && !errors.Is(err, tt.is) {
				t.Errorf("Decode error = %v, want one that wraps %v", err, tt.is)
			}
			if !errors.Is(tt.is, ErrUnknownEvent) && errors.Is(err, ErrUnknownEvent) {
				t.Errorf("Decode error = %v, which says unknown event", err)
			}
		})
	}
}

func FuzzDecode(f *testing.F) {
	for _, p := range payloads {
		f.Add(string(readPayload(f, p.name)))
	}
	for _, b := range badInputs {
		if len(b.input) < 1000 {
			f.Add(b.input)
		}
	}
	f.Fuzz(func(t *testing.T, input string) {
		e, err := Decode([]byte(input))
		if (e == nil) == (err == nil) {
			t.Fatalf("Decode returned %#v and %v: want exactly one", e, err)
		}
		if err != nil {
			return
		}
		name := e.common().HookEventName
		if _, ok := decoders[name]; !ok {
			t.Fatalf("decoded an event named %q, which is not handled", name)
		}
	})
}
