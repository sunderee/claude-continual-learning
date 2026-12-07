package state

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// childProject, when set, makes the test binary a child process that adds
// to a counter in the project it names: see TestCountersSurviveProcesses.
const childProject = "STATE_TEST_CHILD_PROJECT"

// childAdds is how many times each child process adds one.
const childAdds = 25

func TestMain(m *testing.M) {
	if project := os.Getenv(childProject); project != "" {
		os.Exit(countInChild(project))
	}
	os.Exit(m.Run())
}

func countInChild(project string) int {
	f := NewFolder(project, nil, slog.New(slog.DiscardHandler))
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	for range childAdds {
		if err := f.UpdateState(ctx, func(s *State) { s.Deliveries["L-k7q2m9"]++ }); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	return 0
}

// sessionID is shaped like the ids Claude Code gives sessions.
const sessionID = "8c3f2a61-5d0e-4b7a-9f14-2e6c8d9b0a37"

// logTo returns a logger writing text records to b.
func logTo(b *bytes.Buffer) *slog.Logger {
	return slog.New(slog.NewTextHandler(b, nil))
}

func folder(t *testing.T, project string) (*Folder, *bytes.Buffer) {
	t.Helper()
	var log bytes.Buffer
	return NewFolder(project, nil, logTo(&log)), &log
}

func stateDir(project string) string {
	return filepath.Join(project, filepath.FromSlash(Dir))
}

// gitStatus returns what git status shows in project. CI must run it, so
// a missing git fails the test there instead of skipping it.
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
	cmd := exec.CommandContext(t.Context(), git, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules")
	cmd.Dir = project
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

// TestFolderIsIgnoredByGit: after every kind of write, git status in the
// project shows nothing from the state folder.
func TestFolderIsIgnoredByGit(t *testing.T) {
	project := t.TempDir()
	if got := gitStatus(t, project); got != "" {
		t.Fatalf("a new repository shows %q", got)
	}
	f, _ := folder(t, project)
	ctx := t.Context()
	if err := f.UpdateState(ctx, func(s *State) { s.Breaches["L-k7q2m9"] = 1 }); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Delivered = append(s.Delivered, "L-k7q2m9") }); err != nil {
		t.Fatal(err)
	}
	write(t, NewErrorLog(project, nil, io.Discard), "level=ERROR msg=x\n")
	for _, name := range []string{".gitignore", "state.json", "sessions/" + sessionID + ".json", "errors.log", "lock"} {
		if _, err := os.Stat(filepath.Join(stateDir(project), filepath.FromSlash(name))); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if got := gitStatus(t, project); got != "" {
		t.Errorf("git status shows:\n%s", got)
	}
}

// TestGitignoreComesBack: a .gitignore that was deleted is written again
// before anything else, and one that was changed is left alone.
func TestGitignoreComesBack(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	if err := f.UpdateState(ctx, func(*State) {}); err != nil {
		t.Fatal(err)
	}
	gitignore := filepath.Join(stateDir(project), ".gitignore")
	if err := os.Remove(gitignore); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Cue = true }); err != nil {
		t.Fatal(err)
	}
	if got := read(t, gitignore); got != "*\n" {
		t.Errorf(".gitignore = %q, want %q", got, "*\n")
	}
	if err := os.WriteFile(gitignore, []byte("*\n!keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateState(ctx, func(*State) {}); err != nil {
		t.Fatal(err)
	}
	if got := read(t, gitignore); got != "*\n!keep\n" {
		t.Errorf(".gitignore = %q, want it left as it was", got)
	}
}

// TestNothingIsCreatedByReading: reading state that does not exist yet
// leaves the project as it was.
func TestNothingIsCreatedByReading(t *testing.T) {
	project := t.TempDir()
	f, log := folder(t, project)
	ctx := t.Context()
	s, err := f.State(ctx)
	if err != nil || len(s.Breaches)+len(s.Deliveries)+len(s.Checked) != 0 {
		t.Errorf("State = %+v, %v; want an empty state", s, err)
	}
	sess, err := f.Session(ctx, sessionID)
	if err != nil || sess.Cue || len(sess.Reminded)+len(sess.Delivered)+len(sess.Failures) != 0 {
		t.Errorf("Session = %+v, %v; want an empty session", sess, err)
	}
	if n, err := f.PruneSessions(time.Now()); n != 0 || err != nil {
		t.Errorf("PruneSessions = %d, %v; want 0, nil", n, err)
	}
	if entries, _ := os.ReadDir(project); len(entries) != 0 {
		t.Errorf("reading created %d entries in the project", len(entries))
	}
	if log.Len() != 0 {
		t.Errorf("logged %q", log.String())
	}
}

