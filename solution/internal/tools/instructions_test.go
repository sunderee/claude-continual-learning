package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/stale"
)

// writeFile writes a file of the project.
func (p *project) writeFile(name, content string) {
	p.t.Helper()
	path := filepath.Join(p.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		p.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// remember calls remember with a rule of statement and the further
// arguments extra, a JSON object's members or "".
func (p *project) remember(statement, extra string) (string, bool) {
	p.t.Helper()
	args := `{"kind":"rule","statement":` + jsonString(statement) + `,"why":"The person said so."`
	if extra != "" {
		args += "," + extra
	}
	return p.call("remember", args+"}")
}

// mustRemember records a rule and returns its id.
func (p *project) mustRemember(statement, extra string) string {
	p.t.Helper()
	text, isErr := p.remember(statement, extra)
	if isErr {
		p.t.Fatalf("remember %q: %s", statement, text)
	}
	id, _, _ := strings.Cut(strings.TrimPrefix(text, "Recorded "), " ")
	return id
}

// refused checks that text is a refusal for being close to each of keys,
// and that the ledger is still before.
func (p *project) refused(text string, isErr bool, before string, keys ...string) {
	p.t.Helper()
	if !isErr || !strings.HasPrefix(text, "not recorded: LEARNINGS.md or the instruction files already hold something close") {
		p.t.Errorf("got %q, want a refusal for being close", text)
	}
	for _, k := range keys {
		if !strings.Contains(text, "\n- "+k+", ") {
			p.t.Errorf("the refusal does not name %s:\n%s", k, text)
		}
	}
	for _, way := range []string{"supersedes", "distinct_from", "already noted"} {
		if !strings.Contains(text, way) {
			p.t.Errorf("the refusal does not mention %s:\n%s", way, text)
		}
	}
	if p.ledger() != before {
		p.t.Errorf("a refused call changed the ledger:\n%s", p.ledger())
	}
}

// TestRememberRefusesWhatIsClose is #44: a statement close to an active
// learning of the same scope is refused with its id, and goes in once
// Claude says it supersedes it or is distinct from it.
func TestRememberRefusesWhatIsClose(t *testing.T) {
	p := newProject(t)
	old := p.mustRemember("Use moment.js for dates.", "")
	before := p.ledger()

	// The same again, in other words, order, letter case and filler, and
	// a change of mind on the same subject.
	for _, s := range []string{
		"Use moment.js for dates.",
		"use MOMENT.JS for all the dates",
		"For dates, please always remember to use moment.js.",
		"Use date-fns for dates instead of moment.js.",
	} {
		text, isErr := p.remember(s, "")
		p.refused(text, isErr, before, old)
	}
	// A key that names something else does not let it in.
	text, isErr := p.remember("Use date-fns for dates instead of moment.js.", `"distinct_from":["L-zzzzzz","CLAUDE.md:1"]`)
	p.refused(text, isErr, before, old)

	// Unrelated statements in the same scope, and the same words in
	// another scope, go in.
	p.mustRemember("Indent Go files with tabs.", "")
	p.mustRemember("Use moment.js for dates.", `"applies_to":"paths src/api/**"`)
	p.mustRemember("Use moment.js for dates.", `"applies_to":"tasks reports"`)

	// Said to be distinct, it goes in.
	p.mustRemember("Format dates with moment.js in the reports.", `"distinct_from":[" `+old+` "]`)

	// Superseding, it goes in and the old one ends with a pointer to it.
	text, isErr = p.remember("Use date-fns for dates instead of moment.js.", `"supersedes":"`+old+`"`)
	if isErr {
		t.Fatal(text)
	}
	var newID string
	for _, e := range p.entries() {
		if e.Statement == "Use date-fns for dates instead of moment.js." {
			newID = e.ID
		}
	}
	for _, e := range p.entries() {
		if e.ID == old && e.Ended.Reason != "superseded by "+newID {
			t.Errorf("%s ended %+v, want superseded by %s", old, e.Ended, newID)
		}
	}

	// An unknown or ended id is refused.
	for _, id := range []string{"L-zzzzzz", old} {
		before := p.ledger()
		text, isErr := p.remember("Pin the date library's version.", `"supersedes":"`+id+`"`)
		if !isErr || !strings.Contains(text, `"supersedes"`) || !strings.Contains(text, id) {
			t.Errorf("supersedes %s gave %q", id, text)
		}
		if p.ledger() != before {
			t.Errorf("supersedes %s changed the ledger", id)
		}
	}
}

// shop is a CLAUDE.md with a line about the package manager.
const shop = "# Shop\n\n- Use npm for package management.\n- Write tests next to the code they test.\n"

// TestRememberReplacesALine: a learning close to a line of an instruction
// file is refused with the line as file:line; superseding the line
// records the learning and asks Claude to replace the line with it.
func TestRememberReplacesALine(t *testing.T) {
	p := newProject(t)
	p.writeFile("CLAUDE.md", shop)
	text, isErr := p.remember("Use pnpm for package management.", "")
	p.refused(text, isErr, "", "CLAUDE.md:3")
	if !strings.Contains(text, "CLAUDE.md:3, a line of CLAUDE.md: Use npm for package management.") {
		t.Errorf("the refusal does not quote the line:\n%s", text)
	}

	text, isErr = p.remember("Use pnpm for package management.", `"supersedes":"CLAUDE.md:3"`)
	if isErr {
		t.Fatal(text)
	}
	e := p.only()
	for _, want := range []string{
		"It replaces line 3 of CLAUDE.md, which says: Use npm for package management.",
		"Edit CLAUDE.md now to replace that line with this one, keeping the id:\n- Use pnpm for package management. (" + e.ID + ")",
		"approve the edit",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the result does not say %q:\n%s", want, text)
		}
	}

	// A line said to be distinct, its key written another way, lets the
	// learning in.
	d := newProject(t)
	d.writeFile("CLAUDE.md", shop)
	d.mustRemember("Use pnpm for package management.", `"distinct_from":[" CLAUDE.md:03 "]`)

	// Lines are only for a learning an instruction file can hold.
	q := newProject(t)
	q.writeFile("CLAUDE.md", "- Never push to main.\n")
	q.mustRemember("Never push to main.", `"applies_to":"commands git push"`)

	// A line that is not there, or of a file that is no instruction file,
	// is refused.
	for _, key := range []string{"CLAUDE.md:9", "CLAUDE.md:2", "README.md:1", "../CLAUDE.md:3"} {
		r := newProject(t)
		r.writeFile("CLAUDE.md", shop)
		r.writeFile("README.md", "- Use npm for package management.\n")
		text, isErr := r.remember("Use pnpm for package management.", `"supersedes":"`+key+`"`)
		if !isErr || !strings.Contains(text, "no line of an instruction file") {
			t.Errorf("supersedes %s gave %q", key, text)
		}
		if r.ledger() != "" {
			t.Errorf("supersedes %s wrote the ledger", key)
		}
	}
}

// TestRememberReplacesALearningsLine: superseding a learning that lives in
// an instruction file, by its id or by its line, asks Claude to replace
// the line; the line itself is no candidate of its own.
func TestRememberReplacesALearningsLine(t *testing.T) {
	for _, by := range []string{"id", "line"} {
		t.Run(by, func(t *testing.T) {
			p := newProject(t)
			old := p.mustRemember("Use npm for package management.", "")
			p.writeFile("CLAUDE.md", "# Shop\n\n- Use npm for package management. ("+old+")\n")
			before := p.ledger()
			text, isErr := p.remember("Use pnpm for package management.", "")
			p.refused(text, isErr, before, old)
			if strings.Contains(text, "CLAUDE.md:3") {
				t.Errorf("the learning's line is a candidate of its own:\n%s", text)
			}
			key := old
			if by == "line" {
				key = "CLAUDE.md:3"
			}
			text, isErr = p.remember("Use pnpm for package management.", `"supersedes":"`+key+`"`)
			if isErr {
				t.Fatal(text)
			}
			if !strings.Contains(text, "in place of "+old) || !strings.Contains(text, "Edit CLAUDE.md now to replace that line") {
				t.Errorf("the result does not replace %s and its line:\n%s", old, text)
			}
		})
	}
}

// TestRememberProposesTheMove is #45: a permanent learning that applies
// everywhere or to paths is to move into the instruction file Claude
// Code loads; one with an end condition or a guard, or scoped to
// commands or tasks, never is.
func TestRememberProposesTheMove(t *testing.T) {
	p := newProject(t)
	text, isErr := p.remember("Indent Go files with tabs.", "")
	if isErr {
		t.Fatal(text)
	}
	id := p.only().ID
	if want := "Edit CLAUDE.md now to add this line where it fits, keeping the id:\n- Indent Go files with tabs. (" + id + ")"; !strings.Contains(text, want) {
		t.Errorf("the result does not propose the line:\n%s", text)
	}

	text, isErr = p.remember("Validate request bodies with zod.", `"applies_to":"paths src/api/"`)
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{"Edit .claude/rules/src-api.md now", "---\npaths:\n  - \"src/api/**\"\n---\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("the result does not say %q:\n%s", want, text)
		}
	}

	for _, extra := range []string{
		`"until":"date 2099-01-01"`,
		`"until":"\"the client signs off\""`,
		`"applies_to":"commands git push"`,
		`"applies_to":"tasks migration"`,
	} {
		q := newProject(t)
		text, isErr := q.remember("Keep the release notes short.", extra)
		if isErr {
			t.Fatal(text)
		}
		if strings.Contains(text, "Edit ") {
			t.Errorf("with %s the result proposes a move:\n%s", extra, text)
		}
	}
}

