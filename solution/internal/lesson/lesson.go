// Package lesson turns a failed command, and what worked after it, into a
// question for Claude: docs/technical-spec.md, "Learning from failures".
// A session keeps its failed shell commands; a later command that worked
// and looks like the way round one is paired with it; at Stop, Claude is
// asked once whether the pair shows how the project works, and records a
// lesson scoped to the failed command if it does.
package lesson

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"

	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

const (
	// ExcerptMax is the most bytes of a failed command's error a session
	// keeps: enough for the line that says why.
	ExcerptMax = 300
	// CommandMax is the most bytes of a command a session keeps.
	CommandMax = 500
	// Kept is how many failures a session keeps; past it, the oldest go.
	Kept = 10
	// WorkedKept is how many commands that worked after a failure it
	// keeps; past it, the oldest go, since the way round a failure tends
	// to come after the commands that set it up.
	WorkedKept = 3
)

// more ends a text that was cut.
const more = " …"

// Exited reports whether errText, the error of a failed shell command,
// says the command ran and exited with a code other than 0. A command
// that a hook or the person refused, or that timed out, did not.
func Exited(errText string) bool { return strings.HasPrefix(errText, "Exit code ") }

// Excerpt returns the start of a failed command's error, as a session
// keeps it: on one line, each run of white space one space, and cut to
// ExcerptMax bytes before the word that crosses it, ending in " …".
// Only whole words are kept, so a secret is either kept whole, where the
// secret check sees it, or not at all.
func Excerpt(errText string) string { return oneLine(errText, ExcerptMax) }

// Command returns cmd as a session keeps it: on one line, each run of
// white space one space, cut to CommandMax bytes as Excerpt cuts.
func Command(cmd string) string { return oneLine(cmd, CommandMax) }

// oneLine returns s on one line, cut to limit bytes before the word that
// crosses it, or "" when not even its first word fits.
func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "\uFFFD")), " ")
	if len(s) <= limit {
		return s
	}
	cut := strings.LastIndexByte(s[:limit-len(more)+1], ' ')
	if cut < 0 {
		return ""
	}
	return s[:cut] + more
}

// OnlyProbes reports whether every simple command of cmd only looks
// around, as grep, ls, test, cd or git status do. Such a command fails
// when what it looks for is not there, which says nothing about how the
// project works.
func OnlyProbes(cmd string) bool {
	n := 0
	for c := range shellcmd.Split(cmd) {
		if len(c.Args) == 0 {
			continue
		}
		if !probe(c) {
			return false
		}
		n++
	}
	return n > 0
}

// probe reports whether c only looks around.
func probe(c shellcmd.Command) bool {
	if c.Args[0].Dynamic {
		return false
	}
	if protect.OnlyReads(c.Args[0].Text) {
		return true
	}
	return path.Base(c.Args[0].Text) == "git" && gitReads[gitSubcommand(c.Args[1:])]
}

// gitReads are the git subcommands that only read.
var gitReads = map[string]bool{
	"status": true, "log": true, "diff": true, "show": true, "blame": true, "describe": true,
	"rev-parse": true, "ls-files": true, "shortlog": true, "grep": true,
}

// gitSubcommand returns the subcommand of git given args, the words after
// git, or "".
func gitSubcommand(args []shellcmd.Word) string {
	for i := 0; i < len(args); i++ {
		switch t := args[i].Text; {
		case t == "-C" || t == "-c":
			i++ // the option's value
		case !strings.HasPrefix(t, "-"):
			return t
		}
	}
	return ""
}

// Follows reports whether worked, a shell command that succeeded after
// failed failed, may be the way round it: another command, not one that
// only looks around, with a word in common, such as pnpm test after npm
// test, or make release after make deploy. Only the simple commands that
// do more than look around count, and no option does. The same command
// run again is a retry: the failure passed by itself, and taught nothing.
func Follows(failed, worked string) bool {
	failed, worked = Command(failed), Command(worked)
	if failed == "" || worked == "" || failed == worked {
		return false
	}
	have := words(failed)
	for w := range words(worked) {
		if have[w] {
			return true
		}
	}
	return false
}

