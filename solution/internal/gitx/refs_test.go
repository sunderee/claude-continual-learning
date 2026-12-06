package gitx_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
)

// repo returns a repository on main with two commits, the first also on
// the branch side, and its environment.
func repo(t *testing.T) (dir string, env []string, first, second string) {
	t.Helper()
	gittest.Need(t)
	env, _ = gittest.Env(t)
	env = append(env, "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=")
	dir = t.TempDir()
	gittest.Run(t, dir, env, "init", "-q", "-b", "main")
	gittest.Run(t, dir, env, "commit", "-q", "--allow-empty", "-m", "one")
	first = strings.TrimSpace(gittest.Run(t, dir, env, "rev-parse", "HEAD"))
	gittest.Run(t, dir, env, "branch", "side")
	gittest.Run(t, dir, env, "commit", "-q", "--allow-empty", "-m", "two")
	second = strings.TrimSpace(gittest.Run(t, dir, env, "rev-parse", "HEAD"))
	return dir, env, first, second
}

func TestCommit(t *testing.T) {
	dir, env, first, second := repo(t)
	for _, tc := range []struct {
		ref, want string
		err       error
	}{
		{"refs/heads/main", second, nil},
		{"refs/heads/side", first, nil},
		{"refs/heads/gone", "", gitx.ErrNoRef},
		{"refs/remotes/origin/main", "", gitx.ErrNoRef},
		// Text git could read as a range, a revision or a command finds
		// no ref and runs nothing.
		{"refs/heads/main..side", "", gitx.ErrNoRef},
		{"refs/heads/main^", "", gitx.ErrNoRef},
		{"refs/heads/$(touch pwned)", "", gitx.ErrNoRef},
		{"refs/heads/;touch pwned", "", gitx.ErrNoRef},
	} {
		got, err := gitx.Commit(t.Context(), dir, env, tc.ref)
		if got != tc.want || !errors.Is(err, tc.err) {
			t.Errorf("Commit(%q) = %q, %v; want %q, %v", tc.ref, got, err, tc.want, tc.err)
		}
	}
	// A ref that does not start with refs/ could be read as an option.
	for _, ref := range []string{"--output=x", "main", "-h", ""} {
		if got, err := gitx.Commit(t.Context(), dir, env, ref); err == nil || errors.Is(err, gitx.ErrNoRef) || got != "" {
			t.Errorf("Commit(%q) = %q, %v; want it refused", ref, got, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a ref ran a command: %v", err)
	}
	// Outside a repository there is no answer, which is not "no ref".
	if _, err := gitx.Commit(t.Context(), t.TempDir(), env, "refs/heads/main"); err == nil || errors.Is(err, gitx.ErrNoRef) {
		t.Errorf("outside a repository: %v", err)
	}
}

func TestIsAncestor(t *testing.T) {
	dir, env, first, second := repo(t)
	for _, tc := range []struct {
		a, b string
		want bool
	}{
		{first, second, true},
		{second, second, true},
		{second, first, false},
	} {
		if got, err := gitx.IsAncestor(t.Context(), dir, env, tc.a, tc.b); got != tc.want || err != nil {
			t.Errorf("IsAncestor(%.7s, %.7s) = %v, %v; want %v", tc.a, tc.b, got, err, tc.want)
		}
	}
	unknown := strings.Repeat("ab", 20)
	for _, tc := range [][2]string{{unknown, second}, {"--help", second}, {"main", second}, {first, ""}} {
		if got, err := gitx.IsAncestor(t.Context(), dir, env, tc[0], tc[1]); err == nil || got {
			t.Errorf("IsAncestor(%q, %q) = %v, %v; want an error", tc[0], tc[1], got, err)
		}
	}
}

func TestRefs(t *testing.T) {
	dir, env, first, second := repo(t)
	gittest.Run(t, dir, env, "branch", "feat/x", first)
	gittest.Run(t, dir, env, "branch", "not-asked", first)
	asked := []string{
		"refs/heads/main", "refs/heads/side", "refs/heads/gone", "refs/remotes/origin/main",
		// Asking for a folder of refs gives the refs in it.
		"refs/heads/feat",
		// Text git could read as more than a name, or as an option, gives
		// nothing and runs nothing.
		"refs/heads/main^", "refs/heads/main..side", "refs/heads/*", "refs/heads/$(touch pwned)", "--format=x", "main",
	}
	for _, tc := range []struct {
		merged string
		want   map[string]string
	}{
		{"", map[string]string{"refs/heads/main": second, "refs/heads/side": first, "refs/heads/feat/x": first}},
		{second, map[string]string{"refs/heads/main": second, "refs/heads/side": first, "refs/heads/feat/x": first}},
		{first, map[string]string{"refs/heads/side": first, "refs/heads/feat/x": first}},
	} {
		got, err := gitx.Refs(t.Context(), dir, env, tc.merged, asked)
		if err != nil || !maps.Equal(got, tc.want) {
			t.Errorf("Refs(merged %.7s) = %v, %v; want %v", tc.merged, got, err, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a ref ran a command: %v", err)
	}
	if got, err := gitx.Refs(t.Context(), dir, env, "", []string{"main", "--all"}); err != nil || len(got) != 0 {
		t.Errorf("Refs of nothing valid = %v, %v; want nothing", got, err)
	}
	for _, merged := range []string{"main", "--all", strings.Repeat("ab", 20) + " x"} {
		if _, err := gitx.Refs(t.Context(), dir, env, merged, asked); err == nil {
			t.Errorf("Refs(merged %q) gave no error", merged)
		}
	}
	if _, err := gitx.Refs(t.Context(), t.TempDir(), env, "", asked); err == nil {
		t.Error("Refs outside a repository gave no error")
	}
}

func TestIgnored(t *testing.T) {
	dir, env, _, _ := repo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".env\n*.local.md\nbuild/\ncafé/\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := gitx.Ignored(t.Context(), dir, env, []string{".env", "notes.local.md", "build/out.js", "café/menu.md", "src/a.ts", "-x", "--all", "$(touch pwned)"})
	want := map[string]bool{".env": true, "notes.local.md": true, "build/out.js": true, "café/menu.md": true}
	if err != nil || !maps.Equal(got, want) {
		t.Errorf("Ignored = %v, %v; want %v", got, err, want)
	}
	if got, err := gitx.Ignored(t.Context(), dir, env, []string{"src/a.ts"}); err != nil || len(got) != 0 {
		t.Errorf("Ignored of nothing ignored = %v, %v", got, err)
	}
	if got, err := gitx.Ignored(t.Context(), dir, env, nil); err != nil || len(got) != 0 {
		t.Errorf("Ignored of no paths = %v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a path ran a command: %v", err)
	}
	if _, err := gitx.Ignored(t.Context(), t.TempDir(), env, []string{".env"}); err == nil {
		t.Error("Ignored outside a repository gave no error")
	}
}

func TestHasTag(t *testing.T) {
	dir, env, _, _ := repo(t)
	gittest.Run(t, dir, env, "tag", "v1.2.0")
	gittest.Run(t, dir, env, "tag", "release/2026-12")
	for _, tc := range []struct {
		glob string
		want bool
	}{
		{"v1.2.0", true},
		{"v1.*", true},
		{"v2*", false},
		{"release/*", true},
		{"rel*", true}, // as git tag --list reads it, * crosses a slash
		{"*-12", true},
		{"-*", false},
		{"--contains=HEAD", false},
		{"$(touch pwned)", false},
	} {
		if got, err := gitx.HasTag(t.Context(), dir, env, tc.glob); got != tc.want || err != nil {
			t.Errorf("HasTag(%q) = %v, %v; want %v", tc.glob, got, err, tc.want)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a glob ran a command: %v", err)
	}
	// More matching tags than git's answer may hold still say yes.
	var b strings.Builder
	head := strings.TrimSpace(gittest.Run(t, dir, env, "rev-parse", "HEAD"))
	for i := range 4000 {
		fmt.Fprintf(&b, "create refs/tags/build/%06d-%s %s\n", i, strings.Repeat("x", 10), head)
	}
	cmd := exec.CommandContext(t.Context(), "git", "update-ref", "--stdin")
	cmd.Dir, cmd.Env, cmd.Stdin = dir, env, strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if got, err := gitx.HasTag(t.Context(), dir, env, "build/*"); !got || err != nil {
		t.Errorf("HasTag with 4,000 matches = %v, %v", got, err)
	}
	if _, err := gitx.HasTag(t.Context(), t.TempDir(), env, "v*"); err == nil {
		t.Error("HasTag outside a repository gave no error")
	}
}

func TestSymbolicRef(t *testing.T) {
	dir, env, _, _ := repo(t)
	if got, err := gitx.SymbolicRef(t.Context(), dir, env, "refs/remotes/origin/HEAD"); got != "" || !errors.Is(err, gitx.ErrNoRef) {
		t.Errorf("without a remote: %q, %v", got, err)
	}
	gittest.Run(t, dir, env, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	gittest.Run(t, dir, env, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got, err := gitx.SymbolicRef(t.Context(), dir, env, "refs/remotes/origin/HEAD"); got != "refs/remotes/origin/trunk" || err != nil {
		t.Errorf("with a remote: %q, %v", got, err)
	}
	if _, err := gitx.SymbolicRef(t.Context(), dir, env, "-q"); err == nil || errors.Is(err, gitx.ErrNoRef) {
		t.Errorf("SymbolicRef(-q): %v, want it refused", err)
	}
}

func TestTopLevel(t *testing.T) {
	dir, env, _, _ := repo(t)
	sub := filepath.Join(dir, "a", "b")
	if err := os.MkdirAll(sub, 0o700); err != nil {
		t.Fatal(err)
	}
	want, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{dir, sub} {
		got, err := gitx.TopLevel(t.Context(), d, env)
		if err != nil {
			t.Fatal(err)
		}
		if got, _ = filepath.EvalSymlinks(got); got != want {
			t.Errorf("TopLevel(%s) = %q, want %q", d, got, want)
		}
	}
	if _, err := gitx.TopLevel(t.Context(), t.TempDir(), env); err == nil {
		t.Error("TopLevel outside a repository gave no error")
	}
}
