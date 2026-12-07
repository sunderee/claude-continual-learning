package stale_test

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// write writes files, by their paths relative to dir.
func write(tb testing.TB, dir string, files map[string]string) {
	tb.Helper()
	for name, content := range files {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
}

// project is a small project: a script, a package.json with two scripts,
// a Makefile with two targets, and a link out of the project.
func project(tb testing.TB) string {
	tb.Helper()
	dir := tb.TempDir()
	write(tb, dir, map[string]string{
		"scripts/release.sh": "#!/bin/sh\n",
		"src/api/users.ts":   "export {};\n",
		"README.md":          "# x\n",
		".env.example":       "A=1\n",
		"package.json":       `{"name":"x","scripts":{"build":"tsc","test:unit":"vitest"}}`,
		"Makefile":           "build: deps\n\tgo build\n\ndeps lint:\n\t@true\nVERSION := 1\n.PHONY: build\n",
	})
	if err := os.Symlink(tb.TempDir(), filepath.Join(dir, "out")); err != nil {
		tb.Fatal(err)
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
		// An option's value is not the target. Another folder or Makefile
		// may have any target.
		{"make -j 4 build", false},
		{"make -j 4 release", true},
		{"make -j release", true},
		{"make -o build release", true},
		{"make -l 2 -W x build", false},
		{"make -C solution build test lint", false},
		{"make -Csolution release", false},
		{"make --directory=web release", false},
		{"make -f other.mk release", false},
		{"make --file=other.mk release", false},
		{"make --makefile other.mk release", false},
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
		// A path with .. is not checked, even inside the project: it is
		// not where it reads.
		{"src/../CHANGELOG.md", false},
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
	// With no package.json or Makefile at the root, the scripts and
	// targets may be a subfolder's, as in a monorepo, so none is flagged.
	write(t, dir, map[string]string{"web/package.json": `{"scripts":{"test":"vitest"}}`, "web/Makefile": "build:\n\t@true\n"})
	for _, ref := range []string{"npm run build", "npm test", "pnpm deploy-docs", "make build"} {
		if why, missing := p.Check(ref); missing {
			t.Errorf("Check(%q) with no package.json or Makefile at the root = %q", ref, why)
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
	for _, makefile := range []string{"%.o: %.c\n\tcc -c $<\nbuild:\n\t@true\n", "$(BIN): main.go\n\tgo build\nbuild:\n\t@true\n"} {
		write(t, dir, map[string]string{"Makefile": makefile})
		m, err := stale.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		if why, missing := m.Check("make release"); missing {
			t.Errorf("with the Makefile %q: %q", makefile, why)
		}
		if err := m.Close(); err != nil {
			t.Error(err)
		}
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
		".claude/rules/binary.md":  "\x00\x01 `scripts/binary.sh`\n",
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

// FuzzInstructions: whatever a CLAUDE.md holds, the scan ends, and each
// finding names a line the file has, a reference written on that line,
// and a reason that names it.
func FuzzInstructions(f *testing.F) {
	for _, seed := range []string{
		"Deploy with `scripts/deploy.sh`.\n",
		"```\n`scripts/fenced.sh`\n```\n`make release`\n",
		"``a`b`` and `` `x` `` and `npm run deploy`\n",
		"~~~~\n```\n`scripts/x.sh`\n~~~~\n`docs/y.md`\n",
		"   ```\n`a.md`\n    ```\n`b.md`\n",
		"`../x.md` `src/../y.md` `/abs.md` `https://x.io/a.md`\n",
		"\r\n`c.md`\r\n",
	} {
		f.Add(seed)
	}
	dir := project(f)
	f.Fuzz(func(t *testing.T, md string) {
		write(t, dir, map[string]string{"CLAUDE.md": md})
		p, err := stale.Open(dir)
		if err != nil {
			t.Fatal(err)
		}
		defer p.Close()
		lines := strings.Split(md, "\n")
		for _, x := range p.Instructions() {
			if x.File != "CLAUDE.md" || x.Line < 1 || x.Line > len(lines) {
				t.Fatalf("%+v: no such line in %q", x, md)
			}
			if !strings.Contains(lines[x.Line-1], x.Ref) || !strings.Contains(x.Why, x.Ref) {
				t.Fatalf("%+v: the reference is not on its line %q, or not in the reason", x, lines[x.Line-1])
			}
		}
		// Each line FindLine finds is a line of the file, holding the
		// words asked for.
		for _, want := range lines {
			got, ok := p.FindLine(want)
			if !ok {
				continue
			}
			if got.File != "CLAUDE.md" || got.Number < 1 || got.Number > len(lines) {
				t.Fatalf("FindLine(%q) = %+v: no such line in %q", want, got, md)
			}
			if !strings.Contains(strings.Join(strings.Fields(strings.ToLower(lines[got.Number-1])), " "), strings.ToLower(got.Text)) {
				t.Fatalf("FindLine(%q) = %+v, not on its line %q", want, got, lines[got.Number-1])
			}
		}
	})
}

func TestPathOf(t *testing.T) {
	for ref, want := range map[string]string{"./scripts/x.sh": "scripts/x.sh", "src/api/": "src/api", " .env ": ".env", "npm run x": "", "https://x.io/a.md": "", "../x.md": ""} {
		got, ok := stale.PathOf(ref)
		if got != want || ok != (want != "") {
			t.Errorf("PathOf(%q) = %q, %v; want %q", ref, got, ok, want)
		}
	}
}

func TestFindLine(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, map[string]string{
		"CLAUDE.md":             "# Shop\n\n- Never run `npm publish` by hand.\n1. Use pnpm.\n\n```\n- Never run `make clean`.\n```\n",
		".claude/rules/api.md":  "Validate bodies   with zod.\n",
		".claude/rules/web.md":  "---\npaths:\n  - \"src/web/**\"\n---\n\n- Use the design tokens.\n---\nlast",
		".claude/rules/open.md": "---\nnot closed\n",
		// Only a rules file has frontmatter: CLAUDE.local.md opens with a
		// rule.
		"CLAUDE.local.md": "---\n- Never run `make deploy`.\n---\n",
	})
	p, err := stale.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, tc := range []struct {
		text string
		want stale.Line
		ok   bool
	}{
		{"- Never run `npm publish` by hand.", stale.Line{File: "CLAUDE.md", Number: 3, Text: "Never run `npm publish` by hand."}, true},
		{"never run `npm publish`\n by hand.", stale.Line{File: "CLAUDE.md", Number: 3, Text: "Never run `npm publish` by hand."}, true},
		{"* Use pnpm.", stale.Line{File: "CLAUDE.md", Number: 4, Text: "Use pnpm."}, true},
		{"Validate bodies with zod.", stale.Line{File: ".claude/rules/api.md", Number: 1, Text: "Validate bodies with zod."}, true},
		{"Never run `make clean`.", stale.Line{}, false},
		{"Never run `npm publish`.", stale.Line{}, false},
		{"", stale.Line{}, false},
		{"  - ", stale.Line{}, false},
	} {
		got, ok := p.FindLine(tc.text)
		if got != tc.want || ok != tc.ok {
			t.Errorf("FindLine(%q) = %+v, %v; want %+v, %v", tc.text, got, ok, tc.want, tc.ok)
		}
	}
	// Lines gives every line that says something, outside fenced code and
	// frontmatter. A file whose first line is --- with no line to close it
	// has no frontmatter.
	want := []stale.Line{
		{File: ".claude/rules/api.md", Number: 1, Text: "Validate bodies with zod."},
		{File: ".claude/rules/open.md", Number: 1, Text: "---"},
		{File: ".claude/rules/open.md", Number: 2, Text: "not closed"},
		{File: ".claude/rules/web.md", Number: 6, Text: "Use the design tokens."},
		{File: ".claude/rules/web.md", Number: 7, Text: "---"},
		{File: ".claude/rules/web.md", Number: 8, Text: "last"},
		{File: "CLAUDE.local.md", Number: 1, Text: "---"},
		{File: "CLAUDE.local.md", Number: 2, Text: "Never run `make deploy`."},
		{File: "CLAUDE.local.md", Number: 3, Text: "---"},
		{File: "CLAUDE.md", Number: 1, Text: "# Shop"},
		{File: "CLAUDE.md", Number: 3, Text: "Never run `npm publish` by hand."},
		{File: "CLAUDE.md", Number: 4, Text: "Use pnpm."},
	}
	if got := slices.Collect(p.Lines()); !slices.Equal(got, want) {
		t.Errorf("Lines() = %+v, want %+v", got, want)
	}
	// Files counts every line, a last one without a line break included.
	files := []stale.File{
		{Name: ".claude/rules/api.md", Lines: 1},
		{Name: ".claude/rules/open.md", Lines: 2},
		{Name: ".claude/rules/web.md", Lines: 8},
		{Name: "CLAUDE.local.md", Lines: 3},
		{Name: "CLAUDE.md", Lines: 8},
	}
	if got := p.Files(); !slices.Equal(got, files) {
		t.Errorf("Files() = %+v, want %+v", got, files)
	}
}
