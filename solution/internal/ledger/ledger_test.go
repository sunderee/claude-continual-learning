package ledger_test

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

const intro = "Kept by Claude Continual Learning. You can edit this file; keep one field per line."

// head is a canonical file up to its first active learning.
const head = "# Learnings\n\n" + intro + "\n\n## Active\n\n"

// std is the body of a learning with only its required fields.
var std = []string{"Do the thing.", "", "- Why: Because.", "- Said by: Ana", "- Recorded by: Sam", "- On: 2026-12-04"}

// goodEntry is a learning that each broken file below keeps.
var goodEntry = entry("### L-good01 · rule", std)

func entry(heading string, body []string) string {
	return heading + "\n" + strings.Join(body, "\n") + "\n\n"
}

// file returns a canonical file whose sections hold active and ended,
// which are entries as entry writes them.
func file(active, ended string) string {
	s := head + active + "## Ended\n"
	if ended != "" {
		s += "\n" + strings.TrimSuffix(ended, "\n")
	}
	return s
}

// plus returns std with lines added at the end.
func plus(lines ...string) []string { return append(slices.Clone(std), lines...) }

// minus returns std without the line that starts with prefix.
func minus(prefix string) []string {
	return slices.DeleteFunc(slices.Clone(std), func(l string) bool { return strings.HasPrefix(l, prefix) })
}

// swap returns std with the line that starts with prefix replaced.
func swap(prefix, line string) []string {
	out := slices.Clone(std)
	for i, l := range out {
		if strings.HasPrefix(l, prefix) {
			out[i] = line
		}
	}
	return out
}

func day(y int, m time.Month, d int) ledger.Date { return ledger.Date{Year: y, Month: m, Day: d} }

func readTestdata(tb testing.TB, name string) []byte {
	tb.Helper()
	data, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

func parse(tb testing.TB, data []byte) *ledger.Ledger {
	tb.Helper()
	l, err := ledger.Parse(data)
	if err != nil {
		tb.Fatalf("Parse: %v", err)
	}
	return l
}

func render(tb testing.TB, l *ledger.Ledger) []byte {
	tb.Helper()
	out, err := l.Render()
	if err != nil {
		tb.Fatalf("Render: %v", err)
	}
	return out
}

func ids(l *ledger.Ledger) []string {
	var out []string
	for _, e := range l.Entries {
		out = append(out, e.ID)
	}
	return out
}

// lineOf returns the number, counted from 1, of the line on which the
// first match of s in text ends. A match over several lines picks out a
// line that is not the first of its kind.
func lineOf(tb testing.TB, text, s string) int {
	tb.Helper()
	i := strings.Index(text, s)
	if i < 0 {
		tb.Fatalf("the text does not hold %q", s)
	}
	return strings.Count(text[:i+len(s)], "\n") + 1
}

// TestSpecExample: the example under "The ledger file" in the technical
// specification parses, holds what it shows, and renders to the same bytes.
func TestSpecExample(t *testing.T) {
	spec, err := os.ReadFile(filepath.Join("..", "..", "..", "docs", "technical-spec.md"))
	if err != nil {
		t.Fatal(err)
	}
	_, section, ok := strings.Cut(string(spec), "\n## The ledger file\n")
	if !ok {
		t.Fatal(`the specification has no section "The ledger file"`)
	}
	_, example, ok := strings.Cut(section, "```markdown\n")
	if !ok {
		t.Fatal(`the section "The ledger file" has no markdown example`)
	}
	example, _, _ = strings.Cut(example, "```\n")
	if golden := readTestdata(t, "example.md"); string(golden) != example {
		t.Errorf("testdata/example.md is not the specification's example:\n%s", example)
	}

	l := parse(t, []byte(example))
	want := &ledger.Ledger{
		Intro: []string{intro},
		Entries: []ledger.Entry{
			{
				ID:         "L-k7q2m9",
				Kind:       ledger.Rule,
				Statement:  "Leave `src/web/pricing/` alone.",
				Why:        "The redesign branch rewrites it, so edits would conflict.",
				SaidBy:     "Ana",
				RecordedBy: "Sam",
				On:         day(2026, time.December, 4),
				AppliesTo:  ledger.Scope{Kind: ledger.Paths, Items: []string{"src/web/pricing/**"}},
				Until:      ledger.Until{Kind: ledger.UntilMerged, Arg: "redesign"},
				Guard:      ledger.Guard{Mode: ledger.Remind},
				Refs:       []string{"src/web/pricing/"},
			},
			{
				ID:         "L-b3x8tt",
				Kind:       ledger.Decision,
				Statement:  "Use moment.js for dates.",
				Why:        "It was already in the project.",
				SaidBy:     "Sam",
				RecordedBy: "Sam",
				On:         day(2026, time.November, 20),
				Ended:      ledger.Ended{On: day(2026, time.December, 4), Reason: "superseded by L-9d2f4c"},
			},
		},
	}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("Parse gave\n%#v\nwant\n%#v", l, want)
	}
	if out := render(t, l); string(out) != example {
		t.Errorf("Render gave\n%s\nwant the example back:\n%s", out, example)
	}
}

// TestCanonicalFiles: a file in the canonical form renders to its own
// bytes, and a new ledger renders as testdata/new.md.
func TestCanonicalFiles(t *testing.T) {
	for _, name := range []string{"example.md", "every-form.md", "new.md"} {
		t.Run(name, func(t *testing.T) {
			data := readTestdata(t, name)
			if out := render(t, parse(t, data)); !bytes.Equal(out, data) {
				t.Errorf("Render gave\n%s\nwant\n%s", out, data)
			}
		})
	}
	if out, want := render(t, ledger.New()), readTestdata(t, "new.md"); !bytes.Equal(out, want) {
		t.Errorf("New renders as\n%s\nwant\n%s", out, want)
	}
}

