package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// guardLedger holds rules of every scope, one of them blocked, and one
// that has ended.
const guardLedger = "# Learnings\n\n## Active\n\n" +
	"### L-npm001 · rule\nNever run npm install; this project uses pnpm.\n\n" +
	"- Why: npm writes a lockfile pnpm does not read.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: commands `npm install`\n\n" +
	"### L-gen001 · rule\nNever edit the generated client by hand.\n\n" +
	"- Why: It is generated from the schema.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: paths `src/gen/**`\n- Guard: remind\n\n" +
	"### L-blk001 · rule\nNever force-push.\n\n" +
	"- Why: Others build on the branches.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: commands `git push -f`, `git push --force`\n- Guard: block since 2026-11-30\n\n" +
	"### L-evr001 · rule\nWrite commit messages in English.\n\n" +
	"- Why: The team reads English.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n\n" +
	"### L-tsk001 · rule\nEvery migration needs a down step.\n\n" +
	"- Why: Rollbacks run the down steps.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: tasks `migration`\n\n" +
	"## Ended\n\n" +
	"### L-0ld001 · rule\nUse joi.\n\n" +
	"- Why: It was there.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-10-01\n- Applies to: commands `npm i joi`\n- Ended: 2026-11-01, superseded by L-zzzzzz\n"

const guardClaudeMD = "# Shop\n\n" +
	"- Never run `npm publish` by hand; the release job publishes.\n" +
	"- Use pnpm.\n\n" +
	"```\n- Never run `make clean` in CI.\n```\n"

