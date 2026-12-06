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
	"strings"
	"unicode/utf8"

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
)

// Excerpt returns the start of a failed command's error, as a session
// keeps it: on one line, each run of white space one space, cut to
// ExcerptMax bytes at a whole character, ending in "…" when cut.
func Excerpt(errText string) string { return oneLine(errText, ExcerptMax) }

// Command returns cmd as a session keeps it: on one line, each run of
// white space one space, cut to CommandMax bytes.
func Command(cmd string) string { return oneLine(cmd, CommandMax) }

func oneLine(s string, limit int) string {
	s = strings.Join(strings.Fields(strings.ToValidUTF8(s, "�")), " ")
	if len(s) <= limit {
		return s
	}
	const more = "…"
	cut := limit - len(more)
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + more
}

// OnlyProbes reports whether every simple command of cmd only reads, as
// grep, ls or test do. Such a command fails when what it looks for is not
// there, which says nothing about how the project works.
func OnlyProbes(cmd string) bool {
	n := 0
	for c := range shellcmd.Split(cmd) {
		if len(c.Args) == 0 {
			continue
		}
		if !protect.OnlyReads(c.Args[0].Text) {
			return false
		}
		n++
	}
	return n > 0
}

// Follows reports whether worked, a shell command that succeeded after
// failed failed, may be the way round it: another command, not one that
// only looks around, with a word in common, such as pnpm test after npm
// test, or make release after make deploy. The same command run again is
// a retry: the failure passed by itself, and taught nothing.
func Follows(failed, worked string) bool {
	failed, worked = Command(failed), Command(worked)
	if failed == "" || worked == "" || failed == worked || OnlyProbes(worked) {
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

// words returns the words of the simple commands of cmd that are known
// when it is written, each program by the last part of its path.
func words(cmd string) map[string]bool {
	out := map[string]bool{}
	for c := range shellcmd.Split(cmd) {
		for i, w := range c.Args {
			if w.Dynamic || w.Text == "" {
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

// Ask returns what Stop tells Claude about fs, failures each followed by
// a command that worked, or "" when there are none. It asks Claude to
// record a lesson if a failure shows how the project works, and to record
// nothing for a one-off.
func Ask(fs []state.Failure) string {
	if len(fs) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("Earlier in this session a shell command failed, and another worked after it:\n")
	for _, f := range fs {
		fmt.Fprintf(&b, "- %s failed", code(f.Command))
		if f.Excerpt != "" {
			fmt.Fprintf(&b, ": %s", f.Excerpt)
		}
		fmt.Fprintf(&b, ". Then %s worked.\n", code(f.Then))
	}
	b.WriteString("If a failure shows how this project works, such as a command that does not fit it and another that does, " +
		"record it now with the remember tool, one call each: kind lesson, applies_to commands with the command that failed, " +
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
