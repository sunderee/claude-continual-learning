//go:build e2e || record

package e2e

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// recallTool is the name Claude Code gives the recall tool of the plugin's
// tool server. The recording plugin has the real plugin's name and server
// name, so the recorded name is the real one.
const recallTool = "mcp__plugin_continual-learning_learnings__recall"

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

// removeInlinePluginData removes, when the test ends, the empty data folder
// that --plugin-dir creates, if it did not exist before.
func removeInlinePluginData(t *testing.T) {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(home, ".claude", "plugins", "data", "continual-learning-inline")
	if _, err := os.Stat(dir); err == nil {
		return
	}
	t.Cleanup(func() { _ = os.Remove(dir) })
}
