package until

import (
	"context"
	"errors"
	"io/fs"
	"math/rand/v2"
	"os"
	"slices"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// Answer is what a check can say of a condition.
type Answer int

// The answers.
const (
	NotMet Answer = iota
	Met
	Unknown // the program cannot tell
)

func (a Answer) String() string {
	return [...]string{"not met", "met", "cannot tell"}[a]
}

// Result is what a check found for one condition.
type Result struct {
	Answer Answer
	// Why is, for Met, the reason the learning ends, as the ledger writes
	// it; for Unknown, why the program cannot tell.
	Why string
	// Ask is set, with Unknown, when the person can tell what the program
	// cannot, as for a branch that is gone: Claude should ask them.
	Ask bool
}

// gitBudget is how long one Checker may spend on git. Past it, a
// condition that needs git answers Unknown, and is checked the next time.
// It leaves most of a hook's second to the rest of the hook, on a machine
// several times slower than the one it was measured on.
const gitBudget = 250 * time.Millisecond

// tipBudget is how long OwnTip may spend on git. It runs for a call of
// remember, not in a hook, so it may wait longer than a check, but a git
// that hangs still cannot hold the call up.
const tipBudget = time.Second

// Checker checks the end conditions of one project's learnings, against
// the clock, the project's files and its git repository. It never runs
// anything a learning holds: a branch, tag or path is only ever an
// argument to git, or a name inside the project's root.
type Checker struct {
	project string
	environ []string
	now     time.Time
	// tips holds, by learning id, the commit the branch of its condition
	// was last seen at, so that a branch merged and then deleted can still
	// be told merged. Check keeps it up to date.
	tips map[string]string

	budget   time.Duration // how long it may spend on git: gitBudget
	started  time.Time
	defaults []string // commit ids of the default branch, local and remote
	gitErr   error    // why git cannot answer, once known
	asked    bool     // defaults has been asked for

	// refs holds, once CheckAll has asked git for the branches of its
	// conditions, the commit each of their refs is at, local and on
	// origin; nil before. merged holds, by ref, the commits of the
	// default branch that ref is merged into.
	refs   map[string]string
	merged map[string][]string
}

// New returns a Checker for the project in the folder project, with git's
// environment environ, whose clock reads now. tips holds the branch tips
// seen before; Check adds to it and changes it. A nil tips keeps none.
func New(project string, environ []string, now time.Time, tips map[string]string) *Checker {
	if tips == nil {
		tips = map[string]string{}
	}
	return &Checker{project: project, environ: environ, now: now, tips: tips, budget: gitBudget}
}

// SetBudget gives c the time d for git, in place of the quarter second it
// has by default. Tests give it more, so that what a check answers does
// not depend on how busy the machine is.
func (c *Checker) SetBudget(d time.Duration) {
	c.budget = d
}

// CheckAll returns whether the end condition of each of es is met, as
// Check does, in the order of es. It asks git for the branches of all
// their conditions at once, so that their number costs no more calls.
// The rest are checked in a random order: past the time git is given,
// those left answer that they cannot tell, and over a few checks each
// gets its turn.
func (c *Checker) CheckAll(ctx context.Context, es []ledger.Entry) []Result {
	ctx, cancel := c.gitContext(ctx)
	defer cancel()
	c.prepare(ctx, es)
	results := make([]Result, len(es))
	for _, i := range rand.Perm(len(es)) { //nolint:gosec // G404: an order to check in, not a secret
		results[i] = c.Check(ctx, es[i])
	}
	return results
}

// prepare asks git, in a few calls, where the branches of the conditions
// of es are, and which of them are merged into the default branch. When
// git cannot tell, it leaves refs nil, and each branch is asked for
// alone.
func (c *Checker) prepare(ctx context.Context, es []ledger.Entry) {
	var names []string
	for _, e := range es {
		if e.Until.Kind == ledger.UntilMerged {
			names = append(names, "refs/heads/"+e.Until.Arg, "refs/remotes/origin/"+e.Until.Arg)
		}
	}
	if len(names) == 0 || c.gitAllowed() != nil {
		return
	}
	defaults, err := c.defaultBranch(ctx)
	if err != nil || len(defaults) == 0 {
		return
	}
	refs, err := gitx.Refs(ctx, c.project, c.environ, "", names)
	if err != nil {
		return
	}
	merged := map[string][]string{}
	for _, d := range defaults {
		in, err := gitx.Refs(ctx, c.project, c.environ, d, names)
		if err != nil {
			return
		}
		for ref := range in {
			merged[ref] = append(merged[ref], d)
		}
	}
	c.refs, c.merged = refs, merged
}

// fromRefs returns where the branch name is, as prepare found it: its
// tip, and whether the tip is in the default branch. found is false for a
// branch prepare did not find, and ok false when prepare did not look.
func (c *Checker) fromRefs(name string) (tip string, merged, found, ok bool) {
	if c.refs == nil {
		return "", false, false, false
	}
	for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
		if tip, found := c.refs[ref]; found {
			return tip, len(c.merged[ref]) > 0, true, true
		}
	}
	return "", false, false, true
}

