package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// recallLedger holds a learning of each scope and an ended one.
const recallLedger = "# Learnings\n\n## Active\n\n" +
	"### L-d4t3f5 · decision\nUse date-fns for dates, not moment.js.\n\n" +
	"- Why: moment.js is too heavy for the bundle.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n\n" +
	"### L-z0d1v4 · decision\nValidate request bodies with zod.\n\n" +
	"- Why: joi has no TypeScript types of its own.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-18\n" +
	"- Applies to: paths `src/api/**`\n\n" +
	"### L-pn9m4x · rule\nInstall packages with pnpm.\n\n" +
	"- Why: The lockfile is pnpm's.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-21\n" +
	"- Applies to: commands `npm install`, `npm i`\n- Until: branch `bun` is merged\n- Guard: remind\n\n" +
	"### L-r3g3x5 · rule\nMatch versions with the pattern a.*b( literally.\n\n" +
	"- Why: The release script greps for it.\n- Said by: Cy\n- Recorded by: Sam\n- On: 2026-11-22\n\n" +
	"## Ended\n\n" +
	"### L-m0m3nt · decision\nUse moment.js for dates.\n\n" +
	"- Why: It was already in the project.\n- Said by: Sam\n- Recorded by: Sam\n- On: 2026-10-01\n" +
	"- Ended: 2026-11-20, superseded by L-d4t3f5\n"

// ids returns the ids in a recall result, in order.
func ids(text string) []string {
	var out []string
	for line := range strings.Lines(text) {
		if id, _, ok := strings.Cut(line, " · "); ok && strings.HasPrefix(id, "L-") {
			out = append(out, id)
		}
	}
	return out
}

func TestRecall(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger)
	abs := filepath.Join(p.dir, "src", "api", "users", "create.ts")
	for _, tc := range []struct {
		name, args string
		want       []string
	}{
		{"words of a statement", `{"query":"date-fns"}`, []string{"L-d4t3f5"}},
		{"words of a reason", `{"query":"TypeScript types"}`, []string{"L-z0d1v4"}},
		{"a name", `{"query":"Ben"}`, []string{"L-z0d1v4"}},
		{"another case", `{"query":"DATE-FNS"}`, []string{"L-d4t3f5"}},
		{"ended learnings too", `{"query":"moment.js"}`, []string{"L-d4t3f5", "L-m0m3nt"}},
		{"the best match first", `{"query":"moment.js heavy bundle"}`, []string{"L-d4t3f5", "L-m0m3nt"}},
		{"a later learning that matches more words first", `{"query":"joi bundle typescript"}`, []string{"L-z0d1v4", "L-d4t3f5"}},
		{"a path under a glob", `{"path":"src/api/users/create.ts"}`, []string{"L-z0d1v4"}},
		{"an absolute path in the project", `{"path":` + jsonString(abs) + `}`, []string{"L-z0d1v4"}},
		{"a command", `{"command":"cd app && npm install lodash"}`, []string{"L-pn9m4x"}},
		{"a command and words", `{"command":"npm i","query":"lockfile"}`, []string{"L-pn9m4x"}},
		{"regular-expression characters as plain text", `{"query":"a.*b("}`, []string{"L-r3g3x5"}},
		{"nothing given lists every learning", `{}`, []string{"L-d4t3f5", "L-z0d1v4", "L-pn9m4x", "L-r3g3x5", "L-m0m3nt"}},

		{"no match", `{"query":"webpack"}`, nil},
		{"a path elsewhere", `{"path":"src/web/index.ts"}`, nil},
		{"a path outside the project", `{"path":"../src/api/x.ts"}`, nil},
		{"a command elsewhere", `{"command":"pnpm install"}`, nil},
		{"words that only match together with a path", `{"query":"date-fns","path":"src/api/x.ts"}`, nil},
		{"a regular expression that would match", `{"query":"zo.*d"}`, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			text, isErr := p.call("recall", tc.args)
			if isErr {
				t.Fatalf("error: %s", text)
			}
			if got := ids(text); fmt.Sprint(got) != fmt.Sprint(tc.want) {
				t.Errorf("recall(%s) gave %v, want %v:\n%s", tc.args, got, tc.want, text)
			}
			if len(tc.want) == 0 && !strings.Contains(text, "No learning") {
				t.Errorf("an empty result does not say so: %q", text)
			}
		})
	}
}

// TestRecallNamesProjectWideLearnings: a path or a command finds the
// learnings scoped to it, and the result says how many more apply
// everywhere, since those apply there too.
func TestRecallNamesProjectWideLearnings(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger)
	for _, args := range []string{`{"path":"src/web/index.ts"}`, `{"path":"src/api/x.ts"}`, `{"command":"npm install"}`} {
		text, isErr := p.call("recall", args)
		if isErr {
			t.Fatal(text)
		}
		if !strings.Contains(text, "2 active learnings apply everywhere") || !strings.Contains(text, "without a path or a command") {
			t.Errorf("recall(%s) does not count the learnings that apply everywhere:\n%s", args, text)
		}
	}
	for _, args := range []string{`{"query":"pnpm"}`, `{}`} {
		if text, _ := p.call("recall", args); strings.Contains(text, "apply everywhere") {
			t.Errorf("recall(%s) counts the learnings that apply everywhere, which it lists:\n%s", args, text)
		}
	}
}

