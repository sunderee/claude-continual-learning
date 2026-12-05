package ledger

import (
	"context"
	"errors"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
)

// Recorder returns the name of the person who records learnings in
// project: git's user.name, read in the project's folder and made safe by
// CleanName. environ is git's environment, as for NewStore.
//
// When git has no name the ledger can hold, the name is Unknown, and
// notice is a line for the session-start brief that says why and how to
// fix it, without what git holds. Otherwise notice is "".
func Recorder(ctx context.Context, project string, environ []string) (name, notice string) {
	name, why := recorder(gitx.UserName(ctx, project, environ))
	if why == "" {
		return name, ""
	}
	return name, `New learnings say "Recorded by: ` + Unknown + `", because ` + why +
		`. To fix it, set a name: git config user.name "Your Name"`
}

// recorder returns the name for Recorded by from git's answer for
// user.name, and if it is Unknown, why.
func recorder(user string, err error) (name, why string) {
	switch {
	case errors.Is(err, gitx.ErrNoGit):
		return Unknown, "git was not found"
	case errors.Is(err, gitx.ErrUnset):
		return Unknown, "git has no user.name here"
	case err != nil:
		return Unknown, "asking git for user.name failed"
	}
	name, err = CleanName(user)
	if err != nil {
		return Unknown, "git's user.name " + err.Error()
	}
	return name, ""
}

// stamp fills in who recorded e and when. Recorded by is git's user.name,
// made safe, or Unknown; On is the day by the store's clock, in the
// clock's own time zone; and Said by, if e names no one, is the recorder.
// What e brings for Recorded by and On is ignored, and a name it gives for
// Said by is made safe by CleanName, or refused.
//
// It returns the names as they came, for the secret check to read too:
// making a name safe can break a secret into pieces the check no longer
// knows.
func (s *Store) stamp(ctx context.Context, e *Entry) (given []string, err error) {
	user, err := s.gitUser(ctx)
	e.RecordedBy, _ = recorder(user, err)
	e.On = DateOf(s.now())
	said := e.SaidBy
	if said == "" {
		e.SaidBy = e.RecordedBy
	} else if e.SaidBy, err = CleanName(said); err != nil {
		return nil, &FieldError{Field: "said by", Err: err}
	}
	return []string{user, said}, nil
}
