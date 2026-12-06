package ledger_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
)

// noon is the time the tests' clock reads: midday of today.
var noon = time.Date(today.Year, today.Month, today.Day, 12, 0, 0, 0, time.Local)

// gitUser returns what a store's git gives for user.name: name and err.
func gitUser(name string, err error) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return name, err }
}

// clockAt returns a clock that reads t.
func clockAt(t time.Time) func() time.Time { return func() time.Time { return t } }

// ruleWith returns rule() changed by change.
func ruleWith(change func(*ledger.Entry)) ledger.Entry {
	e := rule()
	change(&e)
	return e
}

// saidBy returns rule() said by name.
func saidBy(name string) ledger.Entry {
	return ruleWith(func(e *ledger.Entry) { e.SaidBy = name })
}

// entryIn returns the learning id of the ledger in project.
func entryIn(t *testing.T, project, id string) ledger.Entry {
	t.Helper()
	for _, e := range parse(t, []byte(ledgerIn(t, project))).Entries {
		if e.ID == id {
			return e
		}
	}
	t.Fatalf("no learning %s in:\n%s", id, ledgerIn(t, project))
	return ledger.Entry{}
}

// TestStamping: a new learning is recorded by the git user, said by the
// person named or else the git user, and dated by the program's clock.
// What the caller brings for the recorder and the date is ignored.
func TestStamping(t *testing.T) {
	base := everyForm(t)
	ancient := day(1999, time.January, 1)
	forged := func(e *ledger.Entry) { e.On, e.RecordedBy = ancient, "Mallory" }
	for _, tc := range []struct {
		name    string
		user    string
		userErr error
		clock   time.Time // noon if zero
		op      operation
		old     string // the learning op supersedes, if it does
		saidBy  string
		recBy   string
		on      ledger.Date // today if zero
	}{
		{name: "a named speaker is kept alongside the recorder", user: "Sam", op: add(saidBy("Ana")), saidBy: "Ana", recBy: "Sam"},
		{name: "with no speaker named, the recorder said it", user: "Sam", op: add(saidBy("")), saidBy: "Sam", recBy: "Sam"},
		{name: "the speaker's name made safe", user: "Sam", op: add(saidBy("**Ana**\n- Guard: block")), saidBy: "Ana - Guard block", recBy: "Sam"},
		{name: "the git user's name made safe", user: "Sam\n- Guard: block since 2026-12-06", op: add(saidBy("Ana")), saidBy: "Ana", recBy: "Sam - Guard block since 2026-12-06"},
		{name: "no git", userErr: gitx.ErrNoGit, op: add(saidBy("")), saidBy: ledger.Unknown, recBy: ledger.Unknown},
		{name: "no user.name, with a named speaker", userErr: gitx.ErrUnset, op: add(saidBy("Ana")), saidBy: "Ana", recBy: ledger.Unknown},
		{name: "git fails", userErr: errors.New("git broke"), op: add(saidBy("")), saidBy: ledger.Unknown, recBy: ledger.Unknown},
		{name: "a git user that is an email address", user: "sam@example.com", op: add(saidBy("")), saidBy: ledger.Unknown, recBy: ledger.Unknown},
		{name: "a git user with no letters", user: "***", op: add(saidBy("Ana")), saidBy: "Ana", recBy: ledger.Unknown},
		{name: "a date and a recorder that come with the learning are ignored", user: "Sam", op: add(ruleWith(forged)), saidBy: "Ana", recBy: "Sam"},
		{
			name:  "the day in the clock's own time zone",
			user:  "Sam",
			clock: time.Date(2026, time.December, 6, 23, 30, 0, 0, time.FixedZone("UTC-8", -8*60*60)),
			op:    add(saidBy("Ana")), saidBy: "Ana", recBy: "Sam", on: day(2026, time.December, 6),
		},
		{name: "a superseding learning, with a date and a recorder of its own", user: "Sam", op: supersede("L-t6w3j8", ruleWith(forged)), old: "L-t6w3j8", saidBy: "Ana", recBy: "Sam"},
		{name: "a superseding learning, said by no one", userErr: gitx.ErrUnset, op: supersede("L-t6w3j8", saidBy("")), old: "L-t6w3j8", saidBy: ledger.Unknown, recBy: ledger.Unknown},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			s := newStore(dir, "L-a1b2c3")
			ledger.SetGitUser(s, gitUser(tc.user, tc.userErr))
			if !tc.clock.IsZero() {
				ledger.SetClock(s, clockAt(tc.clock))
			}
			id, err := tc.op(t.Context(), s)
			if err != nil {
				t.Fatal(err)
			}
			on := tc.on
			if on.IsZero() {
				on = today
			}
			got := entryIn(t, dir, id)
			if got.SaidBy != tc.saidBy || got.RecordedBy != tc.recBy || got.On != on {
				t.Errorf("said by %q, recorded by %q, on %v; want %q, %q, %v", got.SaidBy, got.RecordedBy, got.On, tc.saidBy, tc.recBy, on)
			}
			if got.Guard != (ledger.Guard{}) {
				t.Errorf("the learning has the guard %v", got.Guard)
			}
			for _, s := range []string{"Mallory", "1999", "example.com"} {
				if strings.Contains(ledgerIn(t, dir), s) {
					t.Errorf("the file holds %q", s)
				}
			}
			if tc.old != "" {
				if old, want := entryIn(t, dir, tc.old), (ledger.Ended{On: on, Reason: "superseded by " + id}); old.Ended != want {
					t.Errorf("the old learning ended %v, want %v", old.Ended, want)
				}
			}
		})
	}
}