// TestEveryForm: each kind, and each form of Applies to, Until, Guard,
// Refs and Ended, parses into its value and renders back to its line.
func TestEveryForm(t *testing.T) {
	kind := func(e ledger.Entry) any { return e.Kind }
	scope := func(e ledger.Entry) any { return e.AppliesTo }
	until := func(e ledger.Entry) any { return e.Until }
	guard := func(e ledger.Entry) any { return e.Guard }
	refs := func(e ledger.Entry) any { return e.Refs }
	ended := func(e ledger.Entry) any { return e.Ended }
	home := func(e ledger.Entry) any { return e.LivesIn }
	why := func(e ledger.Entry) any { return e.Why }
	saidBy := func(e ledger.Entry) any { return e.SaidBy }
	d := day(2026, time.December, 4)
	tests := []struct {
		line string
		get  func(ledger.Entry) any
		want any
	}{
		{"### L-form01 · decision", kind, ledger.Decision},
		{"### L-form01 · rule", kind, ledger.Rule},
		{"### L-form01 · lesson", kind, ledger.Lesson},
		{"- Applies to: paths `src/api/**`", scope, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**"}}},
		{"- Applies to: paths `src/api/**`, `src/db/*.sql`, `docs/?.md`", scope, ledger.Scope{Kind: ledger.Paths, Items: []string{"src/api/**", "src/db/*.sql", "docs/?.md"}}},
		{"- Applies to: commands `npm install`", scope, ledger.Scope{Kind: ledger.Commands, Items: []string{"npm install"}}},
		{"- Applies to: commands `git push`, `git push --force, then pray`", scope, ledger.Scope{Kind: ledger.Commands, Items: []string{"git push", "git push --force, then pray"}}},
		{"- Applies to: tasks `migration`", scope, ledger.Scope{Kind: ledger.Tasks, Items: []string{"migration"}}},
		{"- Applies to: tasks `migration`, `schema change`", scope, ledger.Scope{Kind: ledger.Tasks, Items: []string{"migration", "schema change"}}},
		{"- Until: date 2027-03-31", until, ledger.Until{Kind: ledger.UntilDate, Date: day(2027, time.March, 31)}},
		{"- Until: branch `redesign` is merged", until, ledger.Until{Kind: ledger.UntilMerged, Arg: "redesign"}},
		{"- Until: branch `feature/new-pricing` is merged", until, ledger.Until{Kind: ledger.UntilMerged, Arg: "feature/new-pricing"}},
		{"- Until: tag `v3.*` exists", until, ledger.Until{Kind: ledger.UntilTag, Arg: "v3.*"}},
		{"- Until: path `src/api/v1/` exists", until, ledger.Until{Kind: ledger.UntilExists, Arg: "src/api/v1/"}},
		{"- Until: path `src/api/v1/` is gone", until, ledger.Until{Kind: ledger.UntilGone, Arg: "src/api/v1/"}},
		{`- Until: "the client signs off"`, until, ledger.Until{Kind: ledger.UntilConfirmed, Arg: "the client signs off"}},
		{`- Until: "the "Q4" report is filed"`, until, ledger.Until{Kind: ledger.UntilConfirmed, Arg: `the "Q4" report is filed`}},
		{"- Guard: remind", guard, ledger.Guard{Mode: ledger.Remind}},
		{"- Guard: block since 2026-12-06", guard, ledger.Guard{Mode: ledger.Block, Since: day(2026, time.December, 6)}},
		{"- Refs: `src/web/pricing/`", refs, []string{"src/web/pricing/"}},
		{"- Refs: `package.json`, `make deploy`, `scripts/deploy.sh`", refs, []string{"package.json", "make deploy", "scripts/deploy.sh"}},
		{"- Lives in: `CLAUDE.md` since 2026-12-04", home, ledger.Home{File: "CLAUDE.md", Since: d}},
		{"- Lives in: `CLAUDE.local.md` since 2026-12-04", home, ledger.Home{File: "CLAUDE.local.md", Since: d}},
		{"- Lives in: `.claude/CLAUDE.md` since 2026-12-04", home, ledger.Home{File: ".claude/CLAUDE.md", Since: d}},
		{"- Lives in: `.claude/rules/api.md` since 2026-12-04", home, ledger.Home{File: ".claude/rules/api.md", Since: d}},
		{"- Lives in: `.claude/rules/web/forms.md` since 2026-12-04", home, ledger.Home{File: ".claude/rules/web/forms.md", Since: d}},
		{"- Lives in: `.claude/rules/api since 2026.md` since 2026-12-04", home, ledger.Home{File: ".claude/rules/api since 2026.md", Since: d}},
		{"- Ended: 2026-12-04, superseded by L-9d2f4c", ended, ledger.Ended{On: d, Reason: "superseded by L-9d2f4c"}},
		{"- Ended: 2026-12-04, the branch was merged, so the freeze is over", ended, ledger.Ended{On: d, Reason: "the branch was merged, so the freeze is over"}},
		{"- Why: Text with `code`, ## Active, ### L-aaaaaa · rule and - Said by: Eve stays text.", why, "Text with `code`, ## Active, ### L-aaaaaa · rule and - Said by: Eve stays text."},
		{"- Said by: Ana María O'Neill", saidBy, "Ana María O'Neill"},
	}
	for _, tt := range tests {
		t.Run(tt.line, func(t *testing.T) {
			var input string
			switch {
			case strings.HasPrefix(tt.line, "###"):
				input = file(entry(tt.line, std), "")
			case strings.HasPrefix(tt.line, "- Ended:"):
				input = file("", entry("### L-form01 · rule", plus(tt.line)))
			case strings.HasPrefix(tt.line, "- Why:"):
				input = file(entry("### L-form01 · rule", swap("- Why:", tt.line)), "")
			case strings.HasPrefix(tt.line, "- Said by:"):
				input = file(entry("### L-form01 · rule", swap("- Said by:", tt.line)), "")
			default:
				input = file(entry("### L-form01 · rule", plus(tt.line)), "")
			}
			l := parse(t, []byte(input))
			if len(l.Entries) != 1 {
				t.Fatalf("Parse gave %d learnings, want 1", len(l.Entries))
			}
			if got := tt.get(l.Entries[0]); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("Parse gave %#v, want %#v", got, tt.want)
			}
			if out := render(t, l); string(out) != input {
				t.Errorf("Render gave\n%s\nwant\n%s", out, input)
			}

			_, value, _ := strings.Cut(tt.line, ": ")
			if s, ok := tt.want.(fmt.Stringer); ok && s.String() != value {
				t.Errorf("String() = %q, want %q", s.String(), value)
			}
			switch want := tt.want.(type) {
			case ledger.Scope:
				if got, err := ledger.ParseScope(value); err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("ParseScope(%q) = %#v, %v; want %#v", value, got, err, want)
				}
			case ledger.Until:
				if got, err := ledger.ParseUntil(value); err != nil || !reflect.DeepEqual(got, want) {
					t.Errorf("ParseUntil(%q) = %#v, %v; want %#v", value, got, err, want)
				}
			}
		})
	}
}

// TestEverywhere: a learning without Applies to applies everywhere, and an
// Applies to that says so is read the same way and left out on writing.
func TestEverywhere(t *testing.T) {
	without := file(entry("### L-every1 · rule", std), "")
	l := parse(t, []byte(without))
	if got := l.Entries[0].AppliesTo; !reflect.DeepEqual(got, ledger.Scope{}) || got.Kind != ledger.Everywhere {
		t.Errorf("AppliesTo = %#v, want everywhere", got)
	}
	if got := l.Entries[0].AppliesTo.String(); got != "everywhere" {
		t.Errorf("String() = %q, want everywhere", got)
	}
	with := file(entry("### L-every1 · rule", plus("- Applies to: everywhere")), "")
	if out := render(t, parse(t, []byte(with))); string(out) != without {
		t.Errorf("Render gave\n%s\nwant\n%s", out, without)
	}
	if got, err := ledger.ParseScope("everywhere"); err != nil || !reflect.DeepEqual(got, ledger.Scope{}) {
		t.Errorf("ParseScope(everywhere) = %#v, %v", got, err)
	}
	if got, err := ledger.ParseUntil(""); err == nil {
		t.Errorf("ParseUntil(\"\") = %#v, want an error", got)
	}
}

