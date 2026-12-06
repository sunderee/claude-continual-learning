package tools

import (
	"encoding/json/v2"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// project is a project folder for the tools' tests, with the environment
// git and the secret check read.
type project struct {
	t       *testing.T
	dir     string
	environ []string
}

// newProject returns an empty project whose git user is Sam.
func newProject(t *testing.T) *project {
	t.Helper()
	gittest.Need(t)
	environ, _ := gittest.Env(t)
	dir := t.TempDir()
	gittest.Run(t, dir, environ, "config", "--global", "user.name", "Sam")
	return &project{t: t, dir: dir, environ: environ}
}

// call calls the named tool of the project with args, a JSON object, and
// returns its text and whether it is an error.
func (p *project) call(name, args string) (string, bool) {
	p.t.Helper()
	for _, tool := range ForProject(p.dir, p.environ) {
		if tool.Name == name {
			text, err := tool.Call(p.t.Context(), []byte(args))
			if err != nil {
				return err.Error(), true
			}
			return text, false
		}
	}
	p.t.Fatalf("no tool %s", name)
	return "", false
}

// ledger returns LEARNINGS.md, or "" if there is none.
func (p *project) ledger() string {
	p.t.Helper()
	data, err := os.ReadFile(filepath.Join(p.dir, ledger.File))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		p.t.Fatal(err)
	}
	return string(data)
}

// write sets LEARNINGS.md to content.
func (p *project) write(content string) {
	p.t.Helper()
	if err := os.WriteFile(filepath.Join(p.dir, ledger.File), []byte(content), 0o600); err != nil {
		p.t.Fatal(err)
	}
}

// entries returns the learnings LEARNINGS.md holds, failing on a line the
// parser cannot read.
func (p *project) entries() []ledger.Entry {
	p.t.Helper()
	l, err := ledger.Parse([]byte(p.ledger()))
	if err != nil {
		p.t.Fatalf("%v\n%s", err, p.ledger())
	}
	return l.Entries
}

// only returns the one learning LEARNINGS.md holds.
func (p *project) only() ledger.Entry {
	p.t.Helper()
	e := p.entries()
	if len(e) != 1 {
		p.t.Fatalf("%d learnings, want 1:\n%s", len(e), p.ledger())
	}
	return e[0]
}

// isToday reports whether d is today, or yesterday for a test that ran
// over midnight.
func isToday(d ledger.Date) bool {
	now := time.Now()
	return d == ledger.DateOf(now) || d == ledger.DateOf(now.AddDate(0, 0, -1))
}

func TestRememberFullCall(t *testing.T) {
	p := newProject(t)
	text, isErr := p.call("remember", `{
		"kind": "rule",
		"statement": "Leave src/web/pricing/ alone.",
		"why": "The redesign branch rewrites it, so edits would conflict.",
		"said_by": "Ana",
		"applies_to": "paths `+"`src/web/pricing/**`"+`",
		"until": "branch `+"`redesign`"+` is merged",
		"refs": ["src/web/pricing/"]
	}`)
	if isErr {
		t.Fatalf("error: %s", text)
	}
	e := p.only()
	want := ledger.Entry{
		ID: e.ID, Kind: ledger.Rule, Statement: "Leave src/web/pricing/ alone.",
		Why: "The redesign branch rewrites it, so edits would conflict.", SaidBy: "Ana", RecordedBy: "Sam", On: e.On,
		AppliesTo: ledger.Scope{Kind: ledger.Paths, Items: []string{"src/web/pricing/**"}},
		Until:     ledger.Until{Kind: ledger.UntilMerged, Arg: "redesign"},
		Refs:      []string{"src/web/pricing/"},
	}
	if !entriesEqual(e, want) {
		t.Errorf("recorded %+v\nwant %+v", e, want)
	}
	if !isToday(e.On) {
		t.Errorf("recorded on %v, want today", e.On)
	}
	// The result gives the id and asks for a one-line mention.
	if !strings.Contains(text, e.ID) || !strings.Contains(text, "one line") {
		t.Errorf("result %q does not give the id and ask for a one-line mention", text)
	}
	if !Recorded(text) {
		t.Errorf("Recorded(%q) = false", text)
	}
}

