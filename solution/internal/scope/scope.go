package scope

import (
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
)

// MatchPath reports whether glob, a path glob from a learning's scope,
// matches p, a path relative to the project's root with forward slashes.
//
// In a glob, * and ? match within one name, and a name that is ** matches
// any number of names, none included. A glob matches everything under
// what it names, so a folder, with or without its trailing slash, holds
// every path below it. Letter case is ignored, as the disks of macOS
// ignore it; Unicode forms are compared as written.
//
// The glob and the path are cleaned first, so ./a, a//b and a/x/../b read
// as the paths they name. A path that is absolute or leads out of the
// root never matches, and neither does such a glob, nor one that is not
// well formed.
func MatchPath(glob, p string) bool {
	g, ok := clean(glob)
	if !ok {
		return false
	}
	q, ok := clean(p)
	if !ok {
		return false
	}
	globNames := strings.Split(strings.ToLower(g), "/")
	if globNames[len(globNames)-1] != "**" {
		globNames = append(globNames, "**")
	}
	return matchNames(globNames, strings.Split(strings.ToLower(q), "/"))
}

// clean returns p cleaned, and false if it is empty, absolute, the root
// itself or leads out of the root.
func clean(p string) (string, bool) {
	if p == "" || strings.HasPrefix(p, "/") {
		return "", false
	}
	c := path.Clean(p)
	if c == "." || c == ".." || strings.HasPrefix(c, "../") {
		return "", false
	}
	return c, true
}

// matchNames reports whether the names of a glob match the names of a
// path. It walks the glob a name at a time, keeping the set of path
// prefixes the glob so far can match, so its time grows with the product
// of the two lengths whatever the glob holds.
func matchNames(glob, names []string) bool {
	reach := make([]bool, len(names)+1) // reach[j]: the glob so far matches names[:j]
	reach[0] = true
	next := make([]bool, len(names)+1)
	for _, g := range glob {
		clear(next)
		if g == "**" {
			seen := false
			for j := range reach {
				seen = seen || reach[j]
				next[j] = seen
			}
		} else {
			for j := 1; j < len(reach); j++ {
				if reach[j-1] {
					ok, err := path.Match(g, names[j-1])
					next[j] = ok && err == nil
				}
			}
		}
		reach, next = next, reach
	}
	return reach[len(names)]
}

// MatchCommand reports whether pattern, a command pattern from a
// learning's scope, matches one of the simple commands of line, a shell
// command line.
//
// A pattern is a sequence of words, such as npm install, and matches a
// command whose words start with them. A word of the pattern may hold *
// and ?, which match as in a path glob within one word, so np? matches
// npm and npx. A pattern between slashes, such as /^git (push|tag)( |$)/,
// is a regular expression in Go's syntax, matched against the command's
// words joined by single spaces; Go's regexp runs in time linear in the
// line. A pattern that is not well formed matches nothing.
//
// shellcmd splits the line, so cd app && npm install holds the command
// npm install, and takes off wrappers such as env CI=1 and sudo. The
// first word is compared by its last element, so /usr/local/bin/npm is
// npm, and so is a pattern's. A word that changes when the line runs
// matches only a pattern word written the same way, as $HOME matches
// $HOME, or a * ; a command named that way, such as $(echo npm), matches
// no name but *.
func MatchCommand(pattern, line string) bool {
	return SplitLine(line).Matches(pattern)
}

// Line is a shell command line split into its simple commands, so that
// many patterns can be matched against it with one split.
type Line struct {
	cmds []shellcmd.Command
	// byName holds the commands by name, and names the names in order, so
	// that a pattern is matched only against the commands its first word
	// can name.
	byName map[string][]shellcmd.Command
	names  []string
	// texts holds, once a regular expression needs it, each distinct
	// command's words joined by single spaces.
	texts []string
}

// SplitLine splits line into its simple commands, as shellcmd does.
func SplitLine(line string) *Line {
	l := &Line{byName: map[string][]shellcmd.Command{}}
	for cmd := range shellcmd.Split(line) {
		if len(cmd.Args) > 0 {
			l.cmds = append(l.cmds, cmd)
			l.byName[cmd.Name()] = append(l.byName[cmd.Name()], cmd)
		}
	}
	l.names = slices.Sorted(maps.Keys(l.byName))
	return l
}

