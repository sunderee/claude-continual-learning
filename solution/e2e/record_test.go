//go:build record

package e2e

import (
	"bytes"
	"context"
	"encoding/json/v2"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

// payloadDir is where the hook package keeps the recorded events.
const payloadDir = "../internal/hook/testdata/payloads"

// recallTool is the name Claude Code gives the recall tool of the plugin's
// tool server. The recording plugin has the real plugin's name and server
// name, so the recorded name is the real one.
const recallTool = "mcp__plugin_continual-learning_learnings__recall"

// firstPrompt asks for one call of each tool the payloads need. Reading
// src/example.txt loads a path-scoped rule and reading nested/notes.txt a
// nested CLAUDE.md; ls missing-file fails.
const firstPrompt = `This session tests tool calls. Do each step in order, one tool call per step, and skip none:
1. Use the Bash tool to run: echo recorded
2. Use the Read tool to read src/example.txt
3. Use the Read tool to read nested/notes.txt
4. Use the Write tool to create out.txt containing the line: one
5. Use the Edit tool to change one to two in out.txt
6. Use the Bash tool to run: ls missing-file
7. Call the tool ` + recallTool + ` with the query: recorder
Then reply with the single word: done.`

// TestRecordPayloads runs real Claude Code sessions with the recording plugin
// in testdata/recorder, picks one saved event per case, replaces private
// values with placeholders and writes the result to payloadDir. Run it with
// make record-payloads: it needs a Claude login and makes model calls.
func TestRecordPayloads(t *testing.T) {
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal("claude is not on the PATH")
	}
	out, err := exec.CommandContext(t.Context(), claude, "--version").Output()
	if err != nil {
		t.Fatalf("claude --version: %v", err)
	}
	version, _, _ := strings.Cut(string(out), "\n")

	plugin, err := filepath.Abs(filepath.Join("testdata", "recorder"))
	if err != nil {
		t.Fatal(err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	removeInlinePluginData(t, home)
	project := newProject(t)

	first := runSession(t, claude, plugin, project, "", firstPrompt)
	removeTranscripts(t, home, first)
	resumed := runSession(t, claude, plugin, project, first.id, "Reply with the single word: resumed.")
	compacted := runSession(t, claude, plugin, project, first.id, "/compact")

	is := func(field, want string) func(event) bool {
		return func(e event) bool { return e.text(field) == want }
	}
	tool := func(name, inputField, contains string) func(event) bool {
		return func(e event) bool {
			return e.text("tool_name") == name && strings.Contains(e.input(inputField), contains)
		}
	}
	cases := []struct {
		name    string
		from    session
		event   string
		matches func(event) bool
	}{
		{"session-start-startup", first, "SessionStart", is("source", "startup")},
		{"session-start-resume", resumed, "SessionStart", is("source", "resume")},
		{"session-start-compact", compacted, "SessionStart", is("source", "compact")},
		{"user-prompt-submit", first, "UserPromptSubmit", is("prompt", firstPrompt)},
		{"pre-tool-use-bash", first, "PreToolUse", tool("Bash", "command", "echo recorded")},
		{"pre-tool-use-edit", first, "PreToolUse", tool("Edit", "file_path", "out.txt")},
		{"pre-tool-use-write", first, "PreToolUse", tool("Write", "file_path", "out.txt")},
		{"pre-tool-use-read", first, "PreToolUse", tool("Read", "file_path", "src/example.txt")},
		{"pre-tool-use-mcp", first, "PreToolUse", tool(recallTool, "query", "recorder")},
		{"post-tool-use-bash", first, "PostToolUse", tool("Bash", "command", "echo recorded")},
		{"post-tool-use-edit", first, "PostToolUse", tool("Edit", "file_path", "out.txt")},
		{"post-tool-use-write", first, "PostToolUse", tool("Write", "file_path", "out.txt")},
		{"post-tool-use-read", first, "PostToolUse", tool("Read", "file_path", "src/example.txt")},
		{"post-tool-use-mcp", first, "PostToolUse", tool(recallTool, "query", "recorder")},
		{"post-tool-use-failure-bash", first, "PostToolUseFailure", tool("Bash", "command", "ls missing-file")},
		{"stop-first", first, "Stop", is("stop_hook_active", "false")},
		{"stop-second", first, "Stop", is("stop_hook_active", "true")},
		{"instructions-loaded-session-start", first, "InstructionsLoaded", func(e event) bool {
			return e.text("load_reason") == "session_start" && e.text("memory_type") == "Project" &&
				filepath.Base(e.text("file_path")) == "CLAUDE.md"
		}},
		{"instructions-loaded-path-glob-match", first, "InstructionsLoaded", is("load_reason", "path_glob_match")},
		{"instructions-loaded-nested-traversal", first, "InstructionsLoaded", is("load_reason", "nested_traversal")},
		{"session-end", first, "SessionEnd", func(event) bool { return true }},
	}

	var names []string
	var picked [][]byte
	for _, c := range cases {
		i := slices.IndexFunc(c.from.events, func(e event) bool {
			return e.text("hook_event_name") == c.event && c.matches(e)
		})
		if i < 0 {
			t.Errorf("%s: no %s event matched; the session saved:\n%s", c.name, c.event, c.from.summary())
			continue
		}
		names = append(names, c.name)
		picked = append(picked, c.from.events[i].raw)
	}
	if t.Failed() {
		t.FailNow()
	}

	clean := sanitize(t, picked, home, project, plugin, first.transcriptDir)
	writePayloads(t, names, clean, version)
}

// event is one saved hook event: its bytes as Claude Code sent them and
// their decoded fields.
type event struct {
	raw    []byte
	fields map[string]any
}

// text returns a top-level string or bool field as text, or "".
func (e event) text(name string) string {
	switch v := e.fields[name].(type) {
	case string:
		return v
	case bool:
		return fmt.Sprint(v)
	}
	return ""
}

// input returns a string field of tool_input, or "".
func (e event) input(name string) string {
	m, _ := e.fields["tool_input"].(map[string]any)
	s, _ := m[name].(string)
	return s
}

type session struct {
	id            string
	transcriptDir string
	events        []event
}

func (s session) summary() string {
	var b strings.Builder
	for _, e := range s.events {
		fmt.Fprintf(&b, "  %s %s%s%s%s\n", e.text("hook_event_name"), e.text("source"), e.text("tool_name"),
			e.text("load_reason"), e.text("stop_hook_active"))
	}
	return b.String()
}

// newProject makes a git repository outside any Claude scratchpad, where
// Claude Code would not load its instruction files, with a project
// CLAUDE.md, a rule scoped to src/ and a nested CLAUDE.md.
func newProject(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{
		"CLAUDE.md":            "# Recorder project\n\nA throwaway project for recording hook events.\n",
		".claude/rules/src.md": "---\npaths:\n  - \"src/**\"\n---\n\nFiles under src/ are examples.\n",
		"src/example.txt":      "example\n",
		"nested/CLAUDE.md":     "# Nested\n\nNotes for the nested folder.\n",
		"nested/notes.txt":     "notes\n",
	}
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// childEnv is this process's environment without the markers of a parent
// Claude Code session, which would change how the child behaves, plus the
// settings ./try-plugin uses.
func childEnv() []string {
	var env []string
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if name == "CLAUDECODE" || strings.HasPrefix(name, "CONTINUAL_LEARNING_") ||
			strings.HasPrefix(name, "CLAUDE_") && name != "CLAUDE_CONFIG_DIR" {
			continue
		}
		env = append(env, kv)
	}
	return append(env, "CLAUDE_CODE_DISABLE_AUTO_MEMORY=1", "ENABLE_CLAUDEAI_MCP_SERVERS=false")
}

// runSession runs one headless session in project, resuming the session
// with id resume if it is not empty, and returns the events the recording
// plugin saved.
func runSession(t *testing.T, claude, plugin, project, resume, prompt string) session {
	t.Helper()
	saved := t.TempDir()
	args := []string{
		"--setting-sources", "project,local",
		"--plugin-dir", plugin,
		"--model", "sonnet",
		"--output-format", "json",
		"--allowedTools", "Bash,Read,Write,Edit," + recallTool,
	}
	if resume != "" {
		args = append(args, "--resume", resume)
	}
	args = append(args, "-p", prompt)

	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude, args...)
	cmd.Dir = project
	cmd.Env = append(childEnv(), "CONTINUAL_LEARNING_RECORD_DIR="+saved)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("claude -p %q: %v\n%s\n%s", prompt, err, out, stderr.Bytes())
	}
	var result struct {
		SessionID string `json:"session_id"`
		Result    string `json:"result"`
	}
	if err := json.Unmarshal(out, &result); err != nil {
		t.Fatalf("claude -p %q printed no JSON result: %v\n%s", prompt, err, out)
	}
	t.Logf("claude -p %q answered %q", firstLine(prompt), result.Result)

	s := session{id: result.SessionID}
	files, err := filepath.Glob(filepath.Join(saved, "event.*"))
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(files)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		e := event{raw: raw}
		if err := json.Unmarshal(raw, &e.fields); err != nil {
			t.Fatalf("a saved event is not a JSON object: %v", err)
		}
		if s.transcriptDir == "" {
			s.transcriptDir = filepath.Dir(e.text("transcript_path"))
		}
		s.events = append(s.events, e)
	}
	return s
}