// Check returns whether the end condition of e is met. A learning with no
// condition, or one only a person can confirm, is never met.
func (c *Checker) Check(ctx context.Context, e ledger.Entry) Result {
	u := e.Until
	if u.Kind == ledger.UntilMerged || u.Kind == ledger.UntilTag {
		var cancel context.CancelFunc
		ctx, cancel = c.gitContext(ctx)
		defer cancel()
	}
	switch u.Kind {
	case ledger.UntilDate:
		// The day is the clock's own, in its own time zone, as the store
		// dates every change.
		if today := ledger.DateOf(c.now); !before(today, u.Date) {
			return Result{Answer: Met, Why: "its end date " + u.Date.String() + " came"}
		}
	case ledger.UntilMerged:
		return c.branch(ctx, e.ID, u.Arg)
	case ledger.UntilTag:
		if err := c.gitAllowed(); err != nil {
			return Result{Answer: Unknown, Why: err.Error()}
		}
		ok, err := gitx.HasTag(ctx, c.project, c.environ, u.Arg)
		switch {
		case err != nil:
			return unknown(ctx, "git cannot list the tags here")
		case ok:
			return Result{Answer: Met, Why: u.String()}
		}
	case ledger.UntilExists, ledger.UntilGone:
		return c.path(u)
	}
	return Result{Answer: NotMet}
}

// before reports whether the day a comes before the day b.
func before(a, b ledger.Date) bool {
	return a.Year < b.Year || a.Year == b.Year && (a.Month < b.Month || a.Month == b.Month && a.Day < b.Day)
}

// path checks a path condition inside the project's root. A path that
// leads out of it, by .., by being absolute or through a link, cannot be
// checked.
func (c *Checker) path(u ledger.Until) Result {
	root, err := os.OpenRoot(c.project)
	if err != nil {
		return Result{Answer: Unknown, Why: "the project folder cannot be read"}
	}
	defer root.Close()
	_, err = root.Stat(u.Arg)
	var exists bool
	switch {
	case err == nil:
		exists = true
	case errors.Is(err, fs.ErrNotExist):
	default:
		return Result{Answer: Unknown, Why: "the path `" + u.Arg + "` cannot be checked inside the project"}
	}
	if exists == (u.Kind == ledger.UntilExists) {
		return Result{Answer: Met, Why: u.String()}
	}
	return Result{Answer: NotMet}
}

// errNoTime is why a condition that needs git cannot tell once the time
// given to git is spent.
var errNoTime = errors.New("there was no time left to ask git in this check")

// gitAllowed returns why git cannot be asked now, or nil.
func (c *Checker) gitAllowed() error {
	if c.started.IsZero() {
		c.started = time.Now()
	}
	if time.Since(c.started) > c.budget {
		return errNoTime
	}
	return nil
}

// gitContext returns ctx, done when the time given to git is spent, so
// that a git call that takes longer is stopped.
func (c *Checker) gitContext(ctx context.Context) (context.Context, context.CancelFunc) {
	_ = c.gitAllowed() // starts the clock
	return context.WithDeadline(ctx, c.started.Add(c.budget))
}

// unknown is the Result for a condition git could not answer: why, or
// errNoTime when git's time ran out in ctx.
func unknown(ctx context.Context, why string) Result {
	if ctx.Err() != nil {
		why = errNoTime.Error()
	}
	return Result{Answer: Unknown, Why: why}
}

// branch checks whether the branch name is merged into the default
// branch. It is when a commit the plugin saw on the branch, outside the
// default branch's history, is now in it, locally or on the remote
// origin. tips keeps, for each learning, the last such commit, so that a
// branch merged and then deleted can still be told merged. A branch made
// from the default branch, with no commit of its own yet, is not merged
// when the default branch moves past it.
func (c *Checker) branch(ctx context.Context, id, name string) Result {
	cond := "branch `" + name + "` is merged"
	tip, merged, found, prepared := c.fromRefs(name)
	if !prepared {
		var r Result
		if tip, merged, r = c.locate(ctx, name); r.Answer == Unknown {
			return r
		}
		found = tip != ""
	}
	kept := c.tips[id]
	switch {
	case found && !merged:
		c.tips[id] = tip // its own work, not merged yet
		return Result{Answer: NotMet}
	case found && kept == "":
		return Result{Answer: NotMet} // nothing of its own seen yet
	case found && kept == tip:
		return Result{Answer: Met, Why: cond}
	case kept == "":
		return Result{Answer: Unknown, Ask: true,
			Why: "the branch `" + name + "` is not in this repository, and the plugin never saw a commit of its own on it, so it cannot tell whether it was merged"}
	}
	// The branch is gone, or now points into the default branch at a
	// commit the plugin did not see on it: is the one it saw merged?
	in, r := c.inDefault(ctx, kept)
	switch {
	case r.Answer == Unknown:
		return r
	case in:
		return Result{Answer: Met, Why: cond}
	case !found:
		return Result{Answer: Unknown, Ask: true,
			Why: "the branch `" + name + "` is gone, and its last commit is not in the default branch, as after a squash merge, so the plugin cannot tell whether it was merged"}
	}
	return Result{Answer: Unknown, Ask: true,
		Why: "the branch `" + name + "` now points into the default branch, but not at a commit the plugin saw on it, as after a rebase, so it cannot tell whether it was merged"}
}

