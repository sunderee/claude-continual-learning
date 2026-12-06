package scope

import (
	"path"
	"strings"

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

// MatchCommand reports whether pattern, a sequence of words such as
// npm install, matches one of the simple commands of line, a shell
// command line: whether the command's words start with the pattern's.
//
// shellcmd splits the line, so cd app && npm install holds the command
// npm install, and takes off wrappers such as env CI=1 and sudo. The
// first word is compared by its last element, so /usr/local/bin/npm is
// npm, and so is a pattern's. A word that changes when the line runs
// matches only a pattern word written the same way, as $HOME matches
// $HOME; a command named that way, such as $(echo npm), matches nothing.
func MatchCommand(pattern, line string) bool {
	want := strings.Fields(pattern)
	if len(want) == 0 {
		return false
	}
	want[0] = path.Base(want[0])
	for cmd := range shellcmd.Split(line) {
		if startsWith(cmd, want) {
			return true
		}
	}
	return false
}

// startsWith reports whether the words of cmd start with want.
func startsWith(cmd shellcmd.Command, want []string) bool {
	if len(cmd.Args) < len(want) || cmd.Name() != want[0] {
		return false
	}
	for i, w := range want[1:] {
		if cmd.Args[i+1].Text != w {
			return false
		}
	}
	return true
}