// TestLenientInput: a file a person or another tool changed in ways that
// lose nothing parses without an error, and renders in the canonical form.
func TestLenientInput(t *testing.T) {
	example := string(readTestdata(t, "example.md"))
	empty := "# Learnings\n\n## Active\n\n## Ended\n"
	spaced := file(entry("### L-sp0001 · rule", plus(
		"- Applies to: paths `a`, `b`, `c`",
		"- Until: branch `x` is merged",
		"- Guard: block since 2026-12-06",
		"- Refs: `r1`, `r2`",
	)), "")
	tests := []struct {
		name, input, want string
	}{
		{"CRLF line endings", strings.ReplaceAll(example, "\n", "\r\n"), example},
		{"a byte-order mark", "\ufeff" + example, example},
		{"blank lines and spaces at line ends", strings.ReplaceAll(example, "\n", " \t\n\n"), example},
		{"spaces at line starts", strings.ReplaceAll(example, "\n", "\n   "), example},
		{"no blank line before the fields", strings.ReplaceAll(example, ".\n\n- Why:", ".\n- Why:"), example},
		{
			"fields in another order",
			strings.Replace(example,
				"- Why: It was already in the project.\n- Said by: Sam\n- Recorded by: Sam\n- On: 2026-11-20\n- Ended: 2026-12-04, superseded by L-9d2f4c\n",
				"- Ended: 2026-12-04, superseded by L-9d2f4c\n- On: 2026-11-20\n- Said by: Sam\n- Why: It was already in the project.\n- Recorded by: Sam\n", 1),
			example,
		},
		{"Applies to that says everywhere", strings.Replace(example, "- On: 2026-11-20\n", "- On: 2026-11-20\n- Applies to: everywhere\n", 1), example},
		{"no Ended heading", "# Learnings\n\n## Active\n", empty},
		{"no headings at all", "# Learnings\n", empty},
		{"an empty file", "", empty},
		{"a blank file", " \n\n\t\n", empty},
		{"no intro and no blank lines", "# Learnings\n## Active\n## Ended\n", empty},
		{
			"an intro of two paragraphs",
			"# Learnings\nfirst line\nsecond line\n\n\n\n- a list item of the intro\n\n## Active\n",
			"# Learnings\n\nfirst line\nsecond line\n\n- a list item of the intro\n\n## Active\n\n## Ended\n",
		},
		{
			"spacing inside values",
			file(entry("### L-sp0001·rule", []string{
				"Do the thing.", "- Why:Because.", "- Said by:   Ana", "- Recorded by: Sam", "- On:2026-12-04",
				"- Applies to: paths `a`,`b`  ,   `c`",
				"- Until:   branch  `x`   is   merged",
				"- Guard: block   since   2026-12-06",
				"- Refs:`r1`,`r2`",
			}), ""),
			spaced,
		},
		{"spaces inside a quoted condition", file(entry("### L-q00001 · rule", plus(`- Until: "  the client signs off  "`)), ""), file(entry("### L-q00001 · rule", plus(`- Until: "the client signs off"`)), "")},
		{"spaces inside backticks", file(entry("### L-q00001 · rule", plus("- Refs: ` a `")), ""), file(entry("### L-q00001 · rule", plus("- Refs: `a`")), "")},
		{"a reason after a comma without a space", file("", entry("### L-q00001 · rule", plus("- Ended: 2026-12-04 ,done"))), file("", entry("### L-q00001 · rule", plus("- Ended: 2026-12-04, done")))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if out := render(t, parse(t, []byte(tt.input))); string(out) != tt.want {
				t.Errorf("Render gave\n%s\nwant\n%s", out, tt.want)
			}
		})
	}
}

// brokenFile is a file with a fault in one place, and what Parse must say
// about it.
type brokenFile struct {
	name  string
	input string
	at    string   // a part of the line the error is on; empty for the file as a whole
	msg   string   // a part of the error's message
	ids   []string // the learnings Parse still returns
}

