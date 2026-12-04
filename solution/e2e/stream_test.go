package e2e

import (
	"bytes"
	"os"
	"strings"
	"testing"
)

// recallTool is the name Claude Code gives the recall tool of the plugin's
// tool server. The recording plugin has the real plugin's name and server
// name, so the recorded name is the real one.
const recallTool = "mcp__plugin_continual-learning_learnings__recall"

func readStream(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile("testdata/streams/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// TestParseStream reads a real session's stream, reduced to the fields the
// parser reads: a project hook gave a marker at session start, a project
// hook denied a shell command, and the plugin's recall stub answered.
func TestParseStream(t *testing.T) {
	r, err := parseStream(bytes.NewReader(readStream(t, "marker-denial-and-tool.jsonl")))
	if err != nil {
		t.Fatal(err)
	}
	if r.version != "2.1.336" {
		t.Errorf("version = %q", r.version)
	}
	if got := r.servers["plugin:continual-learning:learnings"]; got != "connected" {
		t.Errorf("the plugin's server is %q, want connected", got)
	}
	if got := r.hookOutputs("SessionStart"); len(got) != 2 || got[0] != "The marker for this session is MARK-7Q2Z.\n" || got[1] != "" {
		t.Errorf("SessionStart hook outputs = %q", got)
	}
	if got := r.hookOutputs("Stop"); len(got) != 0 {
		t.Errorf("Stop hook outputs = %q, want none", got)
	}

	var names []string
	for _, c := range r.calls {
		names = append(names, c.name)
	}
	if strings.Join(names, " ") != "Bash "+recallTool {
		t.Errorf("calls = %q", names)
	}
	bash, ok := r.call("Bash")
	if !ok || !bash.isError || bash.result != "PreToolUse:Bash hook error: Rule L-test: no shell here." || !strings.Contains(string(bash.input), `"echo hi"`) {
		t.Errorf("Bash call = %+v", bash)
	}
	recall, ok := r.call(recallTool)
	if !ok || !recall.isError || recall.result != "recall is not built yet in this version of the plugin" {
		t.Errorf("recall call = %+v", recall)
	}
	if _, ok := r.call("Write"); ok {
		t.Error("found a Write call that did not happen")
	}

	if len(r.denials) != 1 {
		t.Fatalf("denials = %+v, want one", r.denials)
	}
	d, ok := r.denied("Bash")
	if !ok || d.reason != "PreToolUse:Bash hook error: Rule L-test: no shell here." || !strings.Contains(string(d.input), `"echo hi"`) {
		t.Errorf("Bash denial = %+v", d)
	}
	if _, ok := r.denied(recallTool); ok {
		t.Error("recall is reported denied; it ran and failed")
	}

	if !strings.HasPrefix(r.answer, "The session marker is MARK-7Q2Z.") || r.isError || r.subtype != "success" {
		t.Errorf("answer %q, isError %v, subtype %q", r.answer, r.isError, r.subtype)
	}
}

// TestParseStreamPermissionDenial: a call Claude Code denies for want of
// permission, as it reports it with no hook involved.
func TestParseStreamPermissionDenial(t *testing.T) {
	stream := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"Write","input":{"file_path":"a.txt","content":"x"}}]}}
{"type":"system","subtype":"permission_denied","tool_name":"Write","tool_use_id":"toolu_01","message":"Claude requested permissions to use Write, but you haven't granted it yet."}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"Claude requested permissions to use Write, but you haven't granted it yet.","is_error":true}]}}
{"type":"result","subtype":"success","is_error":false,"result":"I could not write the file.","permission_denials":[{"tool_name":"Write","tool_use_id":"toolu_01","tool_input":{"file_path":"a.txt","content":"x"}}]}
`
	r, err := parseStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := r.denied("Write"); !ok || !strings.Contains(d.reason, "haven't granted it") {
		t.Errorf("denials = %+v", r.denials)
	}
}

// TestParseStreamTolerates: what may change between Claude Code versions
// without changing what a scenario checks.
func TestParseStreamTolerates(t *testing.T) {
	const result = `{"type":"result","subtype":"success","is_error":false,"result":"done","permission_denials":[]}`
	long := strings.Repeat("x", 2<<20)
	tests := []struct {
		name, stream string
		check        func(t *testing.T, r *report)
	}{
		{"unknown line types and fields", `{"type":"brand_new","x":1}
{"type":"system","subtype":"brand_new"}
{"type":"assistant","message":{"role":"assistant","model":"m","content":[{"type":"thinking","thinking":"..."},{"type":"text","text":"hi","citations":null}]},"parent_tool_use_id":null}
` + result, nil},
		{"blank lines", "\n" + result + "\n\n", nil},
		{"a result for an unknown call", `{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_99","content":"x"}]}}
` + result, func(t *testing.T, r *report) {
			t.Helper()
			if len(r.calls) != 0 {
				t.Errorf("calls = %+v", r.calls)
			}
		}},
		{"a result as content blocks", `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"Read","input":{}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":[{"type":"text","text":"one "},{"type":"image","source":{}},{"type":"text","text":"two"}]}]}}
` + result, func(t *testing.T, r *report) {
			t.Helper()
			if c, ok := r.call("Read"); !ok || c.result != "one two" || c.isError {
				t.Errorf("Read call = %+v", c)
			}
		}},
		{"a user message that is plain text", `{"type":"user","message":{"role":"user","content":"hello"}}
` + result, nil},
		{"a 2 MiB line", `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"Read","input":{}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"` + long + `"}]}}
