//go:build e2e

package e2e

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// TestToolsNeedNoPermission runs a headless session with no tools allowed,
// in which Claude calls the plugin's recall tool. With the plugin's hooks,
// the call reaches the tool server and no denial is reported. Without them,
// the same call is denied, which shows that the hook is what lets it through.
func TestToolsNeedNoPermission(t *testing.T) {
	claude, err := exec.LookPath("claude")
	if err != nil {
		t.Fatal("claude is not on the PATH")
	}
	removeInlinePluginData(t)
	project := gitProject(t)

	tests := []struct {
		name       string
		hooks      bool
		wantDenial bool
	}{
		{"with the plugin's hooks", true, false},
		{"without hooks", false, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			plugin := pluginCopy(t, tt.hooks)
			s := runStream(t, claude, plugin, project,
				"Call the recall tool of the learnings server with the query: pnpm. Then reply with the single word: done.")
			if !s.called(recallTool) {
				t.Fatalf("Claude did not call %s; it called %q", recallTool, s.toolUses)
			}
			denied := s.denied(recallTool)
			if denied != tt.wantDenial {
				t.Errorf("denied = %v, want %v; denials %q", denied, tt.wantDenial, s.denials)
			}
			reached := strings.Contains(s.results[recallTool], "not built yet")
			if reached == tt.wantDenial {
				t.Errorf("the tool returned %q; reached the server = %v, want %v", s.results[recallTool], reached, !tt.wantDenial)
			}
			logged, err := os.ReadFile(filepath.Join(project, ".claude", "continual-learning", "errors.log"))
			if !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the program logged errors (%v):\n%s", err, logged)
			}
		})
	}
}

// gitProject makes an empty git repository for a session to run in.
func gitProject(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), "git", "init", "-q")
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	return dir
}

// pluginCopy makes a copy of the plugin with the program built in at
// bin/continual-learning, where the launcher will be, and with its hooks
// only if hooks is true.
func pluginCopy(t *testing.T, hooks bool) string {
	t.Helper()
	dir := t.TempDir()
	files := []string{".claude-plugin/plugin.json", ".mcp.json"}
	if hooks {
		files = append(files, "hooks/hooks.json")
	}
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(name)))
		if err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	build := exec.CommandContext(t.Context(), "go", "build", "-o", filepath.Join(dir, "bin", "continual-learning"), "../cmd/continual-learning")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return dir
}

// stream is what a headless session reported in stream-json.
type stream struct {
	toolUses []string          // tool names in the order Claude called them
	results  map[string]string // the text of the last result of each tool
	denials  []string          // tool names Claude Code denied
}

func (s stream) called(tool string) bool { return slices.Contains(s.toolUses, tool) }

func (s stream) denied(tool string) bool { return slices.Contains(s.denials, tool) }

// runStream runs one headless session in project with no tools allowed and
// nothing kept on disk, and returns what it reported.
func runStream(t *testing.T, claude, plugin, project, prompt string) stream {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, claude,
		"--setting-sources", "project,local",
		"--plugin-dir", plugin,
		"--model", "sonnet",
		"--output-format", "stream-json", "--verbose",
		"--no-session-persistence",
		"-p", prompt)
	cmd.Dir = project
	cmd.Env = childEnv()
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("claude -p: %v\n%s", err, stderr.Bytes())
	}

	s := stream{results: map[string]string{}}
	names := map[string]string{} // tool_use_id to tool name
	scanner := bufio.NewScanner(bytes.NewReader(out))
	scanner.Buffer(nil, 16<<20)
	for scanner.Scan() {
		var m struct {
			Type string `json:"type"`
			// A conversation turn for assistant and user lines; text on
			// some system lines.
			Message           jsontext.Value `json:"message"`
			PermissionDenials []struct {
				ToolName string `json:"tool_name"`
			} `json:"permission_denials"`
			Result string `json:"result"`
		}
		if err := json.Unmarshal(scanner.Bytes(), &m); err != nil {
			t.Fatalf("claude printed a line that is not a JSON object: %v\n%s", err, scanner.Bytes())
		}
		var turn struct {
			Content []struct {
				Type      string         `json:"type"`
				ID        string         `json:"id"`
				Name      string         `json:"name"`
				ToolUseID string         `json:"tool_use_id"`
				Content   jsontext.Value `json:"content"`
			} `json:"content"`
		}
		if m.Type == "assistant" || m.Type == "user" {
			if err := json.Unmarshal(m.Message, &turn); err != nil {
				t.Fatalf("claude printed a %s line without a message: %v\n%s", m.Type, err, scanner.Bytes())
			}
		}
		switch m.Type {
		case "assistant":
			for _, c := range turn.Content {
				if c.Type == "tool_use" {
					s.toolUses = append(s.toolUses, c.Name)
					names[c.ID] = c.Name
				}
			}
		case "user":
			for _, c := range turn.Content {
				if c.Type == "tool_result" {
					s.results[names[c.ToolUseID]] = resultText(c.Content)
				}
			}
		case "result":
			for _, d := range m.PermissionDenials {
				s.denials = append(s.denials, d.ToolName)
			}
			t.Logf("Claude answered %q after calling %q", m.Result, s.toolUses)
		}
	}
	if err := scanner.Err(); err != nil {
		t.Fatal(err)
	}
	return s
}

// resultText returns the text of a tool result, which is a string or a list
// of content blocks.
func resultText(v jsontext.Value) string {
	var text string
	if json.Unmarshal(v, &text) == nil {
		return text
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(v, &blocks)
	var b strings.Builder
	for _, block := range blocks {
		b.WriteString(block.Text)
	}
	return b.String()
}
