package ledger

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// File is the ledger's name, at the root of the project.
const File = "LEARNINGS.md"

// MaxEnded is how many ended learnings the file keeps: the ones that
// ended last. Git history has the rest.
const MaxEnded = 30

// tempFile is where a change writes the new file before it renames it
// into place: in the state folder, whose .gitignore hides it from git if
// the change is cut short.
const tempFile = state.Dir + "/" + File + ".tmp"

// idChars are the characters of an id after L-.
const idChars = "abcdefghijklmnopqrstuvwxyz0123456789"

// unbiased is the number of byte values that map evenly onto idChars: a
// byte from it up is skipped, as it would make the first few characters
// likelier than the rest.
const unbiased = 256 - 256%len(idChars)

// idTries is how many ids a change draws before it gives up on one that
// no learning in the file has. With 36^6 ids, even a second draw is rare.
const idTries = 16

var (
	// ErrLinked is the error for a LEARNINGS.md that is a symbolic link.
	// The program refuses one wherever it points, inside the project too.
	ErrLinked = errors.New("ledger: LEARNINGS.md is a symbolic link, which the program refuses wherever it points")
	// ErrUnreadable is the error for a change to a file with lines the
	// parser cannot read. It comes with the parser's ParseErrors. The
	// program changes nothing until the lines are fixed, so a hand edit is
	// never lost.
	ErrUnreadable = errors.New("ledger: LEARNINGS.md has lines the program cannot read, so it changes nothing until they are fixed")
	// ErrTooLarge is the error for a change that would make the file
	// larger than the parser reads.
	ErrTooLarge = fmt.Errorf("ledger: the change would make LEARNINGS.md larger than the %d bytes the program reads", MaxSize)
	// ErrUnknownID is the error for a change to a learning that is not in
	// the file.
	ErrUnknownID = errors.New("ledger: no learning in LEARNINGS.md has this id")
	// ErrEnded is the error for a change to a learning that has ended.
	ErrEnded = errors.New("ledger: the learning has ended")
	// ErrBlocked is the error for a change of guard that would lift a
	// block: only Unblock lifts one.
	ErrBlocked = errors.New("ledger: the learning's guard is a block, which only the person can lift")
	// ErrNotBlocked is the error for unblocking a learning whose guard is
	// not a block.
	ErrNotBlocked = errors.New("ledger: the learning is not blocked")
)

// beforeRename is called after a change has written its new file and
// before it renames the file into place. Tests set it, to stop a change
// there.
var beforeRename = func() {}

// Store reads and changes a project's LEARNINGS.md: docs/technical-spec.md,
// "The ledger file" and "Concurrency". It is the only code that writes the
// file.
//
// A change takes the state folder's lock, reads the file again, refuses to
// change one with lines the parser cannot read, applies the change, passes
// the text it adds through the secret check, and writes the new file to a
// temporary file in the state folder, which then replaces LEARNINGS.md by
// rename. A reader sees the old file or the new one, never part of either.
// A LEARNINGS.md that is a symbolic link is refused wherever it points.
//
// A new learning is recorded by git's user.name, made safe, and dated by
// the program's clock, whatever the caller gives for either. It is said
// by the person the caller names, or else by the recorder.
//
// Render validates every learning and writes each list in the order of
// Ledger.Entries, and Parse gives the active learnings first. So a change
// appends a new learning to Entries, and ends a learning where it stands,
// which puts it at the top of the ended list.
type Store struct {
	project string
	environ []string
	folder  *state.Folder
	rand    io.Reader
	// gitUser asks git for user.name, and now reads the clock.
	gitUser func(context.Context) (string, error)
	now     func() time.Time

	// KeepBlocks makes End and Supersede refuse a learning whose guard is
	// a block, with ErrBlocked, since ending it would lift the block. The
	// tools Claude calls set it, so that no tool lifts a block; the
	// person's end and the end conditions leave it unset. The check is
	// part of the change, under the lock, so a block set by another
	// session a moment before still holds.
	KeepBlocks bool

	// Before, when set, is called by Add and Supersede with the ledger as
	// it stands under the lock, before the change; an error from it
	// refuses the change. The remember tool sets it to refuse a learning
	// close to one already recorded, so that two sessions recording the
	// same thing at once cannot both get through.
	Before func(*Ledger) error
}

