// Package brief writes what the session-start hook tells Claude: what the
// ledger is and how to use the plugin's tools, the active learnings that
// apply everywhere, and notices about the ledger.
package brief

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// MaxRunes is the most characters a brief holds: under the 10,000 that
// Claude Code takes in a hook's context, as docs/technical-spec.md's table
// of platform facts records.
const MaxRunes = 9000

// MaxLine is the most characters a line of the brief holds, so that no
// learning or notice crowds out the rest.
const MaxLine = 500

// How many characters of each part of a learning a line keeps.
const (
	maxStatement = 280
	maxWhy       = 120
	maxUntil     = 60
)

// maxNotices is how many notices a brief lists, and maxParseErrors how
// many lines that cannot be read are among them; the rest are counted.
const (
	maxNotices     = 10
	maxParseErrors = 5
)

// Input is what a brief is written from.
type Input struct {
	// Ledger is what LEARNINGS.md holds: an empty ledger when there is no
	// file, and nil when it cannot be read.
	Ledger *ledger.Ledger
	// ParseErrors are the lines of LEARNINGS.md the parser cannot read.
	ParseErrors ledger.ParseErrors
	// ReadError says why LEARNINGS.md cannot be read at all, or is "".
	ReadError string
	// Notices are further lines for Claude, such as why new learnings
	// are recorded by "unknown".
	Notices []string
}

// intro says what the ledger is and when to call each tool.
const intro = `This project keeps its decisions, rules and lessons in LEARNINGS.md, through the tools of the Claude Continual Learning plugin. Change the file only through them:
- remember: when the person states a decision, a rule, a preference or a correction meant to hold beyond the task at hand, record it at once, in one call, with who said it and why, then mention it in one line. Not for one-off requests or questions. Never put a secret or an email address in it.
- recall: before answering why the project does something, and before going against something that looks deliberate. It finds every learning, scoped and ended ones included.
- end: when a learning's condition is met, or the person says it no longer applies.
- guard: when the person says a rule keeps being broken.
- audit: to check the instruction files and the ledger for stale references, duplicates, length and learnings that never come up.`

// SessionStart returns the brief for the start of a session, after a
// /clear and after compaction. It holds at most MaxRunes characters and
// lines of at most MaxLine. When not every learning that applies
// everywhere fits, it ends with how many were left out and how to find
// them.
func SessionStart(in Input) string {
	var b strings.Builder
	b.WriteString(intro)

	var notices []string
	if in.ReadError != "" {
		notices = append(notices, "LEARNINGS.md cannot be read, so no learning is listed here: "+strings.TrimPrefix(in.ReadError, "ledger: "))
	}
	switch n := len(in.ParseErrors); {
	case in.ParseErrors.Whole():
		notices = append(notices, "LEARNINGS.md cannot be read, so no learning is listed here: "+in.ParseErrors[0].Msg)
	case n > 0:
		notices = append(notices, fmt.Sprintf("LEARNINGS.md has %s the plugin cannot read. Each learning with such a line is left out, "+
			"and the plugin changes nothing in the file until the lines are fixed by hand, so tell the person:", count(n, "line")))
		for _, e := range in.ParseErrors[:min(n, maxParseErrors)] {
			notices = append(notices, e.Error())
		}
		if more := n - maxParseErrors; more > 0 {
			notices = append(notices, fmt.Sprintf("Not listed here: %s that cannot be read.", count(more, "more line")))
		}
	}
	notices = append(notices, in.Notices...)
	if len(notices) > 0 {
		b.WriteString("\n\nNotices:")
		for _, n := range notices[:min(len(notices), maxNotices)] {
			b.WriteString("\n" + line("- "+n))
		}
		if more := len(notices) - maxNotices; more > 0 {
			fmt.Fprintf(&b, "\n- %d more notices are not listed here.", more)
		}
	}

	// A learning that lives in an instruction file reaches Claude through
	// Claude Code, and only that way.
	var everywhere []ledger.Entry
	housed := 0
	if in.Ledger != nil {
		for _, e := range in.Ledger.Entries {
			switch {
			case !e.Ended.IsZero():
			case !e.LivesIn.IsZero():
				housed++
			case e.AppliesTo.Kind == ledger.Everywhere:
				everywhere = append(everywhere, e)
			}
		}
	}
	if housed > 0 {
		fmt.Fprintf(&b, "\n\n%s of LEARNINGS.md %s in the instruction files, which Claude Code loads, and %s not listed here.",
			count(housed, "learning"), verb(housed, "lives", "live"), verb(housed, "is", "are"))
	}
	if len(everywhere) == 0 {
		return b.String()
	}

	// The last line is at most this long; every learning that fits before
	// it is listed.
	const lastLine = 160
	fmt.Fprintf(&b, "\n\nLearnings that apply everywhere (%d):", len(everywhere))
	used := utf8.RuneCountInString(b.String())
	shown := 0
	for _, e := range everywhere {
		l := "\n" + describe(e)
		n := utf8.RuneCountInString(l)
		if used+n+lastLine > MaxRunes {
			break
		}
		b.WriteString(l)
		used += n
		shown++
	}
	if more := len(everywhere) - shown; more > 0 {
		fmt.Fprintf(&b, "\n%d more learnings that apply everywhere are not listed here; find them with recall, or read LEARNINGS.md.", more)
	} else {
		b.WriteString("\nLearnings scoped to paths, commands or tasks are not listed here; recall finds them.")
	}
	return b.String()
}

// verb returns one when n is 1, and many otherwise.
func verb(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// count returns n and the noun, in the plural unless n is 1.
func count(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// Delivery returns header and a line for each of es, as describe gives
// it, for a hook's context, and how many of es it lists. It holds at most
// MaxRunes characters; when not all of es fit, its last line counts those
// left out.
func Delivery(header string, es []ledger.Entry) (string, int) {
	var b strings.Builder
	b.WriteString(line(header))
	used := utf8.RuneCountInString(b.String())
	for i, e := range es {
		l := "\n" + describe(e)
		n := utf8.RuneCountInString(l)
		if used+n+100 > MaxRunes {
			fmt.Fprintf(&b, "\n%s not listed here; recall finds them.", count(len(es)-i, "more learning"))
			return b.String(), i
		}
		used += n
		b.WriteString(l)
	}
	return b.String(), len(es)
}

// describe returns the line of the brief for e: its id, kind, who said
// it and when, the statement, why, the condition that ends it, and when
// and why it ended.
func describe(e ledger.Entry) string {
	s := fmt.Sprintf("- %s (%s, said by %s on %s): %s Why: %s", e.ID, e.Kind, e.SaidBy, e.On, clip(e.Statement, maxStatement), clip(e.Why, maxWhy))
	if e.Until.Kind != ledger.UntilNone {
		s += " Until: " + clip(e.Until.String(), maxUntil)
	}
	if !e.Ended.IsZero() {
		s += " Ended: " + e.Ended.On.String() + ", " + clip(e.Ended.Reason, maxWhy)
	}
	return line(s)
}

// line returns s as one line of at most MaxLine characters.
func line(s string) string {
	return clip(strings.Join(strings.Fields(s), " "), MaxLine)
}

// clip returns s cut to at most n characters, ending in … when it was cut.
func clip(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	r := []rune(s)
	return string(r[:n-1]) + "…"
}