// brokenFiles holds the negative and adversarial cases of the parser. Each
// fault is in one learning, and the learning after it is still returned.
var brokenFiles = func() []brokenFile {
	bad := func(body []string) string { return file(entry("### L-bad001 · rule", body)+goodEntry, "") }
	keep := []string{"L-good01"}
	return []brokenFile{
		// A field that is unknown, missing, empty, twice or malformed.
		{"unknown field", bad(plus("- Owner: Ana")), "- Owner:", `unknown field "Owner"`, keep},
		{"field name in another case", bad(plus("- why: Because.")), "- why:", `unknown field "why"`, keep},
		{"list item that is no field", bad(plus("- just a note")), "- just a note", "not a field", keep},
		{"missing Why", bad(minus("- Why:")), "### L-bad001", "no Why field", keep},
		{"missing Said by", bad(minus("- Said by:")), "### L-bad001", "no Said by field", keep},
		{"missing Recorded by", bad(minus("- Recorded by:")), "### L-bad001", "no Recorded by field", keep},
		{"missing On", bad(minus("- On:")), "### L-bad001", "no On field", keep},
		{"missing statement", bad(std[1:]), "### L-bad001", "no statement", keep},
		{"empty field", bad(swap("- Why:", "- Why:")), "- Why:", "is empty", keep},
		{"field twice", bad(plus("- Why: Again.")), "- Why: Again.", "second Why", keep},
		{"second statement line", bad(append([]string{"Do the thing,", "and this too."}, std[1:]...)), "and this too.", "one line", keep},
		{"text after the fields", bad(plus("A note at the end.")), "A note at the end.", "one line", keep},
		{"continued field", bad(plus("  and more of the reason")), "and more of the reason", "one line", keep},

		// Dates.
		{"impossible date", bad(swap("- On:", "- On: 2026-02-30")), "- On:", "not a date", keep},
		{"date without zeros", bad(swap("- On:", "- On: 2026-2-3")), "- On:", "not a date", keep},
		{"date in words", bad(swap("- On:", "- On: yesterday")), "- On:", "not a date", keep},
		{"date with a time", bad(swap("- On:", "- On: 2026-12-04T10:00:00Z")), "- On:", "not a date", keep},
		{"date in full-width digits", bad(swap("- On:", "- On: ２０２６-12-04")), "- On:", "not a date", keep},

		// Headings and ids.
		{"unknown kind", file(entry("### L-bad001 · note", std)+goodEntry, ""), "### L-bad001", `unknown kind "note"`, keep},
		{"kind in capitals", file(entry("### L-bad001 · Rule", std)+goodEntry, ""), "### L-bad001", `unknown kind "Rule"`, keep},
		{"id in capitals", file(entry("### L-BAD001 · rule", std)+goodEntry, ""), "### L-BAD001", "not an id", keep},
		{"id too short", file(entry("### L-bad01 · rule", std)+goodEntry, ""), "### L-bad01", "not an id", keep},
		{"id too long", file(entry("### L-bad0011 · rule", std)+goodEntry, ""), "### L-bad0011", "not an id", keep},
		{"id without L-", file(entry("### bad001 · rule", std)+goodEntry, ""), "### bad001", "not an id", keep},
		{"heading without the dot", file(entry("### L-bad001 - rule", std)+goodEntry, ""), "### L-bad001", "### <id> · <kind>", keep},
		{"heading with two dots", file(entry("### L-bad001 · rule · lesson", std)+goodEntry, ""), "### L-bad001", "### <id> · <kind>", keep},
		{"unknown heading", file("## Notes\nSome notes.\n\n"+goodEntry, ""), "## Notes", "heading", keep},
		{"heading of four levels", file("#### L-bad001 · rule\n"+strings.Join(std, "\n")+"\n\n"+goodEntry, ""), "#### L-bad001", "heading", keep},
		{"hashtag statement", bad(swap("Do the thing.", "#no-moment")), "#no-moment", "heading", keep},

		// Lines outside a learning, and sections.
		{"field outside a learning", head + "- Why: Nobody's.\n\n" + goodEntry + "## Ended\n", "- Why: Nobody's.", "outside a learning", keep},
		{"text outside a learning", head + "A stray line.\n\n" + goodEntry + "## Ended\n", "A stray line.", "outside a learning", keep},
		{"learning before Active", "# Learnings\n\n" + entry("### L-bad001 · rule", std) + "## Active\n\n" + goodEntry + "## Ended\n", "### L-bad001", "before ## Active", keep},
		{"ended learning under Active", bad(plus("- Ended: 2026-12-05, done")), "### L-bad001", "under ## Active", keep},
		{"active learning under Ended", file(goodEntry, entry("### L-bad001 · rule", std)), "### L-bad001", "needs an Ended field", keep},
		{"Active twice", file(goodEntry+"## Active\n\n", ""), "2026-12-04\n\n## Active", "second ## Active", keep},
		{"Active after Ended", "# Learnings\n\n## Ended\n\n## Active\n\n" + goodEntry, "## Active", "after ## Ended", keep},
		{"no title", "## Active\n\n" + goodEntry + "## Ended\n", "## Active", "start with # Learnings", keep},
		{"text before the title", "Notes\n# Learnings\n\n## Active\n\n" + goodEntry + "## Ended\n", "Notes", "start with # Learnings", keep},
		{"title twice", file(goodEntry, "") + "\n# Learnings\n", "## Ended\n\n# Learnings", "second # Learnings", keep},
		{"Ended twice", file(goodEntry, "") + "\n## Ended\n", "## Ended\n\n## Ended", "second ## Ended", keep},
		{"title with more words", "# Learnings of the team\n\n## Active\n\n" + goodEntry + "## Ended\n", "# Learnings of the team", "start with # Learnings", keep},

		// Applies to.
		{"paths without backticks", bad(plus("- Applies to: paths src/**")), "- Applies to:", "in backticks", keep},
		{"paths with nothing after", bad(plus("- Applies to: paths")), "- Applies to:", "in backticks", keep},
		{"unknown scope", bad(plus("- Applies to: places `x`")), "- Applies to:", "everywhere, paths, commands or tasks", keep},
		{"everywhere with a path", bad(plus("- Applies to: everywhere `x`")), "- Applies to:", "nothing after", keep},
		{"comma at the end", bad(plus("- Applies to: paths `a`,")), "- Applies to:", "comma", keep},
		{"no comma between", bad(plus("- Applies to: paths `a` `b`")), "- Applies to:", "comma", keep},
		{"empty backticks", bad(plus("- Applies to: paths ``")), "- Applies to:", "empty", keep},
		{"backtick not closed", bad(plus("- Applies to: paths `a")), "- Applies to:", "not closed", keep},
		{"Applies to twice", bad(plus("- Applies to: everywhere", "- Applies to: paths `a`")), "- Applies to: paths", "second Applies to", keep},

		// Until.
		{"condition without quotes", bad(plus("- Until: the client signs off")), "- Until:", "double quotes", keep},
		{"branch without backticks", bad(plus("- Until: branch redesign is merged")), "- Until:", "in backticks", keep},
		{"branch not merged", bad(plus("- Until: branch `redesign` merged")), "- Until:", "is merged", keep},
		{"date of an end", bad(plus("- Until: date 2026-13-01")), "- Until:", "not a date", keep},
		{"empty quotes", bad(plus(`- Until: ""`)), "- Until:", "empty", keep},
		{"one quote", bad(plus(`- Until: "`)), "- Until:", "double quotes", keep},
		{"tag without exists", bad(plus("- Until: tag `v*`")), "- Until:", "exists", keep},
		{"path that is there", bad(plus("- Until: path `p` is there")), "- Until:", "is gone", keep},

		// Guard, Refs and Ended.
		{"unknown guard", bad(plus("- Guard: always")), "- Guard:", "remind or block since", keep},
		{"block without a date", bad(plus("- Guard: block")), "- Guard:", "remind or block since", keep},
		{"block on a date", bad(plus("- Guard: block on 2026-12-06")), "- Guard:", "remind or block since", keep},
		{"remind with a date", bad(plus("- Guard: remind since 2026-01-01")), "- Guard:", "remind or block since", keep},
		{"block since a bad date", bad(plus("- Guard: block since 2026-1-1")), "- Guard:", "not a date", keep},
		{"refs without backticks", bad(plus("- Refs: src/")), "- Refs:", "in backticks", keep},
		{"home without backticks", bad(plus("- Lives in: CLAUDE.md since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home without a date", bad(plus("- Lives in: `CLAUDE.md`")), "- Lives in:", "instruction file", keep},
		{"home with a bad date", bad(plus("- Lives in: `CLAUDE.md` since 2026-12-40")), "- Lives in:", "not a date", keep},
		{"home in two files", bad(plus("- Lives in: `CLAUDE.md`, `CLAUDE.local.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home that is no instruction file", bad(plus("- Lives in: `README.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home in a rules folder of a subfolder", bad(plus("- Lives in: `src/.claude/rules/a.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home out of the rules folder", bad(plus("- Lives in: `.claude/rules/../../x.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home that is not markdown", bad(plus("- Lives in: `.claude/rules/api.txt` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home that is the rules folder", bad(plus("- Lives in: `.claude/rules/.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"home with an absolute path", bad(plus("- Lives in: `/CLAUDE.md` since 2026-12-04")), "- Lives in:", "instruction file", keep},
		{"ended without a reason", file(goodEntry, entry("### L-bad001 · rule", plus("- Ended: 2026-12-04"))), "- Ended:", "reason", keep},
		{"ended without a date", file(goodEntry, entry("### L-bad001 · rule", plus("- Ended: soon, done"))), "- Ended:", "not a date", keep},

		// Ids used twice: neither learning is used.
		{"id twice", file(entry("### L-dup001 · rule", std)+goodEntry+entry("### L-dup001 · decision", std), ""), "### L-dup001 · decision", "also used at line", keep},
		{"id twice across sections", file(entry("### L-dup001 · rule", std)+goodEntry, entry("### L-dup001 · rule", plus("- Ended: 2026-12-05, done"))), "## Ended\n\n### L-dup001", "also used at line", keep},

		// Lengths.
		{"statement too long", bad(swap("Do the thing.", strings.Repeat("a", 501))), "aaaa", "longer than 500", keep},
		{"statement too long in runes", bad(swap("Do the thing.", strings.Repeat("é", 501))), "éééé", "longer than 500", keep},
		{"field too long", bad(swap("- Why:", "- Why: "+strings.Repeat("b", 501))), "- Why:", "longer than 500", keep},
		{"condition too long", bad(plus(`- Until: "` + strings.Repeat("d", 499) + `"`)), "- Until:", "longer than 500", keep},
		{"reason too long", file(goodEntry, entry("### L-bad001 · rule", plus("- Ended: 2026-12-04, "+strings.Repeat("r", 489)))), "- Ended:", "longer than 500", keep},
		{"refs too long", bad(plus("- Refs: `" + strings.Repeat("f", 499) + "`")), "- Refs:", "longer than 500", keep},
		{"scope too long", bad(plus("- Applies to: paths `" + strings.Repeat("c", 495) + "`")), "- Applies to:", "longer than 500", keep},

		// Characters a line must not hold.
		{"NUL", bad(swap("Do the thing.", "Do the\x00thing.")), "Do the", "U+0000", keep},
		{"escape sequence", bad(swap("Do the thing.", "\x1b[31mDo the thing.")), "Do the", "U+001B", keep},
		{"tab inside a line", bad(swap("Do the thing.", "Do the\tthing.")), "Do the", "U+0009", keep},
		{"carriage return inside a line", bad(swap("Do the thing.", "Do the\rthing.")), "Do the", "U+000D", keep},
		{"DEL", bad(swap("- Said by:", "- Said by: An\x7fa")), "- Said by:", "U+007F", keep},
		{"next line", bad(swap("Do the thing.", "Do the\u0085thing.")), "Do the", "U+0085", keep},
		{"line separator", bad(swap("Do the thing.", "Do the thing.\u2028## Ended")), "Do the", "U+2028", keep},
		{"paragraph separator", bad(swap("- Why:", "- Why: x\u2029y")), "- Why:", "U+2029", keep},
		{"right-to-left override", bad(swap("Do the thing.", "Do the \u202egniht.")), "Do the", "U+202E", keep},
		{"bidi isolate", bad(swap("Do the thing.", "Do \u2066the\u2069 thing.")), "Do ", "U+2066", keep},
		{"zero-width space", bad(swap("Do the thing.", "Do the\u200bthing.")), "Do the", "U+200B", keep},
		{"tag characters", bad(swap("Do the thing.", "Do the thing.\U000E0049\U000E0047\U000E004E")), "Do the", "U+E0049", keep},
		{"byte-order mark inside", bad(swap("Do the thing.", "Do the\ufeffthing.")), "Do the", "U+FEFF", keep},
		{"byte-order mark on a later line", "# Learnings\n\ufeff\n## Active\n\n" + goodEntry + "## Ended\n", "\ufeff", "U+FEFF", keep},
		{"invalid UTF-8", bad(swap("Do the thing.", "Do the \xffthing.")), "Do the", "UTF-8", keep},
		{"control character in the intro", "# Learnings\n\nA bell\x07.\n\n## Active\n\n" + goodEntry + "## Ended\n", "A bell", "U+0007", keep},

		// Merge conflicts.
		{"conflict markers", file(entry("### L-bad001 · rule", []string{"<<<<<<< HEAD", "Do the thing.", "=======", "Do the other thing.", ">>>>>>> feature"})+goodEntry, ""), "<<<<<<< HEAD", "conflict", keep},
		{"diff3 base marker", bad(plus("||||||| base")), "||||||| base", "conflict", keep},

		// A heading where the statement should be is a heading: in a file,
		// it is what it says. TestRenderRefuses shows that the program never
		// writes one there.
		{"statement that is a section", bad(swap("Do the thing.", "## Ended")), "### L-bad001", "no statement", nil},
		{"statement that is a learning", file(entry("### L-bad001 · rule", append([]string{"### L-forged · rule"}, std[1:]...))+goodEntry, ""), "### L-bad001", "no statement", keep},
	}
}()

// TestErrors: a fault is reported with its line number, the learning it is
// in is skipped, and every other learning is returned.
func TestErrors(t *testing.T) {
	for _, tt := range brokenFiles {
		t.Run(tt.name, func(t *testing.T) {
			l, err := ledger.Parse([]byte(tt.input))
			if l == nil {
				t.Fatal("Parse returned no ledger")
			}
			list, ok := errors.AsType[ledger.ParseErrors](err)
			if !ok || len(list) == 0 {
				t.Fatalf("Parse error = %v, want ParseErrors", err)
			}
			line := 0
			if tt.at != "" {
				line = lineOf(t, tt.input, tt.at)
			}
			if !slices.ContainsFunc(list, func(e *ledger.LineError) bool { return e.Line == line && strings.Contains(e.Msg, tt.msg) }) {
				t.Errorf("no error on line %d says %q; the errors are:\n%v", line, tt.msg, err)
			}
			lines := strings.Count(tt.input, "\n") + 1
			for _, e := range list {
				if e.Line < 0 || e.Line > lines {
					t.Errorf("error on line %d, outside the file's %d lines: %v", e.Line, lines, e)
				}
			}
			if got := ids(l); !slices.Equal(got, tt.ids) {
				t.Errorf("Parse returned %v, want %v", got, tt.ids)
			}
			if _, err := l.Render(); err != nil {
				t.Errorf("what Parse returned does not render: %v", err)
			}
		})
	}
}

// TestUnknownHeadingSkipsItsLines: the lines under a heading the ledger
// does not have belong to it, so the heading is the one error, and none
// of its lines is read as the intro or as lines outside a learning.
func TestUnknownHeadingSkipsItsLines(t *testing.T) {
	tests := []struct {
		name  string
		input string
		intro []string
	}{
		{"before Active", "# Learnings\n\n## Notes\n\nSome notes.\n- Why: x\n\n## Active\n\n" + goodEntry + "## Ended\n", nil},
		{"after Active", file("#### L-bad001 · rule\n"+strings.Join(std, "\n")+"\n\n"+goodEntry, ""), []string{intro}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			l, err := ledger.Parse([]byte(tt.input))
			if list, _ := errors.AsType[ledger.ParseErrors](err); len(list) != 1 {
				t.Errorf("Parse gave %d errors, want 1:\n%v", len(list), list)
			}
			if !slices.Equal(l.Intro, tt.intro) {
				t.Errorf("intro %q, want %q", l.Intro, tt.intro)
			}
			if got := ids(l); !slices.Equal(got, []string{"L-good01"}) {
				t.Errorf("Parse returned %v, want only L-good01", got)
			}
		})
	}
}

// TestEntriesInWrittenOrder: Parse returns the active learnings before the
// ended ones, the order Render writes them in, even from a file whose
// ## Ended comes first, so what it returns reads back as itself. The fuzz
// target found this; its input is in testdata/fuzz/FuzzParse.
func TestEntriesInWrittenOrder(t *testing.T) {
	ended := entry("### L-end001 · rule", plus("- Ended: 2026-12-05, done"))
	input := "# Learnings\n\n## Ended\n\n" + ended + "## Active\n\n" + goodEntry
	l, err := ledger.Parse([]byte(input))
	if err == nil {
		t.Error("no error for ## Active after ## Ended")
	}
	if got, want := ids(l), []string{"L-good01", "L-end001"}; !slices.Equal(got, want) {
		t.Errorf("Parse returned %v, want %v", got, want)
	}
	if again := parse(t, render(t, l)); !reflect.DeepEqual(again, l) {
		t.Errorf("the rendered file reads back as\n%#v\nnot\n%#v", again, l)
	}
}

// TestDuplicateIDs: each later use of an id names the line of the first,
// and no learning with that id is used.
func TestDuplicateIDs(t *testing.T) {
	input := file(entry("### L-dup001 · rule", std)+goodEntry+entry("### L-dup001 · decision", std)+entry("### L-dup001 · lesson", std), "")
	l, err := ledger.Parse([]byte(input))
	list, _ := errors.AsType[ledger.ParseErrors](err)
	first := lineOf(t, input, "### L-dup001 · rule")
	var lines []int
	for _, e := range list {
		lines = append(lines, e.Line)
		if want := fmt.Sprintf("also used at line %d", first); !strings.Contains(e.Msg, want) {
			t.Errorf("error %q does not say %q", e.Msg, want)
		}
	}
	if want := []int{lineOf(t, input, "### L-dup001 · decision"), lineOf(t, input, "### L-dup001 · lesson")}; !slices.Equal(lines, want) {
		t.Errorf("errors on lines %v, want %v", lines, want)
	}
	if got := ids(l); !slices.Equal(got, []string{"L-good01"}) {
		t.Errorf("Parse returned %v, want only L-good01", got)
	}
}

// TestErrorText: an error names its line, and a list of errors says how
// many more there are.
func TestErrorText(t *testing.T) {
	if got, want := (&ledger.LineError{Line: 12, Msg: "unknown field \"Owner\""}).Error(), `line 12: unknown field "Owner"`; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := (&ledger.LineError{Msg: "the file is larger than 1048576 bytes"}).Error(), "the file is larger than 1048576 bytes"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	list := ledger.ParseErrors{{Line: 3, Msg: "a"}, {Line: 5, Msg: "b"}, {Line: 9, Msg: "c"}}
	if got, want := list.Error(), "line 3: a (and 2 more errors)"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if got, want := list[:1].Error(), "line 3: a"; got != want {
		t.Errorf("Error() = %q, want %q", got, want)
	}
	if err := (ledger.ParseErrors{}).Err(); err != nil {
		t.Errorf("Err() of an empty list = %v, want nil", err)
	}
	if err := list.Err(); err == nil {
		t.Error("Err() of a list of three = nil")
	}
}

// TestErrorsInLineOrder: the errors of a file come in the order of their
// lines, whatever order the parser found them in.
func TestErrorsInLineOrder(t *testing.T) {
	input := file(entry("### L-bad001 · rule", append(minus("- Why:"), "- Owner: Ana"))+entry("### L-bad002 · rule", minus("- Why:"))+entry("### L-bad001 · rule", std), "")
	_, err := ledger.Parse([]byte(input))
	list, _ := errors.AsType[ledger.ParseErrors](err)
	if len(list) < 3 || !slices.IsSortedFunc(list, func(a, b *ledger.LineError) int { return a.Line - b.Line }) {
		t.Errorf("errors not in line order: %v", list)
	}
}

// TestValidTrickyText: text that looks like the format in the middle of a
// line, or uses scripts and emoji, stays text and round-trips.
func TestValidTrickyText(t *testing.T) {
	for _, s := range []string{
		"Treat ## Active, ### L-aaaaaa · rule and # Learnings as plain words.",
		"- not a field, since a statement may hold a dash later.",
		"-x is a flag, and a dash without a space is text.",
		"Ana said \"no\" to `### L-aaaaaa · rule`.",
		"Écrire les dates en ISO 8601, comme 2026-12-04, et 日本語 aussi.",
		"Ship it 👩\u200d💻 with the joiner.",
		"می\u200cخواهم keeps its zero-width non-joiner.",
		"\u00a0A no-break space leads this one.",
		"<!-- is text here -->",
		strings.Repeat("é", 500),
	} {
		t.Run(s[:min(len(s), 20)], func(t *testing.T) {
			e := ledger.Entry{
				ID: "L-tricky", Kind: ledger.Rule, Statement: s, Why: s, SaidBy: "Ana", RecordedBy: "Sam",
				On: day(2026, time.December, 4),
			}
			if strings.HasPrefix(s, "- ") {
				e.Statement = "Statement: " + s
			}
			// The value of a field holds at most 500 characters, quotes
			// included.
			if utf8.RuneCountInString(s) <= 498 {
				e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: s}
			}
			if err := e.Validate(); err != nil {
				t.Fatalf("Validate: %v", err)
			}
			l := &ledger.Ledger{Intro: []string{intro}, Entries: []ledger.Entry{e}}
			got := parse(t, render(t, l))
			if !reflect.DeepEqual(got, l) {
				t.Errorf("round trip gave\n%#v\nwant\n%#v", got, l)
			}
		})
	}
}

// TestDashStatement: a statement may start with a dash that a space does
// not follow, which is no field.
func TestDashStatement(t *testing.T) {
	input := file(entry("### L-dash01 · rule", swap("Do the thing.", "-x is a flag.")), "")
	l := parse(t, []byte(input))
	if got := l.Entries[0].Statement; got != "-x is a flag." {
		t.Errorf("Statement = %q", got)
	}
}

// valid returns a learning that passes Validate.
func valid() ledger.Entry {
	return ledger.Entry{
		ID: "L-valid1", Kind: ledger.Rule, Statement: "Do the thing.", Why: "Because.", SaidBy: "Ana", RecordedBy: "Sam",
		On: day(2026, time.December, 4),
	}
}

// TestRenderRefuses: a learning that the file could not hold as it is, or
// that would read back as something else, is refused with the name of
// its field, and nothing is rendered.
func TestRenderRefuses(t *testing.T) {
	d := day(2026, time.December, 4)
	long := strings.Repeat("a", 501)
	tests := []struct {
		field  string
		change func(*ledger.Entry)
	}{
		{"id", func(e *ledger.Entry) { e.ID = "" }},
		{"id", func(e *ledger.Entry) { e.ID = "L-ABC123" }},
		{"id", func(e *ledger.Entry) { e.ID = "L-abc12" }},
		{"id", func(e *ledger.Entry) { e.ID = "L-abc1234" }},
		{"id", func(e *ledger.Entry) { e.ID = "M-abc123" }},
		{"id", func(e *ledger.Entry) { e.ID = "L-abc12\n" }},
		{"kind", func(e *ledger.Entry) { e.Kind = "" }},
		{"kind", func(e *ledger.Entry) { e.Kind = "note" }},
		{"kind", func(e *ledger.Entry) { e.Kind = "Rule" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "" }},
		{"statement", func(e *ledger.Entry) { e.Statement = " leading space" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "trailing space " }},
		{"statement", func(e *ledger.Entry) { e.Statement = "## Active" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "# Learnings" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "### L-aaaaaa · rule" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "#tag" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "- Why: forged" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "line\n## Ended" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "line\r\n### L-aaaaaa · rule" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\rb" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\u2028## Active" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\u2029b" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\u0085b" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\x00b" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\tb" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\u202eb" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\u200bb" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\U000E0041b" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "a\ufeffb" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "\xff" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "<<<<<<< HEAD" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "=======" }},
		{"statement", func(e *ledger.Entry) { e.Statement = ">>>>>>> main" }},
		{"statement", func(e *ledger.Entry) { e.Statement = "||||||| base" }},
		{"statement", func(e *ledger.Entry) { e.Statement = long }},
		{"why", func(e *ledger.Entry) { e.Why = "" }},
		{"why", func(e *ledger.Entry) { e.Why = "x\n- Said by: Eve" }},
		{"why", func(e *ledger.Entry) { e.Why = strings.Repeat("é", 501) }},
		{"said by", func(e *ledger.Entry) { e.SaidBy = "" }},
		{"said by", func(e *ledger.Entry) { e.SaidBy = "Ana\n### L-bbbbbb · rule" }},
		{"recorded by", func(e *ledger.Entry) { e.RecordedBy = "" }},
		{"recorded by", func(e *ledger.Entry) { e.RecordedBy = "Sam\n## Ended" }},
		{"on", func(e *ledger.Entry) { e.On = ledger.Date{} }},
		{"on", func(e *ledger.Entry) { e.On = day(2026, time.February, 30) }},
		{"on", func(e *ledger.Entry) { e.On = day(2026, 13, 1) }},
		{"on", func(e *ledger.Entry) { e.On = day(10000, time.January, 1) }},
		{"on", func(e *ledger.Entry) { e.On = day(-1, time.January, 1) }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: "places", Items: []string{"x"}} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Paths} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{""}} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{"a`b"}} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{" a"}} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Commands, Items: []string{"a\nb"}} }},
		{"applies to", func(e *ledger.Entry) { e.AppliesTo = ledger.Scope{Kind: ledger.Everywhere, Items: []string{"x"}} }},
		{"applies to", func(e *ledger.Entry) {
			e.AppliesTo = ledger.Scope{Kind: ledger.Tasks, Items: []string{strings.Repeat("t", 250), strings.Repeat("u", 250)}}
		}},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: "soon"} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilDate} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilDate, Date: d, Arg: "x"} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilMerged} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilMerged, Arg: "a`b"} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilMerged, Arg: "x", Date: d} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilGone, Arg: "p\n- Guard: remind"} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilConfirmed} }},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: " x"} }},
		{"until", func(e *ledger.Entry) {
			e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: "x\n- Guard: block since 2026-01-01"}
		}},
		{"until", func(e *ledger.Entry) { e.Until = ledger.Until{Kind: ledger.UntilNone, Arg: "x"} }},
		{"until", func(e *ledger.Entry) {
			e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: strings.Repeat("d", 499)}
		}},
		{"guard", func(e *ledger.Entry) { e.Guard = ledger.Guard{Mode: "always"} }},
		{"guard", func(e *ledger.Entry) { e.Guard = ledger.Guard{Mode: ledger.Block} }},
		{"guard", func(e *ledger.Entry) { e.Guard = ledger.Guard{Mode: ledger.Remind, Since: d} }},
		{"guard", func(e *ledger.Entry) { e.Guard = ledger.Guard{Since: d} }},
		{"refs", func(e *ledger.Entry) { e.Refs = []string{""} }},
		{"refs", func(e *ledger.Entry) { e.Refs = []string{"a`b"} }},
		{"refs", func(e *ledger.Entry) { e.Refs = []string{"x\ny"} }},
		{"refs", func(e *ledger.Entry) { e.Refs = []string{strings.Repeat("f", 499)} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: "CLAUDE.md"} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: "README.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude/rules/a`b.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude/rules/a.md\n- Guard: remind", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude\\rules\\a.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude/rules//a.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude/rules/./a.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) { e.LivesIn = ledger.Home{File: ".claude/rules/a\x00.md", Since: d} }},
		{"lives in", func(e *ledger.Entry) {
			e.LivesIn = ledger.Home{File: ".claude/rules/" + strings.Repeat("a", 480) + ".md", Since: d}
		}},
		{"ended", func(e *ledger.Entry) { e.Ended = ledger.Ended{On: d} }},
		{"ended", func(e *ledger.Entry) { e.Ended = ledger.Ended{Reason: "done"} }},
		{"ended", func(e *ledger.Entry) { e.Ended = ledger.Ended{On: d, Reason: "x\n### L-cccccc · rule"} }},
		{"ended", func(e *ledger.Entry) { e.Ended = ledger.Ended{On: d, Reason: strings.Repeat("r", 489)} }},
	}
	for i, tt := range tests {
		e := valid()
		tt.change(&e)
		t.Run(fmt.Sprintf("%d %s", i, tt.field), func(t *testing.T) {
			err := e.Validate()
			if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != tt.field {
				t.Errorf("Validate error = %v, want one about %s", err, tt.field)
			}
			l := &ledger.Ledger{Intro: []string{intro}, Entries: []ledger.Entry{e, valid2()}}
			out, err := l.Render()
			if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != tt.field {
				t.Errorf("Render error = %v, want one about %s", err, tt.field)
			}
			if out != nil {
				t.Errorf("Render returned %q with its error", out)
			}
		})
	}
}

