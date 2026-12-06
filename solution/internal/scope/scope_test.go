package scope_test

import (
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/sunderee/claude-continual-learning/solution/internal/scope"
)

func TestMatchPath(t *testing.T) {
	for _, tc := range []struct {
		glob, path string
		want       bool
	}{
		// ** spans any number of folders, none included.
		{"src/api/**", "src/api/users/v2/create.ts", true},
		{"src/api/**", "src/api/index.ts", true},
		{"src/api/**", "src/api", true},
		{"**/*.sql", "db/migrations/001.sql", true},
		{"**/*.sql", "001.sql", true},
		{"src/**/test/*.go", "src/a/b/test/x.go", true},
		{"src/**/test/*.go", "src/test/x.go", true},
		{"**", "anything/at/all", true},
		// * and ? stay inside one name.
		{"src/*.ts", "src/index.ts", true},
		{"src/*.ts", "src/api/index.ts", false},
		{"docs/v?.md", "docs/v2.md", true},
		{"docs/v?.md", "docs/v10.md", false},
		// A folder, with or without its trailing slash, holds everything
		// under it; a file matches itself.
		{"src/web/pricing/", "src/web/pricing/plans.tsx", true},
		{"src/web/pricing", "src/web/pricing/plans.tsx", true},
		{"src/web/pricing", "src/web/pricing", true},
		{"README.md", "README.md", true},
		// Letter case is ignored, as on the disks of macOS.
		{"src/API/**", "src/api/x.ts", true},
		{"readme.md", "README.md", true},
		// Letter case is ignored beyond ASCII too, but Unicode forms are
		// compared as written: a composed é is not e and a combining accent.
		{"src/café/**", "src/CAFÉ/menu.ts", true},
		{"src/caf\u00e9/**", "src/caf\u00e9/menu.ts", true},
		{"src/cafe\u0301/**", "src/cafe\u0301/menu.ts", true},
		{"src/caf\u00e9/**", "src/cafe\u0301/menu.ts", false},
		{"src/cafe\u0301/**", "src/caf\u00e9/menu.ts", false},
		// A path is cleaned before it is matched.
		{"src/api/**", "./src/api/x.ts", true},
		{"src/api/**", "src//api/x.ts", true},
		{"src/api/**", "src/web/../api/x.ts", true},
		{"./src/api/**", "src/api/x.ts", true},

		// Negative: a sibling with a longer name, another folder.
		{"src/api/**", "src/apix/file", false},
		{"src/api/**", "src/web/index.ts", false},
		{"src/api/**", "src", false},
		{"src/web/pricing/", "src/web/pricing-old/a.ts", false},
		{"src/*.ts", "src/index.tsx", false},
		{"*.md", "docs/a.md", false},

		// Adversarial: nothing matches outside the project's root.
		{"**", "../outside/file", false},
		{"**", "/etc/passwd", false},
		{"src/**", "src/../../outside", false},
		{"../**", "../x", false},
		{"/etc/**", "/etc/passwd", false},
		{"**", "", false},
		{"", "src/a.ts", false},
		{"[", "[", false},
		{"src/[a-", "src/a", false},
	} {
		if got := scope.MatchPath(tc.glob, tc.path); got != tc.want {
			t.Errorf("MatchPath(%q, %q) = %v, want %v", tc.glob, tc.path, got, tc.want)
		}
	}
}

