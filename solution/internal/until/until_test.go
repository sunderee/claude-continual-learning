package until_test

import (
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/until"
)

// noon is the clock of the tests: midday on 6 December 2026, in a zone
// east of UTC, so that the day there and in UTC differ near midnight.
var noon = time.Date(2026, time.December, 6, 12, 0, 0, 0, time.FixedZone("UTC+9", 9*60*60))

// project is a git repository with a commit on main, the branch redesign
// one commit ahead of it, and the branch fresh at main's commit.
type project struct {
	t   *testing.T
	dir string
	env []string
}

func newProject(t *testing.T) *project {
	t.Helper()
	gittest.Need(t)
	env, _ := gittest.Env(t)
	p := &project{t: t, dir: t.TempDir(), env: append(env, "GIT_AUTHOR_NAME=T", "GIT_AUTHOR_EMAIL=", "GIT_COMMITTER_NAME=T", "GIT_COMMITTER_EMAIL=")}
	p.git("init", "-q", "-b", "main")
	p.write("README.md", "hi\n")
	p.git("add", "-A")
	p.git("commit", "-q", "-m", "start")
	p.git("branch", "fresh")
	p.git("switch", "-q", "-c", "redesign")
	p.write("src/web/pricing/plans.tsx", "export {};\n")
	p.git("add", "-A")
	p.git("commit", "-q", "-m", "redesign")
	p.git("switch", "-q", "main")
	return p
}

func (p *project) git(args ...string) {
	gittest.Run(p.t, p.dir, p.env, args...)
}