// TestRecallGivesProvenance: each result carries the statement, who said
// it and recorded it, when, why, its scope and condition, and whether it
// is active or ended, and why it ended.
func TestRecallGivesProvenance(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger)
	text, isErr := p.call("recall", `{"query":"pnpm"}`)
	if isErr {
		t.Fatal(text)
	}
	for _, want := range []string{"L-pn9m4x · rule · active", "Install packages with pnpm.", "Why: The lockfile is pnpm's.",
		"Said by Ana", "recorded by Sam", "2026-11-21", "commands `npm install`, `npm i`", "branch `bun` is merged", "remind"} {
		if !strings.Contains(text, want) {
			t.Errorf("the result lacks %q:\n%s", want, text)
		}
	}
	text, _ = p.call("recall", `{"query":"already in the project"}`)
	for _, want := range []string{"L-m0m3nt · decision · ended 2026-11-20", "superseded by L-d4t3f5"} {
		if !strings.Contains(text, want) {
			t.Errorf("the result lacks %q:\n%s", want, text)
		}
	}
}

func TestRecallWithNoLedger(t *testing.T) {
	p := newProject(t)
	text, isErr := p.call("recall", `{"query":"pnpm"}`)
	if isErr || !strings.Contains(text, "No learning") {
		t.Errorf("got %q, %v; want a result that says no learning matches", text, isErr)
	}
	if p.ledger() != "" {
		t.Error("recall wrote LEARNINGS.md")
	}
}

// TestRecallLimit: a query that matches many learnings returns a limited
// number and says how many more there are.
func TestRecallLimit(t *testing.T) {
	p := newProject(t)
	var b strings.Builder
	b.WriteString("# Learnings\n\n## Active\n\n")
	for i := range 60 {
		fmt.Fprintf(&b, "### L-n%05d · rule\nKeep rule %d about pnpm.\n\n- Why: x.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n\n", i, i)
	}
	p.write(b.String())
	text, isErr := p.call("recall", `{"query":"pnpm"}`)
	if isErr {
		t.Fatal(text)
	}
	if got := len(ids(text)); got != maxRecall {
		t.Errorf("%d results, want %d", got, maxRecall)
	}
	if !strings.Contains(text, fmt.Sprintf("%d more", 60-maxRecall)) {
		t.Errorf("the result does not say how many more match:\n%s", text[len(text)-300:])
	}
}

// TestRecallWithUnreadableLines: the learnings that can be read are
// found, and the result says which lines could not be read.
func TestRecallWithUnreadableLines(t *testing.T) {
	p := newProject(t)
	p.write(strings.Replace(recallLedger, "- Said by: Ben\n", "- Said by: Ben\n- Owner: nobody\n", 1))
	text, isErr := p.call("recall", `{"query":"date-fns"}`)
	if isErr {
		t.Fatal(text)
	}
	if got := ids(text); fmt.Sprint(got) != "[L-d4t3f5]" {
		t.Errorf("got %v", got)
	}
	if !strings.Contains(text, "1 line ") || !strings.Contains(text, "cannot") || strings.Contains(text, "1 lines") {
		t.Errorf("the result does not mention the unreadable line:\n%s", text)
	}
}

// TestRecallWithALedgerTooLarge: a ledger refused as a whole is named as
// such, not as one line.
func TestRecallWithALedgerTooLarge(t *testing.T) {
	p := newProject(t)
	p.write(recallLedger + strings.Repeat("x", ledger.MaxSize))
	text, isErr := p.call("recall", `{"query":"date-fns"}`)
	if isErr {
		t.Fatal(text)
	}
	if !strings.Contains(text, "No learning") || !strings.Contains(text, "larger than") || !strings.Contains(text, "no learning was searched") {
		t.Errorf("the result does not say the whole ledger was refused:\n%s", text)
	}
}

// TestRecallRefusesALinkedLedger: a LEARNINGS.md that is a symbolic link
// is not read through.
func TestRecallRefusesALinkedLedger(t *testing.T) {
	p := newProject(t)
	outside := filepath.Join(t.TempDir(), "elsewhere.md")
	if err := os.WriteFile(outside, []byte(recallLedger), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(p.dir, "LEARNINGS.md")); err != nil {
		t.Fatal(err)
	}
	text, isErr := p.call("recall", `{"query":"date-fns"}`)
	if !isErr || strings.Contains(text, "L-d4t3f5") {
		t.Errorf("got %q, %v; want an error and nothing read through the link", text, isErr)
	}
}