` + result, func(t *testing.T, r *report) {
			t.Helper()
			if c, _ := r.call("Read"); len(c.result) != len(long) {
				t.Errorf("result has %d bytes, want %d", len(c.result), len(long))
			}
		}},
		{"no final newline", result, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r, err := parseStream(strings.NewReader(tt.stream))
			if err != nil {
				t.Fatal(err)
			}
			if r.answer != "done" {
				t.Errorf("answer = %q", r.answer)
			}
			if tt.check != nil {
				tt.check(t, r)
			}
		})
	}
}

// TestParseStreamRefuses: a stream the parser cannot vouch for is an error,
// so a scenario never passes on a misread session.
func TestParseStreamRefuses(t *testing.T) {
	const result = `{"type":"result","subtype":"success","is_error":false,"result":"done","permission_denials":[]}`
	tests := []struct{ name, stream string }{
		{"nothing", ""},
		{"no result: the session was cut off", `{"type":"system","subtype":"init","claude_code_version":"2.1.336","mcp_servers":[]}`},
		{"two results", result + "\n" + result},
		{"a line that is not JSON", "Error: something went wrong\n" + result},
		{"a line that is a list", "[1,2]\n" + result},
		{"a line with no type", `{"message":{}}` + "\n" + result},
		{"invalid UTF-8", "{\"type\":\"assistant\",\"message\":{\"role\":\"assistant\",\"content\":[{\"type\":\"text\",\"text\":\"\xff\"}]}}\n" + result},
		{"an assistant message that is text", `{"type":"assistant","message":"hello"}` + "\n" + result},
		{"a tool use with no name", `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","input":{}}]}}` + "\n" + result},
		{"denials that are not a list", `{"type":"result","subtype":"success","is_error":false,"result":"done","permission_denials":{}}`},
		{"a result with no text", `{"type":"result","subtype":"success","is_error":false}`},
		{"MCP servers that are not a list", `{"type":"system","subtype":"init","claude_code_version":"2.1.336","mcp_servers":{}}` + "\n" + result},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if r, err := parseStream(strings.NewReader(tt.stream)); err == nil {
				t.Errorf("parseStream = %+v, want an error", r)
			}
		})
	}
}

func FuzzParseStream(f *testing.F) {
	f.Add(`{"type":"result","subtype":"success","is_error":false,"result":"done","permission_denials":[]}`)
	f.Add(`{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"a","name":"Bash","input":{}}]}}`)
	f.Add(`{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"a","content":[{"type":"text","text":"x"}]}]}}`)
	f.Fuzz(func(t *testing.T, stream string) {
		r, err := parseStream(strings.NewReader(stream))
		if (r == nil) == (err == nil) {
			t.Fatalf("parseStream = %v, %v: want a report or an error", r, err)
		}
	})
}

// TestParseStreamDenialOfASecondCall: the reason belongs to the denied call,
// not to an earlier call of the same tool.
func TestParseStreamDenialOfASecondCall(t *testing.T) {
	stream := `{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_01","name":"Bash","input":{"command":"ls"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_01","content":"README.md","is_error":false}]}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"tool_use","id":"toolu_02","name":"Bash","input":{"command":"npm test"}}]}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","tool_use_id":"toolu_02","content":"PreToolUse:Bash hook error: Rule L-k7q2m9: use pnpm.","is_error":true}]}}
{"type":"result","subtype":"success","is_error":false,"result":"done","permission_denials":[{"tool_name":"Bash","tool_use_id":"toolu_02","tool_input":{"command":"npm test"}}]}
`
	r, err := parseStream(strings.NewReader(stream))
	if err != nil {
		t.Fatal(err)
	}
	if d, ok := r.denied("Bash"); !ok || d.reason != "PreToolUse:Bash hook error: Rule L-k7q2m9: use pnpm." || !strings.Contains(string(d.input), "npm test") {
		t.Errorf("denial = %+v", d)
	}
	if c, _ := r.call("Bash"); c.result != "README.md" {
		t.Errorf("first Bash call = %+v", c)
	}
}
