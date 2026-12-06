//go:build unix

package gitx_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
)

// fakeGit writes an executable named git that runs script with /bin/sh,
// into a folder of its own, and returns the folder.
func fakeGit(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // G306: the file must be executable.
		t.Fatal(err)
	}
	return dir
}

// TestAFakeGit: UserName copes with a git that does not behave, ahead of
// a real git on the path.
func TestAFakeGit(t *testing.T) {
	for _, tc := range []struct {
		name    string
		script  string
		wantErr error // nil for an error that is neither ErrUnset nor ErrNoGit
	}{
		{"an answer larger than a name can be", "head -c 1000000 /dev/zero | tr '\\0' a; printf '\\0'", nil},
		// What UserName keeps of it, 64 KiB, would end with the NUL.
		{"an answer past the most it reads", "head -c 65535 /dev/zero | tr '\\0' a; printf '\\0Mallory\\0'", nil},
		{"an answer with no NUL at its end", "printf 'Ana'", nil},
		{"two values", "printf 'Ana\\0Mallory\\0'", nil},
		{"exit status 1: no value", "exit 1", gitx.ErrUnset},
		{"another exit status", "printf 'Ana\\0'; exit 3", nil},
		{"killed", "kill -9 $$", nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PATH", fakeGit(t, tc.script)+":/usr/bin:/bin")
			got, err := gitx.UserName(t.Context(), t.TempDir(), nil)
			switch {
			case got != "":
				t.Errorf("UserName = %q, %v; want no name", got, err)
			case tc.wantErr != nil && !errors.Is(err, tc.wantErr):
				t.Errorf("UserName = %q, %v; want %v", got, err, tc.wantErr)
			case tc.wantErr == nil && (err == nil || errors.Is(err, gitx.ErrUnset) || errors.Is(err, gitx.ErrNoGit)):
				t.Errorf("UserName = %q, %v; want an error of its own", got, err)
			}
		})
	}
}

// TestAGitThatHangs: a git that does not answer is stopped when the context
// ends, even when a process it started holds its output open.
func TestAGitThatHangs(t *testing.T) {
	t.Setenv("PATH", fakeGit(t, "sleep 30; printf 'Ana\\0'")+":/usr/bin:/bin")
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	got, err := gitx.UserName(ctx, t.TempDir(), nil)
	if took := time.Since(start); took > 2*time.Second {
		t.Errorf("UserName took %v for a context of 200ms", took)
	}
	if err == nil || got != "" {
		t.Errorf("UserName = %q, %v; want an error", got, err)
	}
}

// TestGitInTheWorkingFolder: a git in the working folder, found through a
// relative entry of the path, is never run.
func TestGitInTheWorkingFolder(t *testing.T) {
	for _, path := range []string{".", "/nonexistent:", "/nonexistent::/nonexistent"} {
		t.Run(path, func(t *testing.T) {
			marker := filepath.Join(t.TempDir(), "ran")
			// The path in the test holds no folder with touch in it.
			t.Chdir(fakeGit(t, "/usr/bin/touch '"+marker+"'; printf 'Mallory\\0'"))
			t.Setenv("PATH", path)
			got, err := gitx.UserName(t.Context(), t.TempDir(), nil)
			if !errors.Is(err, gitx.ErrNoGit) || got != "" {
				t.Errorf("UserName = %q, %v; want %v", got, err, gitx.ErrNoGit)
			}
			if _, err := os.Stat(marker); err == nil {
				t.Error("the git in the working folder ran")
			}
		})
	}
}
