package tools

import (
	"encoding/json/v2"
	"os"
	"slices"
	"testing"
)

func TestIsOwn(t *testing.T) {
	tests := []struct {
		name string
		own  bool
	}{
		{"mcp__plugin_continual-learning_learnings__remember", true},
		{"mcp__plugin_continual-learning_learnings__end", true},
		{"mcp__plugin_continual-learning_learnings__recall", true},
		{"mcp__plugin_continual-learning_learnings__guard", true},
		{"mcp__plugin_continual-learning_learnings__audit", true},

		// The same short name from another server or plugin.
		{"mcp__learnings__remember", false},
		{"mcp__other__remember", false},
		{"mcp__plugin_other_learnings__remember", false},
		{"mcp__plugin_continual-learning_other__remember", false},
		{"mcp__plugin_continual-learning-evil_learnings__remember", false},
		{"mcp__plugin_evil_continual-learning_learnings__remember", false},
		{"remember", false},

		// Near misses.
		{"mcp__plugin_continual-learning_learnings__forget", false},
		{"mcp__plugin_continual-learning_learnings__remember2", false},
		{"mcp__plugin_continual-learning_learnings__remember ", false},
		{" mcp__plugin_continual-learning_learnings__remember", false},
		{"mcp__plugin_continual-learning_learnings__Remember", false},
		{"MCP__plugin_continual-learning_learnings__remember", false},
		{"mcp__plugin_continual-learning_learnings__", false},
		{"mcp__plugin_continual-learning_learnings__remember\x00", false},
		{"mcp__plugin_continual‐learning_learnings__remember", false}, // a Unicode hyphen
		{"", false},
		{"Bash", false},
	}
	for _, tt := range tests {
		if got := IsOwn(tt.name); got != tt.own {
			t.Errorf("IsOwn(%q) = %v, want %v", tt.name, got, tt.own)
		}
	}
}

// TestFullName: each tool's full name is the one Claude Code gives it, and
// IsOwn knows it.
func TestFullName(t *testing.T) {
	if got, want := FullName("remember"), "mcp__plugin_continual-learning_learnings__remember"; got != want {
		t.Errorf("FullName(remember) = %q, want %q", got, want)
	}
	for _, tool := range Catalog() {
		if !IsOwn(FullName(tool.Name)) {
			t.Errorf("IsOwn(FullName(%q)) = false", tool.Name)
		}
	}
}

func TestCatalogNamesAreUnique(t *testing.T) {
	var names []string
	for _, tool := range Catalog() {
		if slices.Contains(names, tool.Name) {
			t.Errorf("%s is in the catalog twice", tool.Name)
		}
		names = append(names, tool.Name)
		if tool.Call == nil {
			t.Errorf("%s has no handler", tool.Name)
		}
	}
}

// TestPluginName checks that the plugin is still called what tool names
// are built from.
func TestPluginName(t *testing.T) {
	data, err := os.ReadFile("../../.claude-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Name string `json:"name"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	if manifest.Name != PluginName {
		t.Errorf("plugin.json names the plugin %q, want %q", manifest.Name, PluginName)
	}
}

// TestPluginStartsTheServer checks the plugin's .mcp.json: one server named
// learnings, the launcher with the role mcp, loaded at startup so Claude
// sees the tools without searching for them.
func TestPluginStartsTheServer(t *testing.T) {
	data, err := os.ReadFile("../../.mcp.json")
	if err != nil {
		t.Fatal(err)
	}
	var config struct {
		MCPServers map[string]struct {
			Command    string   `json:"command"`
			Args       []string `json:"args"`
			AlwaysLoad bool     `json:"alwaysLoad"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(data, &config, json.RejectUnknownMembers(true)); err != nil {
		t.Fatalf(".mcp.json: %v", err)
	}
	if len(config.MCPServers) != 1 {
		t.Fatalf(".mcp.json has %d servers, want 1", len(config.MCPServers))
	}
	server, ok := config.MCPServers[ServerName]
	if !ok {
		t.Fatalf(".mcp.json has no server named %q", ServerName)
	}
	if server.Command != "${CLAUDE_PLUGIN_ROOT}/bin/continual-learning" || !slices.Equal(server.Args, []string{"mcp"}) {
		t.Errorf("server runs %q %q, want the launcher with the argument mcp", server.Command, server.Args)
	}
	if !server.AlwaysLoad {
		t.Error("alwaysLoad is not set, so Claude would have to search for the tools")
	}
}