// NewStore returns the store of the project whose root folder is project,
// an absolute path. environ, as NAME=value, is the environment the secret
// check takes values from, and git's, which nil makes the program's own.
func NewStore(project string, environ []string) *Store {
	return &Store{
		project: project,
		environ: environ,
		folder:  state.NewFolder(project, environ, nil),
		rand:    rand.Reader,
		gitUser: func(ctx context.Context) (string, error) { return gitx.UserName(ctx, project, environ) },
		now:     time.Now,
	}
}

// Read returns what LEARNINGS.md holds, and an empty ledger if there is no
// file. Like Parse, it returns the learnings it can read along with a
// ParseErrors for the lines it cannot. It takes no lock, since a change
// replaces the file whole.
func (s *Store) Read() (*Ledger, error) {
	root, err := os.OpenRoot(s.project)
	if err != nil {
		return nil, fmt.Errorf("ledger: %w", err)
	}
	defer root.Close()
	l, _, err := load(root, os.O_RDONLY)
	return l, err
}

// Add records e as a new learning at the end of the active list, under an
// id drawn at random that no learning in the file has, and returns the id.
// e has no id and has not ended. Who recorded it and when are filled in,
// and e.SaidBy if it is "", as Store says.
func (s *Store) Add(ctx context.Context, e Entry) (string, error) {
	if err := checkNew(&e); err != nil {
		return "", err
	}
	given, err := s.stamp(ctx, &e)
	if err != nil {
		return "", err
	}
	err = s.change(ctx, func(l *Ledger) ([]string, error) {
		if err := s.before(l); err != nil {
			return nil, err
		}
		if err := s.assignID(l, &e); err != nil {
			return nil, err
		}
		l.Entries = append(l.Entries, e)
		return append(e.texts(), given...), nil
	})
	if err != nil {
		return "", err
	}
	return e.ID, nil
}

// End moves the active learning id to the top of the ended list, ended
// today by the program's clock, for reason. The caller gives no date, so
// none can be invented. A reason that is empty, or holds an email address,
// is refused.
func (s *Store) End(ctx context.Context, id, reason string) error {
	ended, err := s.ended(reason)
	if err != nil {
		return err
	}
	return s.change(ctx, func(l *Ledger) ([]string, error) {
		i, err := find(l, id)
		if err != nil {
			return nil, err
		}
		if err := s.keep(l.Entries[i]); err != nil {
			return nil, err
		}
		l.Entries[i].Ended = ended
		return []string{ended.Reason}, nil
	})
}

// Ending is a learning to end, and why.
type Ending struct {
	ID     string
	Reason string
}

// EndAll ends each learning of ends as End does, in one change, and
// returns the ids it ended. A learning that is no longer active, or not in
// the ledger, is skipped, since another session may have ended it; with
// none to end, the file is not written. A reason End refuses refuses the
// whole change.
func (s *Store) EndAll(ctx context.Context, ends []Ending) ([]string, error) {
	endings := make([]Ended, len(ends))
	for i, x := range ends {
		var err error
		if endings[i], err = s.ended(x.Reason); err != nil {
			return nil, err
		}
	}
	var done []string
	err := s.change(ctx, func(l *Ledger) ([]string, error) {
		var texts []string
		for i, x := range ends {
			j, err := find(l, x.ID)
			switch {
			case errors.Is(err, ErrUnknownID), errors.Is(err, ErrEnded):
				continue
			case err != nil:
				return nil, err
			}
			l.Entries[j].Ended = endings[i]
			texts = append(texts, endings[i].Reason)
			done = append(done, x.ID)
		}
		if len(done) == 0 {
			return nil, errUnchanged
		}
		return texts, nil
	})
	if errors.Is(err, errUnchanged) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return done, nil
}

