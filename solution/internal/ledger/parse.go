package ledger

import (
	"bytes"
	"cmp"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// MaxSize is the size in bytes of the largest ledger file the parser
// reads. A larger file is refused whole.
const MaxSize = 1 << 20

// LineError is a line of a ledger file that the parser could not read.
type LineError struct {
	// Line is the line's number, counted from 1. It is 0 for an error
	// about the file as a whole.
	Line int
	Msg  string
}

func (e *LineError) Error() string {
	if e.Line == 0 {
		return e.Msg
	}
	return fmt.Sprintf("line %d: %s", e.Line, e.Msg)
}

// ParseErrors is the error Parse returns: every line it could not read, in
// the order of the lines.
type ParseErrors []*LineError

func (l ParseErrors) Error() string {
	switch len(l) {
	case 0:
		return "no errors"
	case 1:
		return l[0].Error()
	}
	return fmt.Sprintf("%s (and %d more errors)", l[0], len(l)-1)
}

// Whole reports whether l refuses the file as a whole, as for a file
// larger than MaxSize, rather than some of its lines.
func (l ParseErrors) Whole() bool {
	return len(l) == 1 && l[0].Line == 0
}

// Err returns l as an error, or nil if l is empty.
func (l ParseErrors) Err() error {
	if len(l) == 0 {
		return nil
	}
	return l
}

// field is a field of a learning, as a line of the ledger writes it:
// - Name: value.
type field struct {
	name     string
	required bool
	// get returns the value the field has in e, or "" when e leaves it
	// out.
	get func(e *Entry) string
	// set reads a value into e.
	set func(e *Entry, value string) error
}

// fields are the fields of a learning, in the order the ledger writes
// them.
var fields = []field{
	{"Why", true, func(e *Entry) string { return e.Why }, func(e *Entry, v string) error {
		e.Why = v
		return checkText(v)
	}},
	{"Said by", true, func(e *Entry) string { return e.SaidBy }, func(e *Entry, v string) error {
		e.SaidBy = v
		return checkText(v)
	}},
	{"Recorded by", true, func(e *Entry) string { return e.RecordedBy }, func(e *Entry, v string) error {
		e.RecordedBy = v
		return checkText(v)
	}},
	{"On", true, func(e *Entry) string { return e.On.String() }, func(e *Entry, v string) (err error) {
		e.On, err = parseDate(v)
		return err
	}},
	{"Applies to", false, func(e *Entry) string {
		if e.AppliesTo.Kind == Everywhere {
			return ""
		}
		return e.AppliesTo.String()
	}, func(e *Entry, v string) (err error) {
		e.AppliesTo, err = parseScope(v)
		return err
	}},
	{"Until", false, func(e *Entry) string { return e.Until.String() }, func(e *Entry, v string) (err error) {
		e.Until, err = parseUntil(v)
		return err
	}},
	{"Guard", false, func(e *Entry) string { return e.Guard.String() }, func(e *Entry, v string) (err error) {
		e.Guard, err = parseGuard(v)
		return err
	}},
	{"Refs", false, func(e *Entry) string { return list(e.Refs) }, func(e *Entry, v string) (err error) {
		if e.Refs, err = parseList(v); err != nil {
			return err
		}
		return checkRefs(e.Refs)
	}},
	{"Lives in", false, func(e *Entry) string { return e.LivesIn.String() }, func(e *Entry, v string) (err error) {
		e.LivesIn, err = parseHome(v)
		return err
	}},
	{"Ended", false, func(e *Entry) string {
		if e.Ended.IsZero() {
			return ""
		}
		return e.Ended.String()
	}, func(e *Entry, v string) (err error) {
		e.Ended, err = parseEnded(v)
		return err
	}},
}

// fieldNames lists the fields for an error message.
var fieldNames = func() string {
	var names []string
	for _, f := range fields {
		names = append(names, f.name)
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}()

// The parts of a file a line can be in.
const (
	preamble = iota // before ## Active: the title and the intro
	active
	ended
)

// block is the lines from a heading to the next one: a learning, or the
// lines under a heading the ledger does not have, which are skipped.
type block struct {
	line    int // of the heading
	section int
	learn   bool // a learning, as opposed to lines to skip
	entry   Entry
	idOK    bool // the heading holds a valid id
	broken  bool // a line of the learning could not be read
	stated  bool // the statement was read
	started bool // a field was read
	seen    []bool
}

type parser struct {
	l       *Ledger
	errs    ParseErrors
	cur     *block
	blocks  []*block
	section int
	started bool // a line that is not blank was read
	titled  bool // the title was read
	blank   bool // a blank line came after the last line of the intro
	actives int  // ## Active headings read
	endeds  int  // ## Ended headings read
}

func (p *parser) fail(line int, format string, args ...any) {
	p.errs = append(p.errs, &LineError{Line: line, Msg: fmt.Sprintf(format, args...)})
}

// Parse reads a ledger file. It always returns a Ledger, which holds the
// intro and every learning it could read: the active ones, then the ended
// ones, each in the order of the file. If a line could not be read, it
// also returns ParseErrors, and the learning the line is in is left out.
// A learning whose id another one also has is left out too.
//
// A byte-order mark at the start, CRLF line endings, blank lines, spaces
// and tabs at either end of a line, fields in another order, and spaces
// inside a value are read as if the file were in the canonical form that
// Render writes. A file larger than MaxSize is refused whole.
func Parse(data []byte) (*Ledger, error) {
	p := &parser{l: &Ledger{}}
	if len(data) > MaxSize {
		p.fail(0, "the file is larger than the %d bytes the program reads", MaxSize)
		return p.l, p.errs.Err()
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	n := 0
	for line := range strings.Lines(string(data)) {
		n++
		line = strings.TrimSuffix(line, "\n")
		line = strings.TrimSuffix(line, "\r")
		p.read(n, strings.Trim(line, " \t"))
	}
	p.end()
	p.finish()
	slices.SortStableFunc(p.errs, func(a, b *LineError) int { return cmp.Compare(a.Line, b.Line) })
	return p.l, p.errs.Err()
}

func (p *parser) read(n int, line string) {
	if line == "" {
		p.blank = true
		return
	}
	if !p.started {
		p.started = true
		if line == "# Learnings" {
			p.titled = true
			return
		}
		p.fail(n, "the file must start with # Learnings")
	}
	switch {
	case line == "# Learnings":
		p.end()
		if p.titled {
			p.fail(n, "a second # Learnings heading")
		}
		p.titled = true
	case line == "## Active":
		p.end()
		switch {
		case p.actives > 0:
			p.fail(n, "a second ## Active heading")
		case p.endeds > 0:
			p.fail(n, "## Active after ## Ended")
		}
		p.actives++
		p.section = active
	case line == "## Ended":
		p.end()
		if p.endeds > 0 {
			p.fail(n, "a second ## Ended heading")
		}
		p.endeds++
		p.section = ended
	case strings.HasPrefix(line, "### "):
		p.end()
		p.heading(n, line)
	case strings.HasPrefix(line, "#"):
		p.end()
		p.fail(n, "a heading the ledger does not have: %q", line)
		p.cur = &block{line: n}
	case conflictMarker(line):
		p.fail(n, "a merge conflict marker: finish the merge first")
		if p.cur != nil {
			p.cur.broken = true
		}
	case p.cur != nil:
		p.cur.read(p, n, line)
	case p.section == preamble:
		if err := checkIntroLine(line); err != nil {
			p.fail(n, "the intro %v", err)
			break
		}
		if p.blank && len(p.l.Intro) > 0 {
			p.l.Intro = append(p.l.Intro, "")
		}
		p.l.Intro = append(p.l.Intro, line)
	case strings.HasPrefix(line, "- "):
		p.fail(n, "a field outside a learning")
	default:
		p.fail(n, "text outside a learning")
	}
	p.blank = false
}

// heading starts the learning whose heading is line: ### <id> · <kind>.
func (p *parser) heading(n int, line string) {
	b := &block{line: n, section: p.section, learn: true, seen: make([]bool, len(fields))}
	p.cur = b
	if p.section == preamble {
		p.fail(n, "a learning before ## Active")
		b.broken = true
	}
	id, kind, ok := strings.Cut(line[len("### "):], "·")
	if !ok || strings.Contains(kind, "·") {
		p.fail(n, "write the heading as ### <id> · <kind>, as in ### L-k7q2m9 · rule")
		b.broken = true
		return
	}
	b.entry.ID = strings.Trim(id, " ")
	b.entry.Kind = Kind(strings.Trim(kind, " "))
	if err := checkID(b.entry.ID); err != nil {
		p.fail(n, "%v", err)
		b.broken = true
	} else {
		b.idOK = true
	}
	if err := checkKind(b.entry.Kind); err != nil {
		p.fail(n, "%v", err)
		b.broken = true
	}
}

// read takes a line of the learning that is not a heading: the statement,
// or a field.
func (b *block) read(p *parser, n int, line string) {
	if !b.learn {
		return
	}
	if !strings.HasPrefix(line, "- ") {
		if b.stated || b.started {
			p.fail(n, "the statement is one line, and the lines after it are fields, written - Name: value")
			b.broken = true
			return
		}
		b.stated = true
		b.entry.Statement = line
		if err := checkStatement(line); err != nil {
			p.fail(n, "the statement %v", err)
			b.broken = true
		}
		return
	}
	b.started = true
	name, value, ok := strings.Cut(line[len("- "):], ":")
	if !ok {
		p.fail(n, "a list item that is not a field: write - Name: value")
		b.broken = true
		return
	}
	name = strings.Trim(name, " ")
	i := slices.IndexFunc(fields, func(f field) bool { return f.name == name })
	switch {
	case i < 0:
		p.fail(n, "unknown field %q; the fields are %s", name, fieldNames)
		b.broken = true
	case b.seen[i]:
		p.fail(n, "a second %s field", name)
		b.broken = true
	default:
		b.seen[i] = true
		if err := fields[i].set(&b.entry, strings.TrimLeft(value, " ")); err != nil {
			p.fail(n, "the %s field %v", name, err)
			b.broken = true
		}
	}
}

// end closes the block being read, if there is one.
func (p *parser) end() {
	b := p.cur
	p.cur = nil
	if b == nil || !b.learn {
		return
	}
	if !b.stated {
		p.fail(b.line, "the learning has no statement")
		b.broken = true
	}
	for i, f := range fields {
		if f.required && !b.seen[i] {
			p.fail(b.line, "the learning has no %s field", f.name)
			b.broken = true
		}
	}
	isEnded := b.seen[len(fields)-1]
	switch {
	case b.section == active && isEnded:
		p.fail(b.line, "an ended learning under ## Active: move it under ## Ended")
		b.broken = true
	case b.section == ended && !isEnded:
		p.fail(b.line, "a learning under ## Ended needs an Ended field")
		b.broken = true
	}
	p.blocks = append(p.blocks, b)
}

// finish keeps the learnings that could be read, unless another learning
// has the same id, in which case none of them is kept.
func (p *parser) finish() {
	first := map[string]int{}
	twice := map[string]bool{}
	for _, b := range p.blocks {
		if !b.idOK {
			continue
		}
		if line, ok := first[b.entry.ID]; ok {
			p.fail(b.line, "the id %s is also used at line %d: no learning with it is used until each has an id of its own", b.entry.ID, line)
			twice[b.entry.ID] = true
			continue
		}
		first[b.entry.ID] = b.line
	}
	// The active learnings come first, as Render writes them, even from a
	// file whose ## Ended comes before ## Active.
	for _, wantEnded := range []bool{false, true} {
		for _, b := range p.blocks {
			if !b.broken && !twice[b.entry.ID] && b.entry.Ended.IsZero() != wantEnded {
				p.l.Entries = append(p.l.Entries, b.entry)
			}
		}
	}
}

// ParseScope reads the value of an Applies to field, such as
// paths `src/api/**`.
func ParseScope(s string) (Scope, error) {
	scope, err := parseScope(s)
	if err != nil {
		return Scope{}, &FieldError{Field: "applies to", Err: err}
	}
	return scope, nil
}

func parseScope(v string) (Scope, error) {
	word, rest, _ := strings.Cut(v, " ")
	rest = strings.TrimLeft(rest, " ")
	switch kind := ScopeKind(word); kind {
	case "everywhere":
		if rest != "" {
			return Scope{}, errors.New("says everywhere, which takes nothing after it")
		}
		return Scope{}, nil
	case Paths, Commands, Tasks:
		items, err := parseList(rest)
		if err != nil {
			return Scope{}, err
		}
		s := Scope{Kind: kind, Items: items}
		return s, s.check()
	}
	return Scope{}, errors.New("must start with everywhere, paths, commands or tasks")
}

// ParseUntil reads the value of an Until field, such as
// branch `redesign` is merged.
func ParseUntil(s string) (Until, error) {
	u, err := parseUntil(s)
	if err != nil {
		return Until{}, &FieldError{Field: "until", Err: err}
	}
	return u, nil
}

var errUntil = errors.New("must be date YYYY-MM-DD, branch `name` is merged, tag `glob` exists, " +
	"path `p` exists, path `p` is gone, or a condition in double quotes that a person confirms")

func parseUntil(v string) (Until, error) {
	if len(v) >= 2 && strings.HasPrefix(v, `"`) && strings.HasSuffix(v, `"`) {
		text := strings.Trim(v[1:len(v)-1], " ")
		u := Until{Kind: UntilConfirmed, Arg: text}
		return u, u.check()
	}
	word, rest, _ := strings.Cut(v, " ")
	rest = strings.TrimLeft(rest, " ")
	var u Until
	switch word {
	case "date":
		d, err := parseDate(rest)
		if err != nil {
			return Until{}, err
		}
		u = Until{Kind: UntilDate, Date: d}
	case "branch", "tag", "path":
		arg, tail, err := backticked(rest, word)
		if err != nil {
			return Until{}, err
		}
		switch tail = squeeze(tail); {
		case word == "branch" && tail == "is merged":
			u = Until{Kind: UntilMerged, Arg: arg}
		case word == "tag" && tail == "exists":
			u = Until{Kind: UntilTag, Arg: arg}
		case word == "path" && tail == "exists":
			u = Until{Kind: UntilExists, Arg: arg}
		case word == "path" && tail == "is gone":
			u = Until{Kind: UntilGone, Arg: arg}
		case word == "branch":
			return Until{}, errors.New("must read branch `name` is merged")
		case word == "tag":
			return Until{}, errors.New("must read tag `glob` exists")
		default:
			return Until{}, errors.New("must read path `p` exists or path `p` is gone")
		}
	default:
		return Until{}, errUntil
	}
	return u, u.check()
}

// backticked reads the item in backticks at the start of s, and returns it
// and what follows it.
func backticked(s, what string) (item, rest string, err error) {
	if !strings.HasPrefix(s, "`") {
		return "", "", fmt.Errorf("needs the %s in backticks, as in %s", what, map[string]string{
			"branch": "branch `name` is merged", "tag": "tag `glob` exists", "path": "path `p` exists",
		}[what])
	}
	item, rest, ok := strings.Cut(s[1:], "`")
	if !ok {
		return "", "", errors.New("has a backtick that is not closed")
	}
	return strings.Trim(item, " "), rest, nil
}

// squeeze joins the words of s, which spaces separate, with one space.
func squeeze(s string) string {
	return strings.Join(strings.FieldsFunc(s, func(r rune) bool { return r == ' ' }), " ")
}

// parseList reads items in backticks, separated by commas: `a`, `b`.
func parseList(s string) ([]string, error) {
	var items []string
	for {
		if !strings.HasPrefix(s, "`") {
			return nil, errNoBackticks
		}
		item, rest, ok := strings.Cut(s[1:], "`")
		if !ok {
			return nil, errors.New("has a backtick that is not closed")
		}
		item = strings.Trim(item, " ")
		if item == "" {
			return nil, errors.New("has an empty item")
		}
		if err := checkItem(item); err != nil {
			return nil, err
		}
		items = append(items, item)
		s = strings.TrimLeft(rest, " ")
		if s == "" {
			return items, nil
		}
		if s[0] != ',' {
			return nil, errors.New("needs a comma between items")
		}
		if s = strings.TrimLeft(s[1:], " "); s == "" {
			return nil, errors.New("has a comma with nothing after it")
		}
	}
}

// parseHome reads the value of a Lives in field, such as
// `CLAUDE.md` since 2026-12-06. The date follows the last " since ",
// since a file's name may hold the words too.
func parseHome(v string) (Home, error) {
	items, rest, ok := strings.CutLast(v, " since ")
	if !ok {
		return Home{}, errHome
	}
	files, err := parseList(strings.TrimSpace(items))
	if err != nil || len(files) != 1 {
		return Home{}, errHome
	}
	d, err := parseDate(strings.TrimSpace(rest))
	if err != nil {
		return Home{}, err
	}
	h := Home{File: files[0], Since: d}
	return h, h.check()
}

func parseGuard(v string) (Guard, error) {
	words := strings.FieldsFunc(v, func(r rune) bool { return r == ' ' })
	switch {
	case len(words) == 1 && words[0] == "remind":
		return Guard{Mode: Remind}, nil
	case len(words) == 3 && words[0] == "block" && words[1] == "since":
		d, err := parseDate(words[2])
		if err != nil {
			return Guard{}, err
		}
		return Guard{Mode: Block, Since: d}, nil
	}
	return Guard{}, errGuard
}

func parseEnded(v string) (Ended, error) {
	date, reason, ok := strings.Cut(v, ",")
	if !ok {
		return Ended{}, errEnded
	}
	d, err := parseDate(strings.Trim(date, " "))
	if err != nil {
		return Ended{}, err
	}
	e := Ended{On: d, Reason: strings.Trim(reason, " ")}
	return e, e.check()
}
