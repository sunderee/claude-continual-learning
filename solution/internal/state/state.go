package state

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"time"
)

// stateFile holds the counters.
const stateFile = "state.json"

// State is what state.json holds: counters that live longer than a
// session.
type State struct {
	// Breaches counts, by the id of the rule a guard belongs to, how often
	// the guard caught a breach.
	Breaches map[string]int `json:"breaches,omitempty"`
	// Deliveries counts, by learning id, how often a learning was given to
	// Claude.
	Deliveries map[string]int `json:"deliveries,omitempty"`
	// Checked holds, by the name of a check such as "end-conditions", when
	// it last ran.
	Checked map[string]time.Time `json:"checked,omitempty"`
	// Tips holds, by learning id, the commit the branch of its end
	// condition was last seen at, so that a branch merged and then
	// deleted can still be told merged. Each value is a commit id as git
	// prints it, which the secret check does not read: it would take any
	// commit id for a random secret, and the file holds nothing else here.
	Tips map[string]string `json:"tips,omitempty"`
	// Sessions counts the sessions started in the project on this
	// machine: the SessionStart events whose source is startup.
	Sessions int `json:"sessions,omitzero"`
	// Used holds, by learning id, the value of Sessions when the learning
	// last came up: a hook gave it to Claude, or recall returned it. A
	// learning the audit may propose to end gets its first value at the
	// start of the first session that sees it (#54).
	Used map[string]int `json:"used,omitempty"`
}

// Use notes that the learnings ids came up in the current session.
func (s *State) Use(ids ...string) {
	if s.Used == nil {
		s.Used = map[string]int{}
	}
	for _, id := range ids {
		s.Used[id] = s.Sessions
	}
}

func (s *State) init() {
	if s.Breaches == nil {
		s.Breaches = map[string]int{}
	}
	if s.Deliveries == nil {
		s.Deliveries = map[string]int{}
	}
	if s.Checked == nil {
		s.Checked = map[string]time.Time{}
	}
	if s.Tips == nil {
		s.Tips = map[string]string{}
	}
	if s.Used == nil {
		s.Used = map[string]int{}
	}
}

// ids returns the keys in the order the file holds them, so that the
// secret check sees as neighbours the keys a reader sees as neighbours.
func (s *State) ids() []string {
	return slices.Concat(slices.Sorted(maps.Keys(s.Breaches)), slices.Sorted(maps.Keys(s.Deliveries)),
		slices.Sorted(maps.Keys(s.Checked)), slices.Sorted(maps.Keys(s.Tips)), slices.Sorted(maps.Keys(s.Used)))
}

// commitID is what a value of State.Tips must be: a commit id as git
// prints it, 40 hex digits, or 64 in a repository that uses SHA-256.
var commitID = regexp.MustCompile(`^([0-9a-f]{40}|[0-9a-f]{64})$`)

// checkCommits returns ErrID if a value of s.Tips is not a commit id.
func (s *State) checkCommits() error {
	for _, c := range s.Tips {
		if !commitID.MatchString(c) {
			return ErrID
		}
	}
	return nil
}

func (s *State) texts() []string { return s.ids() }

// State returns what state.json holds. Its maps are never nil. A state
// file that cannot be read is reset, with one log line.
func (f *Folder) State(ctx context.Context) (State, error) {
	return fetch[State](ctx, f, stateFile)
}

// UpdateState applies change to state.json under the folder's lock,
// waiting for the lock until ctx ends. change gets maps that are never
// nil. The change is stored only if the secret check lets it through.
func (f *Folder) UpdateState(ctx context.Context, change func(*State)) error {
	_, err := update(ctx, f, stateFile, change)
	return err
}

// SessionMaxAge is how long a session file is kept after its last change.
const SessionMaxAge = 14 * 24 * time.Hour

// ErrSessionID is the error for a session id that the program cannot name
// a file after.
var ErrSessionID = errors.New("state: a session id must be 1 to 128 letters, digits, - and _, starting with a letter or digit")

// ErrID is the error for an update that puts something other than an id
// where a state file holds ids: the keys of State's maps, and the lists
// of rules and learnings in a Session. An id never holds free text.
var ErrID = errors.New("state: an id must be 1 to 128 letters, digits, - and _, starting with a letter or digit")

