package hook

import (
	"encoding/json/v2"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// payloadDir holds hook events recorded from a real Claude Code session.
// testdata/payloads/README.md says how to record them again.
const payloadDir = "testdata/payloads"

// payloads lists every recorded event, with the field and value that set it
// apart from the other recordings of the same event.
var payloads = []struct {
	name, event string
	field, want string
}{
	{"session-start-startup", "SessionStart", "source", "startup"},
	{"session-start-resume", "SessionStart", "source", "resume"},
	{"session-start-compact", "SessionStart", "source", "compact"},
	{"user-prompt-submit", "UserPromptSubmit", "", ""},
	{"pre-tool-use-bash", "PreToolUse", "tool_name", "Bash"},
	{"pre-tool-use-edit", "PreToolUse", "tool_name", "Edit"},
	{"pre-tool-use-write", "PreToolUse", "tool_name", "Write"},
	{"pre-tool-use-read", "PreToolUse", "tool_name", "Read"},
	{"pre-tool-use-mcp", "PreToolUse", "tool_name", "mcp__plugin_continual-learning_learnings__recall"},
	{"post-tool-use-bash", "PostToolUse", "tool_name", "Bash"},
	{"post-tool-use-edit", "PostToolUse", "tool_name", "Edit"},
	{"post-tool-use-write", "PostToolUse", "tool_name", "Write"},
	{"post-tool-use-read", "PostToolUse", "tool_name", "Read"},
	{"post-tool-use-mcp", "PostToolUse", "tool_name", "mcp__plugin_continual-learning_learnings__recall"},
	{"post-tool-use-failure-bash", "PostToolUseFailure", "tool_name", "Bash"},
	{"stop-first", "Stop", "stop_hook_active", "false"},
	{"stop-second", "Stop", "stop_hook_active", "true"},
	{"instructions-loaded-session-start", "InstructionsLoaded", "load_reason", "session_start"},
	{"instructions-loaded-path-glob-match", "InstructionsLoaded", "load_reason", "path_glob_match"},
	{"instructions-loaded-nested-traversal", "InstructionsLoaded", "load_reason", "nested_traversal"},
	{"session-end", "SessionEnd", "", ""},
}

func readPayload(tb testing.TB, name string) []byte {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join(payloadDir, name+".json"))
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func TestPayloadsAreAllRecorded(t *testing.T) {
	var want []string
	for _, p := range payloads {
		want = append(want, p.name+".json")
	}
	got, err := filepath.Glob(filepath.Join(payloadDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for i := range got {
		got[i] = filepath.Base(got[i])
	}
	slices.Sort(want)
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Errorf("recorded payloads:\n got %q\nwant %q", got, want)
	}

	version, err := os.ReadFile(filepath.Join(payloadDir, "CLAUDE_CODE_VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`\A[0-9]+\.[0-9]+\.[0-9]+ \(Claude Code\)\n\z`).Match(version) {
		t.Errorf("CLAUDE_CODE_VERSION = %q, want the first line of claude --version", version)
	}
}

func TestPayloadsAreEvents(t *testing.T) {
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			var fields map[string]any
			if err := json.Unmarshal(readPayload(t, p.name), &fields); err != nil {
				t.Fatalf("not a JSON object: %v", err)
			}
			if got := fields["hook_event_name"]; got != p.event {
				t.Errorf("hook_event_name = %#v, want %q", got, p.event)
			}
			if p.field == "" {
				return
			}
			got, ok := fields[p.field]
			if !ok {
				t.Fatalf("no %s field", p.field)
			}
			var text string
			switch v := got.(type) {
			case string:
				text = v
			case bool:
				text = map[bool]string{true: "true", false: "false"}[v]
			default:
				t.Fatalf("%s = %#v, not a string or bool", p.field, got)
			}
			if text != p.want {
				t.Errorf("%s = %q, want %q", p.field, text, p.want)
			}
		})
	}
}

func TestPayloadsArePrivate(t *testing.T) {
	for _, p := range payloads {
		t.Run(p.name, func(t *testing.T) {
			for _, problem := range privacyProblems(string(readPayload(t, p.name))) {
				t.Error(problem)
			}
		})
	}
}

