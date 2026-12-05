package gitx_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
)

// TestUserName: user.name comes back as git holds it, from the repository's
// own configuration first, then the person's, and from the environment
// UserName is given.
func TestUserName(t *testing.T) {
	gittest.Need(t)
	for _, tc := range []struct {
		name    string
		repo    bool     // the folder is a repository
		global  []string // the person's values, in order
		local   []string // the repository's values, in order
		environ []string // added to the environment
		want    string
		wantErr error
	}{
		{name: "the repository's own", repo: true, global: []string{"Sam"}, local: []string{"Ana Novak"}, want: "Ana Novak"},
		{name: "the person's, in a repository without its own", repo: true, global: []string{"Sam"}, want: "Sam"},
		{name: "the person's, outside a repository", global: []string{"Sam"}, want: "Sam"},
		{
			name:    "from the environment it is given",
			environ: []string{"GIT_CONFIG_COUNT=1", "GIT_CONFIG_KEY_0=user.name", "GIT_CONFIG_VALUE_0=Ana"},
			want:    "Ana",
		},
		{name: "set twice: the last one", repo: true, local: []string{"Ana", "Sam"}, want: "Sam"},
		{name: "a newline and spaces, as git holds them", repo: true, local: []string{"Ana\nNovak \t"}, want: "Ana\nNovak \t"},
		{name: "invalid UTF-8, as git holds it", repo: true, local: []string{"Ana\xffNovak"}, want: "Ana\xffNovak"},
		{name: "empty", repo: true, local: []string{""}, want: ""},
		{name: "not set", repo: true, wantErr: gitx.ErrUnset},
		{name: "not set, outside a repository", wantErr: gitx.ErrUnset},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := gittest.Env(t)
			dir := t.TempDir()
			if tc.repo {
				gittest.Run(t, dir, env, "init", "-q")
			}
			for _, v := range tc.global {
				gittest.Run(t, dir, env, "config", "--global", "--add", "user.name", v)
			}
			for _, v := range tc.local {
				gittest.Run(t, dir, env, "config", "--local", "--add", "user.name", v)
			}
			got, err := gitx.UserName(t.Context(), dir, append(env, tc.environ...))
			if got != tc.want || !errors.Is(err, tc.wantErr) {
				t.Errorf("UserName = %q, %v; want %q, %v", got, err, tc.want, tc.wantErr)
			}
		})
	}
}

// TestUserNameFails: when git cannot answer, UserName gives an error that
// is neither ErrUnset nor ErrNoGit, and no name.
func TestUserNameFails(t *testing.T) {
	gittest.Need(t)
	cancelled, cancel := context.WithCancel(t.Context())
	cancel()
	for _, tc := range []struct {
		name string
		ctx  context.Context
		dir  func(t *testing.T, env []string, global string) string
	}{
		{"a configuration git cannot read", t.Context(), func(t *testing.T, _ []string, global string) string {
			t.Helper()
			if err := os.WriteFile(global, []byte("[user\n\tname = Sam\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return t.TempDir()
		}},
		{"a folder that is not there", t.Context(), func(t *testing.T, env []string, _ string) string {
			t.Helper()
			gittest.Run(t, t.TempDir(), env, "config", "--global", "user.name", "Sam")
			return filepath.Join(t.TempDir(), "gone")
		}},
		{"a context that has ended", cancelled, func(t *testing.T, env []string, _ string) string {
			t.Helper()
			dir := t.TempDir()
			gittest.Run(t, dir, env, "config", "--global", "user.name", "Sam")
			return dir
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, global := gittest.Env(t)
			got, err := gitx.UserName(tc.ctx, tc.dir(t, env, global), env)
			if err == nil || errors.Is(err, gitx.ErrUnset) || errors.Is(err, gitx.ErrNoGit) || got != "" {
				t.Errorf("UserName = %q, %v; want no name and an error of its own", got, err)
			}
		})
	}
}

// TestNoGit: with no git on the path, UserName says so.
func TestNoGit(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	if got, err := gitx.UserName(t.Context(), t.TempDir(), nil); !errors.Is(err, gitx.ErrNoGit) || got != "" {
		t.Errorf("UserName = %q, %v; want %v", got, err, gitx.ErrNoGit)
	}
}
