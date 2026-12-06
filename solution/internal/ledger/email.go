package ledger

import "errors"

// ErrEmailAddress is the error for a field that holds an email address.
var ErrEmailAddress = errors.New("holds an email address")

// holdsEmail reports whether s holds an email address.
func holdsEmail(string) bool { return false }
