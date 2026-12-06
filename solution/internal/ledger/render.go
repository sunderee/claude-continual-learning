package ledger

import (
	"errors"
	"fmt"
	"strings"
)

// DefaultIntro is the intro of a new ledger.
const DefaultIntro = "Kept by Claude Continual Learning. You can edit this file; keep one field per line."

// Ledger is what a LEARNINGS.md file holds.
type Ledger struct {
	// Intro is the text between the title and ## Active, a line per
	// element, with "" between paragraphs. A person may change it, so
	// the program keeps it as it is.
	Intro []string
	// Entries are the learnings, active and ended. Parse gives the
	// active ones first, and Render writes each kind in the order of
	// Entries.
	Entries []Entry
}

// New returns an empty ledger with the default intro.
func New() *Ledger {
	return &Ledger{Intro: []string{DefaultIntro}}
}

// Render writes the ledger in its canonical form: the title, the intro,
// the active learnings under ## Active and the ended ones under ## Ended,
// each in the order the ledger holds them, with LF line endings. It
// refuses a ledger with a learning that fails Validate, an id used twice,
// or an intro the file cannot hold as it is, so what it writes always
// parses back to the same ledger. The error wraps a *FieldError.
func (l *Ledger) Render() ([]byte, error) {
	if err := checkIntro(l.Intro); err != nil {
		return nil, fmt.Errorf("ledger: %w", &FieldError{Field: "intro", Err: err})
	}
	ids := make(map[string]bool, len(l.Entries))
	for i := range l.Entries {
		e := &l.Entries[i]
		if err := e.Validate(); err != nil {
			return nil, fmt.Errorf("ledger: learning %d, %q: %w", i+1, e.ID, err)
		}
		if ids[e.ID] {
			return nil, fmt.Errorf("ledger: %w", &FieldError{Field: "id", Err: fmt.Errorf("%s is the id of two learnings", e.ID)})
		}
		ids[e.ID] = true
	}

	var b strings.Builder
	b.WriteString("# Learnings\n")
	if len(l.Intro) > 0 {
		b.WriteString("\n")
		for _, line := range l.Intro {
			b.WriteString(line + "\n")
		}
	}
	b.WriteString("\n## Active\n")
	for i := range l.Entries {
		if l.Entries[i].Ended.IsZero() {
			writeEntry(&b, &l.Entries[i])
		}
	}
	b.WriteString("\n## Ended\n")
	for i := range l.Entries {
		if !l.Entries[i].Ended.IsZero() {
			writeEntry(&b, &l.Entries[i])
		}
	}
	return []byte(b.String()), nil
}

// Markdown returns e as the ledger writes it: its heading, statement and
// fields.
func (e Entry) Markdown() string {
	var b strings.Builder
	writeEntry(&b, &e)
	return strings.TrimPrefix(b.String(), "\n")
}

func writeEntry(b *strings.Builder, e *Entry) {
	fmt.Fprintf(b, "\n### %s · %s\n%s\n\n", e.ID, e.Kind, e.Statement)
	for _, f := range fields {
		if v := f.get(e); v != "" {
			fmt.Fprintf(b, "- %s: %s\n", f.name, v)
		}
	}
}

// checkIntro returns what keeps intro from being written as it is: each
// line must be one the parser reads back as a line of the intro, and ""
// may only stand between two lines, once.
func checkIntro(intro []string) error {
	for i, line := range intro {
		if line == "" {
			if i == 0 || i == len(intro)-1 || intro[i-1] == "" {
				return errors.New("has a blank line at its start or end, or two in a row")
			}
			continue
		}
		if err := checkIntroLine(line); err != nil {
			return fmt.Errorf("has a line that %w", err)
		}
	}
	return nil
}
