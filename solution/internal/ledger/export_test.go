package ledger

import (
	"context"
	"io"
	"time"
)

// IDChars are the characters of an id after L-, in the order the store
// maps random bytes to them.
const IDChars = idChars

// TempFile is where a change writes the new file before it renames it
// into place, relative to the project, with forward slashes.
const TempFile = tempFile

// SetRandom makes s draw its ids from r.
func SetRandom(s *Store, r io.Reader) { s.rand = r }

// DrawID draws an id from r as the store does, without the check against
// the ids in use.
func DrawID(r io.Reader) (string, error) { return drawID(r) }

// SetBeforeRename sets the function a write calls after its new file is
// written and before it is renamed into place. Only a child process of the
// tests sets it, to be killed there.
func SetBeforeRename(f func()) { beforeRename = f }

// SetGitUser makes s take git's user.name from user instead of git.
func SetGitUser(s *Store, user func(context.Context) (string, error)) { s.gitUser = user }

// SetClock makes s date learnings by now instead of the program's clock.
func SetClock(s *Store, now func() time.Time) { s.now = now }

// HoldsEmail reports whether text holds an email address, as the store
// checks each field of a change.
var HoldsEmail = holdsEmail