// TestStateRoundTrip: what UpdateState stores, State reads back, in a
// file a person can read.
func TestStateRoundTrip(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	at := time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC)
	err := f.UpdateState(ctx, func(s *State) {
		s.Breaches["L-k7q2m9"] = 2
		s.Deliveries["L-b3x8tt"] = 7
		s.Checked["end-conditions"] = at
		s.Sessions = 12
		s.Used["L-b3x8tt"] = 11
	})
	if err != nil {
		t.Fatal(err)
	}
	s, err := f.State(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Breaches["L-k7q2m9"] != 2 || s.Deliveries["L-b3x8tt"] != 7 || !s.Checked["end-conditions"].Equal(at) ||
		s.Sessions != 12 || s.Used["L-b3x8tt"] != 11 {
		t.Errorf("State = %+v", s)
	}
	data := read(t, filepath.Join(stateDir(project), "state.json"))
	if !strings.Contains(data, "\n") || !strings.Contains(data, `"L-k7q2m9": 2`) {
		t.Errorf("state.json is not indented JSON:\n%s", data)
	}

	// The secret check reads the keys sorted, so the file must hold them
	// in that order too.
	keys := []string{"L-000000", "L-111111", "L-222222", "L-333333", "L-444444", "L-555555", "L-666666", "L-777777"}
	if err := f.UpdateState(ctx, func(s *State) {
		for _, k := range keys {
			s.Deliveries[k] = 1
		}
	}); err != nil {
		t.Fatal(err)
	}
	data = read(t, filepath.Join(stateDir(project), "state.json"))
	for i := 1; i < len(keys); i++ {
		if strings.Index(data, keys[i-1]) > strings.Index(data, keys[i]) {
			t.Fatalf("state.json does not hold its keys sorted:\n%s", data)
		}
	}
}

// TestCountersSurviveProcesses: eight processes adding to one counter at
// once lose none of their additions.
func TestCountersSurviveProcesses(t *testing.T) {
	project := t.TempDir()
	const children = 8
	var wg sync.WaitGroup
	for range children {
		wg.Go(func() {
			cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$") //nolint:gosec // G702: the test runs its own binary as a child.
			cmd.Env = append(os.Environ(), childProject+"="+project)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Errorf("child: %v\n%s", err, out)
			}
		})
	}
	wg.Wait()
	f, _ := folder(t, project)
	s, err := f.State(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := s.Deliveries["L-k7q2m9"]; got != children*childAdds {
		t.Errorf("the counter is %d, want %d", got, children*childAdds)
	}
}

// TestConcurrentSessionUpdates: twenty writers adding to one session file
// at once leave all twenty entries.
func TestConcurrentSessionUpdates(t *testing.T) {
	project := t.TempDir()
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			f, _ := folder(t, project)
			id := fmt.Sprintf("L-%06d", i)
			if err := f.UpdateSession(t.Context(), sessionID, func(s *Session) { s.Delivered = append(s.Delivered, id) }); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	f, _ := folder(t, project)
	s, err := f.Session(t.Context(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.Delivered) != 20 || len(slices.Compact(slices.Sorted(slices.Values(s.Delivered)))) != 20 {
		t.Errorf("Delivered = %q, want 20 different ids", s.Delivered)
	}
}

// TestLockWaitsForItsBudget: an update that cannot get the lock gives up
// when its context ends, and changes nothing.
func TestLockWaitsForItsBudget(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	if err := f.UpdateState(t.Context(), func(s *State) { s.Deliveries["L-k7q2m9"] = 1 }); err != nil {
		t.Fatal(err)
	}
	held := make(chan struct{})
	release := make(chan struct{})
	done := make(chan error)
	go func() {
		done <- f.UpdateState(context.Background(), func(*State) {
			close(held)
			<-release
		})
	}()
	<-held
	ctx, cancel := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := f.UpdateState(ctx, func(s *State) { s.Deliveries["L-k7q2m9"] = 99 })
	close(release)
	if err := <-done; err != nil {
		t.Errorf("the update that held the lock: %v", err)
	}
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v, want the context's deadline", err)
	}
	if d := time.Since(start); d > time.Second {
		t.Errorf("gave up after %v", d)
	}
	s, err := f.State(t.Context())
	if err != nil || s.Deliveries["L-k7q2m9"] == 99 {
		t.Errorf("State = %+v, %v; want the update that timed out left out", s, err)
	}
}