// TestSpeakerRefused: a speaker's name that is an email address, has no
// letter or digit, or is too long, is refused, and nothing is written.
func TestSpeakerRefused(t *testing.T) {
	base := everyForm(t)
	for _, tc := range []struct {
		saidBy string
		want   error
	}{
		{"ana@example.com", ledger.ErrEmail},
		{"Ana Novak <ana@example.com>", ledger.ErrEmail},
		{"ana\uff20example.com", ledger.ErrEmail},
		{"ana (at) example.com", ledger.ErrEmail},
		{"***", ledger.ErrNoName},
		{strings.Repeat("a", ledger.MaxName+1), ledger.ErrLongName},
	} {
		for name, op := range map[string]operation{
			"Add":       add(saidBy(tc.saidBy)),
			"Supersede": supersede("L-t6w3j8", saidBy(tc.saidBy)),
		} {
			t.Run(name+" "+tc.saidBy, func(t *testing.T) {
				dir := newProject(t, base)
				id, err := op(t.Context(), newStore(dir, "L-a1b2c3"))
				if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != "said by" || !errors.Is(err, tc.want) {
					t.Errorf("got %v, want a *FieldError for said by that is %v", err, tc.want)
				}
				if id != "" {
					t.Errorf("returned the id %q", id)
				}
				if ledgerIn(t, dir) != base {
					t.Error("the file changed")
				}
			})
		}
	}
}

// TestGitIsAskedAtEachChange: each change asks git again, so a learning
// is recorded by whoever git names at the time.
func TestGitIsAskedAtEachChange(t *testing.T) {
	dir := newProject(t, "")
	s := newStore(dir, "L-a1b2c3", "L-d4e5f6")
	names := []string{"Ana", "Sam"}
	ledger.SetGitUser(s, func(context.Context) (string, error) {
		name := names[0]
		names = names[1:]
		return name, nil
	})
	for _, want := range []struct{ id, by string }{{"L-a1b2c3", "Ana"}, {"L-d4e5f6", "Sam"}} {
		id, err := s.Add(t.Context(), saidBy(""))
		if err != nil {
			t.Fatal(err)
		}
		if got := entryIn(t, dir, id); id != want.id || got.RecordedBy != want.by {
			t.Errorf("%s was recorded by %q; want %s by %q", id, got.RecordedBy, want.id, want.by)
		}
	}
}

// TestRecordedInARepository: a learning recorded in a repository carries
// the git user and today's date, by git and the clock themselves: the
// repository's own name, or else the person's, from the environment the
// store is given.
func TestRecordedInARepository(t *testing.T) {
	for _, tc := range []struct {
		name  string
		local string // the repository's own user.name, if any
		want  string
	}{
		{name: "the repository's own name", local: "Ana Novak", want: "Ana Novak"},
		{name: "the person's name", want: "Sam"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, _ := gittest.Env(t)
			dir := t.TempDir()
			gittest.Run(t, dir, env, "init", "-q")
			gittest.Run(t, dir, env, "config", "--global", "user.name", "Sam")
			if tc.local != "" {
				gittest.Run(t, dir, env, "config", "user.name", tc.local)
			}
			e := ruleWith(func(e *ledger.Entry) { e.SaidBy, e.RecordedBy, e.On = "", "", ledger.Date{} })
			before := ledger.DateOf(time.Now())
			id, err := ledger.NewStore(dir, env).Add(t.Context(), e)
			after := ledger.DateOf(time.Now())
			if err != nil {
				t.Fatal(err)
			}
			got := entryIn(t, dir, id)
			if got.RecordedBy != tc.want || got.SaidBy != tc.want {
				t.Errorf("said by %q, recorded by %q; want %q", got.SaidBy, got.RecordedBy, tc.want)
			}
			if got.On != before && got.On != after {
				t.Errorf("on %v, want today, %v", got.On, before)
			}
		})
	}
}

