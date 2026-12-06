package stale_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// write writes files, by their paths relative to dir.
func write(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// project is a small project: a script, a package.json with two scripts,
// a Makefile with two targets, and a link out of the project.
func project(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"scripts/release.sh": "#!/bin/sh\n",
		"src/api/users.ts":   "export {};\n",
		"README.md":          "# x\n",
		".env.example":       "A=1\n",
		"package.json":       `{"name":"x","scripts":{"build":"tsc","test:unit":"vitest"}}`,
		"Makefile":           "build: deps\n\tgo build\n\ndeps lint:\n\t@true\nVERSION := 1\n.PHONY: build\n",
	})
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "out")); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheck(t *testing.T) {
	p, err := stale.Open(project(t))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, tc := range []struct {
		ref     string
		missing bool
	}{
		// Paths, by the root of the project.
		{"scripts/release.sh", false},
		{"./scripts/release.sh", false},
		{"scripts/deploy.sh", true},
		{"src/api/", false},
		{"src/api/users.ts", false},
		{"src/api/orders.ts", true},
		{"src/web/", true}, // src is here, so src/web is a path of the project
		{"README.md", false},
		{"CHANGELOG.md", true},
		{".env.example", false},
		{".env", true},
		// Scripts and targets.
		{"npm run build", false},
		{"npm run test:unit", false},
		{"npm run deploy", true},
		{"pnpm run deploy", true},
		{"pnpm build", false},
		{"pnpm deploy-docs", true},
		{"yarn build", false},
		{"yarn lint", true},
		{"npm test", true}, // npm test runs the script test, which is not there
		{"make build", false},
		{"make lint", false},
		{"make deps VERBOSE=1", false},
		{"make -j4 build", false},
		{"make release", true},
		// What is not a path or a script of the project is not checked.
		{"https://example.com/docs/setup.md", false},
		{"www.example.com/a.md", false},
		{"src/**/*.ts", false},
		{"*.md", false},
		{"v1.2.3", false},
		{"2.1.336", false},
		{"and/or", false},
		{"client/server", false},
		{"feature/x", false},
		{"origin/main", false},
		{"@scope/pkg", false},
		{"Node.js", false},
		{"e.g.", false},
		{"fmt.Println", false},
		{"user.name", false},
		{"console.log", false},
		{"/usr/local/bin/tool", false},
		{"~/.config/x.toml", false},
		{"$HOME/x.sh", false},
		{"--flag", false},
		{"npm install", false},
		{"pnpm add zod", false},
		{"go test ./...", false},
		{"localhost:3000", false},
		{"", false},
		// Nothing outside the project is looked at.
		{"../other/x.sh", false},
		{"out/x.sh", false},
		{"src/../../x.sh", false},
	} {
		why, missing := p.Check(tc.ref)
		if missing != tc.missing {
			t.Errorf("Check(%q) = %q, %v; want missing %v", tc.ref, why, missing, tc.missing)
		}
		if missing && !strings.Contains(why, tc.ref) {
			t.Errorf("Check(%q): %q does not name it", tc.ref, why)
		}
	}
}

func TestCheckWithoutManifests(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{"README.md": "x"})
	p, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, ref := range []string{"npm run build", "make build"} {
		if why, missing := p.Check(ref); !missing {
			t.Errorf("Check(%q) with no package.json or Makefile = %q, %v", ref, why, missing)
		}
	}
	// A Makefile that includes another, or makes targets from patterns or
	// variables, may have any target, so none is flagged.
	write(t, dir, map[string]string{"Makefile": "include rules.mk\nbuild:\n\t@true\n"})
	q, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	if why, missing := q.Check("make release"); missing {
		t.Errorf("a target of an included file: %q", why)
	}
	// A package.json that cannot be read flags nothing.
	write(t, dir, map[string]string{"package.json": "{not json"})
	r, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	if why, missing := r.Check("npm run build"); missing {
		t.Errorf("a package.json that cannot be read: %q", why)
	}
}

func TestInstructions(t *testing.T) {
	dir := project(t)
	write(t, dir, map[string]string{
		"CLAUDE.md": "# Project\n\n" +
			"Deploy with `scripts/deploy.sh`, never by hand.\n" +
			"Build with `npm run build` and release with `make release`.\n" +
			"Docs are at `https://example.com/a.md`; tests are `src/**/*.test.ts`; this is v`1.2`.\n" +
			"Run `npm run deploy` and/or `scripts/release.sh`.\n" +
			"```sh\n" +
			"`scripts/fenced.sh`\n" +
			"```\n" +
			"Twice on a line: `docs/a.md` and `docs/b.md`.\n",
		".claude/rules/api.md":     "---\npaths: src/api/**\n---\nSee `src/api/routes.ts`.\n",
		".claude/rules/deep/x.md":  "Use `src/api/users.ts`.\n",
		".claude/rules/notes.txt":  "`scripts/notmd.sh`\n",
		"CLAUDE.local.md":          "Mine: `scripts/local.sh`.\n",
		".claude/CLAUDE.md":        "Also `scripts/dot.sh`.\n",
		"src/api/CLAUDE.md":        "Nested files are not scanned: `scripts/nested.sh`.\n",
		"docs/unrelated/CLAUDE.md": "`scripts/other.sh`\n",
	})
	p, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	var got []string
	for _, f := range p.Instructions() {
		got = append(got, f.File+":"+strconv.Itoa(f.Line)+" "+f.Ref)
		if !strings.Contains(f.Why, f.Ref) {
			t.Errorf("%+v: the reason does not name the reference", f)
		}
	}
	want := []string{
		".claude/CLAUDE.md:1 scripts/dot.sh",
		".claude/rules/api.md:4 src/api/routes.ts",
		"CLAUDE.local.md:1 scripts/local.sh",
		"CLAUDE.md:3 scripts/deploy.sh",
		"CLAUDE.md:4 make release",
		"CLAUDE.md:6 npm run deploy",
		"CLAUDE.md:10 docs/a.md",
		"CLAUDE.md:10 docs/b.md",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("findings:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}