func (p *project) write(name, content string) {
	path := filepath.Join(p.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *project) checker(tips map[string]string) *until.Checker {
	return newChecker(p.dir, p.env, noon, tips)
}

// newChecker is until.New with a minute for git, so that what a check
// answers does not depend on how busy the machine is. The tests of the
// budget itself use ExpireGit, or until.New.
func newChecker(dir string, env []string, now time.Time, tips map[string]string) *until.Checker {
	c := until.New(dir, env, now, tips)
	until.SetBudget(c, time.Minute)
	return c
}

func entry(id string, u ledger.Until) ledger.Entry {
	return ledger.Entry{ID: id, Kind: ledger.Rule, Statement: "Leave it alone.", Until: u}
}

func branch(name string) ledger.Until { return ledger.Until{Kind: ledger.UntilMerged, Arg: name} }

func check(t *testing.T, c *until.Checker, u ledger.Until) until.Result {
	t.Helper()
	return c.Check(t.Context(), entry("L-abc123", u))
}

func TestDate(t *testing.T) {
	p := newProject(t)
	for _, tc := range []struct {
		clock time.Time
		day   ledger.Date
		want  until.Answer
	}{
		{noon, ledger.Date{Year: 2026, Month: time.December, Day: 6}, until.Met},
		{noon, ledger.Date{Year: 2026, Month: time.December, Day: 5}, until.Met},
		{noon, ledger.Date{Year: 2026, Month: time.December, Day: 7}, until.NotMet},
		{noon, ledger.Date{Year: 2027, Month: time.January, Day: 1}, until.NotMet},
		// The day is the clock's own: 00:30 on the 7th east of UTC is the
		// 7th, though UTC still reads the 6th.
		{time.Date(2026, time.December, 7, 0, 30, 0, 0, time.FixedZone("UTC+9", 9*60*60)), ledger.Date{Year: 2026, Month: time.December, Day: 7}, until.Met},
		// 23:30 on the 6th west of UTC is the 6th, though UTC reads the 7th.
		{time.Date(2026, time.December, 6, 23, 30, 0, 0, time.FixedZone("UTC-8", -8*60*60)), ledger.Date{Year: 2026, Month: time.December, Day: 7}, until.NotMet},
	} {
		c := newChecker(p.dir, p.env, tc.clock, nil)
		r := check(t, c, ledger.Until{Kind: ledger.UntilDate, Date: tc.day})
		if r.Answer != tc.want {
			t.Errorf("date %s at %s: %v, want %v", tc.day, tc.clock, r.Answer, tc.want)
		}
		if r.Answer == until.Met && !strings.Contains(r.Why, tc.day.String()) {
			t.Errorf("date %s: the reason %q does not name the day", tc.day, r.Why)
		}
	}
}

func TestBranch(t *testing.T) {
	p := newProject(t)
	tips := map[string]string{}
	c := p.checker(tips)
	if r := check(t, c, branch("redesign")); r.Answer != until.NotMet {
		t.Fatalf("before the merge: %+v", r)
	}
	if tips["L-abc123"] == "" {
		t.Errorf("the branch's tip was not kept: %v", tips)
	}
	// A branch at main's own commit has nothing of its own to merge yet.
	if r := c.Check(t.Context(), entry("L-fresh1", branch("fresh"))); r.Answer != until.NotMet {
		t.Errorf("a branch at main's commit: %+v", r)
	}
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	r := newChecker(p.dir, p.env, noon, tips).Check(t.Context(), entry("L-abc123", branch("redesign")))
	if r.Answer != until.Met || r.Why != "branch `redesign` is merged" {
		t.Errorf("after the merge: %+v", r)
	}
	// Merged and then deleted: the kept tip tells.
	p.git("branch", "-q", "-D", "redesign")
	if r := newChecker(p.dir, p.env, noon, tips).Check(t.Context(), entry("L-abc123", branch("redesign"))); r.Answer != until.Met {
		t.Errorf("merged and deleted, with the tip kept: %+v", r)
	}
}

func TestBranchOnTheRemote(t *testing.T) {
	p := newProject(t)
	tips := map[string]string{}
	if r := check(t, p.checker(tips), branch("redesign")); r.Answer != until.NotMet {
		t.Fatal(r)
	}
	// origin/HEAD names trunk, which has the merge; the local main does not.
	p.git("switch", "-q", "-c", "trunk")
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	p.git("update-ref", "refs/remotes/origin/trunk", "HEAD")
	p.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	p.git("switch", "-q", "main")
	p.git("branch", "-q", "-D", "trunk")
	if r := check(t, p.checker(tips), branch("redesign")); r.Answer != until.Met {
		t.Errorf("merged into the remote's default branch: %+v", r)
	}
	// A branch that is only on the remote is found there.
	p.git("switch", "-q", "-c", "work")
	p.git("commit", "-q", "--allow-empty", "-m", "remote work")
	p.git("update-ref", "refs/remotes/origin/feature", "HEAD")
	p.git("switch", "-q", "main")
	p.git("branch", "-q", "-D", "work")
	tips = map[string]string{}
	if r := check(t, p.checker(tips), branch("feature")); r.Answer != until.NotMet || tips["L-abc123"] == "" {
		t.Fatalf("a branch only on the remote, before its merge: %+v, tips %v", r, tips)
	}
	p.git("switch", "-q", "-c", "t2", "refs/remotes/origin/trunk")
	p.git("merge", "-q", "--no-ff", "-m", "merge feature", "refs/remotes/origin/feature")
	p.git("update-ref", "refs/remotes/origin/trunk", "HEAD")
	p.git("switch", "-q", "main")
	if r := check(t, p.checker(tips), branch("feature")); r.Answer != until.Met {
		t.Errorf("a branch only on the remote, merged: %+v", r)
	}
}

func TestBranchCannotTell(t *testing.T) {
	p := newProject(t)
	// Squash-merged and deleted: the tip is kept, but it is not in main.
	tips := map[string]string{}
	if r := check(t, p.checker(tips), branch("redesign")); r.Answer != until.NotMet {
		t.Fatal(r)
	}
	p.git("merge", "-q", "--squash", "redesign")
	p.git("commit", "-q", "-m", "squashed")
	p.git("branch", "-q", "-D", "redesign")
	r := check(t, p.checker(tips), branch("redesign"))
	if r.Answer != until.Unknown || !r.Ask || !strings.Contains(r.Why, "redesign") {
		t.Errorf("squash-merged and deleted: %+v, want cannot tell, and ask", r)
	}
	// A branch never seen here.
	if r := check(t, p.checker(nil), branch("no-such-branch")); r.Answer != until.Unknown || !r.Ask {
		t.Errorf("an unknown branch: %+v, want cannot tell, and ask", r)
	}
	// Outside a repository there is nothing to ask about.
	c := newChecker(t.TempDir(), p.env, noon, nil)
	if r := check(t, c, branch("redesign")); r.Answer != until.Unknown || r.Ask {
		t.Errorf("outside a repository: %+v, want cannot tell, without asking", r)
	}
	// Names git would read as options, ranges or commands are passed safely
	// and end nothing.
	for _, name := range []string{"-D", "--output=/tmp/x", "main..redesign", "main^", "$(touch pwned)", "; touch pwned", "redesign@{1}", "a b"} {
		if r := check(t, p.checker(map[string]string{}), branch(name)); r.Answer == until.Met {
			t.Errorf("branch %q: %+v", name, r)
		}
	}
	if _, err := os.Stat(filepath.Join(p.dir, "pwned")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a branch name ran a command: %v", err)
	}
}

func TestTag(t *testing.T) {
	p := newProject(t)
	u := ledger.Until{Kind: ledger.UntilTag, Arg: "v2.*"}
	if r := check(t, p.checker(nil), u); r.Answer != until.NotMet {
		t.Errorf("before the tag: %+v", r)
	}
	p.git("tag", "v2.0.0")
	if r := check(t, p.checker(nil), u); r.Answer != until.Met || r.Why != "tag `v2.*` exists" {
		t.Errorf("after the tag: %+v", r)
	}
	for _, glob := range []string{"-l", "--contains=HEAD", "$(touch pwned)"} {
		if r := check(t, p.checker(nil), ledger.Until{Kind: ledger.UntilTag, Arg: glob}); r.Answer == until.Met {
			t.Errorf("tag %q: %+v", glob, r)
		}
	}
	if r := check(t, newChecker(t.TempDir(), p.env, noon, nil), u); r.Answer != until.Unknown || r.Ask {
		t.Errorf("outside a repository: %+v", r)
	}
}

func TestPath(t *testing.T) {
	p := newProject(t)
	p.write("lib/x.ts", "")
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "there"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(p.dir, "out")); err != nil {
		t.Fatal(err)
	}
	exists := func(arg string) ledger.Until { return ledger.Until{Kind: ledger.UntilExists, Arg: arg} }
	gone := func(arg string) ledger.Until { return ledger.Until{Kind: ledger.UntilGone, Arg: arg} }
	for _, tc := range []struct {
		u    ledger.Until
		want until.Answer
	}{
		{exists("README.md"), until.Met},
		{exists("src/new.ts"), until.NotMet},
		{gone("README.md"), until.NotMet},
		{gone("src/old.ts"), until.Met},
		{exists("lib/../README.md"), until.Met},
		// As the system does, .. after a folder that does not exist leads
		// nowhere.
		{exists("missing/../README.md"), until.NotMet},
		{gone("docs/"), until.Met},
		// Nothing outside the root is looked at, by .., by an absolute path
		// or through a link.
		{exists("../" + filepath.Base(outside) + "/there"), until.Unknown},
		{gone("../nowhere"), until.Unknown},
		{exists(filepath.Join(outside, "there")), until.Unknown},
		{exists("out/there"), until.Unknown},
		{gone("out/missing"), until.Unknown},
	} {
		r := check(t, p.checker(nil), tc.u)
		if r.Answer != tc.want || r.Ask {
			t.Errorf("%s: %+v, want %v", tc.u, r, tc.want)
		}
	}
}