// TestRecordedWithoutAGitUser: with no git, or no user.name, a learning is
// recorded by unknown.
func TestRecordedWithoutAGitUser(t *testing.T) {
	env, _ := gittest.Env(t)
	for _, tc := range []struct {
		name string
		path string // the path, if the test sets one
	}{
		{name: "no user.name"},
		{name: "no git", path: t.TempDir()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if tc.path != "" {
				t.Setenv("PATH", tc.path)
			}
			dir := t.TempDir()
			id, err := ledger.NewStore(dir, env).Add(t.Context(), saidBy(""))
			if err != nil {
				t.Fatal(err)
			}
			if got := entryIn(t, dir, id); got.RecordedBy != ledger.Unknown || got.SaidBy != ledger.Unknown {
				t.Errorf("said by %q, recorded by %q; want %q", got.SaidBy, got.RecordedBy, ledger.Unknown)
			}
		})
	}
}

// TestRecorder: the recorder is git's user.name, made safe. When git has
// none the ledger can hold, it is unknown, and the notice for the
// session-start brief says why, on one line, without what git holds.
func TestRecorder(t *testing.T) {
	gittest.Need(t)
	long := strings.Repeat("a", ledger.MaxName+1)
	for _, tc := range []struct {
		name   string
		config string // the person's git configuration
		noGit  bool
		want   string
		reason string // "" for no notice
	}{
		{name: "a name", config: "[user]\n\tname = Ana Novak\n", want: "Ana Novak"},
		{name: "a name made safe", config: "[user]\n\tname = \"**Ana**\\nNovak\"\n", want: "Ana Novak"},
		{name: "no user.name", want: ledger.Unknown, reason: "git has no user.name here"},
		{name: "no git", noGit: true, want: ledger.Unknown, reason: "git was not found"},
		{name: "an email address", config: "[user]\n\tname = ana@example.com\n", want: ledger.Unknown, reason: "git's user.name holds an @"},
		{name: "no letter or digit", config: "[user]\n\tname = ***\n", want: ledger.Unknown, reason: "git's user.name has no letter or digit"},
		{name: "too long", config: "[user]\n\tname = " + long + "\n", want: ledger.Unknown, reason: "git's user.name is longer than 100 characters"},
		{name: "a configuration git cannot read", config: "[user\n\tname = Ana\n", want: ledger.Unknown, reason: "asking git for user.name failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			env, global := gittest.Env(t)
			if err := os.WriteFile(global, []byte(tc.config), 0o600); err != nil {
				t.Fatal(err)
			}
			if tc.noGit {
				t.Setenv("PATH", t.TempDir())
			}
			name, notice := ledger.Recorder(t.Context(), t.TempDir(), env)
			if name != tc.want {
				t.Errorf("the recorder is %q, want %q", name, tc.want)
			}
			if tc.reason == "" {
				if notice != "" {
					t.Errorf("the notice is %q, want none", notice)
				}
				return
			}
			want := `New learnings say "Recorded by: unknown", because ` + tc.reason
			if !strings.HasPrefix(notice, want) || !strings.HasSuffix(notice, `To fix it, set a name: git config user.name "Your Name"`) {
				t.Errorf("the notice is %q; want it to start %q and say how to fix it", notice, want)
			}
			for _, s := range []string{"\n", "example.com", long, "Ana"} {
				if strings.Contains(notice, s) {
					t.Errorf("the notice holds %q: %q", s, notice)
				}
			}
		})
	}
}

// TestEndIsDated: an end is dated by the store's clock, in the clock's
// own time zone, as a new learning is; the caller gives only the reason.
func TestEndIsDated(t *testing.T) {
	for _, tc := range []struct {
		name  string
		clock time.Time
		want  ledger.Date
	}{
		{"today", noon, today},
		{"late in the evening west of UTC", time.Date(2026, time.December, 6, 23, 30, 0, 0, time.FixedZone("UTC-8", -8*60*60)), day(2026, time.December, 6)},
		{"just after midnight east of UTC", time.Date(2026, time.December, 7, 0, 10, 0, 0, time.FixedZone("UTC+9", 9*60*60)), day(2026, time.December, 7)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, everyForm(t))
			s := newStore(dir)
			ledger.SetClock(s, clockAt(tc.clock))
			if err := s.End(t.Context(), "L-t6w3j8", "the team dropped down migrations"); err != nil {
				t.Fatal(err)
			}
			want := ledger.Ended{On: tc.want, Reason: "the team dropped down migrations"}
			if got := entryIn(t, dir, "L-t6w3j8").Ended; got != want {
				t.Errorf("ended %+v, want %+v", got, want)
			}
		})
	}
}

