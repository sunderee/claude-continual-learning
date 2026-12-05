//go:build unix

package ledger_test

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// TestReadOnly: a change to a read-only LEARNINGS.md, or project folder,
// is an error, not a panic, and the file is left as it is. A read-only
// file is still read.
func TestReadOnly(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes to read-only files")
	}
	base := everyForm(t)
	chmod := func(t *testing.T, path string, mode os.FileMode) {
		t.Helper()
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}

	t.Run("the file", func(t *testing.T) {
		dir := newProject(t, base)
		path := filepath.Join(dir, ledger.File)
		chmod(t, path, 0o444)
		for name, op := range everyOperation() {
			if _, err := op(t.Context(), newStore(dir, "L-a1b2c3")); err == nil {
				t.Errorf("%s went through", name)
			}
		}
		if ledgerIn(t, dir) != base {
			t.Error("the file changed")
		}
		if info, err := os.Stat(path); err != nil || info.Mode().Perm() != 0o444 {
			t.Errorf("the file is now %v, %v", info, err)
		}
		// A file a person made read-only is still read.
		if l, err := ledger.NewStore(dir, nil).Read(); err != nil || len(l.Entries) != 10 {
			t.Errorf("Read = %v, %v; want the ten learnings", l, err)
		}
	})

	t.Run("the project folder, with no file", func(t *testing.T) {
		dir := newProject(t, "")
		chmod(t, dir, 0o555)
		t.Cleanup(func() { chmod(t, dir, 0o755) })
		if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); err == nil {
			t.Error("Add went through")
		}
		if ledgerIn(t, dir) != "" {
			t.Error("LEARNINGS.md was written")
		}
	})

	t.Run("the project folder, with the file", func(t *testing.T) {
		dir := newProject(t, "")
		// An earlier change made the state folder, where a change writes
		// the new file before it renames it into place.
		if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); err != nil {
			t.Fatal(err)
		}
		before := ledgerIn(t, dir)
		chmod(t, dir, 0o555)
		t.Cleanup(func() { chmod(t, dir, 0o755) })
		for name, op := range map[string]operation{
			"Add":       add(temporal()),
			"End":       end("L-a1b2c3", ledger.Ended{On: today, Reason: "a test ended it"}),
			"Supersede": supersede("L-a1b2c3", temporal()),
			"SetGuard":  setGuard("L-a1b2c3", ledger.Guard{Mode: ledger.Remind}),
		} {
			if _, err := op(t.Context(), newStore(dir, "L-d4e5f6")); err == nil {
				t.Errorf("%s went through", name)
			}
		}
		if ledgerIn(t, dir) != before {
			t.Error("the file changed")
		}
	})
}

// TestModeIsKept: a change keeps the file's permissions, and a new file
// gets those of any new file.
func TestModeIsKept(t *testing.T) {
	for _, mode := range []os.FileMode{0o600, 0o640, 0o755} {
		t.Run(mode.String(), func(t *testing.T) {
			dir := newProject(t, everyForm(t))
			path := filepath.Join(dir, ledger.File)
			if err := os.Chmod(path, mode); err != nil {
				t.Fatal(err)
			}
			if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); err != nil {
				t.Fatal(err)
			}
			if info, err := os.Stat(path); err != nil || info.Mode().Perm() != mode {
				t.Errorf("the file is now %v, %v; want %v", info, err, mode)
			}
		})
	}

	t.Run("a new file", func(t *testing.T) {
		reference := filepath.Join(t.TempDir(), "new")
		if err := os.WriteFile(reference, nil, 0o666); err != nil { //nolint:gosec // G306: the mode a new file gets is what the test is after.
			t.Fatal(err)
		}
		want, err := os.Stat(reference)
		if err != nil {
			t.Fatal(err)
		}
		dir := newProject(t, "")
		// A temporary file left by a write cut short, with a mode of its
		// own.
		tmp := filepath.Join(dir, filepath.FromSlash(ledger.TempFile))
		if err := os.MkdirAll(filepath.Dir(tmp), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(tmp, []byte("# Learn"), 0o400); err != nil {
			t.Fatal(err)
		}
		if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); err != nil {
			t.Fatal(err)
		}
		if got, err := os.Stat(filepath.Join(dir, ledger.File)); err != nil || got.Mode() != want.Mode() {
			t.Errorf("the new file is %v, %v; want %v", got, err, want.Mode())
		}
	})
}

// TestNamedPipe: a LEARNINGS.md that is a named pipe is an error at once,
// whether the call reads or writes, instead of holding the call until the
// hook's time is up.
func TestNamedPipe(t *testing.T) {
	dir := newProject(t, "")
	path := filepath.Join(dir, ledger.File)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	calls := map[string]func() error{
		"Read": func() error { _, err := ledger.NewStore(dir, nil).Read(); return err },
	}
	for name, op := range everyOperation() {
		calls[name] = func() error { _, err := op(t.Context(), newStore(dir, "L-a1b2c3")); return err }
	}
	for name, call := range calls {
		done := make(chan error, 1)
		go func() { done <- call() }()
		select {
		case err := <-done:
			if err == nil {
				t.Errorf("%s went through", name)
			}
		case <-time.After(2 * time.Second):
			// Let the call go: a pipe opens once it has a writer.
			if w, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
				defer w.Close()
			}
			t.Fatalf("%s waited on a named pipe", name)
		}
	}
}
