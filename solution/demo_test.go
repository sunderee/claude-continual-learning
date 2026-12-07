package solution_test

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/cli"
)

// demoEnv is an environment whose own git settings get in the way of the
// setup's commits: each commit is to be signed by a program that always
// fails, and a hook refuses every commit.
func demoEnv(t *testing.T) []string {
	t.Helper()
	home := t.TempDir()
	hooks := filepath.Join(home, "hooks")
	if err := os.Mkdir(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hooks, "pre-commit"), []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := "[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = false\n[core]\n\thooksPath = " + hooks + "\n"
	if err := os.WriteFile(filepath.Join(home, "gitconfig"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "HOME=")
	})
	return append(env, "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "gitconfig"))
}

// setupDemo runs demo/setup.sh with shell in dir, and returns its exit
// code and output.
func setupDemo(t *testing.T, shell, dir string, env []string, args ...string) (int, string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "demo", "setup.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(shell, append([]string{script}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if _, ok := err.(*exec.ExitError); err != nil && !ok {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(out)
}

// TestDemoProject (#51): demo/setup.sh makes the project the demo video's
// script needs, under each shell, in a folder whose name starts with a
// dash and holds a space and a quote: history by two people whose
// addresses can receive no mail, a redesign branch with a commit of its
// own to merge, a CLAUDE.md line naming a script that is there to rename,
// a clean tree, and a ledger doctor reads whole, with Ana's rule listed
// as not having come up in 36 sessions. It refuses a folder that exists,
// and changes nothing in it.
func TestDemoProject(t *testing.T) {
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			env, parent, name := demoEnv(t), t.TempDir(), "-invoice desk's"
			dir := filepath.Join(parent, name)
			if code, out := setupDemo(t, shell, parent, env, name); code != 0 || !strings.Contains(out, "invoice-desk is ready in") {
				t.Fatalf("setup: exit %d\n%s", code, out)
			}
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
				cmd.Env = env
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("git %q: %v", args, err)
				}
				return strings.TrimSpace(string(out))
			}

			authors := git("log", "--all", "--format=%an <%ae>")
			for _, line := range strings.Split(authors, "\n") {
				if line != "Sam Rivera <sam@example.invalid>" && line != "Ana Novak <ana@example.invalid>" {
					t.Errorf("a commit by %q", line)
				}
			}
			if !strings.Contains(authors, "Sam Rivera") || !strings.Contains(authors, "Ana Novak") {
				t.Errorf("the commits are not by both people:\n%s", authors)
			}
			if got := git("branch", "--show-current"); got != "master" {
				t.Errorf("on branch %q, want master", got)
			}
			if got := git("rev-list", "--count", "master..redesign"); got != "1" {
				t.Errorf("redesign has %s commits of its own, want 1", got)
			}
			if got := git("status", "--porcelain", "--ignored=no"); got != "" {
				t.Errorf("the tree is not clean:\n%s", got)
			}
			claude, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md"))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(claude), "`scripts/deploy.sh`") {
				t.Errorf("CLAUDE.md does not name scripts/deploy.sh:\n%s", claude)
			}
			if _, err := os.Stat(filepath.Join(dir, "scripts", "deploy.sh")); err != nil {
				t.Error(err)
			}
			info, err := os.Stat(filepath.Join(dir, ".claude", "continual-learning"))
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != 0o700 {
				t.Errorf("the state folder has mode %v, want %v", got, os.FileMode(0o700))
			}

			var stdout, stderr bytes.Buffer
			if code := cli.Run(t.Context(), []string{"doctor"}, dir, env, &stdout, &stderr); code != 0 || stderr.Len() > 0 {
				t.Fatalf("doctor: exit %d, stderr %q\n%s", code, stderr.String(), stdout.String())
			}
			for _, want := range []string{
				"LEARNINGS.md: 1 active, 0 ended",
				"note  L-l3g4cy (rule, applies to paths `src/legacy/**`) has not come up in the last 36 sessions on this machine",
			} {
				if !strings.Contains(stdout.String(), want) {
					t.Errorf("doctor does not say %q:\n%s", want, stdout.String())
				}
			}

			// Run again on the same folder: refused, and nothing changes.
			head := git("rev-parse", "HEAD")
			if code, out := setupDemo(t, shell, parent, env, name); code != 1 || !strings.Contains(out, "exists") {
				t.Errorf("setup on a folder that exists: exit %d\n%s", code, out)
			}
			if got := git("rev-parse", "HEAD"); got != head {
				t.Errorf("HEAD moved from %s to %s", head, got)
			}
			// With no folder, it says how to run it.
			if code, out := setupDemo(t, shell, parent, env); code != 2 || !strings.Contains(out, "usage:") {
				t.Errorf("setup with no folder: exit %d\n%s", code, out)
			}
		})
	}
}
