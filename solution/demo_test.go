package solution_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/cli"
)

// gitHooks are the hooks a commit, a branch switch or a ref update can
// run.
var gitHooks = []string{"pre-commit", "prepare-commit-msg", "commit-msg", "post-commit", "post-checkout", "post-merge", "reference-transaction"}

// demoEnv is an environment that gets in the way of the setup: git signs
// each commit with a program that always fails, every hook leaves a mark
// in home and fails, and CDPATH leads cd to a folder of the same name in
// decoys.
func demoEnv(t *testing.T, home, decoys string) []string {
	t.Helper()
	hooks := filepath.Join(home, "hooks")
	if err := os.Mkdir(hooks, 0o700); err != nil {
		t.Fatal(err)
	}
	for _, name := range gitHooks {
		hook := "#!/bin/sh\ntouch \"$HOME/ran-" + name + "\"\nexit 1\n"
		if err := os.WriteFile(filepath.Join(hooks, name), []byte(hook), 0o700); err != nil { //nolint:gosec // a hook must be executable
			t.Fatal(err)
		}
	}
	config := "[commit]\n\tgpgsign = true\n[gpg]\n\tprogram = false\n[core]\n\thooksPath = " + hooks + "\n"
	if err := os.WriteFile(filepath.Join(home, "gitconfig"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	env := slices.DeleteFunc(os.Environ(), func(kv string) bool {
		return strings.HasPrefix(kv, "GIT_") || strings.HasPrefix(kv, "HOME=") || strings.HasPrefix(kv, "CDPATH=")
	})
	return append(env, "HOME="+home, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+filepath.Join(home, "gitconfig"), "CDPATH="+decoys)
}

// setupDemo runs demo/setup.sh with shell in dir, and returns its exit
// code and output.
func setupDemo(t *testing.T, shell, dir string, env []string, args ...string) (int, string) {
	t.Helper()
	script, err := filepath.Abs(filepath.Join("..", "demo", "setup.sh"))
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.CommandContext(t.Context(), shell, append([]string{script}, args...)...)
	cmd.Dir, cmd.Env = dir, env
	out, err := cmd.CombinedOutput()
	if exit := new(exec.ExitError); err != nil && !errors.As(err, &exit) {
		t.Fatal(err)
	}
	return cmd.ProcessState.ExitCode(), string(out)
}

// TestDemoProject (#51): demo/setup.sh makes the project the demo video's
// script needs, under each shell, in a new folder in a new folder, both
// names starting with a dash, one holding a space and a quote: history by two
// people whose addresses can receive no mail, a redesign branch with a
// commit of its own to merge, a CLAUDE.md line naming a script that is
// there to rename, tests that npm is refused and pnpm may run, a clean
// tree, and a ledger doctor reads whole, with Ana's rule listed as not
// having come up in 36 sessions. Nothing of the person's own git setup
// or shell gets in the way: no hook runs, nothing is signed, and CDPATH
// does not lead it elsewhere. It refuses a folder that exists, and
// changes nothing in it.
func TestDemoProject(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Fatal("node is not installed; the demo test needs it")
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			home, decoys, parent := t.TempDir(), t.TempDir(), t.TempDir()
			name := filepath.Join("-demos", "-invoice desk's")
			decoy := filepath.Join(decoys, name)
			if err := os.MkdirAll(decoy, 0o700); err != nil {
				t.Fatal(err)
			}
			env := demoEnv(t, home, decoys)
			dir := filepath.Join(parent, name)
			if code, out := setupDemo(t, shell, parent, env, name); code != 0 || !strings.Contains(out, "invoice-desk is ready in") {
				t.Fatalf("setup: exit %d\n%s", code, out)
			}
			for _, hook := range gitHooks {
				if _, err := os.Stat(filepath.Join(home, "ran-"+hook)); err == nil {
					t.Errorf("the %s hook ran", hook)
				}
			}
			if left, err := os.ReadDir(decoy); err != nil || len(left) > 0 {
				t.Errorf("CDPATH led the setup into another folder: %v, %v", left, err)
			}
			git := func(args ...string) string {
				t.Helper()
				cmd := exec.CommandContext(t.Context(), "git", append([]string{"-C", dir}, args...)...)
				cmd.Env = env
				out, err := cmd.Output()
				if err != nil {
					t.Fatalf("git %q: %v", args, err)
				}
				return strings.TrimSpace(string(out))
			}

			if got, want := git("log", "--all", "--reverse", "--format=%s"), "Start invoice-desk\n"+
				"Keep the export format the accounting import reads\n"+
				"Redesign the plans: seats, and a business plan"; got != want {
				t.Errorf("the commits are\n%s\nwant\n%s", got, want)
			}
			authors := git("log", "--all", "--format=%an <%ae>")
			for line := range strings.SplitSeq(authors, "\n") {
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
			// Scene 4: npm is refused and pnpm may run, whatever pnpm
			// version the person has, as nothing pins one.
			pkg, err := os.ReadFile(filepath.Join(dir, "package.json"))
			if err != nil {
				t.Fatal(err)
			}
			var manifest map[string]any
			if err := json.Unmarshal(pkg, &manifest); err != nil {
				t.Fatal(err)
			}
			if pin, ok := manifest["packageManager"]; ok {
				t.Errorf("package.json pins %v", pin)
			}
			for agent, wantCode := range map[string]int{"npm/10.9.0 node/v24.1.0": 1, "pnpm/12.26.0 npm/? node/v24.1.0": 0} {
				cmd := exec.CommandContext(t.Context(), node, "scripts/only-pnpm.js")
				cmd.Dir, cmd.Env = dir, append(slices.Clone(env), "npm_config_user_agent="+agent)
				out, err := cmd.CombinedOutput()
				if exit := new(exec.ExitError); err != nil && !errors.As(err, &exit) {
					t.Fatal(err)
				}
				if code := cmd.ProcessState.ExitCode(); code != wantCode || wantCode == 1 && !strings.Contains(string(out), "ERR_PNPM_ONLY") {
					t.Errorf("the pretest check as %q: exit %d, %q; want exit %d", agent, code, out, wantCode)
				}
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
			if code, out := setupDemo(t, shell, parent, env, name); code != 1 || !strings.Contains(out, "exists; give a new folder") {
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
