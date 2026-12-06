package cli_test

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/cli"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

const learnings = "# Learnings\n\n## Active\n\n" +
	"### L-npm001 · rule\nNever run npm install; this project uses pnpm.\n\n" +
	"- Why: npm writes a lockfile pnpm does not read.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n" +
	"- Applies to: commands `npm install`\n- Guard: block since 2026-12-01\n\n" +
	"### L-d4t3f5 · decision\nUse date-fns for dates.\n\n" +
	"- Why: moment.js is too heavy.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-21\n- Refs: `src/dates.ts`\n\n" +
	"## Ended\n\n" +
	"### L-0ld001 · rule\nUse joi.\n\n" +
	"- Why: It was there.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-10-01\n- Ended: 2026-11-01, superseded by L-zzzzzz\n"

type project struct {
	t       *testing.T
	dir     string
	environ []string
}

func newProject(t *testing.T, ledgerText string) *project {
	t.Helper()
	gittest.Need(t)
	environ, _ := gittest.Env(t)
	dir := t.TempDir()
	gittest.Run(t, dir, environ, "init", "-q")
	gittest.Run(t, dir, environ, "config", "user.name", "Sam")
	p := &project{t: t, dir: dir, environ: environ}
	if ledgerText != "" {
		p.write(ledger.File, ledgerText)
	}
	return p
}