func TestOthers(t *testing.T) {
	p := newProject(t)
	for _, u := range []ledger.Until{{}, {Kind: ledger.UntilConfirmed, Arg: "once the client signs off"}} {
		if r := check(t, p.checker(nil), u); r.Answer != until.NotMet || r.Ask {
			t.Errorf("%q: %+v, want not met", u, r)
		}
	}
}

// TestCheckAllAgreesWithCheck: asking git for every branch at once gives
// the answers asking for each alone gives, for every kind of branch.
func TestCheckAllAgreesWithCheck(t *testing.T) {
	p := newProject(t)
	p.git("switch", "-q", "-c", "squashed")
	p.write("s.txt", "s\n")
	p.git("add", "-A")
	p.git("commit", "-q", "-m", "squashed")
	p.git("switch", "-q", "main")
	tips := map[string]string{}
	p.checker(tips).Check(t.Context(), entry("L-sq0001", branch("squashed")))
	p.checker(tips).Check(t.Context(), entry("L-000000", branch("redesign")))
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	p.git("merge", "-q", "--squash", "squashed")
	p.git("commit", "-q", "-m", "squash")
	p.git("branch", "-q", "-D", "squashed")
	p.git("branch", "-q", "feat/x", "redesign")
	p.git("update-ref", "refs/remotes/origin/remote-only", "refs/heads/redesign")
	p.git("switch", "-q", "-c", "ahead")
	p.git("commit", "-q", "--allow-empty", "-m", "ahead")
	p.git("switch", "-q", "main")

	var es []ledger.Entry
	for i, name := range []string{"redesign", "fresh", "squashed", "never-seen", "feat", "feat/x", "remote-only", "ahead", "main", "-D", "main^", "a b", "$(touch pwned)"} {
		es = append(es, entry(fmt.Sprintf("L-%06d", i), branch(name)))
	}
	es = append(es, entry("L-sq0001", branch("squashed")))
	allTips := maps.Clone(tips)
	all := p.checker(allTips).CheckAll(t.Context(), es)
	for i, e := range es {
		oneTips := maps.Clone(tips)
		one := p.checker(oneTips).Check(t.Context(), e)
		if all[i] != one {
			t.Errorf("branch %q: CheckAll gave %+v, Check %+v", e.Until.Arg, all[i], one)
		}
		if allTips[e.ID] != oneTips[e.ID] {
			t.Errorf("branch %q: CheckAll kept the tip %q, Check %q", e.Until.Arg, allTips[e.ID], oneTips[e.ID])
		}
	}
	if all[0].Answer != until.Met || all[7].Answer != until.NotMet || all[8].Answer != until.NotMet || all[13].Answer != until.Unknown || !all[13].Ask {
		t.Errorf("CheckAll gave %+v", all)
	}
}