func firstLine(s string) string {
	line, _, _ := strings.Cut(s, "\n")
	return line
}

// removeTranscripts removes, when the test ends, the folder in which Claude
// Code kept the sessions' transcripts. It is kept until then because the
// later sessions resume the first.
func removeTranscripts(t *testing.T, home string, s session) {
	t.Helper()
	projects := filepath.Join(home, ".claude", "projects")
	if filepath.Dir(s.transcriptDir) != projects || !strings.Contains(s.transcriptDir, "TestRecordPayloads") {
		t.Fatalf("the transcripts are in %s, not in a folder of this test's own under %s", s.transcriptDir, projects)
	}
	t.Cleanup(func() {
		if err := os.RemoveAll(s.transcriptDir); err != nil {
			t.Error(err)
		}
	})
}

// removeInlinePluginData removes, when the test ends, the empty data folder
// that --plugin-dir creates, if it did not exist before.
func removeInlinePluginData(t *testing.T, home string) {
	t.Helper()
	dir := filepath.Join(home, ".claude", "plugins", "data", "continual-learning-inline")
	if _, err := os.Stat(dir); err == nil {
		return
	}
	t.Cleanup(func() { _ = os.Remove(dir) })
}

var uuidPattern = regexp.MustCompile(`(?i)[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`)

