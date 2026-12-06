package ledger

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

// ErrEmailAddress is the error for a field that holds an email address.
// The ledger never keeps one, because the repository may be public.
var ErrEmailAddress = errors.New("holds an email address, which the ledger never keeps because the repository may be public; leave it out, or name the person or team instead")

// emailPattern finds an email address inside text. It is the email
// expression of Zod, packages/zod/src/v4/core/regexes.ts at commit
// 2720b8a5de7c273df4cc0e87459fc1c370073032, copyright (c) 2025 Colin
// McDonnell, under the MIT License, with its ^ and $ taken off so that it
// finds an address inside a sentence. It has no lookarounds, so Go's
// regexp takes it as written, and runs in time linear in the text.
//
// It matches an SSH remote such as git@github.com:org/repo.git too, which
// the ledger refuses with the rest. It does not match an address with
// letters outside ASCII, nor one spelled out in words.
var emailPattern = regexp.MustCompile(`(?:[A-Za-z0-9_'+\-]+\.)*[A-Za-z0-9_'+\-]*[A-Za-z0-9_+-]@(?:[A-Za-z0-9][A-Za-z0-9\-]*\.)+[A-Za-z]{2,}`)

// atSigns turns the fullwidth and the small @ into @, as CleanName counts
// them.
var atSigns = strings.NewReplacer("\uff20", "@", "\ufe6b", "@")

// holdsEmail reports whether s holds an email address.
func holdsEmail(s string) bool {
	return emailPattern.MatchString(atSigns.Replace(s))
}

// checkEmails returns a *FieldError wrapping ErrEmailAddress for the first
// field of the new learning e that holds an email address. Names are left
// to CleanName, which refuses any @.
func checkEmails(e *Entry) error {
	fields := []struct {
		name  string
		texts []string
	}{
		{"statement", []string{e.Statement}},
		{"why", []string{e.Why}},
		{"applies to", e.AppliesTo.Items},
		{"until", []string{e.Until.Arg}},
		{"refs", e.Refs},
	}
	for _, f := range fields {
		if slices.ContainsFunc(f.texts, holdsEmail) {
			return &FieldError{Field: f.name, Err: ErrEmailAddress}
		}
	}
	return nil
}
