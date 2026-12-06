package ledger

import (
	"cmp"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// MaxText is the most characters a statement, a line of the intro or the
// value of a field may hold.
const MaxText = 500

// Kind is what sort of learning an entry is.
type Kind string

// The kinds of learning.
const (
	Decision Kind = "decision"
	Rule     Kind = "rule"
	Lesson   Kind = "lesson"
)

// idPattern is what an id is: L- and six characters, drawn at random from
// lowercase letters and digits when the program makes one.
var idPattern = regexp.MustCompile(`^L-[a-z0-9]{6}$`)

// Date is a day of the calendar, which the ledger writes as YYYY-MM-DD.
// The zero Date is no date.
type Date struct {
	Year  int
	Month time.Month
	Day   int
}

var errNotDate = errors.New("is not a date written as YYYY-MM-DD")

// ParseDate reads a date written as YYYY-MM-DD, such as 2026-12-04.
func ParseDate(s string) (Date, error) {
	d, err := parseDate(s)
	if err != nil {
		return Date{}, fmt.Errorf("ledger: %q %w", s, err)
	}
	return d, nil
}

func parseDate(s string) (Date, error) {
	if len(s) != len("2006-01-02") || s[4] != '-' || s[7] != '-' {
		return Date{}, errNotDate
	}
	for i := range len(s) {
		if i != 4 && i != 7 && (s[i] < '0' || s[i] > '9') {
			return Date{}, errNotDate
		}
	}
	year, _ := strconv.Atoi(s[:4])
	month, _ := strconv.Atoi(s[5:7])
	day, _ := strconv.Atoi(s[8:])
	d := Date{Year: year, Month: time.Month(month), Day: day}
	if !d.valid() {
		return Date{}, errNotDate
	}
	return d, nil
}

// DateOf returns the day t falls on in its own time zone.
func DateOf(t time.Time) Date {
	year, month, day := t.Date()
	return Date{Year: year, Month: month, Day: day}
}

// IsZero reports whether d is no date.
func (d Date) IsZero() bool { return d == Date{} }

// String returns d as YYYY-MM-DD.
func (d Date) String() string {
	return fmt.Sprintf("%04d-%02d-%02d", d.Year, int(d.Month), d.Day)
}

// compare returns -1 if d is before e, +1 if it is after, and 0 if they
// are the same day.
func (d Date) compare(e Date) int {
	return cmp.Or(cmp.Compare(d.Year, e.Year), cmp.Compare(d.Month, e.Month), cmp.Compare(d.Day, e.Day))
}

// valid reports whether d is a real day with a year of four digits.
func (d Date) valid() bool {
	if d.Year < 0 || d.Year > 9999 {
		return false
	}
	t := time.Date(d.Year, d.Month, d.Day, 0, 0, 0, 0, time.UTC)
	return DateOf(t) == d
}

// ScopeKind is where a learning applies: everywhere, or where one of its
// items matches.
type ScopeKind string

// The kinds of scope. The zero ScopeKind is Everywhere.
const (
	Everywhere ScopeKind = ""
	Paths      ScopeKind = "paths"
	Commands   ScopeKind = "commands"
	Tasks      ScopeKind = "tasks"
)

// Scope is the Applies to field: path globs, command patterns or task
// keywords, which the ledger keeps as written. The zero Scope applies
// everywhere, and the ledger leaves its field out.
type Scope struct {
	Kind  ScopeKind
	Items []string
}

// String returns the scope as the ledger writes it, such as
// paths `src/api/**`, `src/db/**`.
func (s Scope) String() string {
	if s.Kind == Everywhere {
		return "everywhere"
	}
	return string(s.Kind) + " " + list(s.Items)
}

func (s Scope) check() error {
	switch s.Kind {
	case Everywhere:
		if len(s.Items) > 0 {
			return errors.New("applies everywhere, so it takes no items")
		}
		return nil
	case Paths, Commands, Tasks:
	default:
		return fmt.Errorf("has the kind %q: it must be everywhere, paths, commands or tasks", string(s.Kind))
	}
	if len(s.Items) == 0 {
		return errNoBackticks
	}
	if err := checkItems(s.Items); err != nil {
		return err
	}
	return checkLength(s.String())
}

// UntilKind is the sort of condition that ends a learning.
type UntilKind string

// The kinds of end condition. The zero UntilKind is no condition.
const (
	UntilNone      UntilKind = ""
	UntilDate      UntilKind = "date"
	UntilMerged    UntilKind = "branch"
	UntilTag       UntilKind = "tag"
	UntilExists    UntilKind = "path exists"
	UntilGone      UntilKind = "path is gone"
	UntilConfirmed UntilKind = "confirmed"
)

// Until is the condition that ends a learning: a date, a branch that is
// merged, a tag that exists, a path that exists or is gone, or text that
// only a person can confirm. The zero Until is no condition.
type Until struct {
	Kind UntilKind
	// Date is the day of UntilDate.
	Date Date
	// Arg is the branch, the tag glob, the path, or the text of
	// UntilConfirmed.
	Arg string
}

// String returns the condition as the ledger writes it, such as
// branch `redesign` is merged.
func (u Until) String() string {
	switch u.Kind {
	case UntilDate:
		return "date " + u.Date.String()
	case UntilMerged:
		return "branch `" + u.Arg + "` is merged"
	case UntilTag:
		return "tag `" + u.Arg + "` exists"
	case UntilExists:
		return "path `" + u.Arg + "` exists"
	case UntilGone:
		return "path `" + u.Arg + "` is gone"
	case UntilConfirmed:
		return `"` + u.Arg + `"`
	}
	return ""
}

func (u Until) check() error {
	switch u.Kind {
	case UntilNone:
		if u.Arg != "" || !u.Date.IsZero() {
			return errors.New("has a value but no kind")
		}
		return nil
	case UntilDate:
		if u.Arg != "" {
			return errors.New("is a date, so it takes no other value")
		}
		if !u.Date.valid() {
			return errNotDate
		}
	case UntilMerged, UntilTag, UntilExists, UntilGone:
		if !u.Date.IsZero() {
			return errors.New("takes no date")
		}
		if err := checkItem(u.Arg); err != nil {
			return err
		}
	case UntilConfirmed:
		if !u.Date.IsZero() {
			return errors.New("takes no date")
		}
		if err := checkText(u.Arg); err != nil {
			return fmt.Errorf("has a condition that %w", err)
		}
	default:
		return fmt.Errorf("has the kind %q, which is no end condition", string(u.Kind))
	}
	return checkLength(u.String())
}

// GuardMode is how a guard enforces its rule.
type GuardMode string

// The modes of a guard. The zero GuardMode is no guard.
const (
	NoGuard GuardMode = ""
	Remind  GuardMode = "remind"
	Block   GuardMode = "block"
)

// Guard is the Guard field: remind, or block since a date. The zero Guard
// is no guard.
type Guard struct {
	Mode  GuardMode
	Since Date
}

// String returns the guard as the ledger writes it.
func (g Guard) String() string {
	switch g.Mode {
	case Remind:
		return "remind"
	case Block:
		return "block since " + g.Since.String()
	}
	return ""
}

func (g Guard) check() error {
	switch g.Mode {
	case NoGuard, Remind:
		if !g.Since.IsZero() {
			return errGuard
		}
		return nil
	case Block:
		if !g.Since.valid() {
			return errNotDate
		}
		return nil
	}
	return errGuard
}

var errGuard = errors.New("must be remind or block since YYYY-MM-DD")

// Ended is the Ended field: the day a learning ended and why. The zero
// Ended is a learning that has not ended.
type Ended struct {
	On     Date
	Reason string
}

// IsZero reports whether e is a learning that has not ended.
func (e Ended) IsZero() bool { return e == Ended{} }

// String returns the field's value as the ledger writes it.
func (e Ended) String() string { return e.On.String() + ", " + e.Reason }

func (e Ended) check() error {
	if !e.On.valid() {
		return errNotDate
	}
	if err := checkText(e.Reason); err != nil {
		return fmt.Errorf("has a reason that %w", err)
	}
	return checkLength(e.String())
}

var errEnded = errors.New("must be the date, a comma and the reason, as in 2026-12-04, superseded by L-9d2f4c")

// Entry is one learning.
type Entry struct {
	ID         string
	Kind       Kind
	Statement  string
	Why        string
	SaidBy     string
	RecordedBy string
	On         Date
	// AppliesTo is where it applies. The zero Scope is everywhere.
	AppliesTo Scope
	// Until is what ends it. The zero Until is nothing.
	Until Until
	Guard Guard
	// Refs are files and commands it mentions, as written.
	Refs []string
	// LivesIn is the instruction file that holds it, which Claude Code
	// loads itself, so the plugin does not deliver it. The zero Home is
	// the ledger alone.
	LivesIn Home
	// Ended is when it ended and why. The zero Ended is an active learning.
	Ended Ended
}

// Home is the instruction file a learning lives in, and since when.
type Home struct {
	// File is the file, relative to the project's root: CLAUDE.md,
	// CLAUDE.local.md, .claude/CLAUDE.md or a .md file under
	// .claude/rules/.
	File  string
	Since Date
}

// IsZero reports whether h is no home: the learning lives in the ledger
// alone.
func (h Home) IsZero() bool { return h == Home{} }

// String returns the home as the ledger writes it, as
// `CLAUDE.md` since 2026-12-06.
func (h Home) String() string {
	if h.IsZero() {
		return ""
	}
	return "`" + h.File + "` since " + h.Since.String()
}

var errHome = errors.New("must be an instruction file in backticks and the date since it is there, as `CLAUDE.md` since 2026-12-06; " +
	"the file is CLAUDE.md, CLAUDE.local.md, .claude/CLAUDE.md or a .md file under .claude/rules/")

func (h Home) check() error {
	switch {
	case h.IsZero():
		return nil
	case !IsInstructionFile(h.File):
		return errHome
	case !h.Since.valid():
		return errNotDate
	}
	return checkItem(h.File)
}

// IsInstructionFile reports whether name, a path relative to the
// project's root written with /, is an instruction file a learning can
// live in: CLAUDE.md, CLAUDE.local.md, .claude/CLAUDE.md, or a .md file
// under .claude/rules/.
func IsInstructionFile(name string) bool {
	switch name {
	case "CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md":
		return true
	}
	rest, ok := strings.CutPrefix(name, ".claude/rules/")
	if !ok || !strings.HasSuffix(rest, ".md") || strings.ContainsAny(rest, "\\`") {
		return false
	}
	for part := range strings.SplitSeq(rest, "/") {
		if part == "" || part == "." || part == ".." || part == ".md" {
			return false
		}
	}
	return true
}

// FieldError is the error for a field that the ledger cannot hold as it
// is. Field is the field's name in lowercase, as in "statement",
// "said by" or "applies to".
type FieldError struct {
	Field string
	Err   error
}

func (e *FieldError) Error() string { return e.Field + ": " + e.Err.Error() }

func (e *FieldError) Unwrap() error { return e.Err }

// Validate returns a *FieldError for the first field of e that the ledger
// cannot hold as it is, or that would read back as something else, and
// nil if there is none.
func (e *Entry) Validate() error {
	checks := []struct {
		field string
		check func() error
	}{
		{"id", func() error { return checkID(e.ID) }},
		{"kind", func() error { return checkKind(e.Kind) }},
		{"statement", func() error { return checkStatement(e.Statement) }},
		{"why", func() error { return checkText(e.Why) }},
		{"said by", func() error { return checkText(e.SaidBy) }},
		{"recorded by", func() error { return checkText(e.RecordedBy) }},
		{"on", func() error {
			if !e.On.valid() {
				return errNotDate
			}
			return nil
		}},
		{"applies to", e.AppliesTo.check},
		{"until", e.Until.check},
		{"guard", e.Guard.check},
		{"refs", func() error { return checkRefs(e.Refs) }},
		{"lives in", e.LivesIn.check},
		{"ended", func() error {
			if e.Ended.IsZero() {
				return nil
			}
			return e.Ended.check()
		}},
	}
	for _, c := range checks {
		if err := c.check(); err != nil {
			return &FieldError{Field: c.field, Err: err}
		}
	}
	return nil
}

// IsID reports whether s is an id, as L-k7q2m9 is.
func IsID(s string) bool { return idPattern.MatchString(s) }

// idInText finds an id inside a text, as a word of its own.
var idInText = regexp.MustCompile(`(?:^|[^A-Za-z0-9_-])(L-[a-z0-9]{6})(?:$|[^A-Za-z0-9_-])`)

// IDsIn returns the ids that text holds as words of their own, such as
// the L-k7q2m9 of "Use pnpm. (L-k7q2m9)", in order, each once.
func IDsIn(text string) []string {
	var out []string
	for i := 0; i < len(text); {
		m := idInText.FindStringSubmatchIndex(text[i:])
		if m == nil {
			break
		}
		if id := text[i+m[2] : i+m[3]]; !slices.Contains(out, id) {
			out = append(out, id)
		}
		i += m[3]
	}
	return out
}

func checkID(id string) error {
	if !idPattern.MatchString(id) {
		return fmt.Errorf("%q is not an id, which is L- and six lowercase letters or digits", id)
	}
	return nil
}

func checkKind(k Kind) error {
	if !slices.Contains([]Kind{Decision, Rule, Lesson}, k) {
		return fmt.Errorf("unknown kind %q; the kinds are decision, rule and lesson", string(k))
	}
	return nil
}

func checkRefs(refs []string) error {
	if len(refs) == 0 {
		return nil
	}
	if err := checkItems(refs); err != nil {
		return err
	}
	return checkLength(list(refs))
}

// checkText returns what keeps s from being a line of the ledger or a part
// of one, or nil: it must be valid UTF-8 and not empty, hold no control,
// line-breaking or invisible formatting character, have no space at
// either end, and hold at most MaxText characters. The zero-width joiner
// and non-joiner pass, since emoji and some scripts need them.
func checkText(s string) error {
	switch {
	case s == "":
		return errors.New("is empty")
	case !utf8.ValidString(s):
		return errors.New("is not valid UTF-8")
	}
	for _, r := range s {
		if what := forbidden(r); what != "" {
			return fmt.Errorf("holds U+%04X, %s", r, what)
		}
	}
	if s[0] == ' ' || s[len(s)-1] == ' ' {
		return errors.New("starts or ends with a space")
	}
	return checkLength(s)
}

// forbidden says what r is if a line of the ledger may not hold it, and
// returns "" if it may.
func forbidden(r rune) string {
	switch {
	case unicode.Is(unicode.Cc, r):
		return "a control character"
	case unicode.In(r, unicode.Zl, unicode.Zp):
		return "a line or paragraph separator"
	case unicode.Is(unicode.Cf, r) && r != '\u200c' && r != '\u200d':
		return "an invisible formatting character"
	}
	return ""
}

func checkLength(s string) error {
	if utf8.RuneCountInString(s) > MaxText {
		return fmt.Errorf("is longer than %d characters", MaxText)
	}
	return nil
}

// checkStatement returns what keeps s from being a statement: it must
// pass checkText and must not start like a line of another sort.
func checkStatement(s string) error {
	if err := checkText(s); err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(s, "#"):
		return errors.New("starts with #, so it would be read as a heading")
	case strings.HasPrefix(s, "- "):
		return errors.New("starts with a dash and a space, so it would be read as a field")
	case conflictMarker(s):
		return errors.New("starts like a merge conflict marker")
	}
	return nil
}

