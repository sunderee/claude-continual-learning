package main

import (
	"bytes"
	"encoding/json/v2"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// gitStatus returns what git status shows in project, after git init if
// it is no repository yet. CI must run it, so a missing git fails the test
// there instead of skipping it.
func gitStatus(t *testing.T, project string) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal("git is missing, and CI must check git status")
		}
		t.Skip("no git")
	}
	if _, err := os.Stat(filepath.Join(project, ".git")); err != nil {
		cmd := exec.CommandContext(t.Context(), git, "init", "-q", project)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}
	cmd := exec.CommandContext(t.Context(), git, "status", "--porcelain", "--untracked-files=all")
	cmd.Dir = project
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// sessionFile returns the path of a session's file in project.
func sessionFile(project, id string) string {
	return filepath.Join(project, filepath.FromSlash(state.Dir), "sessions", id+".json")
}

// ageSession writes a session file for id and makes it age old.
func ageSession(t *testing.T, project, id string, age time.Duration) {
	t.Helper()
	f := state.NewFolder(project, nil, slog.New(slog.DiscardHandler))
	if err := f.UpdateSession(t.Context(), id, func(s *state.Session) { s.Cue = true }); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-age)
	if err := os.Chtimes(sessionFile(project, id), at, at); err != nil {
		t.Fatal(err)
	}
}

// TestHooksLeaveGitClean is #14's test: with every file the state folder
// can hold in place, every hook event, and input that is no event, leave
// git status in the project as it was.
func TestHooksLeaveGitClean(t *testing.T) {
	project := t.TempDir()
	if got := gitStatus(t, project); got != "" {
		t.Fatalf("a new repository shows %q", got)
	}
	f := state.NewFolder(project, nil, slog.New(slog.DiscardHandler))
	if err := f.UpdateState(t.Context(), func(s *state.State) { s.Deliveries["L-k7q2m9"] = 1 }); err != nil {
		t.Fatal(err)
	}
	ageSession(t, project, "fresh", 0)
	ageSession(t, project, "stale", 20*24*time.Hour)

	inputs := map[string][]byte{}
	for _, file := range payloadFiles(t) {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		inputs[filepath.Base(file)] = data
	}
	inputs["malformed"] = []byte(hostile["malformed"])
	for name, input := range inputs {
		var stdout, stderr bytes.Buffer
		if code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project})); code != 0 || stderr.Len() > 0 {
			t.Errorf("%s: exit %d, stderr %q", name, code, stderr.String())
		}
	}

	if log := errorLog(t, project); strings.Count(log, "\n") != 1 {
		t.Errorf("errors.log = %q, want the one line for the malformed event", log)
	}
	if _, err := os.Stat(sessionFile(project, "stale")); !os.IsNotExist(err) {
		t.Errorf("the stale session file is still there: %v", err)
	}
	if got := gitStatus(t, project); got != "" {
		t.Errorf("git status shows:\n%s", got)
	}
}

// TestSessionEndPrunes: SessionEnd removes the session files untouched for
// more than 14 days and keeps the rest, the ending session's own included.
func TestSessionEndPrunes(t *testing.T) {
	project := t.TempDir()
	input, err := os.ReadFile(filepath.Join(payloadDir, "session-end.json"))
	if err != nil {
		t.Fatal(err)
	}
	ageSession(t, project, "old", 15*24*time.Hour)
	ageSession(t, project, "recent", 13*24*time.Hour)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project})); code != 0 || stdout.Len() > 0 || stderr.Len() > 0 {
		t.Errorf("exit %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(sessionFile(project, "old")); !os.IsNotExist(err) {
		t.Errorf("the old session file is still there: %v", err)
	}
	if _, err := os.Stat(sessionFile(project, "recent")); err != nil {
		t.Errorf("the recent session file is gone: %v", err)
	}
	if log := errorLog(t, project); log != "" {
		t.Errorf("errors.log = %q", log)
	}
}

// TestSessionEndWithALinkedStateFolder: SessionEnd in a project whose
// state folder is a link logs one line and touches nothing behind it.
func TestSessionEndWithALinkedStateFolder(t *testing.T) {
	project := t.TempDir()
	target := filepath.Join(project, "src")
	if err := os.MkdirAll(filepath.Join(target, "sessions"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := filepath.Join(target, "sessions", "old.json")
	if err := os.WriteFile(old, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(old, at, at); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(project, filepath.FromSlash(state.Dir))); err != nil {
		t.Fatal(err)
	}
	input, err := os.ReadFile(filepath.Join(payloadDir, "session-end.json"))
	if err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project})); code != 0 || stdout.Len() > 0 {
		t.Errorf("exit %d, stdout %q", code, stdout.String())
	}
	// The error log refuses the folder too, so the line goes to stderr.
	if strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "symbolic link") {
		t.Errorf("stderr = %q, want one line saying the state folder is a link", stderr.String())
	}
	if _, err := os.Stat(old); err != nil {
		t.Errorf("a file behind the link was removed: %v", err)
	}
	if entries, _ := os.ReadDir(target); len(entries) != 1 {
		t.Errorf("the link's target has %d entries, want 1", len(entries))
	}
}

// TestHooksAnswerWithCorruptState is the rest of #14's negative test: with
// state.json and the session's file corrupt, every hook event gets the
// answer it gets in a clean project, and git status stays empty.
func TestHooksAnswerWithCorruptState(t *testing.T) {
	answer := func(t *testing.T, project string, input []byte) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project})); code != 0 || stderr.Len() > 0 {
			t.Errorf("exit %d, stderr %q", code, stderr.String())
		}
		return stdout.String()
	}
	for _, file := range payloadFiles(t) {
		t.Run(filepath.Base(file), func(t *testing.T) {
			input, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			var e struct {
				SessionID string `json:"session_id"`
			}
			if err := json.Unmarshal(input, &e); err != nil {
				t.Fatal(err)
			}
			want := answer(t, t.TempDir(), input)

			project := t.TempDir()
			if got := gitStatus(t, project); got != "" {
				t.Fatalf("a new repository shows %q", got)
			}
			f := state.NewFolder(project, nil, slog.New(slog.DiscardHandler))
			if err := f.UpdateSession(t.Context(), e.SessionID, func(*state.Session) {}); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(project, filepath.FromSlash(state.Dir), "state.json"), []byte(`{"breaches": `), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(sessionFile(project, e.SessionID), []byte("\xff"), 0o600); err != nil {
				t.Fatal(err)
			}
			if got := answer(t, project, input); got != want {
				t.Errorf("answered %q, want %q as in a clean project", got, want)
			}
			if got := gitStatus(t, project); got != "" {
				t.Errorf("git status shows:\n%s", got)
			}
		})
	}
}