func TestMatchCommand(t *testing.T) {
	for _, tc := range []struct {
		pattern, line string
		want          bool
	}{
		{"npm install", "npm install lodash", true},
		{"npm install", "npm install", true},
		{"npm install", "cd app && npm install", true},
		{"npm install", "env CI=1 npm install", true},
		{"npm install", "sudo npm install -g x", true},
		{"npm install", "npm install; echo ok", true},
		{"npm install", "npm install | tee log", true},
		{"npm install", "/usr/local/bin/npm install", true},
		{"git push", "git push origin main", true},
		{"git push", "git status && git push", true},
		{"make release", "make   release", true},
		{"npm", "npm test", true},
		{"/usr/bin/npm install", "npm install lodash", true},
		{"rm -rf $HOME", "rm -rf $HOME", true},
		{"rm -rf $HOME", "rm -rf \"$HOME\"", true},

		{"npm install", "pnpm install", false},
		{"npm install", "npm view", false},
		{"npm install", "npm $CMD", false},
		{"npm install", "$(echo npm) install", false},
		{"rm -rf $HOME", "rm -rf ~", false},
		{"npm install", "npm", false},
		{"npm install", "echo \"npm install\"", false},
		{"npm install", "grep 'npm install' README.md", false},
		{"npm install", "# npm install", false},
		{"git push", "git status", false},
		{"git push", "git pushx", false},
		{"", "npm install", false},
		{"   ", "npm install", false},
		{"npm install", "", false},
	} {
		if got := scope.MatchCommand(tc.pattern, tc.line); got != tc.want {
			t.Errorf("MatchCommand(%q, %q) = %v, want %v", tc.pattern, tc.line, got, tc.want)
		}
	}
}

// TestMatchPathBudget: globs built to make a matcher that tries every way
// of splitting a path take long are matched in time that grows with the
// glob and the path, not exponentially.
// TestOneCommand: a pattern that is one simple command, or a regular
// expression, can match; a command line cannot.
func TestOneCommand(t *testing.T) {
	for pattern, want := range map[string]bool{
		"npm test":                 true,
		"git push --force*":        true,
		"/usr/bin/npm install":     true,
		"FOO=1 make deploy":        false,
		"git commit -m \"wip\"":    false,
		"make > build.log":         false,
		"/npm (test|ci) && x/":     true,
		"cd app && npm test":       false,
		"npm test | tee log":       false,
		"npm ci; npm test":         false,
		"(npm test)":               false,
		"npm run $TASK":            true,
		";":                        false,
		"":                         false,
		"make deploy || true":      false,
		"npm test && npm run lint": false,
	} {
		if got := scope.OneCommand(pattern); got != want {
			t.Errorf("OneCommand(%q) = %v, want %v", pattern, got, want)
		}
	}
}

func TestMatchPathBudget(t *testing.T) {
	glob := strings.Repeat("**/", 50) + "z"
	path := strings.Repeat("a/", 200) + "b"
	start := time.Now()
	for range 100 {
		if scope.MatchPath(glob, path) {
			t.Fatal("matched")
		}
	}
	if d := time.Since(start); d > 500*time.Millisecond {
		t.Errorf("100 matches took %v", d)
	}
}

// FuzzMatchPath: no glob and path make the matcher panic, a path that
// leads out of the root never matches, and a path always matches itself
// as a glob when it has no characters a glob reads.
func FuzzMatchPath(f *testing.F) {
	for _, seed := range [][2]string{
		{"src/api/**", "src/api/x.ts"},
		{"**/*.sql", "db/001.sql"},
		{"src/[a-z]?.go", "src/ab.go"},
		{"**", "../x"},
		{"\\*", "*"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, glob, path string) {
		got := scope.MatchPath(glob, path)
		if got && (strings.HasPrefix(path, "/") || strings.HasPrefix(path, "../") || path == "..") {
			t.Errorf("MatchPath(%q, %q) matched a path outside the root", glob, path)
		}
		if !strings.ContainsAny(path, "*?[\\") && !strings.HasPrefix(path, "/") && path != "" &&
			!strings.Contains(path, "..") && strings.Trim(path, "./") != "" && !scope.MatchPath(path, path) {
			t.Errorf("MatchPath(%q, %q) = false", path, path)
		}
	})
}