// checkIntroLine returns what keeps s from being a line of the intro.
func checkIntroLine(s string) error {
	if err := checkText(s); err != nil {
		return err
	}
	switch {
	case strings.HasPrefix(s, "#"):
		return errors.New("starts with #, so it would be read as a heading")
	case conflictMarker(s):
		return errors.New("starts like a merge conflict marker")
	}
	return nil
}

// conflictMarker reports whether line starts like one of the lines git
// writes into a file with a merge conflict.
func conflictMarker(line string) bool {
	for _, m := range []string{"<<<<<<<", "=======", ">>>>>>>", "|||||||"} {
		if strings.HasPrefix(line, m) {
			return true
		}
	}
	return false
}

var errNoBackticks = errors.New("needs each item in backticks, separated by commas, as in `src/api/**`, `src/db/**`")

// checkItem returns what keeps s from being an item of a list, or the
// branch, tag or path of an end condition.
func checkItem(s string) error {
	if err := checkText(s); err != nil {
		return fmt.Errorf("has an item that %w", err)
	}
	if strings.Contains(s, "`") {
		return errors.New("has an item that holds a backtick")
	}
	return nil
}

func checkItems(items []string) error {
	for _, it := range items {
		if err := checkItem(it); err != nil {
			return err
		}
	}
	return nil
}

// list writes items as the ledger does: `a`, `b`.
func list(items []string) string {
	var b strings.Builder
	for i, it := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("`" + it + "`")
	}
	return b.String()
}