// guardProject is a project with guardLedger and guardClaudeMD.
func guardProject(t *testing.T) *project {
	t.Helper()
	p := newProject(t)
	p.write(guardLedger)
	if err := os.WriteFile(filepath.Join(p.dir, "CLAUDE.md"), []byte(guardClaudeMD), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// learningOf returns the learning id of p's ledger.
func (p *project) learningOf(id string) ledger.Entry {
	p.t.Helper()
	for _, e := range p.entries() {
		if e.ID == id {
			return e
		}
	}
	p.t.Fatalf("no learning %s in:\n%s", id, p.ledger())
	return ledger.Entry{}
}

func today() string { return ledger.DateOf(time.Now()).String() }

func TestGuardTool(t *testing.T) {
	for _, tc := range []struct {
		name, args, id, want string
		says                 []string
	}{
		{"remind", `{"id":"L-npm001","mode":"remind"}`, "L-npm001", "remind", []string{"L-npm001", "Never run npm install"}},
		{"block now", `{"id":" L-npm001 ","mode":"block"}`, "L-npm001", "block since " + today(), []string{"L-npm001", "denied", "Never run npm install"}},
		{"block a reminder", `{"id":"L-gen001","mode":"block"}`, "L-gen001", "block since " + today(), []string{"L-gen001"}},
		{"block a block", `{"id":"L-blk001","mode":"block"}`, "L-blk001", "block since 2026-11-30", []string{"L-blk001", "2026-11-30"}},
		{"remind a reminder", `{"id":"L-gen001","mode":"remind"}`, "L-gen001", "remind", []string{"L-gen001"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := guardProject(t)
			text, isErr := p.call("guard", tc.args)
			if isErr {
				t.Fatalf("guard gave the error %q", text)
			}
			if got := p.learningOf(tc.id).Guard.String(); got != tc.want {
				t.Errorf("the guard is %q, want %q", got, tc.want)
			}
			for _, s := range tc.says {
				if !strings.Contains(text, s) {
					t.Errorf("the result %q lacks %q", text, s)
				}
			}
		})
	}
}

// TestGuardFromAnInstruction is A6.2's tool call: a rule that is only a
// line of CLAUDE.md becomes a learning with a guard that blocks at once.
func TestGuardFromAnInstruction(t *testing.T) {
	for _, quoted := range []string{
		"- Never run `npm publish` by hand; the release job publishes.",
		"Never run `npm publish` by hand; the release job publishes.",
		"  never run `npm publish`  by hand;\nthe release job publishes. ",
	} {
		p := guardProject(t)
		text, isErr := p.call("guard", `{"instruction":`+jsonString(quoted)+`,"applies_to":"commands npm publish","mode":"block","said_by":"Ana","why":"The release job signs the package."}`)
		if isErr {
			t.Fatalf("%q: guard gave the error %q", quoted, text)
		}
		var e ledger.Entry
		for _, x := range p.entries() {
			if x.Statement == "Never run `npm publish` by hand; the release job publishes." {
				e = x
			}
		}
		want := ledger.Entry{
			ID: e.ID, Kind: ledger.Rule, Statement: "Never run `npm publish` by hand; the release job publishes.",
			Why: "The release job signs the package.", SaidBy: "Ana", RecordedBy: "Sam", On: ledger.DateOf(time.Now()),
			AppliesTo: ledger.Scope{Kind: ledger.Commands, Items: []string{"npm publish"}},
			Guard:     ledger.Guard{Mode: ledger.Block, Since: ledger.DateOf(time.Now())},
		}
		if e.ID == "L-npm001" || !equalEntries(e, want) {
			t.Errorf("%q: the new learning is %+v, want %+v", quoted, e, want)
		}
		if !strings.Contains(text, e.ID) || !strings.Contains(text, "denied") {
			t.Errorf("%q: the result %q", quoted, text)
		}
	}

	// Without a reason, the line itself is the reason; a learning that
	// already holds the line is guarded, not recorded twice.
	p := guardProject(t)
	if text, isErr := p.call("guard", `{"instruction":"Never run `+"`npm publish`"+` by hand; the release job publishes.","applies_to":"commands `+"`npm publish`"+`","mode":"remind"}`); isErr {
		t.Fatal(text)
	}
	n := len(p.entries())
	var added ledger.Entry
	for _, e := range p.entries() {
		if e.Statement == "Never run `npm publish` by hand; the release job publishes." {
			added = e
		}
	}
	if added.Why != "It is written in CLAUDE.md, line 3." || added.SaidBy != "Sam" || added.Guard.Mode != ledger.Remind {
		t.Errorf("the learning is %+v", added)
	}
	if text, isErr := p.call("guard", `{"instruction":"- Never run `+"`npm publish`"+` by hand; the release job publishes.","applies_to":"commands npm publish","mode":"block"}`); isErr || !strings.Contains(text, added.ID) {
		t.Fatalf("guarding the line again gave %q, %v", text, isErr)
	}
	if got := len(p.entries()); got != n {
		t.Errorf("guarding the line again recorded it again: %d learnings, want %d", got, n)
	}
	if got := p.learningOf(added.ID).Guard.String(); got != "block since "+today() {
		t.Errorf("the guard is %q", got)
	}
	// Given another scope, it says the learning applies elsewhere, and
	// changes nothing.
	before := p.ledger()
	text, isErr := p.call("guard", `{"instruction":"Never run `+"`npm publish`"+` by hand; the release job publishes.","applies_to":"commands npm pub","mode":"block"}`)
	if !isErr || !strings.Contains(text, added.ID) || !strings.Contains(text, "commands `npm publish`") || !strings.Contains(text, "supersede") {
		t.Errorf("guarding the line with another scope gave %q, %v", text, isErr)
	}
	if p.ledger() != before {
		t.Errorf("guarding the line with another scope changed the ledger")
	}
}

func equalEntries(a, b ledger.Entry) bool {
	return a.ID == b.ID && a.Kind == b.Kind && a.Statement == b.Statement && a.Why == b.Why && a.SaidBy == b.SaidBy &&
		a.RecordedBy == b.RecordedBy && a.On == b.On && a.AppliesTo.String() == b.AppliesTo.String() &&
		a.Guard == b.Guard && a.Until == b.Until && len(a.Refs) == len(b.Refs) && a.Ended == b.Ended
}

func TestGuardToolRefuses(t *testing.T) {
	secret := "ghp_" + strings.Repeat("aB3dE5", 6)
	for _, tc := range []struct {
		name, args string
		want       []string // in the error
	}{
		{"lifting a block", `{"id":"L-blk001","mode":"remind"}`, []string{"L-blk001", "continual-learning unblock L-blk001", "person"}},
		{"a rule that applies everywhere", `{"id":"L-evr001","mode":"block"}`, []string{"only a model can judge"}},
		{"a rule scoped to a task", `{"id":"L-tsk001","mode":"remind"}`, []string{"only a model can judge"}},
		{"an ended rule", `{"id":"L-0ld001","mode":"block"}`, []string{"L-0ld001", "ended"}},
		{"an unknown id", `{"id":"L-zzzzzz","mode":"block"}`, []string{"L-zzzzzz", "recall"}},
		{"no mode", `{"id":"L-npm001"}`, []string{"mode"}},
		{"an unknown mode", `{"id":"L-npm001","mode":"off"}`, []string{"mode"}},
		{"neither id nor instruction", `{"mode":"block"}`, []string{"id", "instruction"}},
		{"both id and instruction", `{"id":"L-npm001","instruction":"Use pnpm.","applies_to":"commands npm","mode":"block"}`, []string{"id", "instruction"}},
		{"an instruction without applies_to", `{"instruction":"Use pnpm.","mode":"block"}`, []string{"applies_to"}},
		{"an instruction that applies everywhere", `{"instruction":"Use pnpm.","applies_to":"everywhere","mode":"block"}`, []string{"only a model can judge"}},
		{"a pattern that matches every command", `{"instruction":"Use pnpm.","applies_to":"commands *","mode":"block"}`, []string{"every"}},
		{"a pattern that matches every command, as a regular expression", `{"instruction":"Use pnpm.","applies_to":"commands /.*/","mode":"block"}`, []string{"every"}},
		{"a glob that matches every file", `{"instruction":"Use pnpm.","applies_to":"paths **","mode":"block"}`, []string{"every"}},
		{"an empty pattern", `{"instruction":"Use pnpm.","applies_to":"commands ` + "``" + `","mode":"block"}`, []string{"applies_to"}},
		{"a line no instruction file has", `{"instruction":"Never deploy on Fridays.","applies_to":"commands make deploy","mode":"block"}`, []string{"CLAUDE.md", "quote"}},
		{"a line in fenced code", `{"instruction":"- Never run ` + "`make clean`" + ` in CI.","applies_to":"commands make clean","mode":"block"}`, []string{"quote"}},
		{"a secret in the reason", `{"instruction":"Use pnpm.","applies_to":"commands npm install","mode":"block","why":"token ` + secret + `"}`, []string{"secret"}},
		{"an email address", `{"instruction":"Use pnpm.","applies_to":"commands npm install","mode":"block","said_by":"ana@example.com"}`, []string{"email"}},
		{"not an object", `[1]`, []string{"arguments"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := guardProject(t)
			text, isErr := p.call("guard", tc.args)
			if !isErr {
				t.Fatalf("guard gave %q, want an error", text)
			}
			if !strings.HasPrefix(text, "not guarded") {
				t.Errorf("the error %q does not start with not guarded", text)
			}
			for _, w := range tc.want {
				if !strings.Contains(text, w) {
					t.Errorf("the error %q lacks %q", text, w)
				}
			}
			if strings.Contains(text, secret) {
				t.Errorf("the error repeats the secret: %q", text)
			}
			if p.ledger() != guardLedger {
				t.Errorf("the ledger changed:\n%s", p.ledger())
			}
		})
	}
}

// TestNoToolLiftsABlock: end and remember's supersedes refuse a blocked
// rule, since ending it would lift its block; the person ends it in a
// terminal.
func TestNoToolLiftsABlock(t *testing.T) {
	p := guardProject(t)
	for _, call := range []struct{ tool, args string }{
		{"end", `{"id":"L-blk001","reason":"The person said force-pushing is fine now."}`},
		{"remember", `{"kind":"rule","statement":"Force-push when you need to.","why":"The person said so.","applies_to":"everywhere","supersedes":"L-blk001"}`},
	} {
		text, isErr := p.call(call.tool, call.args)
		if !isErr || !strings.Contains(text, "blocked") || !strings.Contains(text, "continual-learning end L-blk001") {
			t.Errorf("%s gave %q, %v; want a refusal that says the person ends it", call.tool, text, isErr)
		}
	}
	if p.ledger() != guardLedger {
		t.Errorf("the ledger changed:\n%s", p.ledger())
	}
	// A rule in remind mode can still end, and be superseded.
	if text, isErr := p.call("end", `{"id":"L-gen001","reason":"The client is no longer generated."}`); isErr {
		t.Errorf("ending a rule in remind mode gave %q", text)
	}
	q := guardProject(t)
	if text, isErr := q.call("remember", `{"kind":"rule","statement":"Edit the generated client only through the generator.","why":"The person said so.","applies_to":"paths src/gen/**","supersedes":"L-gen001"}`); isErr {
		t.Errorf("superseding a rule in remind mode gave %q", text)
	}
}