// TestMoveText: the proposal for each kind of learning and line.
func TestMoveText(t *testing.T) {
	e := ledger.Entry{ID: "L-move01", Statement: "Use pnpm."}
	guarded := e
	guarded.Guard = ledger.Guard{Mode: ledger.Remind}
	paths := e
	paths.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**"}}
	commands := e
	commands.AppliesTo = ledger.Scope{Kind: ledger.Commands, Items: []string{"npm"}}
	root := &stale.Line{File: "CLAUDE.md", Number: 3, Text: "Use npm."}
	rules := &stale.Line{File: ".claude/rules/src-api.md", Number: 6, Text: "Use npm."}
	for i, tc := range []struct {
		e       ledger.Entry
		line    *stale.Line
		want    []string
		notWant []string
	}{
		{e, nil, []string{"Edit CLAUDE.md now to add"}, []string{"replace"}},
		{guarded, nil, nil, []string{"Edit"}},
		// A learning that replaces a line takes its place, whatever its
		// scope.
		{guarded, root, []string{"Edit CLAUDE.md now to replace that line with this one, keeping the id:\n- Use pnpm. (L-move01)"}, []string{"remove"}},
		{commands, root, []string{"Edit CLAUDE.md now to replace that line"}, []string{"remove"}},
		{e, root, []string{"Edit CLAUDE.md now to replace that line with this one, keeping the id:\n- Use pnpm. (L-move01)"}, nil},
		{paths, root, []string{"Edit CLAUDE.md now to remove that line.", "Edit .claude/rules/src-api.md now"}, nil},
		{paths, rules, []string{"Edit .claude/rules/src-api.md now to replace that line"}, nil},
		{e, rules, []string{"Edit .claude/rules/src-api.md now to remove that line.", "Edit CLAUDE.md now to add"}, nil},
	} {
		got := moveText(tc.e, tc.line)
		for _, w := range tc.want {
			if !strings.Contains(got, w) {
				t.Errorf("%d: moveText does not say %q:\n%s", i, w, got)
			}
		}
		for _, w := range tc.notWant {
			if strings.Contains(got, w) {
				t.Errorf("%d: moveText says %q:\n%s", i, w, got)
			}
		}
	}
}

