package e2e

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// TestForgetServer: the entry that makes Claude Code skip the plugin's
// tool server goes, and everything else in the file stays as it was.
func TestForgetServer(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want map[string]string // the entries left, compact
	}{
		{
			"the entry among others",
			`{"figma": {"timestamp": 1}, "` + serverName + `": {"timestamp": 2}, "atlassian": {"timestamp": 3}}`,
			map[string]string{"figma": `{"timestamp":1}`, "atlassian": `{"timestamp":3}`},
		},
		{"the entry alone", `{"` + serverName + `":{"timestamp":2}}`, map[string]string{}},
		{
			"names that only look like it",
			`{"` + serverName + `":{"timestamp":2},"` + serverName + `2":{"timestamp":3},"Plugin:continual-learning:learnings":{"timestamp":4}}`,
			map[string]string{serverName + "2": `{"timestamp":3}`, "Plugin:continual-learning:learnings": `{"timestamp":4}`},
		},
		{
			"values of any kind",
			`{"` + serverName + `":null,"a":[1,"x",{"b":true}],"c":"é"}`,
			map[string]string{"a": `[1,"x",{"b":true}]`, "c": `"é"`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "mcp-needs-auth-cache.json")
			if err := os.WriteFile(file, []byte(tt.in), 0o640); err != nil {
				t.Fatal(err)
			}
			if err := forgetServer(file, serverName); err != nil {
				t.Fatal(err)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]jsontext.Value
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("the file is no longer a JSON object: %v\n%s", err, data)
			}
			if len(got) != len(tt.want) {
				t.Errorf("entries %v, want %v", slices.Sorted(maps.Keys(got)), slices.Sorted(maps.Keys(tt.want)))
			}
			for name, want := range tt.want {
				v, ok := got[name]
				if !ok {
					t.Errorf("%s was removed", name)
					continue
				}
				if err := v.Compact(); err != nil {
					t.Fatal(err)
				}
				if string(v) != want {
					t.Errorf("%s is %s, want %s", name, v, want)
				}
			}
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if info.Mode().Perm() != 0o640 {
				t.Errorf("mode %v, want %v", info.Mode().Perm(), os.FileMode(0o640))
			}
			entries, err := os.ReadDir(filepath.Dir(file))
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Errorf("the folder holds %d files, want only the cache", len(entries))
			}
		})
	}
}

// TestForgetServerLeavesAlone: a file without the entry, or one the check
// cannot read as a JSON object, is not written.
func TestForgetServerLeavesAlone(t *testing.T) {
	tests := []struct {
		name    string
		in      string
		wantErr bool
	}{
		{"other entries only", `{"figma": {"timestamp": 1}}`, false},
		{"an empty object", `{}`, false},
		{"null", `null`, false},
		{"the name as a value", `{"x": "` + serverName + `"}`, false},
		{"the name nested", `{"x": {"` + serverName + `": 1}}`, false},
		{"empty", ``, true},
		{"cut short", `{"` + serverName + `": {"timestamp": 2}`, true},
		{"an array", `["` + serverName + `"]`, true},
		{"a string", `"` + serverName + `"`, true},
		{"a name twice", `{"` + serverName + `": 1, "` + serverName + `": 2}`, true},
		{"text after the object", `{"` + serverName + `": 1} {}`, true},
		{"invalid UTF-8", "{\"" + serverName + "\": \"\xff\"}", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "mcp-needs-auth-cache.json")
			if err := os.WriteFile(file, []byte(tt.in), 0o600); err != nil {
				t.Fatal(err)
			}
			past := time.Now().Add(-time.Hour).Truncate(time.Second)
			if err := os.Chtimes(file, past, past); err != nil {
				t.Fatal(err)
			}
			err := forgetServer(file, serverName)
			if (err != nil) != tt.wantErr {
				t.Errorf("error %v, want one: %t", err, tt.wantErr)
			}
			data, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if string(data) != tt.in {
				t.Errorf("the file changed to %q", data)
			}
			info, err := os.Stat(file)
			if err != nil {
				t.Fatal(err)
			}
			if !info.ModTime().Equal(past) {
				t.Errorf("the file was written at %v", info.ModTime())
			}
		})
	}
}

// TestForgetServerWithoutAFile: a missing cache is not created, and a
// folder in its place is an error.
func TestForgetServerWithoutAFile(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "mcp-needs-auth-cache.json")
	if err := forgetServer(file, serverName); err != nil {
		t.Errorf("missing file: %v", err)
	}
	if _, err := os.Lstat(file); !os.IsNotExist(err) {
		t.Errorf("the file was created: %v", err)
	}
	if err := forgetServer(filepath.Join(dir, "missing", "mcp-needs-auth-cache.json"), serverName); err != nil {
		t.Errorf("missing folder: %v", err)
	}
	if err := os.Mkdir(file, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := forgetServer(file, serverName); err == nil {
		t.Error("a folder in place of the file gave no error")
	}
}

// TestAuthCache: the cache is in Claude Code's config folder, which
// CLAUDE_CONFIG_DIR moves.
func TestAuthCache(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	got, err := authCache()
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(home, ".claude", "mcp-needs-auth-cache.json"); got != want {
		t.Errorf("without CLAUDE_CONFIG_DIR: %s, want %s", got, want)
	}

	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	if got, err = authCache(); err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(config, "mcp-needs-auth-cache.json"); got != want {
		t.Errorf("with CLAUDE_CONFIG_DIR: %s, want %s", got, want)
	}
}