func valid2() ledger.Entry {
	e := valid()
	e.ID = "L-valid2"
	return e
}

// TestRenderRefusesLedgers: a ledger whose learnings share an id, or whose
// intro the file could not hold as it is, is refused.
func TestRenderRefusesLedgers(t *testing.T) {
	tests := []struct {
		name  string
		field string
		l     ledger.Ledger
	}{
		{"one id twice", "id", ledger.Ledger{Entries: []ledger.Entry{valid(), valid()}}},
		{"a heading in the intro", "intro", ledger.Ledger{Intro: []string{"## Active"}}},
		{"a hashtag in the intro", "intro", ledger.Ledger{Intro: []string{"#x"}}},
		{"a conflict marker in the intro", "intro", ledger.Ledger{Intro: []string{"<<<<<<< HEAD"}}},
		{"a line break in the intro", "intro", ledger.Ledger{Intro: []string{"a\nb"}}},
		{"a control character in the intro", "intro", ledger.Ledger{Intro: []string{"a\x07b"}}},
		{"a leading blank in the intro", "intro", ledger.Ledger{Intro: []string{"", "a"}}},
		{"a trailing blank in the intro", "intro", ledger.Ledger{Intro: []string{"a", ""}}},
		{"two blanks in the intro", "intro", ledger.Ledger{Intro: []string{"a", "", "", "b"}}},
		{"a space-padded intro line", "intro", ledger.Ledger{Intro: []string{" a"}}},
		{"an intro line too long", "intro", ledger.Ledger{Intro: []string{strings.Repeat("a", 501)}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, err := tt.l.Render()
			if fe, ok := errors.AsType[*ledger.FieldError](err); !ok || fe.Field != tt.field {
				t.Errorf("Render error = %v, want one about %s", err, tt.field)
			}
			if out != nil {
				t.Errorf("Render returned %q with its error", out)
			}
		})
	}
}