// TestLockIsTheFoldersLock: Lock creates the folder, .gitignore first, and
// takes the lock that every change in the folder takes, so a change, or
// another Lock, waits for unlock.
func TestLockIsTheFoldersLock(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	unlock, err := f.Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(stateDir(project), ".gitignore")); got != "*\n" {
		t.Errorf(".gitignore = %q", got)
	}
	if got := gitStatus(t, project); got != "" {
		t.Errorf("git status shows:\n%s", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer cancel()
	if err := f.UpdateState(ctx, func(*State) {}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("UpdateState while the lock is held: got %v, want the deadline", err)
	}
	other, _ := folder(t, project)
	if again, err := other.Lock(ctx); !errors.Is(err, context.DeadlineExceeded) {
		if err == nil {
			again()
		}
		t.Errorf("Lock while the lock is held: got %v, want the deadline", err)
	}
	unlock()
	if err := f.UpdateState(t.Context(), func(*State) {}); err != nil {
		t.Errorf("UpdateState after unlock: %v", err)
	}
	unlock, err = other.Lock(t.Context())
	if err != nil {
		t.Fatalf("Lock after unlock: %v", err)
	}
	unlock()
}

// TestCorruptStateIsReset: a state.json that cannot be read is replaced by
// an empty state with one log line, and reading again logs nothing more.
func TestCorruptStateIsReset(t *testing.T) {
	for name, content := range map[string]string{
		"empty":               "",
		"not JSON":            "not json at all",
		"cut short":           `{"breaches": {"L-k7q2m9": `,
		"a list":              `[1, 2, 3]`,
		"a wrong type":        `{"breaches": {"L-k7q2m9": "two"}}`,
		"a field twice":       `{"breaches": {}, "breaches": {}}`,
		"invalid UTF-8":       "{\"checked\": {\"\xff\": \"2026-12-05T09:30:00Z\"}}",
		"a byte-order mark":   "\ufeff{}",
		"5 MB":                `{"deliveries": {"` + strings.Repeat("a", 5<<20) + `": 1}}`,
		"a key that is no id": `{"checked": {"two words": "2026-12-05T09:30:00Z"}}`,
		"an empty key":        `{"breaches": {"": 1}}`,
	} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			f, log := folder(t, project)
			ctx := t.Context()
			if err := f.UpdateState(ctx, func(*State) {}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(stateDir(project), "state.json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			s, err := f.State(ctx)
			if err != nil || len(s.Breaches)+len(s.Deliveries)+len(s.Checked) != 0 {
				t.Errorf("State = %+v, %v; want an empty state", s, err)
			}
			if got := strings.Count(log.String(), "\n"); got != 1 || !strings.Contains(log.String(), "state.json") {
				t.Errorf("logged %q, want one line naming state.json", log.String())
			}
			if name == "5 MB" && !strings.Contains(log.String(), "larger than") {
				t.Errorf("logged %q, want the reason: the file is too large", log.String())
			}
			if err := f.UpdateState(ctx, func(s *State) { s.Deliveries["L-k7q2m9"]++ }); err != nil {
				t.Fatal(err)
			}
			if s, err := f.State(ctx); err != nil || s.Deliveries["L-k7q2m9"] != 1 {
				t.Errorf("after the reset, State = %+v, %v", s, err)
			}
			if got := strings.Count(log.String(), "\n"); got != 1 {
				t.Errorf("logged %d lines in all, want 1:\n%s", got, log.String())
			}
		})
	}
}

// TestCorruptSessionIsReset: the same for a session file.
func TestCorruptSessionIsReset(t *testing.T) {
	for name, content := range map[string]string{
		"cut short":           `{"cue": tru`,
		"an id that is no id": `{"reminded": ["two words"]}`,
		"an empty id":         `{"delivered": [""]}`,
	} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			f, log := folder(t, project)
			ctx := t.Context()
			if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Cue = true }); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(stateDir(project), "sessions", sessionID+".json")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
			if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Reminded = append(s.Reminded, "L-k7q2m9") }); err != nil {
				t.Fatal(err)
			}
			s, err := f.Session(ctx, sessionID)
			if err != nil || s.Cue || !slices.Equal(s.Reminded, []string{"L-k7q2m9"}) || len(s.Delivered) != 0 {
				t.Errorf("Session = %+v, %v; want only the update after the reset", s, err)
			}
			if got := strings.Count(log.String(), "\n"); got != 1 || !strings.Contains(log.String(), "session") {
				t.Errorf("logged %q, want one line about the session file", log.String())
			}
		})
	}
}