// validID is what an id may be, a session id included: Claude Code's
// session ids are UUIDs, and learning ids are L- and six characters.
var validID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// Session is what a session's file, sessions/<session id>.json, holds:
// flags that last as long as the session.
type Session struct {
	// Reminded holds the ids of the rules whose guard reminder was given.
	Reminded []string `json:"reminded,omitempty"`
	// RemindedAt is when the last of them was given.
	RemindedAt time.Time `json:"reminded_at,omitzero"`
	// Delivered holds the ids of the learnings already given to Claude.
	Delivered []string `json:"delivered,omitempty"`
	// Cue is set when a prompt had cues of a decision or a correction.
	Cue bool `json:"cue,omitempty"`
	// Failures holds the commands that failed, for lesson detection.
	Failures []Failure `json:"failures,omitempty"`
	// Ended holds the ids of the learnings that ended during the session,
	// because their condition was met, and that Claude has not been told
	// of yet.
	Ended []string `json:"ended,omitempty"`
}

// Failure is a command that failed, with an excerpt of its error.
type Failure struct {
	Command string    `json:"command"`
	Excerpt string    `json:"excerpt,omitempty"`
	At      time.Time `json:"at,omitzero"`
	// Then are the later commands that worked and may be the way round
	// it, oldest first.
	Then []string `json:"then,omitempty"`
}

func (s *Session) init() {}

func (s *Session) ids() []string { return slices.Concat(s.Reminded, s.Delivered, s.Ended) }

// dropSecrets drops the failures that check refuses, and all of them if
// it still refuses the session, as when a secret runs from one failure
// into the next. A failure passed the check when it was kept, but a .env
// file written since may hold a value that it holds; refusing the whole
// session file then would stop every later change to it.
func (s *Session) dropSecrets(check func(texts ...string) error) {
	s.Failures = slices.DeleteFunc(s.Failures, func(f Failure) bool {
		return check(append([]string{f.Command, f.Excerpt}, f.Then...)...) != nil
	})
	if len(s.Failures) > 0 && check(s.texts()...) != nil {
		s.Failures = nil
	}
}

func (s *Session) texts() []string {
	out := s.ids()
	for _, f := range s.Failures {
		out = append(append(out, f.Command, f.Excerpt), f.Then...)
	}
	return out
}

func sessionFile(id string) (string, error) {
	if !validID.MatchString(id) {
		return "", ErrSessionID
	}
	return path.Join("sessions", id+".json"), nil
}

// Session returns what the file of the session id holds. A session with
// no file yet is empty, and reading it creates nothing.
func (f *Folder) Session(ctx context.Context, id string) (Session, error) {
	name, err := sessionFile(id)
	if err != nil {
		return Session{}, err
	}
	return fetch[Session](ctx, f, name)
}

// UpdateSession applies change to the file of the session id, creating it
// on first use, as UpdateState does for state.json.
func (f *Folder) UpdateSession(ctx context.Context, id string, change func(*Session)) error {
	name, err := sessionFile(id)
	if err != nil {
		return err
	}
	_, err = update(ctx, f, name, change)
	return err
}

// Sessions returns the ids of the sessions that have a file, in no
// order. A file whose name is no session id is left out, and a state
// folder that does not exist has none.
func (f *Folder) Sessions() ([]string, error) {
	dir, err := openDir(f.project, false)
	if err != nil || dir == nil {
		return nil, err
	}
	defer dir.Close()
	sessions, err := dir.Open("sessions")
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	entries, err := sessions.ReadDir(-1)
	_ = sessions.Close() // read only: the entries are all it gave
	if err != nil {
		return nil, fmt.Errorf("state: %w", err)
	}
	var ids []string
	for _, e := range entries {
		id, ok := strings.CutSuffix(e.Name(), ".json")
		if ok && e.Type().IsRegular() && validID.MatchString(id) {
			ids = append(ids, id)
		}
	}
	return ids, nil
}

// PruneSessions removes the files in sessions/ that have not changed for
// more than SessionMaxAge before now, leftovers of cut-short writes
// included, and returns how many it removed. It leaves folders and links
// alone, and creates nothing.
func (f *Folder) PruneSessions(now time.Time) (int, error) {
	dir, err := openDir(f.project, false)
	if err != nil || dir == nil {
		return 0, err
	}
	defer dir.Close()
	sessions, err := dir.Open("sessions")
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, fmt.Errorf("state: %w", err)
	}
	entries, err := sessions.ReadDir(-1)
	_ = sessions.Close() // read only: the entries are all it gave
	if err != nil {
		return 0, fmt.Errorf("state: %w", err)
	}
	removed := 0
	var errs []error
	for _, e := range entries {
		if !e.Type().IsRegular() {
			continue
		}
		info, err := e.Info()
		if err != nil || now.Sub(info.ModTime()) <= SessionMaxAge {
			continue
		}
		switch err := dir.Remove(path.Join("sessions", e.Name())); {
		case err == nil:
			removed++
		case !errors.Is(err, fs.ErrNotExist):
			errs = append(errs, fmt.Errorf("state: %w", err))
		}
	}
	return removed, errors.Join(errs...)
}
