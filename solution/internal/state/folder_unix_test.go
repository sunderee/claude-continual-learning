//go:build unix

package state

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestANamedPipeIsReset: a state.json that is a named pipe is reset at
// once, whether or not something holds its other end, instead of holding
// the call until the hook's time is up.
func TestANamedPipeIsReset(t *testing.T) {
	for _, writer := range []bool{false, true} {
		name := "no writer"
		if writer {
			name = "a writer that never writes"
		}
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			f, log := folder(t, project)
			if err := f.UpdateState(t.Context(), func(*State) {}); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(stateDir(project), "state.json")
			if err := os.Remove(path); err != nil {
				t.Fatal(err)
			}
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
			// O_RDWR opens a pipe without waiting for a reader.
			var w *os.File
			if writer {
				var err error
				if w, err = os.OpenFile(path, os.O_RDWR, 0); err != nil {
					t.Fatal(err)
				}
				defer w.Close()
			}
			done := make(chan error, 1)
			go func() {
				_, err := f.State(t.Context())
				done <- err
			}()
			select {
			case err := <-done:
				if err != nil {
					t.Fatal(err)
				}
			case <-time.After(2 * time.Second):
				t.Error("State waited on a named pipe")
				// Let the call go, so that the test ends: a writer that
				// closes ends a read, and a pipe with a writer opens.
				if writer {
					_ = w.Close()
				} else if w, err := os.OpenFile(path, os.O_RDWR, 0); err == nil {
					defer w.Close()
				}
				select {
				case err := <-done:
					t.Logf("then State returned %v", err)
				case <-time.After(5 * time.Second):
					t.Fatal("State still waits")
				}
				return
			}
			if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
				t.Errorf("state.json after the reset: %v, %v", info, err)
			}
			if log.Len() == 0 {
				t.Error("the reset was not logged")
			}
		})
	}
}

// TestTheOpenedFolderIsChecked: the state folder is looked at again once
// it is open, so a folder swapped for another, or for a link, between the
// first look and the open is refused.
func TestTheOpenedFolderIsChecked(t *testing.T) {
	project := t.TempDir()
	f, _ := folder(t, project)
	if err := f.UpdateState(t.Context(), func(*State) {}); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(filepath.Join(project, "src"), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	open := func(name string) *os.Root {
		t.Helper()
		r, err := root.OpenRoot(name)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = r.Close() })
		return r
	}

	if err := check(root, open(Dir), false); err != nil {
		t.Errorf("the folder itself: %v", err)
	}
	if err := check(root, open("src"), false); !errors.Is(err, ErrLinked) {
		t.Errorf("another folder: got %v, want ErrLinked", err)
	}
	// The folder opened, then moved away and a link to it put in its place.
	dir := open(Dir)
	moved := filepath.Join(project, ".claude", "moved")
	if err := os.Rename(stateDir(project), moved); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("moved", stateDir(project)); err != nil {
		t.Fatal(err)
	}
	if err := check(root, dir, false); !errors.Is(err, ErrLinked) {
		t.Errorf("a link to the opened folder: got %v, want ErrLinked", err)
	}
}
