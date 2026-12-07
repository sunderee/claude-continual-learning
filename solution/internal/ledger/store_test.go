package ledger_test

import (
	"bufio"
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/iotest"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// childEnv, when set, makes the test binary a child process that adds a
// learning: see child.
const childEnv = "LEDGER_TEST_CHILD"

func TestMain(m *testing.M) {
	// git, which a store asks for user.name, reads no configuration of the
	// machine's, so a learning is recorded by the same name everywhere.
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); strings.HasPrefix(name, "GIT_") {
			_ = os.Unsetenv(name)
		}
	}
	_ = os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	_ = os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if arg := os.Getenv(childEnv); arg != "" {
		os.Exit(child(arg))
	}
	os.Exit(m.Run())
}

// child adds a learning to a project, as one of several processes. arg is
// "add <n> <project>" for the nth child, or "stall <n> <project>" for one
// that, once its new file is written, prints "renaming" and waits to be
// killed instead of renaming the file into place.
func child(arg string) int {
	parts := strings.SplitN(arg, " ", 3)
	if len(parts) != 3 {
		fmt.Fprintf(os.Stderr, "%s=%q is not <what> <n> <project>\n", childEnv, arg)
		return 2
	}
	if parts[0] == "stall" {
		ledger.SetBeforeRename(func() {
			fmt.Println("renaming")
			time.Sleep(time.Minute)
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	e := rule()
	e.Statement = "Child " + parts[1] + " keeps this rule."
	if _, err := ledger.NewStore(parts[2], nil).Add(ctx, e); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// startChild returns the test binary as a child process: see child.
func startChild(t *testing.T, what string, n int, project string) *exec.Cmd {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^$") //nolint:gosec // G702: the test runs its own binary as a child.
	cmd.Env = append(os.Environ(), fmt.Sprintf("%s=%s %d %s", childEnv, what, n, project))
	return cmd
}

// today is the date of the changes the tests make.
var today = day(2026, time.December, 6)

// rule is the learning the tests add. ruleBlock is how the file holds it,
// under the id the tests draw for it.
func rule() ledger.Entry {
	return ledger.Entry{
		Kind: ledger.Rule, Statement: "Run every script with `pnpm`.", Why: "The lockfile is pnpm's.",
		SaidBy: "Ana", RecordedBy: "Sam", On: today,
		AppliesTo: ledger.Scope{Kind: ledger.Commands, Items: []string{"npm run"}},
	}
}

const ruleBlock = "### L-a1b2c3 · rule\nRun every script with `pnpm`.\n\n" +
	"- Why: The lockfile is pnpm's.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-06\n- Applies to: commands `npm run`\n"

// temporal is the decision the tests put in place of dateFns.
func temporal() ledger.Entry {
	return ledger.Entry{
		Kind: ledger.Decision, Statement: "Use Temporal for dates.", Why: "Every runtime the project ships to has it.",
		SaidBy: "Ana", RecordedBy: "Sam", On: today,
	}
}

const temporalBlock = "### L-a1b2c3 · decision\nUse Temporal for dates.\n\n" +
	"- Why: Every runtime the project ships to has it.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-06\n"

// Two active learnings of testdata/every-form.md, as the file holds them.
const (
	dateFns = "### L-2v9c4x · decision\nUse date-fns for dates, not moment.js.\n\n" +
		"- Why: moment.js is too heavy.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-05\n" + dateFnsHome
	dateFnsHome = "- Lives in: `CLAUDE.md` since 2026-12-06\n"
	migration   = "### L-t6w3j8 · rule\nGive every migration a down step.\n\n" +
		"- Why: A rollback in production needs one.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-05\n" +
		"- Applies to: tasks `migration`, `schema change`\n- Until: date 2027-03-31\n"
)

// everyForm returns testdata/every-form.md, a canonical file with eight
// active and two ended learnings.
func everyForm(t *testing.T) string {
	t.Helper()
	return string(readTestdata(t, "every-form.md"))
}

// newProject returns a new project folder whose LEARNINGS.md holds
// content, or that has none if content is "".
func newProject(t *testing.T, content string) string {
	t.Helper()
	dir := t.TempDir()
	if content != "" {
		if err := os.WriteFile(filepath.Join(dir, ledger.File), []byte(content), 0o644); err != nil { //nolint:gosec // G306: LEARNINGS.md is committed and has the mode of any file in a repository.
			t.Fatal(err)
		}
	}
	return dir
}

// ledgerIn returns what LEARNINGS.md in project holds, or "" if there is
// none.
func ledgerIn(t *testing.T, project string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(project, ledger.File))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// newStore returns a store for project that draws the given ids, in
// order, or random ones if none are given. Its git user is Sam, and its
// clock reads noon today.
func newStore(project string, ids ...string) *ledger.Store {
	s := ledger.NewStore(project, nil)
	ledger.SetGitUser(s, gitUser("Sam", nil))
	ledger.SetClock(s, clockAt(noon))
	if len(ids) > 0 {
		ledger.SetRandom(s, idSource(ids...))
	}
	return s
}

// idSource returns the random bytes from which the store draws the ids,
// in order.
func idSource(ids ...string) io.Reader {
	var b []byte
	for _, id := range ids {
		for _, c := range strings.TrimPrefix(id, "L-") {
			b = append(b, idByte(c))
		}
	}
	return bytes.NewReader(b)
}

// idByte returns the random byte from which the store draws c.
func idByte(c rune) byte {
	var b byte
	for _, x := range ledger.IDChars {
		if x == c {
			return b
		}
		b++
	}
	panic(fmt.Sprintf("%q is not a character of an id", c))
}

// replaceOnce returns s with old, which must occur in s once, replaced by
// with.
func replaceOnce(t *testing.T, s, old, with string) string {
	t.Helper()
	if n := strings.Count(s, old); n != 1 {
		t.Fatalf("%q occurs %d times", old, n)
	}
	return strings.Replace(s, old, with, 1)
}

// An operation is a change to the ledger, as a test makes it. It returns
// the id of the learning it adds, if it adds one.
type operation func(ctx context.Context, s *ledger.Store) (string, error)

func add(e ledger.Entry) operation {
	return func(ctx context.Context, s *ledger.Store) (string, error) { return s.Add(ctx, e) }
}

func end(id, reason string) operation {
	return func(ctx context.Context, s *ledger.Store) (string, error) { return "", s.End(ctx, id, reason) }
}

func supersede(id string, e ledger.Entry) operation {
	return func(ctx context.Context, s *ledger.Store) (string, error) { return s.Supersede(ctx, id, e) }
}

func setGuard(id string, mode ledger.GuardMode) operation {
	return func(ctx context.Context, s *ledger.Store) (string, error) { return "", s.SetGuard(ctx, id, mode) }
}

// everyOperation returns an operation of each kind, each on L-t6w3j8, an
// active learning of testdata/every-form.md.
func everyOperation() map[string]operation {
	return map[string]operation{
		"Add":       add(rule()),
		"End":       end("L-t6w3j8", "the team dropped down migrations"),
		"Supersede": supersede("L-t6w3j8", rule()),
		"SetGuard":  setGuard("L-t6w3j8", ledger.Remind),
	}
}

// gitStatus returns what git status shows in project, after making it a
// repository if it is not one. CI must run it, so a missing git fails the
// test there instead of skipping it.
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

// TestFirstWriteCreatesTheFile: adding a learning to a project with no
// LEARNINGS.md creates it, with its title, intro and both sections, and
// git sees nothing else.
func TestFirstWriteCreatesTheFile(t *testing.T) {
	dir := newProject(t, "")
	gitStatus(t, dir)
	id, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule())
	if err != nil {
		t.Fatal(err)
	}
	if id != "L-a1b2c3" {
		t.Errorf("Add returned %q, want L-a1b2c3", id)
	}
	want := "# Learnings\n\nKept by Claude Continual Learning. You can edit this file; keep one field per line.\n\n" +
		"## Active\n\n" + ruleBlock + "\n## Ended\n"
	if got := ledgerIn(t, dir); got != want {
		t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
	}
	if got := gitStatus(t, dir); got != "?? LEARNINGS.md\n" {
		t.Errorf("git status shows:\n%s", got)
	}
}

// TestOperations: each change gives the file it should, byte for byte: a
// new learning goes to the end of the active list, an ended one to the top
// of the ended list, and a superseding one takes the place of the one it
// supersedes.
func TestOperations(t *testing.T) {
	base := everyForm(t)
	tests := []struct {
		name   string
		op     operation
		wantID string
		want   func(t *testing.T) string
	}{
		{"Add", add(rule()), "L-a1b2c3", func(t *testing.T) string {
			t.Helper()
			return replaceOnce(t, base, "\n## Ended\n", "\n"+ruleBlock+"\n## Ended\n")
		}},
		{"End", end("L-t6w3j8", "the team dropped down migrations"), "", func(t *testing.T) string {
			t.Helper()
			s := replaceOnce(t, base, migration+"\n", "")
			return replaceOnce(t, s, "## Ended\n\n", "## Ended\n\n"+migration+"- Ended: 2026-12-06, the team dropped down migrations\n\n")
		}},
		{"Supersede", supersede("L-2v9c4x", temporal()), "L-a1b2c3", func(t *testing.T) string {
			t.Helper()
			s := replaceOnce(t, base, dateFns+"\n", temporalBlock+"\n")
			return replaceOnce(t, s, "## Ended\n\n", "## Ended\n\n"+dateFns+"- Ended: 2026-12-06, superseded by L-a1b2c3\n\n")
		}},
		{"SetGuard to block", setGuard("L-k7q2m9", ledger.Block), "", func(t *testing.T) string {
			t.Helper()
			return replaceOnce(t, base, "- Guard: remind\n- Refs: `src/web/pricing/`\n", "- Guard: block since 2026-12-06\n- Refs: `src/web/pricing/`\n")
		}},
		{"SetGuard on a learning with none", setGuard("L-2v9c4x", ledger.Remind), "", func(t *testing.T) string {
			t.Helper()
			return replaceOnce(t, base, dateFnsHome, "- Guard: remind\n"+dateFnsHome)
		}},
		{"SetGuard to none", setGuard("L-k7q2m9", ledger.NoGuard), "", func(t *testing.T) string {
			t.Helper()
			return replaceOnce(t, base, "- Guard: remind\n- Refs: `src/web/pricing/`\n", "- Refs: `src/web/pricing/`\n")
		}},
		{"Unblock", func(ctx context.Context, s *ledger.Store) (string, error) { return "", s.Unblock(ctx, "L-p4n8r2") }, "", func(t *testing.T) string {
			t.Helper()
			return replaceOnce(t, base, "- Guard: block since 2026-12-06\n", "- Guard: remind\n")
		}},
		{"End the last active learning", end("L-h3r7y5", "the audit is done"), "", func(t *testing.T) string {
			t.Helper()
			const audit = "### L-h3r7y5 · rule\nDo not touch the billing exports.\n\n- Why: Finance is auditing them.\n" +
				"- Said by: Ana\n- Recorded by: Sam\n- On: 2026-12-05\n- Applies to: paths `src/billing/export/**`\n" +
				"- Until: \"the auditors sign off on the \"Q4\" report\"\n- Guard: remind\n"
			s := replaceOnce(t, base, audit+"\n", "")
			return replaceOnce(t, s, "## Ended\n\n", "## Ended\n\n"+audit+"- Ended: 2026-12-06, the audit is done\n\n")
		}},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			id, err := tc.op(t.Context(), newStore(dir, "L-a1b2c3"))
			if err != nil {
				t.Fatal(err)
			}
			if id != tc.wantID {
				t.Errorf("returned the id %q, want %q", id, tc.wantID)
			}
			if got, want := ledgerIn(t, dir), tc.want(t); got != want {
				t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
			}
		})
	}
}

// TestChangesInTurn: changes made one after another, each by a new store,
// as separate hook calls would make them, all stay in the file.
func TestChangesInTurn(t *testing.T) {
	dir := newProject(t, "")
	ctx := t.Context()
	first, err := newStore(dir, "L-first1").Add(ctx, rule())
	if err != nil {
		t.Fatal(err)
	}
	second, err := newStore(dir, "L-secnd2").Supersede(ctx, first, temporal())
	if err != nil {
		t.Fatal(err)
	}
	if err := newStore(dir).SetGuard(ctx, second, ledger.Remind); err != nil {
		t.Fatal(err)
	}
	if err := newStore(dir).End(ctx, second, "the project dropped dates"); err != nil {
		t.Fatal(err)
	}
	l := parse(t, []byte(ledgerIn(t, dir)))
	if got := ids(l); !slices.Equal(got, []string{second, first}) {
		t.Errorf("the ledger holds %q, want the second learning, then the first", got)
	}
	if got := l.Entries[0].Guard; got.Mode != ledger.Remind {
		t.Errorf("the second learning's guard is %v", got)
	}
	if got := l.Entries[1].Ended.Reason; got != "superseded by "+second {
		t.Errorf("the first learning ended with %q", got)
	}
}

// endedFile returns a canonical file with L-active, then an ended learning
// for each date, in order: L-e00000, L-e00001 and so on.
func endedFile(t *testing.T, dates []ledger.Date) string {
	t.Helper()
	l := ledger.New()
	active := valid()
	active.ID = "L-active"
	l.Entries = append(l.Entries, active)
	for i, d := range dates {
		e := valid()
		e.ID = fmt.Sprintf("L-e%05d", i)
		e.Ended = ledger.Ended{On: d, Reason: "a test ended it"}
		l.Entries = append(l.Entries, e)
	}
	return string(render(t, l))
}

// endedIDs returns the ids of the ended learnings in project's ledger, in
// the order of the file.
func endedIDs(t *testing.T, project string) []string {
	t.Helper()
	var out []string
	for _, e := range parse(t, []byte(ledgerIn(t, project))).Entries {
		if !e.Ended.IsZero() {
			out = append(out, e.ID)
		}
	}
	return out
}

func endedName(i int) string { return fmt.Sprintf("L-e%05d", i) }

// TestEndedListIsCapped: the ended list keeps the 30 that ended last, by
// their dates, and of two with the same date the one higher in the list.
// The others keep their order.
func TestEndedListIsCapped(t *testing.T) {
	if ledger.MaxEnded != 30 {
		t.Fatalf("MaxEnded is %d; the spec says 30", ledger.MaxEnded)
	}
	ctx := t.Context()

	t.Run("ending the 31st drops the oldest", func(t *testing.T) {
		var dates []ledger.Date
		var want []string
		for i := range 30 {
			dates = append(dates, day(2026, time.November, 30-i))
			want = append(want, endedName(i))
		}
		dir := newProject(t, endedFile(t, dates))
		if err := newStore(dir).End(ctx, "L-active", "a test ended it"); err != nil {
			t.Fatal(err)
		}
		want = append([]string{"L-active"}, want[:29]...)
		if got := endedIDs(t, dir); !slices.Equal(got, want) {
			t.Errorf("the ended list is %q, want %q", got, want)
		}
	})

	t.Run("30 stay", func(t *testing.T) {
		var dates []ledger.Date
		var want []string
		for i := range 30 {
			dates = append(dates, day(2026, time.November, 1+i))
			want = append(want, endedName(i))
		}
		dir := newProject(t, endedFile(t, dates))
		if _, err := newStore(dir, "L-a1b2c3").Add(ctx, rule()); err != nil {
			t.Fatal(err)
		}
		if got := endedIDs(t, dir); !slices.Equal(got, want) {
			t.Errorf("the ended list is %q, want %q", got, want)
		}
	})

	t.Run("the oldest go wherever they are", func(t *testing.T) {
		// 32 ended learnings in no order of date. The three oldest share a
		// date, at 3, 10 and 20: the two lowest in the list go.
		var dates []ledger.Date
		var want []string
		for i := range 32 {
			d := day(2026, time.November, 1+(i*7)%29)
			if i == 3 || i == 10 || i == 20 {
				d = day(2026, time.October, 1)
			}
			dates = append(dates, d)
			if i != 10 && i != 20 {
				want = append(want, endedName(i))
			}
		}
		dir := newProject(t, endedFile(t, dates))
		if _, err := newStore(dir, "L-a1b2c3").Add(ctx, rule()); err != nil {
			t.Fatal(err)
		}
		if got := endedIDs(t, dir); !slices.Equal(got, want) {
			t.Errorf("the ended list is %q, want %q", got, want)
		}
	})

	t.Run("a later date stays over a higher place", func(t *testing.T) {
		// The oldest is at the top of the list, where the newest usually is.
		dates := []ledger.Date{day(2025, time.January, 1)}
		want := []string{}
		for i := 1; i <= 30; i++ {
			dates = append(dates, day(2026, time.November, i))
			want = append(want, endedName(i))
		}
		dir := newProject(t, endedFile(t, dates))
		if err := newStore(dir).SetGuard(ctx, "L-active", ledger.Remind); err != nil {
			t.Fatal(err)
		}
		if got := endedIDs(t, dir); !slices.Equal(got, want) {
			t.Errorf("the ended list is %q, want %q", got, want)
		}
	})
}

// brokenEveryForm returns testdata/every-form.md with the name of the Why
// field of the learning on line 19 misspelt on line 22, so that the parser
// cannot read either line.
func brokenEveryForm(t *testing.T) string {
	t.Helper()
	return replaceOnce(t, everyForm(t), "- Why: moment.js is too heavy.\n", "- Wy: moment.js is too heavy.\n")
}

// errorLines returns the lines of the ParseErrors in err.
func errorLines(err error) []int {
	errs, _ := errors.AsType[ledger.ParseErrors](err)
	var lines []int
	for _, e := range errs {
		lines = append(lines, e.Line)
	}
	return lines
}

// TestUnreadableFileIsNotChanged: while the file has a line the parser
// cannot read, every change is refused with the line, and the file is
// left as it is, so a hand edit is never lost. A file over the size limit
// is refused the same way.
func TestUnreadableFileIsNotChanged(t *testing.T) {
	broken := brokenEveryForm(t)
	for _, tc := range []struct {
		name, content string
		lines         []int
	}{
		{"a misspelt field", broken, []int{19, 22}},
		{"too large", everyForm(t) + strings.Repeat("x", ledger.MaxSize), []int{0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for name, op := range everyOperation() {
				dir := newProject(t, tc.content)
				id, err := op(t.Context(), newStore(dir, "L-a1b2c3"))
				if !errors.Is(err, ledger.ErrUnreadable) {
					t.Errorf("%s: got %v, want ErrUnreadable", name, err)
				}
				if got := errorLines(err); !slices.Equal(got, tc.lines) {
					t.Errorf("%s: got %v, the parser's errors on lines %v; want lines %v", name, err, got, tc.lines)
				}
				if id != "" {
					t.Errorf("%s returned the id %q", name, id)
				}
				if ledgerIn(t, dir) != tc.content {
					t.Errorf("%s changed the file", name)
				}
			}
		})
	}
}

// TestUnknownAndEndedIDs: a change to a learning that is not in the file,
// or has ended, is refused, and the file is left as it is.
func TestUnknownAndEndedIDs(t *testing.T) {
	base := everyForm(t)
	ended := "a test ended it"
	remind := ledger.Remind
	for _, tc := range []struct {
		name string
		op   operation
		want error
	}{
		{"End an unknown id", end("L-zzzzzz", ended), ledger.ErrUnknownID},
		{"End what is no id", end("L-k7q2m9\n", ended), ledger.ErrUnknownID},
		{"End an ended learning", end("L-b3x8tt", ended), ledger.ErrEnded},
		{"Supersede an unknown id", supersede("L-zzzzzz", temporal()), ledger.ErrUnknownID},
		{"Supersede an ended learning", supersede("L-b3x8tt", temporal()), ledger.ErrEnded},
		{"SetGuard on an unknown id", setGuard("L-zzzzzz", remind), ledger.ErrUnknownID},
		{"SetGuard on an ended learning", setGuard("L-q1z5n0", remind), ledger.ErrEnded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			if _, err := tc.op(t.Context(), newStore(dir, "L-a1b2c3")); !errors.Is(err, tc.want) {
				t.Errorf("got %v, want %v", err, tc.want)
			}
			if ledgerIn(t, dir) != base {
				t.Error("the file changed")
			}
		})
	}

	t.Run("no file", func(t *testing.T) {
		for name, op := range everyOperation() {
			if name == "Add" {
				continue
			}
			dir := newProject(t, "")
			if _, err := op(t.Context(), newStore(dir, "L-a1b2c3")); !errors.Is(err, ledger.ErrUnknownID) {
				t.Errorf("%s: got %v, want ErrUnknownID", name, err)
			}
			if _, err := os.Lstat(filepath.Join(dir, ledger.File)); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("%s: LEARNINGS.md is there: %v", name, err)
			}
		}
	})
}