// locate returns the tip of the branch name, "" when it is gone, and
// whether the tip is in the default branch, asking git for this branch
// alone. When git cannot tell, it returns a Result that says why.
func (c *Checker) locate(ctx context.Context, name string) (tip string, merged bool, r Result) {
	if err := c.gitAllowed(); err != nil {
		return "", false, Result{Answer: Unknown, Why: err.Error()}
	}
	tip, err := c.tip(ctx, name)
	if err != nil {
		return "", false, unknown(ctx, "git cannot read the branch `"+name+"`")
	}
	if tip == "" {
		// Gone: the default branch must still be known for the kept tip.
		_, r := c.inDefault(ctx, "")
		return "", false, r
	}
	merged, r = c.inDefault(ctx, tip)
	return tip, merged, r
}

// inDefault reports whether the commit id is in the history of the
// default branch, local or on origin. With id "", it only checks that the
// default branch is known. When git cannot tell, the Result says why.
func (c *Checker) inDefault(ctx context.Context, id string) (bool, Result) {
	if err := c.gitAllowed(); err != nil {
		return false, Result{Answer: Unknown, Why: err.Error()}
	}
	defaults, err := c.defaultBranch(ctx)
	if err != nil {
		return false, unknown(ctx, "the project is not in a git repository the plugin can read")
	}
	if len(defaults) == 0 {
		return false, Result{Answer: Unknown, Why: "the repository has no default branch the plugin knows: no origin/HEAD, main or master"}
	}
	if id == "" {
		return false, Result{}
	}
	for _, d := range defaults {
		in, err := gitx.IsAncestor(ctx, c.project, c.environ, id, d)
		if err != nil {
			return false, unknown(ctx, "git cannot compare a commit with the default branch")
		}
		if in {
			return true, Result{}
		}
	}
	return false, Result{}
}

// tip returns the commit of the branch name, locally or on the remote
// origin, or "" when neither has it.
func (c *Checker) tip(ctx context.Context, name string) (string, error) {
	return tip(ctx, c.project, c.environ, name)
}

// OwnTip returns the commit the branch name is at in the git repository
// of the folder project, when the branch has a commit of its own, outside
// the default branch's history; else "". It is the commit a check keeps,
// for a learning recorded now. environ is git's environment. It gives
// git tipBudget.
func OwnTip(ctx context.Context, project string, environ []string, name string) (string, error) {
	c := New(project, environ, time.Now(), nil)
	c.budget = tipBudget
	ctx, cancel := c.gitContext(ctx)
	defer cancel()
	t, merged, r := c.locate(ctx, name)
	if r.Answer == Unknown {
		return "", errors.New(r.Why)
	}
	if merged {
		return "", nil
	}
	return t, nil
}

// tip returns the commit the branch name is at in the git repository of
// the folder project, locally or else on the remote origin, or "" when
// neither has it. environ is git's environment.
func tip(ctx context.Context, project string, environ []string, name string) (string, error) {
	for _, ref := range []string{"refs/heads/" + name, "refs/remotes/origin/" + name} {
		id, err := gitx.Commit(ctx, project, environ, ref)
		if err == nil {
			return id, nil
		}
		if !errors.Is(err, gitx.ErrNoRef) {
			return "", err
		}
	}
	return "", nil
}

// defaultBranch returns the commit ids of the default branch: the one
// origin/HEAD names, and the local main, or else master.
func (c *Checker) defaultBranch(ctx context.Context) ([]string, error) {
	if c.asked {
		return c.defaults, c.gitErr
	}
	c.asked = true
	var ids []string
	remote, err := gitx.SymbolicRef(ctx, c.project, c.environ, "refs/remotes/origin/HEAD")
	switch {
	case err == nil:
		if id, err := gitx.Commit(ctx, c.project, c.environ, remote); err == nil {
			ids = append(ids, id)
		}
	case !errors.Is(err, gitx.ErrNoRef):
		c.gitErr = err
		return nil, err
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/master"} {
		id, err := gitx.Commit(ctx, c.project, c.environ, ref)
		if err == nil {
			ids = append(ids, id)
			break
		}
		if !errors.Is(err, gitx.ErrNoRef) {
			c.gitErr = err
			return nil, err
		}
	}
	slices.Sort(ids)
	c.defaults = slices.Compact(ids)
	return c.defaults, nil
}