func TestMatchTask(t *testing.T) {
	for _, tc := range []struct {
		keyword, prompt string
		want            bool
	}{
		{"migration", "Write a migration that adds an email_verified column.", true},
		{"migration", "Add two migrations for the users table.", true},
		{"migrations", "Write a migration for orders.", true},
		{"Migration", "WRITE A MIGRATION", true},
		{"release notes", "Draft the release notes for 2.1.", true},
		{"class", "Split these classes into files.", true},
		{"migration", "migration: add users", true},
		{"db migration", "Write a DB migration, please.", true},
		{"migration", "Fix the migration's down step.", true},

		{"cache", "Clear the caches.", true},
		{"caches", "Clear the cache.", true},
		{"status", "Check the statuses.", true},
		{"alias", "Add two aliases.", true},
		{"bus", "Fix the buses.", true},
		{"category", "List the categories.", true},
		{"categories", "Add a category.", true},
		{"spy", "Catch the spies.", true},
		{"index", "Rebuild the indexes.", true},
		{"migration", "Rename foo to bar.", false},
		{"cache", "Clear the cachet.", false},
		{"status", "Read the statue.", false},
		{"ios", "Fix the io module.", false},
		{"bus", "Rename the bu field.", false},
		{"migration", "Look at the migrator script.", false},
		{"migration", "Update immigration.ts.", false},
		{"release notes", "Note the release date.", false},
		{"release notes", "Release the notes app.", false},
		{"", "anything", false},
		{"   ", "anything", false},
		{"migration", "", false},
	} {
		if got := scope.MatchTask(tc.keyword, tc.prompt); got != tc.want {
			t.Errorf("MatchTask(%q, %q) = %v, want %v", tc.keyword, tc.prompt, got, tc.want)
		}
	}
}

// FuzzMatch: no pattern, line, keyword or prompt makes a matcher panic. A
// line split once gives the same answers as MatchCommand, however many
// patterns are matched against it. A pattern of plain words in UTF-8
// that matches a command also matches it written as a regular expression,
// which Go reads only in UTF-8. A keyword
// with words is found in any prompt that holds it between spaces.
func FuzzMatch(f *testing.F) {
	for _, seed := range [][2]string{
		{"npm install", "cd app && npm install lodash"},
		{"/^git (push|tag)( |$)/", "git tag v1; git push"},
		{"gi? push*", "sudo git push-all"},
		{"migration", "Write two migrations."},
		{"release notes", "the release's notes"},
		{"/(/", "x"},
	} {
		f.Add(seed[0], seed[1])
	}
	f.Fuzz(func(t *testing.T, pattern, line string) {
		got := scope.MatchCommand(pattern, line)
		l := scope.SplitLine(line)
		for range 2 {
			if l.Matches(pattern) != got {
				t.Fatalf("SplitLine(%q).Matches(%q) differs from MatchCommand, %v", line, pattern, got)
			}
			l.Matches("/./")
		}
		words := strings.Fields(pattern)
		if got && len(words) > 0 && utf8.ValidString(pattern) && !strings.ContainsAny(pattern, "*?[\\/") {
			expr := "/^" + regexp.QuoteMeta(strings.Join(words, " ")) + "( |$)/"
			if !scope.MatchCommand(expr, line) {
				t.Errorf("MatchCommand(%q, %q) matched, but not as %s", pattern, line, expr)
			}
		}
		if strings.ContainsFunc(pattern, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			if !scope.MatchTask(pattern, line+" "+pattern+" "+line) {
				t.Errorf("MatchTask(%q, …) did not find the keyword between spaces", pattern)
			}
		}
		scope.MatchTask(line, pattern)
	})
}