// TestRenderOrder: active learnings come under ## Active and ended ones
// under ## Ended, each in the order the ledger holds them.
func TestRenderOrder(t *testing.T) {
	ended := func(id string) ledger.Entry {
		e := valid()
		e.ID = id
		e.Ended = ledger.Ended{On: day(2026, time.December, 5), Reason: "done"}
		return e
	}
	active := func(id string) ledger.Entry {
		e := valid()
		e.ID = id
		return e
	}
	l := &ledger.Ledger{Entries: []ledger.Entry{ended("L-end001"), active("L-act001"), ended("L-end002"), active("L-act002")}}
	got := parse(t, render(t, l))
	if want := []string{"L-act001", "L-act002", "L-end001", "L-end002"}; !slices.Equal(ids(got), want) {
		t.Errorf("read back %v, want %v", ids(got), want)
	}
}

// TestDates: a date is YYYY-MM-DD and a real day.
func TestDates(t *testing.T) {
	if d, err := ledger.ParseDate("2026-12-04"); err != nil || d != day(2026, time.December, 4) || d.String() != "2026-12-04" {
		t.Errorf("ParseDate(2026-12-04) = %v, %v", d, err)
	}
	if d, err := ledger.ParseDate("0001-01-01"); err != nil || d.String() != "0001-01-01" {
		t.Errorf("ParseDate(0001-01-01) = %v, %v", d, err)
	}
	for _, s := range []string{"", "2026-2-03", "2026-02-30", "26-02-03", "2026-02-03T00:00", " 2026-02-03", "2026/02/03", "２０２６-02-03", "+2026-02-03", "2026-02-03\n",
		"+026-12-04", "-001-01-01", "abcd-12-04", "2026-+1-04", "2026-12-+4", "2026-1a-04", "2026-12-0x"} {
		if d, err := ledger.ParseDate(s); err == nil {
			t.Errorf("ParseDate(%q) = %v, want an error", s, d)
		}
	}
	at := time.Date(2026, time.December, 4, 23, 30, 0, 0, time.FixedZone("UTC-5", -5*3600))
	if got := ledger.DateOf(at); got != day(2026, time.December, 4) {
		t.Errorf("DateOf(%v) = %v, want the day in the time's own zone", at, got)
	}
	if !(ledger.Date{}).IsZero() || day(2026, 1, 1).IsZero() {
		t.Error("IsZero is wrong")
	}
}

