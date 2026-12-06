package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// Commands are the commands Run carries out, with their arguments and
// what each does, as the program's usage lists them.
const Commands = `  list                 list the learnings of LEARNINGS.md
  show <id>            show one learning, as the ledger writes it
  end <id> <reason>    end a learning, a blocked one too, for the reason given
  unblock <id>         lift the block of a learning's guard: back to remind
  doctor               check the ledger, the instruction files, git and the state folder
`

// Is reports whether name is one of the commands Run carries out.
func Is(name string) bool {
	return slices.Contains([]string{"list", "show", "end", "unblock", "doctor"}, name)
}

// Run carries out the person's command args[0] with its arguments, for
// the project that holds the folder dir, and returns the exit code: 0
// when it worked, 1 when it failed, 2 when it was called wrongly. environ,
// as NAME=value, is the environment git and the secret check take values
// from. It writes plain text: what it did to stdout, what went wrong to
// stderr.
func Run(ctx context.Context, args []string, dir string, environ []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || !Is(args[0]) {
		name := ""
		if len(args) > 0 {
			name = args[0]
		}
		fmt.Fprintf(stderr, "continual-learning: unknown command %q\n", name)
		return 2
	}
	c := &command{ctx: ctx, project: Project(ctx, dir, environ), environ: environ, stdout: stdout, stderr: stderr}
	command, rest := args[0], args[1:]
	want := map[string]int{"list": 0, "doctor": 0, "show": 1, "unblock": 1}
	if n, fixed := want[command]; fixed && len(rest) != n {
		return c.usage("%s takes %s", command, map[int]string{0: "no arguments", 1: "one argument: the id of a learning"}[n])
	}
	switch command {
	case "list":
		return c.list()
	case "show":
		return c.show(rest[0])
	case "end":
		switch len(rest) {
		case 0:
			return c.usage("end takes the id of a learning and the reason it ended")
		case 1:
			return c.usage("end needs a reason after the id, such as: end %s the client signed off", rest[0])
		}
		return c.end(rest[0], strings.Join(rest[1:], " "))
	case "unblock":
		return c.unblock(rest[0])
	}
	return c.doctor()
}

// Project returns the root folder of the project that holds dir: the
// nearest folder at or above dir with a LEARNINGS.md, or else the top of
// its git repository, or else dir itself.
func Project(ctx context.Context, dir string, environ []string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Lstat(filepath.Join(d, ledger.File)); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			break
		}
	}
	if top, err := gitx.TopLevel(ctx, dir, environ); err == nil && top != "" {
		return top
	}
	return dir
}

// command is one run of a command.
type command struct {
	ctx            context.Context
	project        string
	environ        []string
	stdout, stderr io.Writer
}

func (c *command) usage(format string, args ...any) int {
	fmt.Fprintf(c.stderr, "continual-learning: "+format+"\n", args...)
	return 2
}

func (c *command) fail(err error) int {
	fmt.Fprintf(c.stderr, "continual-learning: %v\n", err)
	return 1
}

func (c *command) print(format string, args ...any) int {
	if _, err := fmt.Fprintf(c.stdout, format, args...); err != nil {
		return c.fail(err)
	}
	return 0
}

func (c *command) store() *ledger.Store { return ledger.NewStore(c.project, c.environ) }

func (c *command) folder() *state.Folder { return state.NewFolder(c.project, c.environ, nil) }

// read returns the project's ledger, or nil with no error when it has
// none.
func (c *command) read() (*ledger.Ledger, error) {
	if _, err := os.Lstat(filepath.Join(c.project, ledger.File)); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	return c.store().Read()
}

func (c *command) list() int {
	l, err := c.read()
	if err != nil {
		return c.fail(err)
	}
	if l == nil {
		return c.print("There is no LEARNINGS.md in %s.\n", c.project)
	}
	st, _ := c.folder().State(c.ctx)
	var active, ended []ledger.Entry
	for _, e := range l.Entries {
		if e.Ended.IsZero() {
			active = append(active, e)
		} else {
			ended = append(ended, e)
		}
	}
	var b strings.Builder
	fmt.Fprintf(&b, "LEARNINGS.md in %s: %d active, %d ended.\n", c.project, len(active), len(ended))
	for _, group := range []struct {
		title string
		es    []ledger.Entry
	}{{"Active", active}, {"Ended", ended}} {
		if len(group.es) == 0 {
			continue
		}
		fmt.Fprintf(&b, "\n%s:\n", group.title)
		for _, e := range group.es {
			fmt.Fprintf(&b, "  %s  %-8s  %s\n", e.ID, e.Kind, e.Statement)
			var notes []string
			if e.AppliesTo.Kind != ledger.Everywhere {
				notes = append(notes, "applies to "+e.AppliesTo.String())
			}
			if e.Until.Kind != ledger.UntilNone {
				notes = append(notes, "until "+e.Until.String())
			}
			if e.Guard.Mode != ledger.NoGuard {
				notes = append(notes, "guard: "+e.Guard.String()+", "+breaches(st.Breaches[e.ID]))
			}
			if !e.Ended.IsZero() {
				notes = append(notes, "ended "+e.Ended.String())
			}
			if len(notes) > 0 {
				fmt.Fprintf(&b, "  %s  %-8s  %s\n", strings.Repeat(" ", len(e.ID)), "", strings.Join(notes, "; "))
			}
		}
	}
	return c.print("%s", b.String())
}

