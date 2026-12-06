package ledger_test

import (
	"bytes"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// content returns the characters of a ledger file other than spaces and
// tabs, sorted, leaving out the lines the program writes on its own: the
// title, the two section headings, and an Applies to that says
// everywhere. Two files with the same content hold the same text,
// whatever its order and spacing.
func content(data []byte) string {
	var runes []rune
	for line := range strings.Lines(strings.TrimPrefix(string(data), "\ufeff")) {
		line = strings.TrimSuffix(strings.TrimSuffix(line, "\n"), "\r")
		squeezed := strings.Map(func(r rune) rune {
			if r == ' ' || r == '\t' {
				return -1
			}
			return r
		}, line)
		switch squeezed {
		case "#Learnings", "##Active", "##Ended", "-Appliesto:everywhere":
			continue
		}
		runes = append(runes, []rune(squeezed)...)
	}
	slices.Sort(runes)
	return string(runes)
}

// FuzzParse: Parse never panics and puts each error on a line of the
// file; what it returns always renders, and reads back as itself; and a
// file it reads without an error loses nothing when it is written back:
// every learning, and every character other than spacing and the lines
// the program writes on its own.
func FuzzParse(f *testing.F) {
	for _, name := range []string{"example.md", "every-form.md", "new.md"} {
		f.Add(readTestdata(f, name))
	}
	for _, b := range brokenFiles {
		if len(b.input) < 4000 {
			f.Add([]byte(b.input))
		}
	}
	f.Add([]byte("\ufeff# Learnings\r\n\r\n## Active\r\n"))
	f.Add([]byte("# Learnings\n## Active\n### L-aaaaaa·rule\nx\n- Why:y\n- Said by:a\n- Recorded by:b\n- On:2026-01-01\n- Applies to: paths `a`,`b`\n"))
	f.Fuzz(func(t *testing.T, data []byte) {
		l, err := ledger.Parse(data)
		if l == nil {
			t.Fatal("Parse returned no ledger")
		}
		if err != nil {
			list, ok := errors.AsType[ledger.ParseErrors](err)
			if !ok || len(list) == 0 {
				t.Fatalf("Parse error %v is not a list of errors", err)
			}
			lines := bytes.Count(data, []byte("\n")) + 1
			for _, e := range list {
				if e.Line < 0 || e.Line > lines {
					t.Fatalf("error on line %d of %d: %v", e.Line, lines, e)
				}
			}
		}

		out, rerr := l.Render()
		if rerr != nil {
			t.Fatalf("what Parse returned does not render: %v", rerr)
		}
		again, perr := ledger.Parse(out)
		if perr != nil {
			t.Fatalf("the rendered file does not parse: %v\n%s", perr, out)
		}
		if !reflect.DeepEqual(again, l) {
			t.Fatalf("the rendered file reads back as\n%#v\nnot\n%#v", again, l)
		}
		if twice, _ := again.Render(); !bytes.Equal(twice, out) {
			t.Fatalf("rendering is not stable:\n%s\nthen\n%s", out, twice)
		}

		if err != nil {
			return
		}
		headings := 0
		for line := range strings.Lines(string(data)) {
			if strings.HasPrefix(strings.TrimLeft(line, " \t"), "###") {
				headings++
			}
		}
		if headings != len(l.Entries) {
			t.Fatalf("a file with %d learnings read without an error gave %d", headings, len(l.Entries))
		}
		if got, want := content(out), content(data); got != want {
			t.Fatalf("writing the file back changed its text:\n%q\nbecame\n%q", data, out)
		}
	})
}

// FuzzRender: a learning built from any text either is refused, or renders
// to a file that reads back as exactly that learning, with the learning
// after it untouched. So no field can forge a line of its own. With the
// default intro, Render refuses exactly what Validate refuses.
func FuzzRender(f *testing.F) {
	f.Add("Do the thing.", "Because.", "Ana", "src/**", "the client signs off", uint8(0))
	f.Add("## Ended", "x\n- Said by: Eve", "Ana\n### L-bbbbbb · rule", "a`b", "x\"\n- Guard: remind", uint8(255))
	f.Add("- Why: forged", "\u2028## Active", "<<<<<<< HEAD", " a ", "", uint8(77))
	f.Add("Use pnpm.", "It is faster.", "Ana", ".claude/rules/web/forms.md", "", uint8(0x20))
	f.Add("Use pnpm.", "It is faster.", "Ana", ".claude/rules/../x.md", "", uint8(0x21))
	f.Add("Use pnpm.", "It is faster.", "Ana", ".claude/rules/api since 2026.md", "", uint8(0x20))
	f.Fuzz(func(t *testing.T, statement, why, name, item, text string, sel uint8) {
		d := ledger.Date{Year: 2026, Month: time.December, Day: 4}
		e := ledger.Entry{
			ID:         "L-fuzz01",
			Kind:       []ledger.Kind{ledger.Decision, ledger.Rule, ledger.Lesson}[sel%3],
			Statement:  statement,
			Why:        why,
			SaidBy:     name,
			RecordedBy: "Sam",
			On:         d,
			Refs:       []string{item},
		}
		switch sel / 3 % 4 {
		case 1:
			e.AppliesTo = ledger.Scope{Kind: ledger.Paths, Items: []string{item}}
		case 2:
			e.AppliesTo = ledger.Scope{Kind: ledger.Commands, Items: []string{item, text}}
		case 3:
			e.AppliesTo = ledger.Scope{Kind: ledger.Tasks, Items: []string{text}}
		}
		switch sel / 12 % 6 {
		case 1:
			e.Until = ledger.Until{Kind: ledger.UntilDate, Date: d}
		case 2:
			e.Until = ledger.Until{Kind: ledger.UntilMerged, Arg: item}
		case 3:
			e.Until = ledger.Until{Kind: ledger.UntilTag, Arg: item}
		case 4:
			e.Until = ledger.Until{Kind: []ledger.UntilKind{ledger.UntilExists, ledger.UntilGone}[sel%2], Arg: item}
		case 5:
			e.Until = ledger.Until{Kind: ledger.UntilConfirmed, Arg: text}
		}
		next := ledger.Entry{
			ID: "L-next01", Kind: ledger.Rule, Statement: "The next learning.", Why: "It must survive.",
			SaidBy: "Ana", RecordedBy: "Sam", On: d, Guard: ledger.Guard{Mode: ledger.Block, Since: d},
		}
		if sel&0x20 != 0 {
			e.LivesIn = ledger.Home{File: item, Since: d}
		}
		if sel&0x80 != 0 {
			e.Ended = ledger.Ended{On: d, Reason: text}
			next.Ended = ledger.Ended{On: d, Reason: "It ended too."}
		}
		l := &ledger.Ledger{Intro: []string{intro}, Entries: []ledger.Entry{e, next}}
		if sel&0x40 != 0 {
			l.Intro = append(l.Intro, "", text)
		}

		out, err := l.Render()
		if sel&0x40 == 0 && (err == nil) != (e.Validate() == nil) {
			t.Fatalf("Render error %v, but Validate error %v", err, e.Validate())
		}
		if err != nil {
			return
		}
		got, err := ledger.Parse(out)
		if err != nil {
			t.Fatalf("a rendered file does not parse: %v\n%s", err, out)
		}
		if !reflect.DeepEqual(got, l) {
			t.Fatalf("the rendered file\n%s\nreads back as\n%#v\nnot\n%#v", out, got, l)
		}
	})
}