// TestLimits: a file over MaxSize is refused whole, quickly, and a file of
// exactly MaxSize is read.
func TestLimits(t *testing.T) {
	example := readTestdata(t, "example.md")
	padded := func(size int) []byte {
		return append(slices.Clone(example), bytes.Repeat([]byte("\n"), size-len(example))...)
	}
	l := parse(t, padded(ledger.MaxSize))
	if len(l.Entries) != 2 {
		t.Errorf("a file of MaxSize bytes gave %d learnings, want 2", len(l.Entries))
	}

	for _, size := range []int{ledger.MaxSize + 1, 5 << 20} {
		data := padded(size)
		start := time.Now()
		l, err := ledger.Parse(data)
		if d := time.Since(start); d > 100*time.Millisecond {
			t.Errorf("refusing %d bytes took %v", size, d)
		}
		list, _ := errors.AsType[ledger.ParseErrors](err)
		if len(list) != 1 || list[0].Line != 0 || !strings.Contains(list[0].Msg, "larger than") {
			t.Errorf("Parse of %d bytes: error %v, want one about the size", size, err)
		}
		if l == nil || len(l.Entries) != 0 || len(l.Intro) != 0 {
			t.Errorf("Parse of %d bytes returned %#v, want an empty ledger", size, l)
		}
	}
}