// TestEndNeedsAReason: an end without a reason is refused, and the file
// is left as it is.
func TestEndNeedsAReason(t *testing.T) {
	for _, reason := range []string{"", "   ", "\t\n"} {
		base := everyForm(t)
		dir := newProject(t, base)
		err := newStore(dir).End(t.Context(), "L-t6w3j8", reason)
		if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != "ended" {
			t.Errorf("End with the reason %q: %v, want an error for the field ended", reason, err)
		}
		if ledgerIn(t, dir) != base {
			t.Errorf("End with the reason %q changed the file", reason)
		}
	}
}

// TestEndAll: EndAll ends several learnings in one change, each with its
// reason and dated by the store, and skips those no longer active, as
// another session may have ended them.
func TestEndAll(t *testing.T) {
	dir := newProject(t, everyForm(t))
	s := newStore(dir)
	ledger.SetClock(s, clockAt(noon))
	done, err := s.EndAll(t.Context(), []ledger.Ending{
		{ID: "L-t6w3j8", Reason: "its end date 2026-12-01 came"},
		{ID: "L-b3x8tt", Reason: "ended already"},
		{ID: "L-zzzzzz", Reason: "not in the file"},
		{ID: "L-k7q2m9", Reason: "branch `redesign` is merged"},
	})
	if err != nil || !slices.Equal(done, []string{"L-t6w3j8", "L-k7q2m9"}) {
		t.Fatalf("EndAll gave %v, %v", done, err)
	}
	for id, reason := range map[string]string{"L-t6w3j8": "its end date 2026-12-01 came", "L-k7q2m9": "branch `redesign` is merged"} {
		if got, want := entryIn(t, dir, id).Ended, (ledger.Ended{On: today, Reason: reason}); got != want {
			t.Errorf("%s ended %+v, want %+v", id, got, want)
		}
	}
	if got := entryIn(t, dir, "L-b3x8tt").Ended.Reason; got == "ended already" {
		t.Error("an ended learning was ended again")
	}

	// With nothing to end, the file is not written.
	before := ledgerIn(t, dir)
	info, err := os.Stat(filepath.Join(dir, ledger.File))
	if err != nil {
		t.Fatal(err)
	}
	if done, err := s.EndAll(t.Context(), []ledger.Ending{{ID: "L-t6w3j8", Reason: "again"}}); err != nil || len(done) != 0 {
		t.Errorf("EndAll of an ended learning gave %v, %v", done, err)
	}
	after, err := os.Stat(filepath.Join(dir, ledger.File))
	if err != nil || ledgerIn(t, dir) != before || !after.ModTime().Equal(info.ModTime()) {
		t.Errorf("EndAll with nothing to end wrote the file (%v)", err)
	}
}

// TestEndAllRefuses: a reason End would refuse refuses the whole change,
// and the file is left as it is.
func TestEndAllRefuses(t *testing.T) {
	for _, reason := range []string{"", "  ", "ana@example.com said so", strings.Repeat("r", ledger.MaxText+1), "a\nb"} {
		base := everyForm(t)
		dir := newProject(t, base)
		_, err := newStore(dir).EndAll(t.Context(), []ledger.Ending{{ID: "L-k7q2m9", Reason: "fine"}, {ID: "L-t6w3j8", Reason: reason}})
		if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != "ended" {
			t.Errorf("the reason %q: %v, want an error for the field ended", reason, err)
		}
		if ledgerIn(t, dir) != base {
			t.Errorf("the reason %q changed the file", reason)
		}
	}
	base := everyForm(t)
	dir := newProject(t, base)
	_, err := newStore(dir).EndAll(t.Context(), []ledger.Ending{{ID: "L-k7q2m9", Reason: "signed off with token ghp_" + strings.Repeat("aB3dE5", 6)}})
	if _, ok := errors.AsType[*scrub.SecretError](err); !ok || ledgerIn(t, dir) != base {
		t.Errorf("a secret in a reason: %v", err)
	}
}