// TestMatchCommandForms: a word of a pattern may hold * and ?, and a
// pattern between slashes is a regular expression.
func TestMatchCommandForms(t *testing.T) {
	for _, tc := range []struct {
		pattern, line string
		want          bool
	}{
		// The shapes #27 names.
		{"npm install", "cd app && npm install", true},
		{"npm install", "env CI=1 npm install", true},
		{"npm i", "sudo npm i", true},
		{"npm install", "npm install; echo ok", true},
		{"npm install", "npm install | tee log", true},
		{"npm install", `echo "npm install"`, false},
		{"npm install", "grep 'npm install' README.md", false},
		{"npm install", "# npm install", false},
		// * and ? cross slashes in a command's words.
		{"git push origin *", "git push origin feature/x", true},
		{"rm -rf *", "rm -rf /tmp/x", true},
		{"npm install @scope/*", "npm install @scope/pkg", true},
		{"git push origin feat?x", "git push origin feat/x", true},
		{"git push origin main*", "git push origin feature/main", false},
		// A word that is not a well-formed glob is plain text.
		{"[ -f", "[ -f x ]", true},
		{"[ -d", "[ -f x ]", false},
		{"echo a\\", "echo a\\", true},
		// A command's words are compared as written, as the shell runs them.
		{"npm install", "npm INSTALL", false},
		{"Git push", "git push", false},
		{"npm*", "npm install", true},
		{"np?", "npx create-app", true},
		{"git push*", "git push-all", true},
		{"git ?ush", "git push", true},
		{"terraform apply", "terraform apply -auto-approve", true},
		{"/^git (push|tag)( |$)/", "git push origin main", true},
		{"/^git (push|tag)( |$)/", "cd app && git tag v1", true},
		{"/^npm (i|install)$/", "/usr/bin/npm i", true},

		{"npm*", "pnpm install", false},
		{"git push*", "git pull", false},
		{"/^git (push|tag)( |$)/", "git status", false},
		{"/^git (push|tag)( |$)/", "echo git push", false},
		// An expression Go cannot compile, or too long a repeat, matches
		// nothing.
		{"/(/", "anything", false},
		{"/a{2000}/", "a", false},
		// A command word that is not a well-formed glob is plain text: [
		// is the shell's test command.
		{"[", "[ -n x ]", true},
		{"[", "test -n x", false},
	} {
		if got := scope.MatchCommand(tc.pattern, tc.line); got != tc.want {
			t.Errorf("MatchCommand(%q, %q) = %v, want %v", tc.pattern, tc.line, got, tc.want)
		}
	}
}

// TestCommandShapes: the shapes of a line that runs npm install that the
// pattern npm install catches, and those it does not, as
// testdata/caught.txtar and testdata/missed.txtar list them.
func TestCommandShapes(t *testing.T) {
	for file, want := range map[string]bool{"testdata/caught.txtar": true, "testdata/missed.txtar": false} {
		shapes := readShapes(t, file)
		if len(shapes) < 10 {
			t.Fatalf("%s holds %d shapes", file, len(shapes))
		}
		for _, s := range shapes {
			if got := scope.MatchCommand("npm install", s.line); got != want {
				t.Errorf("%s, %s: MatchCommand(npm install, %q) = %v", file, s.name, s.line, got)
			}
		}
	}
}

type shape struct{ name, line string }

// readShapes reads a file of shapes: a comment, then for each shape a
// line "-- name --" and the shell text up to the next such line.
func readShapes(t *testing.T, file string) []shape {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var shapes []shape
	for line := range strings.Lines(string(data)) {
		if name, ok := strings.CutPrefix(line, "-- "); ok && strings.HasSuffix(line, " --\n") {
			shapes = append(shapes, shape{name: strings.TrimSuffix(name, " --\n")})
			continue
		}
		if len(shapes) > 0 {
			shapes[len(shapes)-1].line += line
		}
	}
	return shapes
}

// TestMatchersTouchNoFiles: the matchers are pure functions. The package
// imports nothing that reads files, runs commands or reaches the network,
// so what a learning applies to depends only on the text it is given.
func TestMatchersTouchNoFiles(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	banned := []string{"os", "os/exec", "io/fs", "io/ioutil", "path/filepath", "net", "net/http", "syscall"}
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		parsed, err := parser.ParseFile(token.NewFileSet(), f, nil, parser.ImportsOnly)
		if err != nil {
			t.Fatal(err)
		}
		for _, imp := range parsed.Imports {
			p, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				t.Fatal(err)
			}
			if slices.Contains(banned, p) {
				t.Errorf("%s imports %s", f, p)
			}
		}
	}
}