// words returns the words of the simple commands of cmd that do more
// than look around, each known when cmd is written and not an option,
// each program by the last part of its path.
func words(cmd string) map[string]bool {
	out := map[string]bool{}
	for c := range shellcmd.Split(cmd) {
		if len(c.Args) == 0 || probe(c) {
			continue
		}
		for i, w := range c.Args {
			if w.Dynamic || w.Text == "" || strings.HasPrefix(w.Text, "-") {
				continue
			}
			if i == 0 {
				out[path.Base(w.Text)] = true
			} else {
				out[w.Text] = true
			}
		}
	}
	return out
}

// Worked returns then, the commands that worked after a failure, with
// cmd last, once, and at most WorkedKept of them.
func Worked(then []string, cmd string) []string {
	then = append(slices.DeleteFunc(slices.Clone(then), func(t string) bool { return t == cmd }), cmd)
	return then[max(0, len(then)-WorkedKept):]
}

// Scopes returns the commands a lesson about cmd applies to: each simple
// command of cmd that does more than look around, by its words up to the
// first one known only when it runs or with white space in it, its
// program by the last part of its path. For cd app && npm test it is npm test: a pattern is matched
// against one simple command at a time, so the whole line would match
// nothing.
func Scopes(cmd string) []string {
	var out []string
	for c := range shellcmd.Split(cmd) {
		if len(c.Args) == 0 || probe(c) {
			continue
		}
		var ws []string
		for i, w := range c.Args {
			if w.Dynamic || w.Text == "" || strings.ContainsFunc(w.Text, unicode.IsSpace) {
				break
			}
			if i == 0 {
				ws = append(ws, path.Base(w.Text))
			} else {
				ws = append(ws, w.Text)
			}
		}
		if p := strings.Join(ws, " "); p != "" && !slices.Contains(out, p) {
			out = append(out, p)
		}
	}
	return out
}

// Ask returns what Stop tells Claude about fs, failures each followed by
// commands that worked, or "" when there are none. It asks Claude to
// record a lesson if a failure shows how the project works, and to record
// nothing for a one-off.
func Ask(fs []state.Failure) string {
	if len(fs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Earlier in this session a shell command failed, and others worked after it:\n")
	for _, f := range fs {
		fmt.Fprintf(&b, "- %s failed", code(f.Command))
		if f.Excerpt != "" {
			fmt.Fprintf(&b, ": %s", f.Excerpt)
		}
		b.WriteString(". Then ")
		for i, t := range f.Then {
			if i > 0 {
				b.WriteString(", then ")
			}
			b.WriteString(code(t))
		}
		b.WriteString(" worked.")
		if scopes := Scopes(f.Command); len(scopes) > 0 {
			b.WriteString(" A lesson about it applies to commands ")
			for i, sc := range scopes {
				if i > 0 {
					b.WriteString(", ")
				}
				b.WriteString(code(sc))
			}
			b.WriteString(".")
		}
		b.WriteString("\n")
	}
	b.WriteString("If a failure shows how this project works, such as a command that does not fit it and another that does, " +
		"record it now with the remember tool, one call each: kind lesson, applies_to commands with the commands named for it, " +
		"each its own item and cut to the words that matter, " +
		"a statement that names the command that fails and the one to use instead, and why, from the error. Then say so in one line. " +
		"If it was a one-off, such as a network timeout, a typo, or a file that was missing until you made it, " +
		"record nothing and finish without mentioning this check.")
	return b.String()
}

// code returns s as Markdown inline code, with a fence longer than any
// run of backticks in it.
func code(s string) string {
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if strings.HasPrefix(s, "`") || strings.HasSuffix(s, "`") {
		return fence + " " + s + " " + fence
	}
	return fence + s + fence
}