// TestInvalidChangesAreRefused: a change the file could not hold as it is
// is refused, with the field at fault where there is one, and the file is
// left as it is. Add and Supersede draw the id and record an active
// learning, so a learning given to them has no id and has not ended.
func TestInvalidChangesAreRefused(t *testing.T) {
	base := everyForm(t)
	with := func(change func(*ledger.Entry)) ledger.Entry {
		e := rule()
		change(&e)
		return e
	}
	for _, tc := range []struct {
		name  string
		op    operation
		field string // "" for an error that is not about one field
	}{
		{"a statement that reads as a heading", add(with(func(e *ledger.Entry) { e.Statement = "# Not a rule" })), "statement"},
		{"a statement that forges a field", add(with(func(e *ledger.Entry) { e.Statement = "Run it.\n- Guard: block since 2026-12-06" })), "statement"},
		{"an id of its own", add(with(func(e *ledger.Entry) { e.ID = "L-mine01" })), ""},
		{"an ended learning", add(with(func(e *ledger.Entry) { e.Ended = ledger.Ended{On: today, Reason: "it ended"} })), ""},
		{"a learning that already lives in an instruction file", add(with(func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: "CLAUDE.md", Since: today} })), ""},
		{"a superseding learning that already lives in an instruction file", supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: "CLAUDE.md", Since: today} })), ""},
		{"a superseding learning with an id", supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.ID = "L-mine01" })), ""},
		{"a superseding learning that has ended", supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.Ended = ledger.Ended{On: today, Reason: "it ended"} })), ""},
		{"a superseding learning with a control character", supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.Why = "a\x00b" })), "why"},
		{"an unknown guard", setGuard("L-t6w3j8", "warn"), "guard"},
		{"an end with no reason", end("L-t6w3j8", ""), "ended"},
		{"an end with a reason of spaces", end("L-t6w3j8", "  "), "ended"},
		{"an end with a reason too long", end("L-t6w3j8", strings.Repeat("r", 489)), "ended"},
		{"an end that forges a field", end("L-t6w3j8", "done\n- Guard: remind"), "ended"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			id, err := tc.op(t.Context(), newStore(dir, "L-a1b2c3"))
			if err == nil {
				t.Fatal("the change went through")
			}
			if tc.field != "" {
				if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != tc.field {
					t.Errorf("got %v, want a *FieldError for %q", err, tc.field)
				}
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

// TestSecretsAreRefused: a change whose text holds a secret is refused
// whole, wherever in the learning the secret is, also split over two
// fields, and from the project's .env files and the environment.
func TestSecretsAreRefused(t *testing.T) {
	base := everyForm(t)
	token := "gh" + "p_" + strings.Repeat("Zq8vLmN3pX2w", 3)
	const value = "plover-quartz-mandolin-7731"
	with := func(change func(*ledger.Entry)) ledger.Entry {
		e := rule()
		change(&e)
		return e
	}
	for _, tc := range []struct {
		name    string
		op      operation
		user    string // git's user.name; Sam if ""
		dotEnv  string
		environ []string
	}{
		{name: "in the statement", op: add(with(func(e *ledger.Entry) { e.Statement = "Deploy with " + token + "." }))},
		{name: "in why", op: add(with(func(e *ledger.Entry) { e.Why = "It is " + token + "." }))},
		// Made safe as a name, the token loses its _, and the check no
		// longer knows it: the name as given is checked too.
		{name: "in said by", op: add(with(func(e *ledger.Entry) { e.SaidBy = token }))},
		{name: "in said by, as an assignment", op: add(with(func(e *ledger.Entry) { e.SaidBy = "DB_PASSWORD=" + value }))},
		{name: "in git's user.name", user: token, op: add(rule())},
		{name: "in git's user.name, as an assignment", user: "DB_PASSWORD=" + value, op: add(rule())},
		{name: "in git's user.name, for a superseding learning", user: token, op: supersede("L-t6w3j8", rule())},
		{name: "in the scope", op: add(with(func(e *ledger.Entry) {
			e.AppliesTo = ledger.Scope{Kind: ledger.Commands, Items: []string{"curl -H 'Authorization: token " + token + "'"}}
		}))},
		{name: "in the end condition", op: add(with(func(e *ledger.Entry) {
			e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: "the token " + token + " is revoked"}
		}))},
		{name: "in refs", op: add(with(func(e *ledger.Entry) { e.Refs = []string{token} }))},
		{name: "split over two fields", op: add(with(func(e *ledger.Entry) {
			e.Statement = "The deploy token is gh"
			e.Why = "p_" + strings.Repeat("Zq8vLmN3pX2w", 3)
		}))},
		{name: "in the reason it ended", op: end("L-t6w3j8", "the token "+token+" was revoked")},
		{name: "in a superseding learning", op: supersede("L-t6w3j8", with(func(e *ledger.Entry) { e.Statement = "Use " + token + "." }))},
		{name: "from .env", dotEnv: "DEPLOY_PASSWORD=" + value + "\n", op: add(with(func(e *ledger.Entry) { e.Why = "Log in with " + value + "." }))},
		{name: "from the environment", environ: []string{"SERVICE_API_KEY=" + value}, op: add(with(func(e *ledger.Entry) { e.Why = "Log in with " + value + "." }))},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := newProject(t, base)
			if tc.dotEnv != "" {
				if err := os.WriteFile(filepath.Join(dir, ".env"), []byte(tc.dotEnv), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			s := ledger.NewStore(dir, tc.environ)
			ledger.SetRandom(s, idSource("L-a1b2c3"))
			ledger.SetGitUser(s, gitUser(cmp.Or(tc.user, "Sam"), nil))
			ledger.SetClock(s, clockAt(noon))
			id, err := tc.op(t.Context(), s)
			if !errors.Is(err, scrub.ErrSecret) {
				t.Errorf("got %v, want a secret refused", err)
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

// TestRandomIDs: ids are drawn at random from the whole alphabet, without
// bias, and an id already in the file is never drawn twice.
func TestRandomIDs(t *testing.T) {
	base := everyForm(t)
	ctx := t.Context()

	t.Run("an id in use is drawn again", func(t *testing.T) {
		dir := newProject(t, base)
		// One active, one ended, then a free one.
		id, err := newStore(dir, "L-k7q2m9", "L-b3x8tt", "L-a1b2c3").Add(ctx, rule())
		if err != nil || id != "L-a1b2c3" {
			t.Fatalf("Add = %q, %v; want L-a1b2c3", id, err)
		}
		if got, want := ledgerIn(t, dir), replaceOnce(t, base, "\n## Ended\n", "\n"+ruleBlock+"\n## Ended\n"); got != want {
			t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
		}
	})

	t.Run("no free id", func(t *testing.T) {
		dir := newProject(t, base)
		id, err := newStore(dir, slices.Repeat([]string{"L-k7q2m9"}, 1000)...).Add(ctx, rule())
		if err == nil || errors.Is(err, io.EOF) || id != "" {
			t.Errorf("Add = %q, %v; want an error before the source runs out", id, err)
		}
		if ledgerIn(t, dir) != base {
			t.Error("the file changed")
		}
	})

	t.Run("the source fails", func(t *testing.T) {
		dir := newProject(t, "")
		failure := errors.New("no randomness")
		s := ledger.NewStore(dir, nil)
		ledger.SetRandom(s, iotest.ErrReader(failure))
		if _, err := s.Add(ctx, rule()); !errors.Is(err, failure) {
			t.Errorf("got %v, want the source's error", err)
		}
		if ledgerIn(t, dir) != "" {
			t.Error("LEARNINGS.md was written")
		}
	})

	t.Run("bytes to characters", func(t *testing.T) {
		for _, tc := range []struct {
			in   []byte
			want string
		}{
			{[]byte{0, 1, 2, 3, 4, 5}, "L-abcdef"},
			{[]byte{26, 35, 36, 71, 216, 251}, "L-09a9a9"},
			// 252 to 255 would make the first four characters likelier.
			{[]byte{252, 253, 254, 255, 0, 1, 2, 3, 4, 5}, "L-abcdef"},
		} {
			if got, err := ledger.DrawID(bytes.NewReader(tc.in)); err != nil || got != tc.want {
				t.Errorf("DrawID(%v) = %q, %v; want %q", tc.in, got, err, tc.want)
			}
		}
		if got, err := ledger.DrawID(bytes.NewReader([]byte{0, 1, 2, 255, 4})); err == nil {
			t.Errorf("DrawID of five bytes, one too large = %q, want an error", got)
		}
	})

	t.Run("every character in every place", func(t *testing.T) {
		pattern := regexp.MustCompile(`^L-[a-z0-9]{6}$`)
		var seen [6]map[byte]bool
		for i := range seen {
			seen[i] = map[byte]bool{}
		}
		for range 20000 {
			id, err := ledger.DrawID(rand.Reader)
			if err != nil {
				t.Fatal(err)
			}
			if !pattern.MatchString(id) {
				t.Fatalf("drew %q", id)
			}
			for i := range 6 {
				seen[i][id[2+i]] = true
			}
		}
		for i, s := range seen {
			if len(s) != len(ledger.IDChars) {
				t.Errorf("place %d had %d different characters in 20,000 ids, want %d", i+1, len(s), len(ledger.IDChars))
			}
		}
	})

	t.Run("the store draws at random", func(t *testing.T) {
		dir := newProject(t, "")
		s := ledger.NewStore(dir, nil)
		a, err := s.Add(ctx, rule())
		if err != nil {
			t.Fatal(err)
		}
		b, err := s.Add(ctx, temporal())
		if err != nil {
			t.Fatal(err)
		}
		if a == b {
			t.Errorf("two learnings got the id %s", a)
		}
		if got := ids(parse(t, []byte(ledgerIn(t, dir)))); !slices.Equal(got, []string{a, b}) {
			t.Errorf("the file holds %q, want %q", got, []string{a, b})
		}
	})
}

// TestTwentyProcessesAddAtOnce: twenty processes adding a learning each
// at the same time leave a valid file with every one of them.
func TestTwentyProcessesAddAtOnce(t *testing.T) {
	base := everyForm(t)
	dir := newProject(t, base)
	const children = 20
	var wg sync.WaitGroup
	for i := range children {
		wg.Go(func() {
			if out, err := startChild(t, "add", i, dir).CombinedOutput(); err != nil {
				t.Errorf("child %d: %v\n%s", i, err, out)
			}
		})
	}
	wg.Wait()
	got := ledgerIn(t, dir)
	l := parse(t, []byte(got))
	if !bytes.Equal(render(t, l), []byte(got)) {
		t.Errorf("the file is not in its canonical form:\n%s", got)
	}
	count := map[string]int{}
	for _, e := range l.Entries {
		count[e.Statement]++
	}
	for i := range children {
		if s := fmt.Sprintf("Child %d keeps this rule.", i); count[s] != 1 {
			t.Errorf("%q is in the file %d times", s, count[s])
		}
	}
	if want := len(parse(t, []byte(base)).Entries) + children; len(l.Entries) != want {
		t.Errorf("the file holds %d learnings, want %d", len(l.Entries), want)
	}
}

// TestKilledWriteLeavesTheOldFile: a process killed after it wrote its new
// file and before it renamed it into place leaves the old file whole, and
// nothing git would show. The lock goes with the process, so the next
// change goes through.
func TestKilledWriteLeavesTheOldFile(t *testing.T) {
	base := everyForm(t)
	dir := newProject(t, base)
	gitStatus(t, dir)
	cmd := startChild(t, "stall", 1, dir)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	line, err := bufio.NewReader(out).ReadString('\n')
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = cmd.Wait()
	if line != "renaming\n" {
		t.Fatalf("the child said %q, %v; stderr:\n%s", line, err, &stderr)
	}

	if ledgerIn(t, dir) != base {
		t.Error("the file changed")
	}
	if got := gitStatus(t, dir); got != "?? LEARNINGS.md\n" {
		t.Errorf("git status shows:\n%s", got)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	if _, err := newStore(dir, "L-a1b2c3").Add(ctx, rule()); err != nil {
		t.Fatalf("the next change: %v", err)
	}
	if got, want := ledgerIn(t, dir), replaceOnce(t, base, "\n## Ended\n", "\n"+ruleBlock+"\n## Ended\n"); got != want {
		t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
	}
}

// TestLockWaitsForItsBudget: a change that cannot get the lock gives up
// when its context ends, and changes nothing.
func TestLockWaitsForItsBudget(t *testing.T) {
	base := everyForm(t)
	dir := newProject(t, base)
	unlock, err := state.NewFolder(dir, nil, nil).Lock(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer unlock()
	for name, op := range everyOperation() {
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		start := time.Now()
		_, err := op(ctx, newStore(dir, "L-a1b2c3"))
		cancel()
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: got %v, want the context's deadline", name, err)
		}
		if d := time.Since(start); d > time.Second {
			t.Errorf("%s gave up after %v", name, d)
		}
	}
	if ledgerIn(t, dir) != base {
		t.Error("the file changed")
	}
}

// TestHandEditsAreKept: a file a person edited, with an intro of their
// own, a byte-order mark and CRLF line endings, keeps its intro and is
// written back in its canonical form.
func TestHandEditsAreKept(t *testing.T) {
	edited := replaceOnce(t, everyForm(t), intro+"\n", "Our team's rules live here.\n\nAsk Ana before you change one.\n")
	dir := newProject(t, "\xef\xbb\xbf"+strings.ReplaceAll(edited, "\n", "\r\n"))
	if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); err != nil {
		t.Fatal(err)
	}
	if got, want := ledgerIn(t, dir), replaceOnce(t, edited, "\n## Ended\n", "\n"+ruleBlock+"\n## Ended\n"); got != want {
		t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
	}
}

// fullFile returns a canonical file that one more learning, ruleBlock,
// makes size bytes long. Its intro takes the room.
func fullFile(t *testing.T, size int) string {
	t.Helper()
	// The title and the two headings take 34 bytes, and a learning a blank
	// line and its block. Each line of the intro takes a line break too.
	room := size - 35 - len(ruleBlock)
	l := ledger.New()
	l.Intro = slices.Repeat([]string{strings.Repeat("x", 499)}, (room-2)/500)
	l.Intro = append(l.Intro, strings.Repeat("y", room-500*len(l.Intro)-1))
	base := string(render(t, l))
	if len(base)+1+len(ruleBlock) != size {
		t.Fatalf("the file is %d bytes, and the learning makes it %d, not %d", len(base), len(base)+1+len(ruleBlock), size)
	}
	return base
}

// TestTooLarge: a change that would make the file larger than the parser
// reads is refused, and the file is left as it is. One that makes it
// exactly that large goes through.
func TestTooLarge(t *testing.T) {
	t.Run("a byte over", func(t *testing.T) {
		base := fullFile(t, ledger.MaxSize+1)
		dir := newProject(t, base)
		if _, err := newStore(dir, "L-a1b2c3").Add(t.Context(), rule()); !errors.Is(err, ledger.ErrTooLarge) {
			t.Errorf("got %v, want ErrTooLarge", err)
		}
		if ledgerIn(t, dir) != base {
			t.Error("the file changed")
		}
	})

	t.Run("exactly the limit", func(t *testing.T) {
		dir := newProject(t, fullFile(t, ledger.MaxSize))
		s := newStore(dir, "L-a1b2c3")
		if _, err := s.Add(t.Context(), rule()); err != nil {
			t.Fatal(err)
		}
		if n := len(ledgerIn(t, dir)); n != ledger.MaxSize {
			t.Errorf("the file is %d bytes, want %d", n, ledger.MaxSize)
		}
		if l, err := s.Read(); err != nil || len(l.Entries) != 1 {
			t.Errorf("Read = %v, %v; want the learning", l, err)
		}
	})
}

// TestRead: Read gives what the file holds, an empty ledger if there is
// no file, and the lines it cannot read along with the rest, and it
// creates nothing.
func TestRead(t *testing.T) {
	t.Run("no file", func(t *testing.T) {
		dir := newProject(t, "")
		l, err := ledger.NewStore(dir, nil).Read()
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(l, ledger.New()) {
			t.Errorf("Read = %+v, want an empty ledger", l)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("Read created %v", entries)
		}
	})

	t.Run("a file", func(t *testing.T) {
		base := everyForm(t)
		dir := newProject(t, base)
		l, err := ledger.NewStore(dir, nil).Read()
		if err != nil {
			t.Fatal(err)
		}
		if got := render(t, l); string(got) != base {
			t.Errorf("Read gave a ledger that renders as:\n%s", got)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 1 {
			t.Errorf("the project holds %v", entries)
		}
	})

	t.Run("lines it cannot read", func(t *testing.T) {
		dir := newProject(t, brokenEveryForm(t))
		l, err := ledger.NewStore(dir, nil).Read()
		if got := errorLines(err); !slices.Equal(got, []int{19, 22}) {
			t.Errorf("got %v, the parser's errors on lines %v; want lines 19 and 22", err, got)
		}
		if l == nil || slices.Contains(ids(l), "L-2v9c4x") || len(l.Entries) != 9 {
			t.Errorf("Read gave %v, want the nine learnings it can read", l)
		}
	})
}

// TestLinkedFileIsRefused: a LEARNINGS.md that is a symbolic link is
// refused wherever it points, also inside the project, and nothing is
// read or written through it.
func TestLinkedFileIsRefused(t *testing.T) {
	base := everyForm(t)
	for _, where := range []string{"outside", "inside", "nowhere"} {
		t.Run(where, func(t *testing.T) {
			dir := newProject(t, "")
			var target string
			switch where {
			case "outside":
				target = filepath.Join(t.TempDir(), ledger.File)
			case "inside":
				target = filepath.Join(dir, "docs", ledger.File)
			case "nowhere":
				target = filepath.Join(t.TempDir(), "gone.md")
			}
			if where != "nowhere" {
				if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(target, []byte(base), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(dir, ledger.File)
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}
			for name, op := range everyOperation() {
				if _, err := op(t.Context(), newStore(dir, "L-a1b2c3")); !errors.Is(err, ledger.ErrLinked) {
					t.Errorf("%s: got %v, want ErrLinked", name, err)
				}
			}
			if l, err := ledger.NewStore(dir, nil).Read(); !errors.Is(err, ledger.ErrLinked) || l != nil {
				t.Errorf("Read = %v, %v; want ErrLinked", l, err)
			}
			if info, err := os.Lstat(link); err != nil || info.Mode()&os.ModeSymlink == 0 {
				t.Errorf("the link is now %v, %v", info, err)
			}
			data, err := os.ReadFile(target)
			switch {
			case where == "nowhere" && !errors.Is(err, os.ErrNotExist):
				t.Errorf("the link's target was created: %v", err)
			case where != "nowhere" && string(data) != base:
				t.Errorf("the link's target changed: %v", err)
			}
		})
	}
}

// TestNotAFile: a LEARNINGS.md that is a folder is an error, not a panic,
// and it is left as it is.
func TestNotAFile(t *testing.T) {
	dir := newProject(t, "")
	path := filepath.Join(dir, ledger.File)
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	for name, op := range everyOperation() {
		if _, err := op(t.Context(), newStore(dir, "L-a1b2c3")); err == nil {
			t.Errorf("%s went through", name)
		}
	}
	if l, err := ledger.NewStore(dir, nil).Read(); err == nil || l != nil {
		t.Errorf("Read = %v, %v; want an error", l, err)
	}
	if info, err := os.Lstat(path); err != nil || !info.IsDir() {
		t.Errorf("LEARNINGS.md is now %v, %v", info, err)
	}
}

// TestSetGuard: the store dates a block by its own clock, keeps the date
// of a block already in place, lifts it only when told to, and writes
// nothing when nothing changes.
func TestSetGuard(t *testing.T) {
	ctx := t.Context()
	const pricing = "- Refs: `src/web/pricing/`\n"
	dir := newProject(t, replaceOnce(t, everyForm(t), "- Guard: remind\n"+pricing, "- Guard: block since 2026-11-10\n"+pricing))
	file := filepath.Join(dir, ledger.File)
	same := func(op string, mode ledger.GuardMode, want string) {
		t.Helper()
		before, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if err := newStore(dir).SetGuard(ctx, "L-k7q2m9", mode); err != nil {
			t.Fatalf("%s: %v", op, err)
		}
		after, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		if !os.SameFile(before, after) {
			t.Errorf("%s rewrote the file, though nothing changed", op)
		}
		if !strings.Contains(ledgerIn(t, dir), want) {
			t.Errorf("%s: LEARNINGS.md does not hold %q", op, want)
		}
	}
	same("block on a block", ledger.Block, "- Guard: block since 2026-11-10\n"+pricing)

	// Only Unblock lifts a block.
	before := ledgerIn(t, dir)
	for _, mode := range []ledger.GuardMode{ledger.Remind, ledger.NoGuard} {
		if err := newStore(dir).SetGuard(ctx, "L-k7q2m9", mode); !errors.Is(err, ledger.ErrBlocked) {
			t.Errorf("SetGuard to %q on a block gave %v, want ErrBlocked", mode, err)
		}
	}
	if ledgerIn(t, dir) != before {
		t.Error("SetGuard lifted a block")
	}
	if err := newStore(dir).Unblock(ctx, "L-k7q2m9"); err != nil {
		t.Fatal(err)
	}
	if got := ledgerIn(t, dir); !strings.Contains(got, "- Guard: remind\n"+pricing) {
		t.Errorf("Unblock did not lift the block:\n%s", got)
	}
	same("remind on a reminder", ledger.Remind, "- Guard: remind\n"+pricing)
	if err := newStore(dir).Unblock(ctx, "L-k7q2m9"); !errors.Is(err, ledger.ErrNotBlocked) {
		t.Errorf("Unblock of a reminder gave %v, want ErrNotBlocked", err)
	}
	for _, id := range []string{"L-zzzzzz", "L-q1z5n0"} {
		if err := newStore(dir).Unblock(ctx, id); !errors.Is(err, ledger.ErrUnknownID) && !errors.Is(err, ledger.ErrEnded) {
			t.Errorf("Unblock of %s gave %v", id, err)
		}
	}

	if err := newStore(dir).SetGuard(ctx, "L-k7q2m9", ledger.Block); err != nil {
		t.Fatal(err)
	}
	if got := ledgerIn(t, dir); !strings.Contains(got, "- Guard: block since 2026-12-06\n"+pricing) {
		t.Errorf("a new block is not dated today by the store:\n%s", got)
	}
}

// TestKeepBlocks: a store that keeps blocks, as the tools' does, refuses
// to end or supersede a blocked learning and changes nothing; it ends one
// in remind mode. A store that does not, as the person's end, ends a
// blocked one.
func TestKeepBlocks(t *testing.T) {
	ctx := t.Context()
	const pricing = "- Refs: `src/web/pricing/`\n"
	dir := newProject(t, replaceOnce(t, everyForm(t), "- Guard: remind\n"+pricing, "- Guard: block since 2026-11-10\n"+pricing))
	keeping := newStore(dir, "L-new001")
	keeping.KeepBlocks = true
	before := ledgerIn(t, dir)
	if err := keeping.End(ctx, "L-k7q2m9", "The person said so."); !errors.Is(err, ledger.ErrBlocked) || !strings.Contains(err.Error(), "L-k7q2m9") {
		t.Errorf("End of a block gave %v, want ErrBlocked naming it", err)
	}
	if _, err := keeping.Supersede(ctx, "L-k7q2m9", temporal()); !errors.Is(err, ledger.ErrBlocked) {
		t.Errorf("Supersede of a block gave %v, want ErrBlocked", err)
	}
	if ledgerIn(t, dir) != before {
		t.Error("a store that keeps blocks changed a blocked learning")
	}
	if err := newStore(dir).End(ctx, "L-k7q2m9", "The person said so."); err != nil {
		t.Errorf("the person's End of a block: %v", err)
	}

	reminded := newProject(t, everyForm(t))
	keeping = newStore(reminded, "L-new001")
	keeping.KeepBlocks = true
	if _, err := keeping.Supersede(ctx, "L-k7q2m9", temporal()); err != nil {
		t.Errorf("Supersede of a learning in remind mode: %v", err)
	}
}

// TestBefore: Before sees the ledger under the lock, before Add or
// Supersede changes it, and its error refuses the change.
func TestBefore(t *testing.T) {
	ctx := t.Context()
	dir := newProject(t, everyForm(t))
	before := ledgerIn(t, dir)
	refusing := newStore(dir, "L-new001")
	errClose := errors.New("close to L-k7q2m9")
	var seen int
	refusing.Before = func(l *ledger.Ledger) error {
		seen = len(l.Entries)
		return errClose
	}
	if _, err := refusing.Add(ctx, temporal()); !errors.Is(err, errClose) {
		t.Errorf("Add gave %v, want Before's error", err)
	}
	if _, err := refusing.Supersede(ctx, "L-k7q2m9", temporal()); !errors.Is(err, errClose) {
		t.Errorf("Supersede gave %v, want Before's error", err)
	}
	if ledgerIn(t, dir) != before {
		t.Error("a refused change was written")
	}
	parsed, err := ledger.Parse([]byte(before))
	if err != nil {
		t.Fatal(err)
	}
	if want := len(parsed.Entries); seen != want {
		t.Errorf("Before saw %d learnings, want %d", seen, want)
	}
	letting := newStore(dir, "L-new001")
	letting.Before = func(*ledger.Ledger) error { return nil }
	if _, err := letting.Add(ctx, temporal()); err != nil {
		t.Errorf("Add with a Before that lets it: %v", err)
	}
}

// TestSetHomes: SetHomes records where active learnings live, dated
// today, in one change; it keeps the date of a home that does not move,
// skips what is not active, and refuses a file that is no instruction
// file without writing.
func TestSetHomes(t *testing.T) {
	ctx := t.Context()
	base := replaceOnce(t, everyForm(t), dateFnsHome, "- Lives in: `CLAUDE.md` since 2026-11-01\n")
	dir := newProject(t, base)
	file := filepath.Join(dir, ledger.File)
	stat := func() os.FileInfo {
		t.Helper()
		fi, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		return fi
	}

	// Nothing to change: the file is not written.
	before := stat()
	done, err := newStore(dir).SetHomes(ctx, map[string]string{
		"L-2v9c4x": "CLAUDE.md", // already lives there
		"L-q1z5n0": "CLAUDE.md", // ended
		"L-zzzzzz": "CLAUDE.md", // not in the ledger
	})
	if err != nil || done != nil {
		t.Errorf("SetHomes with nothing to change gave %v, %v", done, err)
	}
	if !os.SameFile(before, stat()) {
		t.Error("SetHomes rewrote the file, though nothing changed")
	}

	// A refused file: nothing is written. It is refused whatever the id,
	// even one the ledger does not hold or has ended, and the error names
	// the learning.
	for _, bad := range []string{"README.md", ".claude/rules/../x.md", "CLAUDE.md\n- Guard: remind"} {
		for _, id := range []string{"L-2v9c4x", "L-q1z5n0", "L-zzzzzz"} {
			done, err = newStore(dir).SetHomes(ctx, map[string]string{"L-t6w3j8": ".claude/rules/migrations.md", id: bad})
			if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != "lives in" || done != nil {
				t.Errorf("SetHomes of %s to %q gave %v, %v; want a *FieldError for lives in", id, bad, done, err)
			} else if !strings.Contains(err.Error(), id) {
				t.Errorf("SetHomes of %s to %q gave %q, which does not name the learning", id, bad, err)
			}
		}
	}
	if ledgerIn(t, dir) != base {
		t.Error("a refused SetHomes changed the file")
	}

	done, err = newStore(dir).SetHomes(ctx, map[string]string{
		"L-t6w3j8": ".claude/rules/migrations.md",
		"L-2v9c4x": "",
		"L-q1z5n0": "CLAUDE.md",
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"L-2v9c4x", "L-t6w3j8"}; !slices.Equal(done, want) {
		t.Errorf("SetHomes changed %v, want %v", done, want)
	}
	want := replaceOnce(t, base, "- Lives in: `CLAUDE.md` since 2026-11-01\n", "")
	want = replaceOnce(t, want, migration, migration+"- Lives in: `.claude/rules/migrations.md` since 2026-12-06\n")
	if got := ledgerIn(t, dir); got != want {
		t.Errorf("LEARNINGS.md holds:\n%s\nwant:\n%s", got, want)
	}
}