var (
	// A home folder on macOS, Linux or Windows (with JSON's escaped
	// backslashes), followed by a user name. Only the Windows form ignores
	// case, so the /HOME placeholder is not taken for one.
	homePath = regexp.MustCompile(`(/Users/|/home/|(?i:[a-z]:\\\\Users\\\\))[^/\\"]+`)
	email    = regexp.MustCompile(`[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}`)
	// An id in UUID form; longer runs of hex digits at either end are part
	// of the match, so a placeholder with more digits is not taken for one.
	uuid = regexp.MustCompile(`(?i)[0-9a-f]{8,}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12,}`)
	// The placeholder the recorder puts in place of each session and prompt
	// id, numbered in order of appearance.
	placeholderID = regexp.MustCompile(`\A00000000-0000-4000-8000-0000000000[0-9]{2}\z`)
)

// privacyProblems reports what in a recorded payload could identify the
// person or machine that recorded it.
func privacyProblems(payload string) []string {
	var problems []string
	for _, m := range homePath.FindAllString(payload, -1) {
		problems = append(problems, "home folder path "+m)
	}
	for _, m := range email.FindAllString(payload, -1) {
		problems = append(problems, "email address "+m)
	}
	for _, m := range uuid.FindAllString(payload, -1) {
		if !placeholderID.MatchString(m) {
			problems = append(problems, "unsanitised id "+m)
		}
	}
	return problems
}

func TestPrivacyProblems(t *testing.T) {
	tests := []struct {
		name, payload string
		want          []string // a substring of each problem, in order
	}{
		{"placeholders only", `{"session_id":"00000000-0000-4000-8000-000000000001","cwd":"/PROJECT","transcript_path":"/HOME/.claude/projects/-PROJECT/00000000-0000-4000-8000-000000000001.jsonl"}`, nil},
		{"no ids at all", `{"hook_event_name":"Stop","stop_hook_active":false}`, nil},
		{"tool use id", `{"tool_use_id":"toolu_01ABCdef234"}`, nil},
		{"an at sign that is no address", `{"command":"git log @{u}.."}`, nil},

		{"macOS home", `{"cwd":"/Users/alice/project"}`, []string{"/Users/alice"}},
		{"Linux home", `{"cwd":"/home/bob"}`, []string{"/home/bob"}},
		{"Windows home", `{"cwd":"C:\\Users\\carol\\project"}`, []string{`C:\\Users\\carol`}},
		{"home in a tool result", `{"tool_response":{"stdout":"see /Users/dave/notes.txt"}}`, []string{"/Users/dave"}},
		{"email address", `{"prompt":"ask someone@example.com"}`, []string{"someone@example.com"}},
		{"email in a subdomain", `{"prompt":"a.b+tag@mail.example.co.uk"}`, []string{"a.b+tag@mail.example.co.uk"}},
		{"real session id", `{"session_id":"3f2b8c1e-9d4a-4b7e-8f21-0c5d6e7a8b90"}`, []string{"3f2b8c1e-9d4a-4b7e-8f21-0c5d6e7a8b90"}},
		{"upper-case id", `{"prompt_id":"3F2B8C1E-9D4A-4B7E-8F21-0C5D6E7A8B90"}`, []string{"3F2B8C1E"}},
		{"id in a path", `{"transcript_path":"/HOME/.claude/projects/-PROJECT/3f2b8c1e-9d4a-4b7e-8f21-0c5d6e7a8b90.jsonl"}`, []string{"3f2b8c1e"}},
		{"placeholder with extra digits", `{"session_id":"00000000-0000-4000-8000-000000000001ff"}`, []string{"000000000001ff"}},
		{"placeholder with a hex prefix", `{"session_id":"ab00000000-0000-4000-8000-000000000001"}`, []string{"ab00000000"}},
		{"Linux home in capitals is no home", `{"cwd":"/HOME/x"}`, nil},
		{"everything at once", `{"cwd":"/home/eve","prompt":"eve@example.org","session_id":"aaaaaaaa-bbbb-4ccc-8ddd-eeeeeeeeeeee"}`,
			[]string{"/home/eve", "eve@example.org", "aaaaaaaa-bbbb"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := privacyProblems(tt.payload)
			if len(got) != len(tt.want) {
				t.Fatalf("privacyProblems(%s) = %q, want %d problems", tt.payload, got, len(tt.want))
			}
			for i, w := range tt.want {
				if !strings.Contains(got[i], w) {
					t.Errorf("problem %d = %q, want it to name %q", i, got[i], w)
				}
			}
		})
	}
}