// SetHomes records, for each active learning by its id in homes, the
// instruction file it lives in, dated today by the store's clock; ""
// records that it lives in the ledger alone. A learning that already
// lives there keeps its date, and one that is not active, or not in the
// ledger, is skipped. It returns the ids it changed, in the order of the
// ledger, in one change; with none, the file is not written. A file that
// is not an instruction file refuses the whole call before the ledger is
// read, whatever the id, with a *FieldError that names the learning.
func (s *Store) SetHomes(ctx context.Context, homes map[string]string) ([]string, error) {
	today := DateOf(s.now())
	for id, file := range homes {
		h := Home{File: file, Since: today}
		if file == "" {
			h = Home{}
		}
		if err := h.check(); err != nil {
			return nil, &FieldError{Field: "lives in", Err: fmt.Errorf("of %s %w", id, err)}
		}
	}
	var done []string
	err := s.change(ctx, func(l *Ledger) ([]string, error) {
		var texts []string
		for i := range l.Entries {
			e := &l.Entries[i]
			file, ok := homes[e.ID]
			if !ok || !e.Ended.IsZero() || e.LivesIn.File == file {
				continue
			}
			e.LivesIn = Home{}
			if file != "" {
				e.LivesIn = Home{File: file, Since: today}
			}
			texts = append(texts, file)
			done = append(done, e.ID)
		}
		if len(done) == 0 {
			return nil, errUnchanged
		}
		return texts, nil
	})
	if errors.Is(err, errUnchanged) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return done, nil
}

// errUnchanged stops a change that has nothing to write.
var errUnchanged = errors.New("ledger: nothing to change")

// ended returns the Ended of a learning that ends today for reason, or
// why reason is refused: it is empty, holds an email address, or is no
// valid value of the field.
func (s *Store) ended(reason string) (Ended, error) {
	if strings.TrimSpace(reason) == "" {
		return Ended{}, &FieldError{Field: "ended", Err: errors.New("needs a reason")}
	}
	if holdsEmail(reason) {
		return Ended{}, &FieldError{Field: "ended", Err: ErrEmailAddress}
	}
	ended := Ended{On: DateOf(s.now()), Reason: reason}
	if err := ended.check(); err != nil {
		return Ended{}, &FieldError{Field: "ended", Err: err}
	}
	return ended, nil
}

// Supersede records e as a new learning in the place of the active
// learning old, and moves old to the top of the ended list, ended on e's
// date as superseded by e. e is new as for Add: its id is drawn, and who
// recorded it and when are filled in, as Add does.
func (s *Store) Supersede(ctx context.Context, old string, e Entry) (string, error) {
	if err := checkNew(&e); err != nil {
		return "", err
	}
	given, err := s.stamp(ctx, &e)
	if err != nil {
		return "", err
	}
	err = s.change(ctx, func(l *Ledger) ([]string, error) {
		i, err := find(l, old)
		if err != nil {
			return nil, err
		}
		if err := s.keep(l.Entries[i]); err != nil {
			return nil, err
		}
		if err := s.before(l); err != nil {
			return nil, err
		}
		if err := s.assignID(l, &e); err != nil {
			return nil, err
		}
		l.Entries[i].Ended = Ended{On: e.On, Reason: "superseded by " + e.ID}
		l.Entries = slices.Insert(l.Entries, i+1, e)
		return append(e.texts(), given...), nil
	})
	if err != nil {
		return "", err
	}
	return e.ID, nil
}

// SetGuard sets the guard of the active learning id to mode. A block is
// dated today by the store's clock, and a block already in place keeps
// its date; NoGuard takes the guard away. It never lifts a block: on a
// blocked learning, any other mode is ErrBlocked, and only Unblock lifts
// it. A change that changes nothing writes nothing.
func (s *Store) SetGuard(ctx context.Context, id string, mode GuardMode) error {
	g := Guard{Mode: mode}
	if mode == Block {
		g.Since = DateOf(s.now())
	}
	if err := g.check(); err != nil {
		return &FieldError{Field: "guard", Err: err}
	}
	return s.guard(ctx, id, func(old Guard) (Guard, error) {
		if old.Mode == Block && mode != Block {
			return old, fmt.Errorf("%w: %s", ErrBlocked, id)
		}
		return g, nil
	})
}

// keep returns ErrBlocked when the store keeps blocks and e is blocked.
func (s *Store) before(l *Ledger) error {
	if s.Before == nil {
		return nil
	}
	return s.Before(l)
}

func (s *Store) keep(e Entry) error {
	if s.KeepBlocks && e.Guard.Mode == Block {
		return fmt.Errorf("%w: %s", ErrBlocked, e.ID)
	}
	return nil
}