func breaches(n int) string {
	if n == 1 {
		return "1 breach"
	}
	return fmt.Sprintf("%d breaches", n)
}

func (c *command) show(id string) int {
	l, err := c.read()
	if err != nil {
		return c.fail(err)
	}
	if l != nil {
		for _, e := range l.Entries {
			if e.ID == id {
				st, _ := c.folder().State(c.ctx)
				return c.print("%s\nBreaches: %d\nDeliveries: %d\n", e.Markdown(), st.Breaches[id], st.Deliveries[id])
			}
		}
	}
	return c.fail(fmt.Errorf("%w: %q", ledger.ErrUnknownID, id))
}

func (c *command) end(id, reason string) int {
	if err := c.store().End(c.ctx, id, reason); err != nil {
		return c.fail(err)
	}
	return c.print("Ended %s: %s\n", id, reason)
}

// unblock lifts the block of the learning id, resets its breach count,
// and lets every session be reminded of it afresh.
func (c *command) unblock(id string) int {
	if err := c.store().Unblock(c.ctx, id); err != nil {
		return c.fail(err)
	}
	f := c.folder()
	errs := []error{f.UpdateState(c.ctx, func(s *state.State) { delete(s.Breaches, id) })}
	sessions, err := f.Sessions()
	errs = append(errs, err)
	for _, session := range sessions {
		errs = append(errs, f.UpdateSession(c.ctx, session, func(s *state.Session) {
			s.Reminded = slices.DeleteFunc(s.Reminded, func(r string) bool { return r == id })
		}))
	}
	if err := errors.Join(errs...); err != nil {
		fmt.Fprintf(c.stderr, "continual-learning: the block is lifted, but the local state could not all be reset: %v\n", err)
	}
	return c.print("Unblocked %s: its guard is back to remind. The next matching call in each session is stopped once with the rule.\n", id)
}

// executable returns the path of the running program.
func executable() string {
	self, err := os.Executable()
	if err != nil {
		return "(its path is unknown)"
	}
	return self
}

// doctor reports whether the program, git, the ledger, the instruction
// files and the state folder are in order. It fails when one of them
// keeps the plugin from working; references to what is gone are notes.
func (c *command) doctor() int {
	var b strings.Builder
	failed := false
	report := func(ok bool, format string, args ...any) {
		mark := "ok  "
		if !ok {
			mark, failed = "FAIL", true
		}
		fmt.Fprintf(&b, "%s  %s\n", mark, fmt.Sprintf(format, args...))
	}
	note := func(format string, args ...any) { fmt.Fprintf(&b, "note  %s\n", fmt.Sprintf(format, args...)) }

	report(true, "continual-learning %s, at %s", solution.Version(), executable())

	git, err := exec.LookPath("git")
	if err == nil {
		report(true, "git, at %s", git)
	} else {
		report(false, "git is not on the PATH: end conditions on branches and tags cannot be checked, and learnings are recorded by no one")
	}
	report(true, "project: %s", c.project)

	l, err := c.read()
	unreadable, partial := errors.AsType[ledger.ParseErrors](err)
	switch {
	case err != nil && !partial:
		report(false, "LEARNINGS.md cannot be read: %v", err)
	case partial:
		report(false, "LEARNINGS.md has lines the program cannot read, so it changes nothing until they are fixed:")
		for _, pe := range unreadable {
			fmt.Fprintf(&b, "      %v\n", pe)
		}
	case l == nil:
		report(true, "there is no LEARNINGS.md yet; the first learning recorded makes it")
	default:
		n := 0
		for _, e := range l.Entries {
			if e.Ended.IsZero() {
				n++
			}
		}
		report(true, "LEARNINGS.md: %d active, %d ended", n, len(l.Entries)-n)
	}

	if _, err := c.folder().State(c.ctx); err != nil {
		report(false, "the state folder, %s: %v", state.Dir, err)
	} else {
		report(true, "the state folder, %s", state.Dir)
	}

	if p, err := stale.Open(c.project); err == nil {
		if l != nil {
			for _, e := range l.Entries {
				if !e.Ended.IsZero() {
					continue
				}
				for _, ref := range e.Refs {
					if why, gone := p.Check(ref); gone {
						note("%s refers to what is gone: %s", e.ID, why)
					}
				}
			}
		}
		for _, f := range p.Instructions() {
			note("%s line %d: %s", f.File, f.Line, f.Why)
		}
		_ = p.Close()
	}

	if _, err := io.WriteString(c.stdout, b.String()); err != nil {
		return c.fail(err)
	}
	if failed {
		return 1
	}
	return 0
}