// Matches reports whether pattern matches one of the commands of l, as
// MatchCommand says.
func (l *Line) Matches(pattern string) bool {
	if expr, ok := regexpForm(pattern); ok {
		re, err := regexp.Compile(expr)
		if err != nil {
			return false
		}
		return slices.ContainsFunc(l.joined(), re.MatchString)
	}
	want := strings.Fields(pattern)
	if len(want) == 0 {
		return false
	}
	want[0] = path.Base(want[0])
	match := func(cmd shellcmd.Command) bool { return startsWith(cmd, want) }
	if !isGlob(want[0]) {
		return slices.ContainsFunc(l.byName[want[0]], match)
	}
	// Only the names that start with the glob's text before its first
	// special character can match it.
	prefix := want[0][:strings.IndexAny(want[0], "*?[\\")]
	i, _ := slices.BinarySearch(l.names, prefix)
	for _, name := range l.names[i:] {
		if !strings.HasPrefix(name, prefix) {
			break
		}
		if slices.ContainsFunc(l.byName[name], match) {
			return true
		}
	}
	return false
}

// joined returns the words of each distinct command of l, joined by
// single spaces, the first word by its name.
func (l *Line) joined() []string {
	if l.texts == nil {
		seen := map[string]bool{}
		l.texts = []string{}
		for _, cmd := range l.cmds {
			if t := words(cmd); !seen[t] {
				seen[t] = true
				l.texts = append(l.texts, t)
			}
		}
	}
	return l.texts
}

// regexpForm returns the expression of a pattern written between
// slashes, and false for a pattern of words.
func regexpForm(pattern string) (string, bool) {
	p := strings.TrimSpace(pattern)
	if len(p) < 2 || p[0] != '/' || p[len(p)-1] != '/' {
		return "", false
	}
	return p[1 : len(p)-1], true
}

// words returns the words of cmd joined by single spaces, the first by
// its name.
func words(cmd shellcmd.Command) string {
	var b strings.Builder
	b.WriteString(cmd.Name())
	for _, w := range cmd.Args[1:] {
		b.WriteString(" " + w.Text)
	}
	return b.String()
}

// startsWith reports whether the words of cmd start with want.
func startsWith(cmd shellcmd.Command, want []string) bool {
	if len(cmd.Args) < len(want) || !wordMatches(want[0], cmd.Name()) {
		return false
	}
	for i, w := range want[1:] {
		if !wordMatches(w, cmd.Args[i+1].Text) {
			return false
		}
	}
	return true
}

// wordMatches reports whether word matches a word of a pattern, which may
// hold * and ? as a path glob does.
func wordMatches(pattern, word string) bool {
	if !isGlob(pattern) {
		return pattern == word
	}
	ok, err := path.Match(pattern, word)
	return ok && err == nil
}

// isGlob reports whether a word of a pattern holds a character a glob
// reads.
func isGlob(word string) bool {
	return strings.ContainsAny(word, "*?[\\")
}

// MatchTask reports whether keyword, a task keyword from a learning's
// scope such as migration or release notes, is in prompt. Words are
// compared ignoring case, the keyword's words must follow one another in
// the prompt, and an English plural on either side still matches:
// migration matches migrations, and classes matches class.
func MatchTask(keyword, prompt string) bool {
	return ReadPrompt(prompt).Mentions(keyword)
}

// Prompt is a prompt read as words, so that many task keywords can be
// matched against it with one reading.
type Prompt []string

// ReadPrompt reads prompt as MatchTask does.
func ReadPrompt(prompt string) Prompt {
	return taskWords(prompt)
}

// Mentions reports whether keyword is in p, as MatchTask says.
func (p Prompt) Mentions(keyword string) bool {
	want := taskWords(keyword)
	if len(want) == 0 {
		return false
	}
	for i := 0; i+len(want) <= len(p); i++ {
		if slices.Equal(p[i:i+len(want)], want) {
			return true
		}
	}
	return false
}

// taskWords returns the words of s, lowercase and singular: runs of
// letters and digits, with a possessive 's dropped.
func taskWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '’'
	}) {
		w = strings.TrimSuffix(strings.TrimSuffix(strings.Trim(w, "'’"), "'s"), "’s")
		if w != "" {
			out = append(out, singular(w))
		}
	}
	return out
}

// singular returns w without the s or es of an English plural, roughly:
// classes is class, migrations is migration, and class stays class.
func singular(w string) string {
	if len(w) <= 3 || !strings.HasSuffix(w, "s") || strings.HasSuffix(w, "ss") {
		return w
	}
	for _, end := range []string{"sses", "shes", "ches", "xes"} {
		if strings.HasSuffix(w, end) {
			return w[:len(w)-2]
		}
	}
	return w[:len(w)-1]
}