func (p *project) write(name, content string) {
	p.t.Helper()
	path := filepath.Join(p.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

func (p *project) ledger() string {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.dir, ledger.File))
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

// run runs the command args in the folder dir of the project, "" for its
// root, and returns the exit code and what it printed.
func (p *project) run(dir string, args ...string) (int, string, string) {
	p.t.Helper()
	var stdout, stderr bytes.Buffer
	code := cli.Run(p.t.Context(), args, filepath.Join(p.dir, dir), p.environ, &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func (p *project) folder() *state.Folder { return state.NewFolder(p.dir, p.environ, nil) }

func contains(t *testing.T, what, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Errorf("%s lacks %q:\n%s", what, w, text)
		}
	}
}

func TestList(t *testing.T) {
	p := newProject(t, learnings)
	if err := p.folder().UpdateState(t.Context(), func(s *state.State) { s.Breaches["L-npm001"] = 2 }); err != nil {
		t.Fatal(err)
	}
	code, out, errs := p.run("", "list")
	if code != 0 || errs != "" {
		t.Fatalf("list: exit %d, stderr %q", code, errs)
	}
	contains(t, "list", out, "L-npm001", "Never run npm install", "block since 2026-12-01", "2 breaches",
		"L-d4t3f5", "Use date-fns", "L-0ld001", "superseded by L-zzzzzz")
	if strings.Index(out, "L-0ld001") < strings.Index(out, "L-d4t3f5") {
		t.Errorf("the ended learning comes before an active one:\n%s", out)
	}

	// From a subfolder, the project is found above it.
	p.mkdir("src/deep")
	if code, sub, _ := p.run("src/deep", "list"); code != 0 || sub != out {
		t.Errorf("list from a subfolder: exit %d:\n%s", code, sub)
	}

	empty := newProject(t, "")
	code, out, _ = empty.run("", "list")
	if code != 0 || !strings.Contains(out, "no LEARNINGS.md") {
		t.Errorf("list with no ledger: exit %d, %q", code, out)
	}
}

// TestProject: the project is the nearest folder with a LEARNINGS.md,
// even inside a larger repository; with none, the top of the repository;
// outside one, the folder itself.
func TestProject(t *testing.T) {
	p := newProject(t, "")
	p.write("app/"+ledger.File, learnings)
	p.mkdir("app/src")
	p.mkdir("lib/x")
	ctx := t.Context()
	for dir, want := range map[string]string{"app/src": "app", "app": "app", "lib/x": "", "": ""} {
		if got := cli.Project(ctx, filepath.Join(p.dir, dir), p.environ); !sameDir(t, got, filepath.Join(p.dir, want)) {
			t.Errorf("Project(%q) = %q, want %q", dir, got, filepath.Join(p.dir, want))
		}
	}
	outside := t.TempDir()
	if got := cli.Project(ctx, outside, p.environ); !sameDir(t, got, outside) {
		t.Errorf("Project outside a repository = %q, want %q", got, outside)
	}
}

// sameDir reports whether a and b name the same folder, which git may
// spell with its links resolved.
func sameDir(t *testing.T, a, b string) bool {
	t.Helper()
	x, errA := os.Stat(a)
	y, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(x, y)
}

func (p *project) mkdir(name string) {
	p.t.Helper()
	if err := os.MkdirAll(filepath.Join(p.dir, name), 0o700); err != nil {
		p.t.Fatal(err)
	}
}

func TestShow(t *testing.T) {
	p := newProject(t, learnings)
	code, out, errs := p.run("", "show", "L-npm001")
	if code != 0 || errs != "" {
		t.Fatalf("show: exit %d, stderr %q", code, errs)
	}
	contains(t, "show", out, "### L-npm001 · rule\nNever run npm install; this project uses pnpm.\n", "- Guard: block since 2026-12-01\n", "Breaches: 0")
	for _, args := range [][]string{{"show", "L-zzzzzz"}, {"show", "x"}} {
		if code, _, errs := p.run("", args...); code != 1 || !strings.Contains(errs, args[1]) {
			t.Errorf("%v: exit %d, stderr %q", args, code, errs)
		}
	}
	for _, args := range [][]string{{"show"}, {"show", "L-npm001", "L-d4t3f5"}} {
		if code, _, _ := p.run("", args...); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
	}
}

func TestEnd(t *testing.T) {
	p := newProject(t, learnings)
	// The person may end a blocked rule, which lifts its block.
	code, out, errs := p.run("", "end", "L-npm001", "We", "moved", "to", "npm.")
	if code != 0 || errs != "" {
		t.Fatalf("end: exit %d, stderr %q", code, errs)
	}
	contains(t, "end", out, "L-npm001")
	contains(t, "the ledger", p.ledger(), "- Ended: "+ledger.DateOf(time.Now()).String()+", We moved to npm.\n")

	for _, tc := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"end", "L-npm001", "again"}, 1, "ended"},
		{[]string{"end", "L-zzzzzz", "gone"}, 1, "L-zzzzzz"},
		{[]string{"end", "L-d4t3f5", "ana@example.com", "said", "so"}, 1, "email"},
		{[]string{"end", "L-d4t3f5"}, 2, "reason"},
		{[]string{"end"}, 2, "id"},
	} {
		before := p.ledger()
		code, _, errs := p.run("", tc.args...)
		if code != tc.code || !strings.Contains(errs, tc.says) {
			t.Errorf("%v: exit %d, stderr %q; want %d and %q", tc.args, code, errs, tc.code, tc.says)
		}
		if p.ledger() != before {
			t.Errorf("%v changed the ledger", tc.args)
		}
	}
}

func TestUnblock(t *testing.T) {
	p := newProject(t, learnings)
	ctx := t.Context()
	if err := p.folder().UpdateState(ctx, func(s *state.State) { s.Breaches["L-npm001"] = 3 }); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"s-1", "s-2"} {
		if err := p.folder().UpdateSession(ctx, id, func(s *state.Session) { s.Reminded = []string{"L-npm001", "L-other1"} }); err != nil {
			t.Fatal(err)
		}
	}
	code, out, errs := p.run("", "unblock", "L-npm001")
	if code != 0 || errs != "" {
		t.Fatalf("unblock: exit %d, stderr %q", code, errs)
	}
	contains(t, "unblock", out, "L-npm001", "remind")
	contains(t, "the ledger", p.ledger(), "- Applies to: commands `npm install`\n- Guard: remind\n")
	st, err := p.folder().State(ctx)
	if err != nil || st.Breaches["L-npm001"] != 0 {
		t.Errorf("the breach count is %d, %v; want it reset", st.Breaches["L-npm001"], err)
	}
	// Each session is reminded afresh.
	for _, id := range []string{"s-1", "s-2"} {
		s, err := p.folder().Session(ctx, id)
		if err != nil || strings.Join(s.Reminded, " ") != "L-other1" {
			t.Errorf("session %s reminded of %v, %v", id, s.Reminded, err)
		}
	}

	for _, tc := range []struct {
		args []string
		code int
		says string
	}{
		{[]string{"unblock", "L-npm001"}, 1, "not blocked"},
		{[]string{"unblock", "L-d4t3f5"}, 1, "not blocked"},
		{[]string{"unblock", "L-0ld001"}, 1, "ended"},
		{[]string{"unblock", "L-zzzzzz"}, 1, "L-zzzzzz"},
		{[]string{"unblock"}, 2, "id"},
	} {
		before := p.ledger()
		code, _, errs := p.run("", tc.args...)
		if code != tc.code || !strings.Contains(errs, tc.says) {
			t.Errorf("%v: exit %d, stderr %q; want %d and %q", tc.args, code, errs, tc.code, tc.says)
		}
		if p.ledger() != before {
			t.Errorf("%v changed the ledger", tc.args)
		}
	}
}