// Unblock lifts the block of the active learning id: its guard goes back
// to remind. It is for the person alone, through the program's unblock
// command: docs/technical-spec.md, "Guards". A learning that is not
// blocked is ErrNotBlocked.
func (s *Store) Unblock(ctx context.Context, id string) error {
	return s.guard(ctx, id, func(old Guard) (Guard, error) {
		if old.Mode != Block {
			return old, fmt.Errorf("%w: %s", ErrNotBlocked, id)
		}
		return Guard{Mode: Remind}, nil
	})
}

// guard changes the guard of the active learning id to what set returns
// for its guard now, and writes nothing when that is the same.
func (s *Store) guard(ctx context.Context, id string, set func(Guard) (Guard, error)) error {
	err := s.change(ctx, func(l *Ledger) ([]string, error) {
		i, err := find(l, id)
		if err != nil {
			return nil, err
		}
		g, err := set(l.Entries[i].Guard)
		if err != nil {
			return nil, err
		}
		if g.Mode == l.Entries[i].Guard.Mode {
			return nil, errUnchanged
		}
		l.Entries[i].Guard = g
		return nil, nil
	})
	if errors.Is(err, errUnchanged) {
		return nil
	}
	return err
}

// change applies apply to the ledger under the lock, drops the ended
// learnings past MaxEnded, and saves the result. apply returns the text
// the change adds, for the secret check.
func (s *Store) change(ctx context.Context, apply func(*Ledger) ([]string, error)) error {
	unlock, err := s.folder.Lock(ctx)
	if err != nil {
		return err
	}
	defer unlock()
	root, err := os.OpenRoot(s.project)
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}
	defer root.Close()
	// Opening the file to write tells a read-only file at once. The rename
	// that replaces it would not.
	l, perm, err := load(root, os.O_RDWR)
	if errs, ok := errors.AsType[ParseErrors](err); ok {
		return fmt.Errorf("%w: %w", ErrUnreadable, errs)
	}
	if err != nil {
		return err
	}
	texts, err := apply(l)
	if err != nil {
		return err
	}
	capEnded(l)
	return s.save(root, l, texts, perm)
}

// load reads LEARNINGS.md from root, opened with flag, and returns what it
// holds and its permissions. With no file, it returns an empty ledger and
// no permissions. A file with lines the parser cannot read gives the
// learnings it can read and a ParseErrors.
func load(root *os.Root, flag int) (*Ledger, fs.FileMode, error) {
	link, err := root.Lstat(File)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return New(), 0, nil
	case err != nil:
		return nil, 0, fmt.Errorf("ledger: %w", err)
	case link.Mode()&fs.ModeSymlink != 0:
		return nil, 0, ErrLinked
	}
	// It opens without waiting, so a named pipe cannot hold the call up.
	f, err := root.OpenFile(File, flag|nonBlock, 0)
	if err != nil {
		return nil, 0, fmt.Errorf("ledger: %w", err)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, fmt.Errorf("ledger: %w", err)
	}
	if !info.Mode().IsRegular() {
		return nil, 0, errors.New("ledger: LEARNINGS.md is not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxSize+1))
	if err != nil {
		return nil, 0, fmt.Errorf("ledger: %w", err)
	}
	l, err := Parse(data)
	return l, info.Mode().Perm(), err
}

// save writes l to LEARNINGS.md, if the secret check lets texts, the text
// the change adds, through. It writes tempFile first, which then replaces
// the file by rename, so a write cut short leaves the file as it was. The
// new file gets perm, the permissions of the file it replaces, or those of
// any new file if perm is 0. It is synced to disk before the rename, and
// the project folder after it, so a change that returned is not lost to a
// crash of the machine.
func (s *Store) save(root *os.Root, l *Ledger, texts []string, perm fs.FileMode) error {
	checker, err := scrub.New(s.project, s.environ)
	if err != nil {
		return err
	}
	if err := checker.Check(texts...); err != nil {
		return err
	}
	data, err := l.Render()
	if err != nil {
		return err
	}
	if len(data) > MaxSize {
		return ErrTooLarge
	}
	// A file left by a write cut short goes first, so that the new one
	// gets the permissions of a new file.
	if err := root.Remove(tempFile); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("ledger: %w", err)
	}
	f, err := root.OpenFile(tempFile, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o666)
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}
	if perm != 0 {
		err = f.Chmod(perm)
	}
	if err == nil {
		_, err = f.Write(data)
	}
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("ledger: %w", err)
	}
	beforeRename()
	if err := root.Rename(tempFile, File); err != nil {
		return fmt.Errorf("ledger: %w", err)
	}
	syncDir(root)
	return nil
}