// TestCheckAllManyBranches: 300 merged branches all end in one check,
// since git is asked for them at once, not one by one.
func TestCheckAllManyBranches(t *testing.T) {
	p, es := manyBranches(t)
	// Seen before the merge, as a check at session start would.
	tips := map[string]string{}
	for i, r := range p.checker(tips).CheckAll(t.Context(), es) {
		if r.Answer != until.NotMet {
			t.Errorf("%s before the merge: %+v", es[i].Until.Arg, r)
		}
	}
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	for i, r := range p.checker(tips).CheckAll(t.Context(), es) {
		if r.Answer != until.Met {
			t.Errorf("%s: %+v", es[i].Until.Arg, r)
		}
	}
}

// manyBranches returns a project with 300 branches at redesign's commit,
// and a learning that ends when each is merged.
func manyBranches(t *testing.T) (*project, []ledger.Entry) {
	t.Helper()
	p := newProject(t)
	var b strings.Builder
	var es []ledger.Entry
	for i := range 300 {
		fmt.Fprintf(&b, "create refs/heads/feature-%03d refs/heads/redesign\n", i)
		es = append(es, entry(fmt.Sprintf("L-%06d", i), branch(fmt.Sprintf("feature-%03d", i))))
	}
	cmd := exec.CommandContext(t.Context(), "git", "update-ref", "--stdin")
	cmd.Dir, cmd.Env, cmd.Stdin = p.dir, p.env, strings.NewReader(b.String())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	return p, es
}