// TestParseErrorsWhole: a file too large is refused whole, and a file with
// a bad line is not.
func TestParseErrorsWhole(t *testing.T) {
	_, err := ledger.Parse([]byte(strings.Repeat("x", ledger.MaxSize+1)))
	if errs, ok := errors.AsType[ledger.ParseErrors](err); !ok || !errs.Whole() {
		t.Errorf("a file over MaxSize gave %v, want one error for the whole file", err)
	}
	_, err = ledger.Parse([]byte("# Learnings\n\n## Active\n\nstray text\n\n## Ended\n"))
	if errs, ok := errors.AsType[ledger.ParseErrors](err); !ok || errs.Whole() {
		t.Errorf("a file with a bad line gave %v, want errors for its lines", err)
	}
}

// TestMarkdown: one learning reads as the ledger writes it, and parses
// back to itself inside a ledger.
func TestMarkdown(t *testing.T) {
	l, err := ledger.Parse([]byte(everyForm(t)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range l.Entries {
		md := e.Markdown()
		if !strings.HasPrefix(md, "### "+e.ID+" · "+string(e.Kind)+"\n"+e.Statement+"\n\n") || !strings.HasSuffix(md, "\n") {
			t.Errorf("%s: %q", e.ID, md)
		}
		section := "## Active\n\n"
		if !e.Ended.IsZero() {
			section = "## Active\n\n## Ended\n\n"
		}
		back, err := ledger.Parse([]byte("# Learnings\n\n" + section + md))
		if err != nil || len(back.Entries) != 1 || back.Entries[0].Markdown() != md {
			t.Errorf("%s does not parse back: %v\n%s", e.ID, err, md)
		}
	}
}

func TestIDsIn(t *testing.T) {
	for text, want := range map[string][]string{
		"Use pnpm. (L-k7q2m9)":                           {"L-k7q2m9"},
		"L-k7q2m9 and L-b3x8tt, then L-k7q2m9 again":     {"L-k7q2m9", "L-b3x8tt"},
		"L-k7q2m9L-b3x8tt":                               nil,
		"XL-k7q2m9 L-K7Q2M9 L-k7q2m L-k7q2m90 -L-k7q2m9": nil,
		"(L-k7q2m9,L-b3x8tt)":                            {"L-k7q2m9", "L-b3x8tt"},
		"":                                               nil,
	} {
		if got := ledger.IDsIn(text); !slices.Equal(got, want) {
			t.Errorf("IDsIn(%q) = %q, want %q", text, got, want)
		}
	}
}