// TestRememberRefusesSecretsInKeys: distinct_from is checked for secrets
// like every other argument.
func TestRememberRefusesSecretsInKeys(t *testing.T) {
	p := newProject(t)
	token := "gh" + "p_" + strings.Repeat("Zq8vLmN3pX2w", 3)
	text, isErr := p.remember("Use pnpm.", fmt.Sprintf(`"distinct_from":[%q]`, token))
	if !isErr || !strings.Contains(text, "secret") || strings.Contains(text, "Zq8vLmN3pX2w") {
		t.Errorf("got %q, want a refusal for a secret that does not hold it", text)
	}
	if p.ledger() != "" {
		t.Error("the ledger was written")
	}
}

// TestEndProposesRemovingTheLine: ending a learning that lives in an
// instruction file asks Claude to remove its line.
func TestEndProposesRemovingTheLine(t *testing.T) {
	p := newProject(t)
	id := p.mustRemember("Indent Go files with tabs.", "")
	other := p.mustRemember("Keep the changelog current.", "")
	p.writeFile("CLAUDE.md", "# Go\n\n- Indent Go files with tabs. ("+id+")\n")
	text, isErr := p.call("end", `{"id":"`+id+`","reason":"We use gofmt's defaults now."}`)
	if isErr {
		t.Fatal(text)
	}
	if want := "It lives in CLAUDE.md, on line 3, which says: Indent Go files with tabs. (" + id + ")\nEdit CLAUDE.md now to remove that line"; !strings.Contains(text, want) {
		t.Errorf("the result does not ask to remove the line:\n%s", text)
	}
	text, isErr = p.call("end", `{"id":"`+other+`","reason":"Release notes replace it."}`)
	if isErr || strings.Contains(text, "Edit") {
		t.Errorf("ending a learning no file holds gave %q", text)
	}
}