// syncDir syncs root's folder to disk, so that a rename in it lasts
// through a crash of the machine. The change is made by then, and some
// file systems cannot sync a folder, so an error is not reported.
func syncDir(root *os.Root) {
	d, err := root.Open(".")
	if err != nil {
		return
	}
	_ = d.Sync()
	_ = d.Close()
}

// checkNew refuses a learning that Add and Supersede cannot record: they
// draw its id, and record it as active, and no field of it may hold an
// email address.
func checkNew(e *Entry) error {
	switch {
	case e.ID != "":
		return errors.New("ledger: a new learning has no id; the store draws one")
	case !e.Ended.IsZero():
		return errors.New("ledger: a new learning has not ended")
	case !e.LivesIn.IsZero():
		return errors.New("ledger: a new learning lives in the ledger; the store records where it moves")
	}
	return checkEmails(e)
}

// assignID gives e an id that no learning in l has.
func (s *Store) assignID(l *Ledger, e *Entry) error {
	for range idTries {
		id, err := drawID(s.rand)
		if err != nil {
			return fmt.Errorf("ledger: drawing an id: %w", err)
		}
		if slices.ContainsFunc(l.Entries, func(x Entry) bool { return x.ID == id }) {
			continue
		}
		e.ID = id
		return nil
	}
	return fmt.Errorf("ledger: the %d ids drawn at random were all taken", idTries)
}

// drawID draws an id from r: L- and six characters of idChars, each from
// a byte of r below unbiased.
func drawID(r io.Reader) (string, error) {
	id := []byte("L-")
	var buf [6]byte
	for len(id) < len("L-")+len(buf) {
		b := buf[:len("L-")+len(buf)-len(id)]
		if _, err := io.ReadFull(r, b); err != nil {
			return "", err
		}
		for _, c := range b {
			if int(c) < unbiased {
				id = append(id, idChars[int(c)%len(idChars)])
			}
		}
	}
	return string(id), nil
}

// find returns the index of the active learning id in l.
func find(l *Ledger, id string) (int, error) {
	i := slices.IndexFunc(l.Entries, func(e Entry) bool { return e.ID == id })
	switch {
	case i < 0:
		return 0, fmt.Errorf("%w: %q", ErrUnknownID, id)
	case !l.Entries[i].Ended.IsZero():
		return 0, fmt.Errorf("%w: %s", ErrEnded, id)
	}
	return i, nil
}

// capEnded keeps the MaxEnded learnings of l that ended last, by their
// dates, and of two that ended on the same day, the one first in Entries,
// which Render writes higher in the list. A learning that ends goes to its
// top. The rest keep their order.
func capEnded(l *Ledger) {
	var ended []int
	for i, e := range l.Entries {
		if !e.Ended.IsZero() {
			ended = append(ended, i)
		}
	}
	if len(ended) <= MaxEnded {
		return
	}
	// Latest first; the stable sort keeps the list's order within a day.
	slices.SortStableFunc(ended, func(a, b int) int { return l.Entries[b].Ended.On.compare(l.Entries[a].Ended.On) })
	drop := make(map[int]bool, len(ended)-MaxEnded)
	for _, i := range ended[MaxEnded:] {
		drop[i] = true
	}
	kept := make([]Entry, 0, len(l.Entries)-len(drop))
	for i, e := range l.Entries {
		if !drop[i] {
			kept = append(kept, e)
		}
	}
	l.Entries = kept
}

// texts returns the text of every field of e that is not fixed in form,
// in the order the file writes them, for the secret check.
func (e *Entry) texts() []string {
	return slices.Concat([]string{e.Statement, e.Why, e.SaidBy, e.RecordedBy}, e.AppliesTo.Items, []string{e.Until.Arg}, e.Refs, []string{e.LivesIn.File})
}