// TestIDsAreChecked: the keys of state.json and the lists of a session
// hold ids, never free text, so an update that puts anything else there
// is refused and leaves the files as they were.
func TestIDsAreChecked(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	long := strings.Repeat("a", 128)
	if err := f.UpdateState(ctx, func(s *State) {
		s.Breaches["L-k7q2m9"] = 1
		s.Deliveries[long] = 1
		s.Checked["end-conditions"] = time.Now()
	}); err != nil {
		t.Fatalf("valid ids: %v", err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) {
		s.Reminded = []string{"L-k7q2m9"}
		s.Delivered = []string{"L-b3x8tt", "A_9"}
	}); err != nil {
		t.Fatalf("valid ids: %v", err)
	}
	statePath := filepath.Join(stateDir(project), "state.json")
	sessionPath := filepath.Join(stateDir(project), "sessions", sessionID+".json")
	beforeState, beforeSession := read(t, statePath), read(t, sessionPath)

	for _, id := range []string{"", "two words", "L-k7q2m9\n", "a/b", "../x", "-x", "_x", ".x", "\u00e9t\u00e9", long + "a"} {
		if err := f.UpdateState(ctx, func(s *State) { s.Checked[id] = time.Now() }); !errors.Is(err, ErrID) {
			t.Errorf("Checked[%q]: got %v, want ErrID", id, err)
		}
		if err := f.UpdateState(ctx, func(s *State) { s.Breaches[id]++ }); !errors.Is(err, ErrID) {
			t.Errorf("Breaches[%q]: got %v, want ErrID", id, err)
		}
		if err := f.UpdateState(ctx, func(s *State) { s.Deliveries[id]++ }); !errors.Is(err, ErrID) {
			t.Errorf("Deliveries[%q]: got %v, want ErrID", id, err)
		}
		if err := f.UpdateState(ctx, func(s *State) { s.Used[id] = 1 }); !errors.Is(err, ErrID) {
			t.Errorf("Used[%q]: got %v, want ErrID", id, err)
		}
		if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Reminded = append(s.Reminded, id) }); !errors.Is(err, ErrID) {
			t.Errorf("Reminded %q: got %v, want ErrID", id, err)
		}
		if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Delivered = append(s.Delivered, id) }); !errors.Is(err, ErrID) {
			t.Errorf("Delivered %q: got %v, want ErrID", id, err)
		}
	}
	if got := read(t, statePath); got != beforeState {
		t.Errorf("state.json changed:\n%s", got)
	}
	if got := read(t, sessionPath); got != beforeSession {
		t.Errorf("the session file changed:\n%s", got)
	}
}