func TestRememberMinimalCall(t *testing.T) {
	p := newProject(t)
	text, isErr := p.call("remember", `{"kind":"decision","statement":"Use date-fns for dates.","why":"moment.js is too heavy.","applies_to":"everywhere"}`)
	if isErr {
		t.Fatalf("error: %s", text)
	}
	e := p.only()
	want := ledger.Entry{ID: e.ID, Kind: ledger.Decision, Statement: "Use date-fns for dates.", Why: "moment.js is too heavy.", SaidBy: "Sam", RecordedBy: "Sam", On: e.On}
	if !entriesEqual(e, want) {
		t.Errorf("recorded %+v\nwant %+v", e, want)
	}
	// With applies_to left out, it applies everywhere too.
	q := newProject(t)
	if text, isErr := q.call("remember", `{"kind":"rule","statement":"Use pnpm.","why":"The lockfile is pnpm's."}`); isErr {
		t.Fatalf("without applies_to: %s", text)
	}
	if e := q.only(); e.AppliesTo.Kind != ledger.Everywhere {
		t.Errorf("without applies_to, the scope is %v", e.AppliesTo)
	}
}

// TestRememberForgivesMissingBackticks: a scope or an end condition written
// without the backticks the ledger needs is read as if it had them.
func TestRememberForgivesMissingBackticks(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		scope      ledger.Scope
		until      ledger.Until
	}{
		{"paths", `"applies_to":"paths src/api/**, src/db/**"`, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**", "src/db/**"}}, ledger.Until{}},
		{"paths by spaces", `"applies_to":"paths src/api/** src/db/**"`, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**", "src/db/**"}}, ledger.Until{}},
		{"commands", `"applies_to":"commands npm install, npm i"`, ledger.Scope{Kind: ledger.Commands, Items: []string{"npm install", "npm i"}}, ledger.Until{}},
		{"a command as a regular expression", "\"applies_to\":\"commands `/npm (test|ci) && x/`\"", ledger.Scope{Kind: ledger.Commands, Items: []string{"/npm (test|ci) && x/"}}, ledger.Until{}},
		{"tasks", `"applies_to":"tasks writing migrations"`, ledger.Scope{Kind: ledger.Tasks, Items: []string{"writing migrations"}}, ledger.Until{}},
		{"a branch", `"until":"branch redesign is merged"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilMerged, Arg: "redesign"}},
		{"a tag", `"until":"tag v2.* exists"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilTag, Arg: "v2.*"}},
		{"a path that exists", `"until":"path src/new.ts exists"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilExists, Arg: "src/new.ts"}},
		{"a path that is gone", `"until":"path src/old/ is gone"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilGone, Arg: "src/old/"}},
		{"a date", `"until":"date 2027-01-31"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilDate, Date: ledger.Date{Year: 2027, Month: time.January, Day: 31}}},
		{"a condition in quotes", `"until":"\"the client signs off\""`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilConfirmed, Arg: "the client signs off"}},
		// The first word's letter case is forgiven, as for applies_to.
		{"a capital scope word", `"applies_to":"Paths src/api/**"`, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**"}}, ledger.Until{}},
		{"a capital date", `"until":"Date 2027-01-31"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilDate, Date: ledger.Date{Year: 2027, Month: time.January, Day: 31}}},
		{"a capital branch", `"until":"Branch redesign is merged"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilMerged, Arg: "redesign"}},
		{"a capital tag in backticks", "\"until\":\"TAG `v2.*` exists\"", ledger.Scope{}, ledger.Until{Kind: ledger.UntilTag, Arg: "v2.*"}},
		{"a capital path", `"until":"PATH src/old/ is gone"`, ledger.Scope{}, ledger.Until{Kind: ledger.UntilGone, Arg: "src/old/"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t)
			text, isErr := p.call("remember", `{"kind":"rule","statement":"Keep it.","why":"It matters.",`+tc.args+`}`)
			if isErr {
				t.Fatalf("error: %s", text)
			}
			e := p.only()
			if e.AppliesTo.Kind != tc.scope.Kind || !slices.Equal(e.AppliesTo.Items, tc.scope.Items) || e.Until != tc.until {
				t.Errorf("recorded scope %v and until %v, want %v and %v", e.AppliesTo, e.Until, tc.scope, tc.until)
			}
		})
	}
}

func TestRememberSupersedes(t *testing.T) {
	p := newProject(t)
	old, isErr := p.call("remember", `{"kind":"decision","statement":"Use moment.js for dates.","why":"It was already in the project."}`)
	if isErr {
		t.Fatal(old)
	}
	oldID := p.only().ID
	text, isErr := p.call("remember", `{"kind":"decision","statement":"Use date-fns for dates.","why":"moment.js is too heavy.","supersedes":"`+oldID+`"}`)
	if isErr {
		t.Fatalf("error: %s", text)
	}
	entries := p.entries()
	if len(entries) != 2 || entries[0].Statement != "Use date-fns for dates." || !entries[0].Ended.IsZero() ||
		entries[1].ID != oldID || !strings.HasPrefix(entries[1].Ended.Reason, "superseded by "+entries[0].ID) {
		t.Errorf("the ledger after supersedes:\n%s", p.ledger())
	}
	if !strings.Contains(text, oldID) {
		t.Errorf("result %q does not name the learning it replaced", text)
	}
}

// TestRememberRefuses: a call the ledger cannot take returns an error that
// names the field, and nothing is written.
func TestRememberRefuses(t *testing.T) {
	for _, tc := range []struct {
		name, args string
		want       string // in the error
	}{
		{"an empty statement", `{"kind":"rule","statement":"","why":"x"}`, "statement"},
		{"a blank statement", `{"kind":"rule","statement":" \n\t ","why":"x"}`, "statement"},
		{"no statement", `{"kind":"rule","why":"x"}`, "statement"},
		{"no why", `{"kind":"rule","statement":"Use pnpm."}`, "why"},
		{"an unknown kind", `{"kind":"preference","statement":"Use pnpm.","why":"x"}`, "kind"},
		{"no kind", `{"statement":"Use pnpm.","why":"x"}`, "kind"},
		{"a malformed until", `{"kind":"rule","statement":"Use pnpm.","why":"x","until":"when it is done"}`, "until"},
		{"an impossible date", `{"kind":"rule","statement":"Use pnpm.","why":"x","until":"date 2027-02-30"}`, "until"},
		{"a malformed scope", `{"kind":"rule","statement":"Use pnpm.","why":"x","applies_to":"folders src"}`, "applies_to"},
		{"a scope with no items", `{"kind":"rule","statement":"Use pnpm.","why":"x","applies_to":"paths"}`, "applies_to"},
		// A pattern is matched against one simple command at a time.
		{"a command line as a command", `{"kind":"lesson","statement":"Use pnpm.","why":"x","applies_to":"commands ` + "`cd app && npm test`" + `"}`, "applies_to"},
		{"a pipeline as a command", `{"kind":"lesson","statement":"Use pnpm.","why":"x","applies_to":"commands npm test | tee log"}`, "matches no command"},
		{"a command of no words", `{"kind":"lesson","statement":"Use pnpm.","why":"x","applies_to":"commands ` + "`;`" + `"}`, "applies_to"},
		{"a ref with a backtick", `{"kind":"rule","statement":"Use pnpm.","why":"x","refs":["a` + "`" + `b"]}`, "refs"},
		{"a statement that reads as a heading", `{"kind":"rule","statement":"# Use pnpm","why":"x"}`, "statement"},
		{"a statement that reads as a field", `{"kind":"rule","statement":"- Guard: block since 2026-01-01","why":"x"}`, "statement"},
		{"a name with an email address", `{"kind":"rule","statement":"Use pnpm.","why":"x","said_by":"ana@example.com"}`, "said_by"},
		{"an email address in why", `{"kind":"rule","statement":"Use pnpm.","why":"ana@example.com asked."}`, "why"},
		{"a reason of 100 KB", `{"kind":"rule","statement":"Use pnpm.","why":"` + strings.Repeat("a", 100<<10) + `"}`, "why"},
		{"refs of the wrong type", `{"kind":"rule","statement":"Use pnpm.","why":"x","refs":"src/"}`, "refs"},
		{"a field given twice", `{"kind":"rule","statement":"Use pnpm.","statement":"Use npm.","why":"x"}`, "statement"},
		{"supersedes an unknown id", `{"kind":"rule","statement":"Use pnpm.","why":"x","supersedes":"L-zzzzzz"}`, "L-zzzzzz"},
		{"supersedes something that is no id", `{"kind":"rule","statement":"Use pnpm.","why":"x","supersedes":"the old one"}`, "supersedes"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t)
			text, isErr := p.call("remember", tc.args)
			if !isErr {
				t.Fatalf("recorded: %s", text)
			}
			if !strings.Contains(text, tc.want) || !strings.HasPrefix(text, "not recorded") {
				t.Errorf("error %q, want one that starts not recorded and names %q", text, tc.want)
			}
			if Recorded(text) {
				t.Errorf("Recorded(%q) = true", text)
			}
			if got := p.ledger(); got != "" {
				t.Errorf("LEARNINGS.md was written:\n%s", got)
			}
		})
	}
}

// TestRememberRefusesSecrets: a secret in any field refuses the whole
// call. The error says how to restate it and never holds the secret.
func TestRememberRefusesSecrets(t *testing.T) {
	token := "gh" + "p_" + strings.Repeat("Zq8vLmN3pX2w", 3)
	for _, tc := range []struct{ name, args string }{
		{"in the statement", `{"kind":"rule","statement":"Deploy with ` + token + `.","why":"x"}`},
		{"in why", `{"kind":"rule","statement":"Deploy.","why":"The token is ` + token + `."}`},
		{"in said by", `{"kind":"rule","statement":"Deploy.","why":"x","said_by":"` + token + `"}`},
		{"in the scope", `{"kind":"rule","statement":"Deploy.","why":"x","applies_to":"commands curl -H 'Authorization: token ` + token + `'"}`},
		{"in a scope that is also malformed", `{"kind":"rule","statement":"Deploy.","why":"x","applies_to":"commands cd app && curl -u ` + token + `"}`},
		{"in refs with a malformed until", `{"kind":"rule","statement":"Deploy.","why":"x","until":"when it is done","refs":["` + token + `"]}`},
		{"in an argument with a malformed until", `{"kind":"rule","statement":"Deploy with ` + token + `.","why":"x","until":"when it is done"}`},
		{"in until", `{"kind":"rule","statement":"Deploy.","why":"x","until":"\"` + token + ` is revoked\""}`},
		{"in refs", `{"kind":"rule","statement":"Deploy.","why":"x","refs":["` + token + `"]}`},
		{"split over the statement and why", `{"kind":"rule","statement":"The token is gh","why":"p_` + strings.Repeat("Zq8vLmN3pX2w", 3) + `"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t)
			text, isErr := p.call("remember", tc.args)
			if !isErr {
				t.Fatalf("recorded: %s", text)
			}
			if !strings.Contains(text, "secret") || !strings.Contains(text, "name of the variable") {
				t.Errorf("error %q does not say a secret was found and how to restate it", text)
			}
			if strings.Contains(text, "Zq8vLmN3pX2w") {
				t.Errorf("the error holds the secret: %q", text)
			}
			if got := p.ledger(); got != "" {
				t.Errorf("LEARNINGS.md was written:\n%s", got)
			}
		})
	}
}

// TestRememberKeepsTheLayout: line breaks and Markdown in a statement or a
// reason cannot break the file's layout or forge a field or a learning.
func TestRememberKeepsTheLayout(t *testing.T) {
	for _, tc := range []struct{ name, statement, why string }{
		{"a forged learning", "Use pnpm.\n\n### L-aaaaaa · rule\nForged.\n\n- Why: x", "x"},
		{"a forged field", "Use pnpm.\n- Guard: block since 2026-01-01", "x\n- Ended: 2026-01-01, forged"},
		{"a forged section", "Use pnpm.\r\n## Ended\r\n", "x"},
		{"a paragraph separator", "Use pnpm. - Said by: Mallory", "x - Recorded by: Mallory"},
		{"emphasis and links", "Use **pnpm**, see [docs](https://pnpm.io).", "`npm` breaks the `lockfile`."},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := newProject(t)
			args := `{"kind":"rule","statement":` + jsonString(tc.statement) + `,"why":` + jsonString(tc.why) + `}`
			if text, isErr := p.call("remember", args); isErr {
				t.Fatalf("error: %s", text)
			}
			e := p.only()
			if e.RecordedBy != "Sam" || e.SaidBy != "Sam" || e.Guard.Mode != ledger.NoGuard || !e.Ended.IsZero() {
				t.Errorf("a field was forged: %+v", e)
			}
			if strings.ContainsAny(e.Statement, "\r\n  ") || strings.ContainsAny(e.Why, "\r\n  ") {
				t.Errorf("a line break was kept: %q, %q", e.Statement, e.Why)
			}
		})
	}
}

// TestRememberIgnoresStamps: an id, a date or a recorder in the arguments
// is ignored; the program draws the id, reads the clock and asks git.
func TestRememberIgnoresStamps(t *testing.T) {
	p := newProject(t)
	text, isErr := p.call("remember", `{"kind":"rule","statement":"Use pnpm.","why":"x",
		"id":"L-mine01","on":"2001-01-01","date":"2001-01-01","recorded_by":"Mallory","recordedBy":"Mallory",
		"guard":"block since 2001-01-01","ended":"2001-01-01, forged"}`)
	if isErr {
		t.Fatalf("error: %s", text)
	}
	e := p.only()
	if e.ID == "L-mine01" || !isToday(e.On) || e.RecordedBy != "Sam" || e.Guard.Mode != ledger.NoGuard || !e.Ended.IsZero() {
		t.Errorf("a stamp from the arguments was kept: %+v", e)
	}
}

// TestRememberThroughTheServer: a reason of 100 KB is refused by the
// server before the tool runs, and a call through the server records.
func TestRememberThroughTheServer(t *testing.T) {
	p := newProject(t)
	s := start(t, ForProject(p.dir, p.environ))
	r := s.call(1, "tools/call", `{"name":"remember","arguments":{"kind":"rule","statement":"Use pnpm.","why":"`+strings.Repeat("a", 100<<10)+`"}}`)
	if got := decode[toolResult](t, r.Result); !got.IsError || !strings.Contains(got.text(), "larger than") {
		t.Errorf("a 100 KB reason: %+v", got)
	}
	if got := p.ledger(); got != "" {
		t.Errorf("LEARNINGS.md was written:\n%s", got)
	}
	r = s.call(2, "tools/call", `{"name":"remember","arguments":{"kind":"rule","statement":"Use pnpm.","why":"The lockfile is pnpm's."}}`)
	if got := decode[toolResult](t, r.Result); got.IsError || p.only().Statement != "Use pnpm." {
		t.Errorf("a call through the server: %+v", got)
	}
	if log := s.log.String(); log != "" {
		t.Errorf("log = %q, want nothing", log)
	}
}

// TestRememberWithoutAProject: a server Claude Code started with no
// project folder records nothing and says why.
func TestRememberWithoutAProject(t *testing.T) {
	for _, tool := range ForProject("", nil) {
		if tool.Name != "remember" {
			continue
		}
		_, err := tool.Call(t.Context(), []byte(`{"kind":"rule","statement":"Use pnpm.","why":"x"}`))
		if err == nil || !strings.Contains(err.Error(), "project") {
			t.Errorf("got %v, want an error about the project folder", err)
		}
	}
}

// entriesEqual compares two learnings field by field.
func entriesEqual(a, b ledger.Entry) bool {
	return a.ID == b.ID && a.Kind == b.Kind && a.Statement == b.Statement && a.Why == b.Why &&
		a.SaidBy == b.SaidBy && a.RecordedBy == b.RecordedBy && a.On == b.On &&
		a.AppliesTo.Kind == b.AppliesTo.Kind && slices.Equal(a.AppliesTo.Items, b.AppliesTo.Items) &&
		a.Until == b.Until && a.Guard == b.Guard && slices.Equal(a.Refs, b.Refs) && a.Ended == b.Ended
}

// jsonString returns s as a JSON string.
func jsonString(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(data)
}