// TestGitBudget: once a check has spent the time it may give git, a
// condition that needs git cannot tell, and one that does not is still
// checked.
func TestGitBudget(t *testing.T) {
	p := newProject(t)
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	for _, all := range []bool{false, true} {
		c := p.checker(nil)
		until.ExpireGit(c)
		es := []ledger.Entry{
			entry("L-br0001", branch("redesign")),
			entry("L-t4g001", ledger.Until{Kind: ledger.UntilTag, Arg: "v*"}),
			entry("L-d4te01", ledger.Until{Kind: ledger.UntilDate, Date: ledger.Date{Year: 2026, Month: 1, Day: 1}}),
		}
		var got []until.Result
		if all {
			got = c.CheckAll(t.Context(), es)
		} else {
			for _, e := range es {
				got = append(got, c.Check(t.Context(), e))
			}
		}
		if got[0].Answer != until.Unknown || got[0].Ask || got[1].Answer != until.Unknown || got[2].Answer != until.Met {
			t.Errorf("CheckAll %v, with git's time spent: %+v", all, got)
		}
	}
}

// TestBranchWithoutCommitsOfItsOwn: a branch counts as merged only when a
// commit the plugin saw on it, outside the default branch, is in the
// default branch. A branch made from the default branch, with nothing of
// its own yet, is not merged when the default branch moves past it.
func TestBranchWithoutCommitsOfItsOwn(t *testing.T) {
	p := newProject(t)
	tips := map[string]string{}
	if r := check(t, p.checker(tips), branch("fresh")); r.Answer != until.NotMet || tips["L-abc123"] != "" {
		t.Fatalf("a branch at main's commit: %+v, tips %v", r, tips)
	}
	p.git("commit", "-q", "--allow-empty", "-m", "main moves on")
	for _, all := range []bool{false, true} {
		c := p.checker(tips)
		var r until.Result
		if all {
			r = c.CheckAll(t.Context(), []ledger.Entry{entry("L-abc123", branch("fresh"))})[0]
		} else {
			r = c.Check(t.Context(), entry("L-abc123", branch("fresh")))
		}
		if r.Answer != until.NotMet {
			t.Errorf("CheckAll %v: main moved past a branch with nothing of its own: %+v", all, r)
		}
	}
	// Deleted with nothing of its own seen: only the person can tell.
	p.git("branch", "-q", "-D", "fresh")
	if r := check(t, p.checker(tips), branch("fresh")); r.Answer != until.Unknown || !r.Ask {
		t.Errorf("deleted with nothing of its own: %+v", r)
	}

	// The local main is behind origin's, and the branch is made from it.
	q := newProject(t)
	q.git("switch", "-q", "-c", "ahead")
	q.git("commit", "-q", "--allow-empty", "-m", "fetched")
	q.git("update-ref", "refs/remotes/origin/main", "HEAD")
	q.git("symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	q.git("switch", "-q", "main")
	q.git("branch", "-q", "-D", "ahead")
	q.git("branch", "new-work")
	if r := q.checker(nil).CheckAll(t.Context(), []ledger.Entry{entry("L-abc123", branch("new-work"))})[0]; r.Answer != until.NotMet {
		t.Errorf("a new branch from a main behind origin's: %+v", r)
	}
}

// TestBranchMergedLater: commits the plugin did not see on the branch,
// merged with those it saw, and a fast-forward merge both count.
func TestBranchMergedLater(t *testing.T) {
	p := newProject(t)
	tips := map[string]string{}
	check(t, p.checker(tips), branch("redesign"))
	p.git("switch", "-q", "redesign")
	p.git("commit", "-q", "--allow-empty", "-m", "more, not seen")
	p.git("switch", "-q", "main")
	p.git("merge", "-q", "--no-ff", "-m", "merge", "redesign")
	for _, all := range []bool{false, true} {
		c := p.checker(maps.Clone(tips))
		var r until.Result
		if all {
			r = c.CheckAll(t.Context(), []ledger.Entry{entry("L-abc123", branch("redesign"))})[0]
		} else {
			r = c.Check(t.Context(), entry("L-abc123", branch("redesign")))
		}
		if r.Answer != until.Met {
			t.Errorf("CheckAll %v: merged with commits not seen: %+v", all, r)
		}
	}

	ff := newProject(t)
	tips = map[string]string{}
	check(t, ff.checker(tips), branch("redesign"))
	ff.git("merge", "-q", "--ff-only", "redesign")
	if r := ff.checker(tips).CheckAll(t.Context(), []ledger.Entry{entry("L-abc123", branch("redesign"))})[0]; r.Answer != until.Met {
		t.Errorf("a fast-forward merge: %+v", r)
	}
}

// TestOwnTip: the tip kept when a learning is recorded is the branch's
// only when it has a commit of its own.
// TestBranchRebased: a branch whose own commit the plugin saw, and that
// then points into the default branch at another commit, as after a
// squash and a reset, cannot be told merged, and Claude asks.
func TestBranchRebased(t *testing.T) {
	p := newProject(t)
	tips := map[string]string{}
	check(t, p.checker(tips), branch("redesign"))
	p.git("commit", "-q", "--allow-empty", "-m", "the redesign, squashed")
	p.git("branch", "-q", "-f", "redesign", "main")
	for _, all := range []bool{false, true} {
		c := p.checker(maps.Clone(tips))
		var r until.Result
		if all {
			r = c.CheckAll(t.Context(), []ledger.Entry{entry("L-abc123", branch("redesign"))})[0]
		} else {
			r = c.Check(t.Context(), entry("L-abc123", branch("redesign")))
		}
		if r.Answer != until.Unknown || !r.Ask || !strings.Contains(r.Why, "rebase") {
			t.Errorf("CheckAll %v: a branch moved into main at a commit not seen on it: %+v", all, r)
		}
	}
}

func TestOwnTip(t *testing.T) {
	p := newProject(t)
	for name, want := range map[string]bool{"redesign": true, "fresh": false, "main": false, "gone": false} {
		tip, err := until.OwnTip(t.Context(), p.dir, p.env, name)
		if err != nil || (tip != "") != want {
			t.Errorf("OwnTip(%q) = %q, %v; want a tip %v", name, tip, err, want)
		}
	}
	if tip, err := until.OwnTip(t.Context(), t.TempDir(), p.env, "redesign"); tip != "" || err == nil {
		t.Errorf("outside a repository: %q, %v", tip, err)
	}
}

// TestSlowGitIsCutOff: a git that takes longer than a check gives it is
// stopped, and its conditions cannot tell, well within the hook's second.
func TestSlowGitIsCutOff(t *testing.T) {
	p := newProject(t)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\nexec sleep 5\n"), 0o700); err != nil { //nolint:gosec // G306: a script the test runs
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	es := []ledger.Entry{
		entry("L-br0001", branch("redesign")),
		entry("L-t4g001", ledger.Until{Kind: ledger.UntilTag, Arg: "v*"}),
		entry("L-d4te01", ledger.Until{Kind: ledger.UntilDate, Date: ledger.Date{Year: 2026, Month: 1, Day: 1}}),
	}
	start := time.Now()
	got := until.New(p.dir, p.env, noon, nil).CheckAll(t.Context(), es)
	if d := time.Since(start); d > 700*time.Millisecond {
		t.Errorf("the check took %v with a git that hangs", d)
	}
	if got[0].Answer != until.Unknown || got[1].Answer != until.Unknown || got[2].Answer != until.Met {
		t.Errorf("with a git that hangs: %+v", got)
	}
	// One condition at a time, and the tip remember keeps.
	for _, e := range es[:2] {
		start := time.Now()
		r := until.New(p.dir, p.env, noon, nil).Check(t.Context(), e)
		if d := time.Since(start); d > 700*time.Millisecond {
			t.Errorf("%v took %v with a git that hangs", e.Until, d)
		}
		if r.Answer != until.Unknown || r.Why != "there was no time left to ask git in this check" {
			t.Errorf("%v with a git that hangs: %+v", e.Until, r)
		}
	}
	start = time.Now()
	tip, err := until.OwnTip(t.Context(), p.dir, p.env, "redesign")
	if d := time.Since(start); d > 700*time.Millisecond || tip != "" || err == nil {
		t.Errorf("OwnTip with a git that hangs: %q, %v, in %v", tip, err, d)
	}
}
