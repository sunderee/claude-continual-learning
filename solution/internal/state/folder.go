package state

import (
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// Dir is the state folder, relative to the project root, with forward
// slashes as os.Root expects.
const Dir = ".claude/continual-learning"

// ErrLinked is the error for a state folder that is a symbolic link. The
// program refuses one wherever it points: inside the project, the folder's
// .gitignore would hide the target's new files from git.
var ErrLinked = errors.New("state: the state folder is a symbolic link, which the program refuses wherever it points")

// maxFile is the size of the largest state file the program reads. A
// larger one is taken for corrupt.
const maxFile = 1 << 20

// lockWait is how long the program sleeps between two tries at the lock.
const lockWait = 2 * time.Millisecond

// Folder is a project's state folder: docs/technical-spec.md, "Local
// state". It is created, with a .gitignore holding a single *, the first
// time something is written, so git never sees it.
//
// Every path goes through os.Root, so nothing can lead a write out of the
// state folder, and a state folder that is a symbolic link is refused.
// Every change takes the folder's advisory lock, reads the file again,
// passes the secret check, and replaces the file by rename, so a reader
// sees the old file or the new one and never a part of either.
type Folder struct {
	project string
	environ []string
	log     *slog.Logger
}

// NewFolder returns the state folder of the project whose root folder is
// project, an absolute path. environ, as NAME=value, is the environment
// the secret check takes values from, and log gets a line for each file
// that could not be read and was reset. Nothing is created until the
// first change.
func NewFolder(project string, environ []string, log *slog.Logger) *Folder {
	if log == nil {
		log = slog.Default()
	}
	return &Folder{project: project, environ: environ, log: log}
}

// openDir opens the state folder of project, an absolute path, as an
// os.Root. With create, it makes the folder first if it is missing, and
// the folder's .gitignore before anything else; without, a missing folder
// gives a nil root and no error.
func openDir(project string, create bool) (*os.Root, error) {
	if !filepath.IsAbs(project) {
		return nil, fmt.Errorf("state: the project folder %q is not an absolute path", project)
	}
	root, err := os.OpenRoot(project)
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	defer root.Close()

	info, err := root.Lstat(Dir)
	switch {
	case errors.Is(err, fs.ErrNotExist) && !create:
		return nil, nil
	case errors.Is(err, fs.ErrNotExist):
		if err := root.MkdirAll(Dir, 0o700); err != nil {
			return nil, fmt.Errorf("state: %w", err)
		}
	case err != nil:
		return nil, fmt.Errorf("state: %w", err)
	case info.Mode()&fs.ModeSymlink != 0:
		return nil, ErrLinked
	}
	dir, err := root.OpenRoot(Dir)
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	if err := check(root, dir, create); err != nil {
		_ = dir.Close()
		return nil, err
	}
	return dir, nil
}

// check looks at the state folder again once it is open as dir, so that a
// folder or link put in its place meanwhile is refused too, and with
// create, writes its .gitignore. Lstat of a link gives the link's own
// file, never the folder it points to, so a link fails SameFile.
func check(root, dir *os.Root, create bool) error {
	opened, err := dir.Stat(".")
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	info, err := root.Lstat(Dir)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if !os.SameFile(info, opened) {
		return ErrLinked
	}
	if create {
		return prepare(dir)
	}
	return nil
}

// prepare writes the state folder's .gitignore if it is missing. One that
// exists is left as it is.
func prepare(dir *os.Root) error {
	f, err := create(dir, ".gitignore", os.O_WRONLY|os.O_EXCL)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	_, err = f.WriteString("*\n")
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	return nil
}

// create opens name with O_CREATE added to flag. On macOS, os.Root's
// OpenFile with O_CREATE can fail with "no such file or directory" while
// another process creates the same file (seen with Go 1.27.4: 277 of 6,000
// concurrent opens; os.OpenFile on the full path never failed). The file
// then exists, so a second try succeeds. A file that stays missing, because
// its folder went away, still ends in the error.
func create(root *os.Root, name string, flag int) (*os.File, error) {
	var err error
	for range 3 {
		var f *os.File
		if f, err = root.OpenFile(name, flag|os.O_CREATE, 0o600); !errors.Is(err, fs.ErrNotExist) {
			return f, err
		}
	}
	return nil, err
}

// lock takes the state folder's advisory lock, trying until ctx ends.
// unlock lets it go. Closing the lock file is what lets the lock go, and
// the file holds nothing, so an error in closing it says nothing worth
// handling.
func lock(ctx context.Context, dir *os.Root) (unlock func(), err error) {
	f, err := create(dir, "lock", os.O_RDWR)
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	unlock = func() { _ = f.Close() }
	for {
		ok, err := tryLock(f)
		if err != nil {
			unlock()
			return nil, fmt.Errorf("state: taking the lock: %w", err)
		}
		if ok {
			return unlock, nil
		}
		select {
		case <-ctx.Done():
			unlock()
			return nil, fmt.Errorf("state: waiting for the lock: %w", ctx.Err())
		case <-time.After(lockWait):
		}
	}
}

// Lock takes the folder's advisory lock, the one every change in the
// folder takes, trying until ctx ends, and returns the function that lets
// it go. It creates the folder first if it is missing. Code that changes a
// file outside the folder, such as LEARNINGS.md, takes it so that changes
// from every process come one at a time.
//
// The lock belongs to the call, not the process: until unlock, a change
// in the folder from the same process waits for it like any other.
func (f *Folder) Lock(ctx context.Context) (unlock func(), err error) {
	dir, err := openDir(f.project, true)
	if err != nil {
		return nil, err
	}
	defer dir.Close()
	return lock(ctx, dir)
}

// stored is what a state file holds.
type stored interface {
	// init gives the value's maps, if it has any, so that a change can
	// write to them.
	init()
	// ids returns every id the value holds, each of which must match
	// validID.
	ids() []string
	// texts returns every string the value holds, for the secret check,
	// in the order the file holds them.
	texts() []string
}

// checkIDs returns ErrID if v holds an id that does not match validID.
// The error does not name the id, which might be what the check is for.
func checkIDs(v stored) error {
	for _, id := range v.ids() {
		if !validID.MatchString(id) {
			return ErrID
		}
	}
	if s, ok := v.(*State); ok {
		return s.checkCommits()
	}
	return nil
}

// corruptError is the error for a state file that could not be read.
type corruptError struct {
	name string
	err  error
}

func (e *corruptError) Error() string {
	return fmt.Sprintf("state: %s could not be read: %v", e.name, e.err)
}

func (e *corruptError) Unwrap() error { return e.err }

// load reads the JSON file name in dir into v. A missing file leaves v as
// it is. A file that is not a regular file, is larger than maxFile, is not
// the JSON v takes, or holds an id that is no id, is a *corruptError.
func load(dir *os.Root, name string, v stored) error {
	// It opens without waiting, so a named pipe cannot hold the call up.
	f, err := dir.OpenFile(name, os.O_RDONLY|nonBlock, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if !info.Mode().IsRegular() {
		return &corruptError{name, errors.New("it is not a regular file")}
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	if len(data) > maxFile {
		return &corruptError{name, fmt.Errorf("it is larger than %d bytes", maxFile)}
	}
	if err := json.Unmarshal(data, v); err != nil {
		return &corruptError{name, err}
	}
	if err := checkIDs(v); err != nil {
		return &corruptError{name, err}
	}
	return nil
}

// fetch returns what the file name in the state folder holds, the zero
// value if there is none. A file that cannot be read is reset under the
// lock, which logs it.
func fetch[T any, P interface {
	*T
	stored
}](ctx context.Context, f *Folder, name string) (T, error) {
	var v T
	dir, err := openDir(f.project, false)
	if err != nil || dir == nil {
		P(&v).init()
		return v, err
	}
	defer dir.Close()
	err = load(dir, name, P(&v))
	if _, ok := errors.AsType[*corruptError](err); ok {
		return update[T, P](ctx, f, name, nil)
	}
	P(&v).init()
	return v, err
}

// update changes the file name in the state folder under the lock: it
// reads the file, starts from the zero value if the file cannot be read,
// with one log line, applies change, and saves the result. It returns
// what it saved.
func update[T any, P interface {
	*T
	stored
}](ctx context.Context, f *Folder, name string, change func(P)) (T, error) {
	var v T
	dir, err := openDir(f.project, true)
	if err != nil {
		return v, err
	}
	defer dir.Close()
	if parent := path.Dir(name); parent != "." {
		if err := dir.Mkdir(parent, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return v, fmt.Errorf("state: %w", err)
		}
	}
	unlock, err := lock(ctx, dir)
	if err != nil {
		return v, err
	}
	defer unlock()

	err = load(dir, name, P(&v))
	if c, ok := errors.AsType[*corruptError](err); ok {
		f.log.Error("a state file could not be read and was reset", "file", path.Join(Dir, name), "err", c.err)
		v = *new(T)
	} else if err != nil {
		return v, err
	}
	P(&v).init()
	if change != nil {
		change(&v)
	}
	return v, f.save(dir, name, P(&v))
}

// save writes v to the file name in dir, if its ids are ids and the
// secret check lets it through: first to name.tmp, which then replaces
// name. A write cut short leaves name as it was. A session's failures
// that the check refuses are dropped first, and the rest is checked.
func (f *Folder) save(dir *os.Root, name string, v stored) error {
	if err := checkIDs(v); err != nil {
		return err
	}
	checker, err := scrub.New(f.project, f.environ)
	if err != nil {
		return err
	}
	if d, ok := v.(interface{ dropSecrets(func(...string) error) }); ok {
		d.dropSecrets(checker.Check)
	}
	if err := checker.Check(v.texts()...); err != nil {
		return err
	}
	data, err := json.Marshal(v, jsontext.WithIndent("  "), json.Deterministic(true))
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	data = append(data, '\n')
	tmp := name + ".tmp"
	file, err := create(dir, tmp, os.O_WRONLY|os.O_TRUNC)
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	_, err = file.Write(data)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = dir.Rename(tmp, name)
	}
	if err != nil {
		return fmt.Errorf("state: %w", err)
	}
	return nil
}