// TestAuditTool is #46: a clean project gives no finding; a duplicated
// line and a file over its budget are each reported with file and line.
func TestAuditTool(t *testing.T) {
	p := newProject(t)
	p.writeFile("CLAUDE.md", "# Shop\n\n- Use pnpm.\n")
	p.mustRemember("Never push to main.", `"applies_to":"commands git push"`)
	if text, isErr := p.call("audit", `{}`); isErr || !strings.HasPrefix(text, "No findings") {
		t.Errorf("a clean project gave %q", text)
	}

	var b strings.Builder
	b.WriteString("# Shop\n\n- Use pnpm.\n")
	for i := range 200 {
		fmt.Fprintf(&b, "- Plan %d costs %d euros.\n", i, 10+i)
	}
	b.WriteString("- use PNPM\n")
	p.writeFile("CLAUDE.md", b.String())
	text, isErr := p.call("audit", `{}`)
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{
		"Findings on the instruction files and LEARNINGS.md (2):",
		"\n- CLAUDE.md: has 204 lines, over its budget of 200",
		"\n- CLAUDE.md line 204: says what line 3 says: use PNPM",
		"Propose the fixes to the person.",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("the audit does not say %q:\n%s", want, text)
		}
	}
	// It changes nothing.
	before := p.ledger()
	if p.call("audit", `{}`); p.ledger() != before {
		t.Error("audit changed the ledger")
	}

	// It lists 50 findings at most, and counts the rest.
	b.Reset()
	for range 60 {
		b.WriteString("- Use pnpm.\n")
	}
	p.writeFile("CLAUDE.md", b.String())
	text, _ = p.call("audit", `{}`)
	if n := strings.Count(text, "\n- "); n != 50 || !strings.Contains(text, "\n9 more findings are not listed here") {
		t.Errorf("with 59 findings the audit lists %d:\n%s", n, text)
	}

	// A ledger with a line the parser cannot read is still audited, with a
	// note.
	p.write(p.ledger() + "### L-bad001 · rule\nBroken.\n")
	text, _ = p.call("audit", `{}`)
	if !strings.Contains(text, "LEARNINGS.md has lines the plugin cannot read") {
		t.Errorf("the audit of a partly readable ledger:\n%s", text)
	}
}

// TestRememberSupersedesAStatementLine: a line that says a learning's
// statement, without its id, is that learning: it is no candidate of its
// own, and superseding the line supersedes the learning.
func TestRememberSupersedesAStatementLine(t *testing.T) {
	for _, by := range []string{"id", "line"} {
		t.Run(by, func(t *testing.T) {
			p := newProject(t)
			old := p.mustRemember("Use date-fns for dates and times.", "")
			p.writeFile("CLAUDE.md", "# Shop\n\n- Use date-fns for dates and times.\n")
			key := old
			if by == "line" {
				key = "CLAUDE.md:3"
			}
			text, isErr := p.remember("Use date-fns for dates, times and durations.", `"supersedes":"`+key+`"`)
			if isErr {
				t.Fatalf("superseding by %s: %s", by, text)
			}
			if !strings.Contains(text, "in place of "+old) || !strings.Contains(text, "replace that line") {
				t.Errorf("the result does not supersede %s and replace its line:\n%s", old, text)
			}
			for _, e := range p.entries() {
				if e.ID == old && e.Ended.IsZero() {
					t.Errorf("%s is still active next to what replaced it", old)
				}
			}
		})
	}
}