// TestASecretSplitOverNeighbouringKeys: a .env value whose halves are two
// keys that the file holds next to each other is refused, whatever order
// the map gives the keys in.
func TestASecretSplitOverNeighbouringKeys(t *testing.T) {
	first, second := "Aq7vT2xK9p", "Lr4WbN8sYd"
	for range 20 {
		project := t.TempDir()
		if err := os.WriteFile(filepath.Join(project, ".env"), []byte("DB_PASSWORD="+first+second+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		f, _ := folder(t, project)
		err := f.UpdateState(t.Context(), func(s *State) {
			s.Checked[first] = time.Time{}
			s.Checked[second] = time.Time{}
		})
		if !errors.Is(err, scrub.ErrSecret) {
			t.Fatalf("got %v, want a rejection", err)
		}
	}
}

// TestAWriteCutShortLeavesTheOldFile: a write that stopped before its
// rename, as when the process is killed, leaves the old file whole, and the
// next write goes through.
func TestAWriteCutShortLeavesTheOldFile(t *testing.T) {
	project := t.TempDir()
	f, log := folder(t, project)
	ctx := t.Context()
	if err := f.UpdateState(ctx, func(s *State) { s.Deliveries["L-k7q2m9"] = 3 }); err != nil {
		t.Fatal(err)
	}
	// What a killed write leaves behind: half a file under the name the
	// program writes to before it renames.
	tmp := filepath.Join(stateDir(project), "state.json.tmp")
	if err := os.WriteFile(tmp, []byte(`{"deliveries": {"L-k7q`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := f.State(ctx); err != nil || s.Deliveries["L-k7q2m9"] != 3 {
		t.Errorf("State = %+v, %v; want the old state", s, err)
	}
	if err := f.UpdateState(ctx, func(s *State) { s.Deliveries["L-k7q2m9"]++ }); err != nil {
		t.Fatal(err)
	}
	if s, err := f.State(ctx); err != nil || s.Deliveries["L-k7q2m9"] != 4 {
		t.Errorf("State = %+v, %v; want 4", s, err)
	}
	if _, err := os.Stat(tmp); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the temporary file is still there: %v", err)
	}
	if log.Len() != 0 {
		t.Errorf("logged %q", log.String())
	}
}

// TestSessionIDs: a session file is named after its session id, so an id
// that could name anything but one file in sessions/ is refused, and
// nothing is written for it.
func TestSessionIDs(t *testing.T) {
	for _, id := range []string{sessionID, "abc", "A-b_9", strings.Repeat("a", 128)} {
		project := t.TempDir()
		f, _ := folder(t, project)
		if err := f.UpdateSession(t.Context(), id, func(s *Session) { s.Cue = true }); err != nil {
			t.Errorf("UpdateSession(%q): %v", id, err)
		}
		if _, err := os.Stat(filepath.Join(stateDir(project), "sessions", id+".json")); err != nil {
			t.Errorf("%q: %v", id, err)
		}
	}
	for _, id := range []string{"", ".", "..", "../x", "../../escape", "a/b", `a\b`, "/abs", "x\x00y", ".hidden",
		"-starts-with-a-dash", "a b", "a.json", "ab\n", "\u00e9t\u00e9", strings.Repeat("a", 129)} {
		t.Run(strconv.Quote(id), func(t *testing.T) {
			parent := t.TempDir()
			project := filepath.Join(parent, "project")
			if err := os.Mkdir(project, 0o700); err != nil {
				t.Fatal(err)
			}
			f, _ := folder(t, project)
			ctx := t.Context()
			if err := f.UpdateSession(ctx, id, func(s *Session) { s.Cue = true }); !errors.Is(err, ErrSessionID) {
				t.Errorf("UpdateSession: got %v, want ErrSessionID", err)
			}
			if _, err := f.Session(ctx, id); !errors.Is(err, ErrSessionID) {
				t.Errorf("Session: got %v, want ErrSessionID", err)
			}
			entries, err := os.ReadDir(parent)
			if err != nil {
				t.Fatal(err)
			}
			if len(entries) != 1 {
				t.Errorf("the folder around the project has %d entries", len(entries))
			}
			if _, err := os.Stat(filepath.Join(stateDir(project), "sessions")); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("sessions/ was created: %v", err)
			}
		})
	}
}

// TestPruneSessions: session files untouched for more than 14 days are
// removed; newer ones, and anything that is not a regular file, stay.
func TestPruneSessions(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	now := time.Now()
	ids := map[string]time.Duration{
		"old":       15 * 24 * time.Hour,
		"just-over": SessionMaxAge + time.Minute,
		"recent":    13 * 24 * time.Hour,
		"new":       0,
	}
	for id, age := range ids {
		if err := f.UpdateSession(ctx, id, func(s *Session) { s.Cue = true }); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(stateDir(project), "sessions", id+".json")
		if err := os.Chtimes(path, now.Add(-age), now.Add(-age)); err != nil {
			t.Fatal(err)
		}
	}
	sessions := filepath.Join(stateDir(project), "sessions")
	oldDir := filepath.Join(sessions, "a-folder")
	if err := os.Mkdir(oldDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(oldDir, now.Add(-30*24*time.Hour), now.Add(-30*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	leftover := filepath.Join(sessions, "old.json.tmp")
	if err := os.WriteFile(leftover, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(leftover, now.Add(-20*24*time.Hour), now.Add(-20*24*time.Hour)); err != nil {
		t.Fatal(err)
	}

	n, err := f.PruneSessions(now)
	if err != nil || n != 3 {
		t.Errorf("PruneSessions = %d, %v; want 3, nil", n, err)
	}
	for id, want := range map[string]bool{"old": false, "just-over": false, "recent": true, "new": true} {
		_, err := os.Stat(filepath.Join(sessions, id+".json"))
		if got := err == nil; got != want {
			t.Errorf("%s: kept %v, want %v", id, got, want)
		}
	}
	if _, err := os.Stat(oldDir); err != nil {
		t.Errorf("a folder in sessions/ was removed: %v", err)
	}
	if _, err := os.Stat(leftover); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("an old leftover temporary file was kept: %v", err)
	}
}

// TestPruneLeavesLinkTargets: a link in sessions/ is not followed: its
// target stays, whatever its age.
func TestPruneLeavesLinkTargets(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	if err := f.UpdateSession(t.Context(), sessionID, func(*Session) {}); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(project, "keep.txt")
	if err := os.WriteFile(victim, []byte("keep\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-60 * 24 * time.Hour)
	if err := os.Chtimes(victim, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(stateDir(project), "sessions", "link.json")); err != nil {
		t.Fatal(err)
	}
	if _, err := f.PruneSessions(time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := read(t, victim); got != "keep\n" {
		t.Errorf("the link's target holds %q", got)
	}
}

// TestUpdatesAreChecked: a state update that would store a secret is
// refused whole, and the file stays as it was. So is one the check cannot
// judge. A session's failure that would store one is dropped, and the
// rest of the session kept.
func TestUpdatesAreChecked(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Cue = true }); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(stateDir(project), "sessions", sessionID+".json")
	before := read(t, path)

	for name, failures := range map[string][]Failure{
		"a token in an excerpt":            {{Command: "git push", Excerpt: "bad credentials: " + token, At: time.Now()}},
		"a token in a command that worked": {{Command: "git push", Then: []string{"git push https://" + token + "@example.com/x.git"}}},
		// Two halves of a token in two fields, or two failures, are one
		// secret.
		"a token split over two fields":   {{Command: token[:20], Excerpt: token[20:]}},
		"a token split over two failures": {{Command: "deploy", Excerpt: token[:20]}, {Command: token[20:]}},
	} {
		err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Failures = append(s.Failures, failures...) })
		if err != nil {
			t.Errorf("%s: %v", name, err)
		}
		if got := read(t, path); got != before {
			t.Errorf("%s: the session file is\n%s", name, got)
		}
	}
	// Only the failure that holds the secret goes, wherever it holds it.
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) {
		s.Failures = []Failure{{Command: "git push", Then: []string{"git push https://" + token + "@example.com/x.git"}}, {Command: "npm test"}}
	}); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.Session(ctx, sessionID); len(s.Failures) != 1 || s.Failures[0].Command != "npm test" {
		t.Errorf("a token in a command that worked: the session keeps %+v", s.Failures)
	}
	// A secret whose halves pass the check alone, split between what
	// worked after one failure and the next failure, takes them all.
	first, second := "Aq7vT2xK9p", "Lr4WbN8sYd"
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("DB_PASSWORD="+first+second+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) {
		s.Failures = []Failure{{Command: "deploy", Then: []string{first}}, {Command: second}, {Command: "npm test"}}
	}); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.Session(ctx, sessionID); len(s.Failures) != 0 {
		t.Errorf("a secret split between failures: the session keeps %+v", s.Failures)
	}
	if err := os.Remove(filepath.Join(project, ".env")); err != nil {
		t.Fatal(err)
	}

	// A failure kept before a .env named its secret goes, and the change
	// that comes with it is kept.
	password := "Tr0ub4dor" + "&3x"
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) {
		s.Failures = append(s.Failures, Failure{Command: "deploy --password " + password}, Failure{Command: "npm test"})
	}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("DB_PASSWORD="+password+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Delivered = append(s.Delivered, "L-k7q2m9") }); err != nil {
		t.Fatal(err)
	}
	if s, _ := f.Session(ctx, sessionID); len(s.Failures) != 1 || s.Failures[0].Command != "npm test" || !s.Cue || len(s.Delivered) != 1 {
		t.Errorf("after the .env the session is %+v", s)
	}
	if err := os.Remove(filepath.Join(project, ".env")); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Failures, s.Delivered = nil, nil }); err != nil {
		t.Fatal(err)
	}

	err := f.UpdateState(ctx, func(s *State) { s.Checked[token] = time.Now() })
	if !errors.Is(err, scrub.ErrSecret) {
		t.Errorf("a token as a key: got %v, want a rejection", err)
	}
	if got := read(t, path); got != before {
		t.Errorf("the session file changed:\n%s", got)
	}
	if data, _ := os.ReadFile(filepath.Join(stateDir(project), "state.json.tmp")); bytes.Contains(data, []byte(token)) {
		t.Error("the secret reached the temporary file")
	}

	if os.Getuid() == 0 {
		return // root reads any file
	}
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("K=v\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Cue = false }); err == nil {
		t.Error("an update went through with a .env the check cannot read")
	}
	if got := read(t, path); got != before {
		t.Errorf("the session file changed:\n%s", got)
	}
}

