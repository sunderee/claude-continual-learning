package ledger

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// MaxName is the most characters a name may hold.
const MaxName = 100

// Unknown is the name the ledger gives a person the program cannot name.
const Unknown = "unknown"

var (
	// ErrEmail is the error for a name with an @ in it. The ledger holds
	// names only, because the repository may be public.
	ErrEmail = errors.New("holds an @, as an email address does, and the ledger holds names only")
	// ErrNoName is the error for a name with no letter or digit.
	ErrNoName = errors.New("has no letter or digit")
	// ErrLongName is the error for a name longer than MaxName characters.
	ErrLongName = fmt.Errorf("is longer than %d characters", MaxName)
)

// CleanName returns s as a name the ledger can hold. It keeps letters,
// marks, digits, the punctuation of names (. , - ' and ’) and the
// zero-width joiner and non-joiner. Any run of other characters becomes
// one space, and spaces at either end go: line breaks, control and
// invisible characters, invalid UTF-8, and the characters of Markdown and
// HTML. So no name can break the file's layout, forge a field, or carry a
// link or emphasis.
//
// It refuses, with ErrEmail, a name with an @ in it, a fullwidth or small
// @ included, or with "at" standing between brackets, as in
// ana (at) example.com. It refuses, with ErrNoName, a name left with no
// letter or digit, and with ErrLongName, one left longer than MaxName
// characters.
func CleanName(s string) (string, error) {
	if strings.ContainsAny(s, "@\uff20\ufe6b") {
		return "", ErrEmail
	}
	// words are the runs of characters a name keeps. gaps[i] is the run of
	// other characters before words[i], and the last gap the run after the
	// last word.
	var words, gaps []string
	start, inWord := 0, false
	for i, r := range s {
		if kept := nameRune(r); kept != inWord {
			if inWord {
				words = append(words, s[start:i])
			} else {
				gaps = append(gaps, s[start:i])
			}
			start, inWord = i, kept
		}
	}
	if inWord {
		words = append(words, s[start:])
		gaps = append(gaps, "")
	} else {
		gaps = append(gaps, s[start:])
	}
	for i, w := range words {
		if strings.EqualFold(w, "at") && strings.ContainsAny(gaps[i], "([{<\uff08\uff3b\uff5b\uff1c") &&
			strings.ContainsAny(gaps[i+1], ")]}>\uff09\uff3d\uff5d\uff1e") {
			return "", ErrEmail
		}
	}
	name := strings.Join(words, " ")
	switch {
	case !strings.ContainsFunc(name, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }):
		return "", ErrNoName
	case utf8.RuneCountInString(name) > MaxName:
		return "", ErrLongName
	}
	return name, nil
}

// nameRune reports whether a name keeps r. A byte of invalid UTF-8 comes
// as utf8.RuneError, which it does not keep.
func nameRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsMark(r) || unicode.IsDigit(r) || strings.ContainsRune(".,-'\u2019\u200c\u200d", r)
}
