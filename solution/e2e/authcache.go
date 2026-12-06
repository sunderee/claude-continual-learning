package e2e

import (
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
)

// serverName is how Claude Code names the plugin's tool server.
const serverName = "plugin:continual-learning:learnings"

// authCache is the file in which Claude Code lists each tool server that
// failed to connect, and skips it in every session for the next 15
// minutes. A session whose program cannot run puts the plugin's server
// there.
func authCache() (string, error) {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "mcp-needs-auth-cache.json"), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".claude", "mcp-needs-auth-cache.json"), nil
}

// forgetServer removes the plugin's tool server from the cache file and
// keeps every other entry. It writes nothing when the file is missing or
// does not list the server, and returns an error, writing nothing, when
// the file is not one JSON object.
func forgetServer(file string) error {
	data, err := os.ReadFile(file) //nolint:gosec // G304: the path is Claude Code's config file, or a test's own.
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var entries map[string]jsontext.Value
	if err := json.Unmarshal(data, &entries); err != nil {
		return fmt.Errorf("%s: %w", file, err)
	}
	if _, ok := entries[serverName]; !ok {
		return nil
	}
	delete(entries, serverName)
	out, err := json.Marshal(entries, json.Deterministic(true))
	if err != nil {
		return err
	}
	info, err := os.Stat(file)
	if err != nil {
		return err
	}

	// Write a new file and rename it over the old one, so that a session
	// reading the cache meanwhile reads it whole.
	tmp, err := os.CreateTemp(filepath.Dir(file), ".mcp-needs-auth-cache-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name()) // fails once the file is renamed
	_, err = tmp.Write(out)
	err = errors.Join(err, tmp.Chmod(info.Mode().Perm()), tmp.Close())
	if err != nil {
		return err
	}
	return os.Rename(tmp.Name(), file)
}