// TestUpdatesAreCheckedAgainstTheEnvironment: the value of an environment
// variable with a secret name is not kept, though nothing else about the
// text looks secret. The same failure is kept without that variable.
func TestUpdatesAreCheckedAgainstTheEnvironment(t *testing.T) {
	password := "Tr0ub4dor" + "&3x"
	change := func(s *Session) {
		s.Cue = true
		s.Failures = append(s.Failures, Failure{Command: "deploy", Excerpt: "login failed with " + password})
	}
	for _, tc := range []struct {
		name    string
		environ []string
		kept    int
	}{
		{"with the variable", []string{"SERVICE_PASSWORD=" + password}, 0},
		{"without the variable", nil, 1},
	} {
		f := NewFolder(t.TempDir(), tc.environ, slog.New(slog.DiscardHandler))
		if err := f.UpdateSession(t.Context(), sessionID, change); err != nil {
			t.Errorf("%s: %v", tc.name, err)
		}
		if s, _ := f.Session(t.Context(), sessionID); len(s.Failures) != tc.kept || !s.Cue {
			t.Errorf("%s: the session is %+v", tc.name, s)
		}
	}
}

// TestALinkedFolderIsRefused: a state folder that is a symbolic link is
// refused wherever it points, also inside the project, where its
// .gitignore would hide the target's new files from git. Nothing is
// written through it. A .claude folder that links inside the project is
// followed: the state folder there is a real folder.
func TestALinkedFolderIsRefused(t *testing.T) {
	for _, where := range []string{"inside", "outside"} {
		t.Run(where, func(t *testing.T) {
			project := t.TempDir()
			target := filepath.Join(project, "src")
			if where == "outside" {
				target = t.TempDir()
			}
			if err := os.MkdirAll(target, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.MkdirAll(filepath.Join(project, ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, stateDir(project)); err != nil {
				t.Fatal(err)
			}
			f, _ := folder(t, project)
			ctx := t.Context()
			for name, err := range map[string]error{
				"UpdateState":   f.UpdateState(ctx, func(*State) {}),
				"UpdateSession": f.UpdateSession(ctx, sessionID, func(*Session) {}),
				"State":         func() error { _, err := f.State(ctx); return err }(),
				"Session":       func() error { _, err := f.Session(ctx, sessionID); return err }(),
				"PruneSessions": func() error { _, err := f.PruneSessions(time.Now()); return err }(),
				"ErrorLog":      func() error { _, err := NewErrorLog(project, nil, io.Discard).Write([]byte("x\n")); return err }(),
				"Lock": func() error {
					unlock, err := f.Lock(ctx)
					if err == nil {
						unlock()
					}
					return err
				}(),
			} {
				if !errors.Is(err, ErrLinked) {
					t.Errorf("%s: got %v, want ErrLinked", name, err)
				}
			}
			if entries, _ := os.ReadDir(target); len(entries) != 0 {
				t.Errorf("%d entries were written through the link", len(entries))
			}
		})
	}

	t.Run(".claude links inside the project", func(t *testing.T) {
		project := t.TempDir()
		if err := os.MkdirAll(filepath.Join(project, "config", "claude"), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(filepath.Join("config", "claude"), filepath.Join(project, ".claude")); err != nil {
			t.Fatal(err)
		}
		f, _ := folder(t, project)
		if err := f.UpdateState(t.Context(), func(*State) {}); err != nil {
			t.Fatal(err)
		}
		if got := read(t, filepath.Join(project, "config", "claude", "continual-learning", ".gitignore")); got != "*\n" {
			t.Errorf(".gitignore = %q", got)
		}
		if got := gitStatus(t, project); strings.Contains(got, "continual-learning") {
			t.Errorf("git status shows the state folder:\n%s", got)
		}
	})

	t.Run(".claude links out of the project", func(t *testing.T) {
		project, outside := t.TempDir(), t.TempDir()
		if err := os.Symlink(outside, filepath.Join(project, ".claude")); err != nil {
			t.Fatal(err)
		}
		f, _ := folder(t, project)
		if err := f.UpdateState(t.Context(), func(*State) {}); err == nil {
			t.Error("UpdateState wrote through a link out of the project")
		}
		if _, err := NewErrorLog(project, nil, io.Discard).Write([]byte("x\n")); err == nil {
			t.Error("ErrorLog wrote through a link out of the project")
		}
		if entries, _ := os.ReadDir(outside); len(entries) != 0 {
			t.Errorf("%d entries were written out of the project", len(entries))
		}
	})
}

// TestTheFolderIsNotAFolder: a state folder, or sessions/, that is a file
// is an error, not a panic, and the file is left as it was.
func TestTheFolderIsNotAFolder(t *testing.T) {
	for _, name := range []string{Dir, Dir + "/sessions"} {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			path := filepath.Join(project, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, []byte("a file\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			f, _ := folder(t, project)
			if err := f.UpdateSession(t.Context(), sessionID, func(*Session) {}); err == nil {
				t.Error("UpdateSession went through")
			}
			if got := read(t, path); got != "a file\n" {
				t.Errorf("the file holds %q", got)
			}
		})
	}
}

// TestTips: state.json keeps, by learning id, the commit a branch was last
// seen at. A value is a commit id as git prints it and nothing else; the
// secret check does not read it, since it would take any commit id for a
// random secret.
func TestTips(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	sha1 := "33f08964dbfd413b453ae94e80954714190a02be"
	sha256 := strings.Repeat("e3b0c442", 8)
	if err := f.UpdateState(ctx, func(s *State) {
		s.Tips["L-k7q2m9"] = sha1
		s.Tips["L-b3x8tt"] = sha256
	}); err != nil {
		t.Fatalf("commit ids: %v", err)
	}
	got, err := f.State(ctx)
	if err != nil || got.Tips["L-k7q2m9"] != sha1 || got.Tips["L-b3x8tt"] != sha256 {
		t.Fatalf("State() = %v, %v", got.Tips, err)
	}
	statePath := filepath.Join(stateDir(project), "state.json")
	before := read(t, statePath)
	for _, tc := range []struct{ id, tip string }{
		{"L-k7q2m9", "main"},
		{"L-k7q2m9", strings.ToUpper(sha1)},
		{"L-k7q2m9", sha1[:39]},
		{"L-k7q2m9", sha1 + "0"},
		{"L-k7q2m9", "ghp_" + sha1[:36]},
		{"L-k7q2m9", ""},
		{"two words", sha1},
		{"../x", sha1},
	} {
		if err := f.UpdateState(ctx, func(s *State) { s.Tips[tc.id] = tc.tip }); !errors.Is(err, ErrID) {
			t.Errorf("Tips[%q] = %q: got %v, want ErrID", tc.id, tc.tip, err)
		}
	}
	if got := read(t, statePath); got != before {
		t.Errorf("state.json changed:\n%s", got)
	}
	// A file that holds anything else there is reset when read.
	if err := os.WriteFile(statePath, []byte(`{"tips":{"L-k7q2m9":"not a commit"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, err := f.State(ctx); err != nil || len(got.Tips) != 0 {
		t.Errorf("a file with a tip that is no commit id: %v, %v", got.Tips, err)
	}
}

// TestSessionEnded: a session keeps the ids of the learnings that ended
// during it and that Claude has not been told of; they are ids.
func TestSessionEnded(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	ctx := t.Context()
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Ended = []string{"L-k7q2m9"} }); err != nil {
		t.Fatal(err)
	}
	if got, err := f.Session(ctx, sessionID); err != nil || !slices.Equal(got.Ended, []string{"L-k7q2m9"}) {
		t.Errorf("Session() = %v, %v", got.Ended, err)
	}
	if err := f.UpdateSession(ctx, sessionID, func(s *Session) { s.Ended = append(s.Ended, "two words") }); !errors.Is(err, ErrID) {
		t.Errorf("an Ended that is no id: %v", err)
	}
}

func TestSessions(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	if ids, err := f.Sessions(); err != nil || len(ids) != 0 {
		t.Fatalf("with no state folder: %v, %v", ids, err)
	}
	for _, id := range []string{"s-1", "s-2", "abc_3"} {
		if err := f.UpdateSession(t.Context(), id, func(s *Session) { s.Cue = true }); err != nil {
			t.Fatal(err)
		}
	}
	dir := filepath.Join(project, ".claude", "continual-learning", "sessions")
	for name, content := range map[string]string{"notes.txt": "x", "-bad.json": "{}", "x.json.tmp": "{}"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "d.json"), 0o700); err != nil {
		t.Fatal(err)
	}
	ids, err := f.Sessions()
	slices.Sort(ids)
	if err != nil || !slices.Equal(ids, []string{"abc_3", "s-1", "s-2"}) {
		t.Errorf("Sessions = %v, %v", ids, err)
	}
}