func TestDoctor(t *testing.T) {
	p := newProject(t, learnings)
	p.write("src/dates.ts", "export {};\n")
	p.write("CLAUDE.md", "- Run `scripts/gone.sh` to deploy.\n")
	code, out, errs := p.run("", "doctor")
	if code != 0 || errs != "" {
		t.Fatalf("doctor on a sound project: exit %d, stderr %q\n%s", code, errs, out)
	}
	contains(t, "doctor", out, "continual-learning", "git", "LEARNINGS.md", "2 active", "1 ended", "state folder", "CLAUDE.md line 1", "scripts/gone.sh")
	if strings.Contains(out, "FAIL") {
		t.Errorf("doctor on a sound project failed:\n%s", out)
	}

	// The audit's findings are notes, and doctor still passes: here a
	// duplicate line and a CLAUDE.md over its budget.
	p.write("CLAUDE.md", "- Use pnpm.\n"+strings.Repeat("- A line of its own.\n", 1)+strings.Repeat("\n", 199)+"- use PNPM\n")
	code, out, _ = p.run("", "doctor")
	contains(t, "doctor", out, "note  CLAUDE.md: has 202 lines, over its budget of 200", "note  CLAUDE.md line 202: says what line 1 says: use PNPM")
	if code != 0 {
		t.Errorf("doctor with findings: exit %d\n%s", code, out)
	}

	// A ledger line the parser cannot read fails, with its line.
	p.write(ledger.File, strings.Replace(learnings, "- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-21\n", "- Said by: Ben\n- Recorded by: Sam\n- On: 21 November\n", 1))
	code, out, _ = p.run("", "doctor")
	if code != 1 || !strings.Contains(out, "FAIL") || !strings.Contains(out, "line") {
		t.Errorf("doctor on a ledger with a bad line: exit %d\n%s", code, out)
	}

	// A state folder that is a link fails.
	q := newProject(t, learnings)
	q.mkdir(".claude")
	if err := os.Symlink(t.TempDir(), filepath.Join(q.dir, ".claude", "continual-learning")); err != nil {
		t.Fatal(err)
	}
	code, out, _ = q.run("", "doctor")
	if code != 1 || !strings.Contains(out, "symbolic link") {
		t.Errorf("doctor with a linked state folder: exit %d\n%s", code, out)
	}

	// No ledger yet is in order.
	r := newProject(t, "")
	if code, out, _ := r.run("", "doctor"); code != 0 || !strings.Contains(out, "no LEARNINGS.md") {
		t.Errorf("doctor with no ledger: exit %d\n%s", code, out)
	}
}

func TestUnknownCommand(t *testing.T) {
	p := newProject(t, learnings)
	if code, _, errs := p.run("", "lift", "L-npm001"); code != 2 || !strings.Contains(errs, "lift") {
		t.Errorf("an unknown command: exit %d, stderr %q", code, errs)
	}
	if code, _, _ := p.run("", "list", "extra"); code != 2 {
		t.Errorf("list with an argument: exit %d", code)
	}
}
