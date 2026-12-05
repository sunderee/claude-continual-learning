// Package gittest runs git for tests, in an environment where git reads no
// configuration of the machine's own: no system file, and as the person's
// file one that starts empty.
package gittest

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// Need returns the path of git. Without git it fails the test in CI, which
// must run it, and skips it elsewhere.
func Need(t testing.TB) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("git is missing, and CI must run this test")
		}
		t.Skip("no git")
	}
	return git
}

// Env returns the process's environment without its GIT_ variables, HOME
// and XDG_CONFIG_HOME. In it, git reads no system configuration, and as
// the person's configuration, which git config --global writes, the file
// global, which starts empty.
func Env(t testing.TB) (env []string, global string) {
	t.Helper()
	dir := t.TempDir()
	global = filepath.Join(dir, "gitconfig")
	if err := os.WriteFile(global, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if strings.HasPrefix(name, "GIT_") || name == "HOME" || name == "XDG_CONFIG_HOME" {
			continue
		}
		env = append(env, kv)
	}
	env = append(env,
		"HOME="+dir,
		"XDG_CONFIG_HOME="+filepath.Join(dir, "xdg"),
		"GIT_CONFIG_NOSYSTEM=1",
		"GIT_CONFIG_GLOBAL="+global,
	)
	return env, global
}

// Run runs git with args in dir and env, and returns what it printed. It
// fails the test if git fails.
func Run(t testing.TB, dir string, env []string, args ...string) string {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), Need(t), args...) //nolint:gosec // G204: tests choose the arguments.
	cmd.Dir = dir
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}
