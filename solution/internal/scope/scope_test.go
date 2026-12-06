package scope_test

import (
	"strings"
	"testing"
	"time"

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