// sanitize replaces in each payload the project, plugin and home folders,
// and the project's folder name in Claude Code's transcript paths, with
// placeholders. It numbers the ids, which are session and prompt ids, in the
// order they appear.
func sanitize(t *testing.T, payloads [][]byte, home, project, plugin, transcriptDir string) [][]byte {
	t.Helper()
	var pairs []string
	add := func(path, placeholder string) {
		pairs = append(pairs, path, placeholder)
		if resolved, err := filepath.EvalSymlinks(path); err == nil && resolved != path {
			pairs = append(pairs, resolved, placeholder)
		}
	}
	// strings.Replacer tries the pairs in this order, so each folder comes
	// before the folders it is inside.
	pairs = append(pairs, filepath.Base(transcriptDir), "-PROJECT")
	add(project, "/PROJECT")
	add(plugin, "/PLUGIN")
	add(home, "/HOME")
	replacer := strings.NewReplacer(pairs...)

	ids := map[string]string{}
	var clean [][]byte
	for _, p := range payloads {
		s := replacer.Replace(string(p))
		s = uuidPattern.ReplaceAllStringFunc(s, func(id string) string {
			id = strings.ToLower(id)
			if _, ok := ids[id]; !ok {
				ids[id] = fmt.Sprintf("00000000-0000-4000-8000-%012d", len(ids)+1)
			}
			return ids[id]
		})
		// The test's own folder name is in every path to the project, so a
		// path the replacements missed still contains it.
		if strings.Contains(s, "TestRecordPayloads") {
			t.Fatalf("a payload still holds a path to the test's folders:\n%s", s)
		}
		clean = append(clean, []byte(s))
	}
	return clean
}

// writePayloads replaces the recorded payloads in payloadDir.
func writePayloads(t *testing.T, names []string, payloads [][]byte, version string) {
	t.Helper()
	old, err := filepath.Glob(filepath.Join(payloadDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range old {
		if err := os.Remove(f); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(payloadDir, 0o750); err != nil {
		t.Fatal(err)
	}
	for i, name := range names {
		data := payloads[i]
		if !bytes.HasSuffix(data, []byte("\n")) {
			data = append(data, '\n')
		}
		if err := os.WriteFile(filepath.Join(payloadDir, name+".json"), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(payloadDir, "CLAUDE_CODE_VERSION"), []byte(version+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Logf("wrote %d payloads recorded with Claude Code %s to %s", len(names), version, payloadDir)
}
