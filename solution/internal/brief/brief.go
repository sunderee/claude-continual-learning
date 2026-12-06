// Package brief writes what the session-start hook tells Claude about the
// project's ledger.
package brief

import "github.com/sunderee/claude-continual-learning/solution/internal/ledger"

// MaxRunes is the most characters a brief holds.
const MaxRunes = 0

// MaxLine is the most characters a line of the brief holds.
const MaxLine = 0

// Input is what a brief is written from.
type Input struct {
	Ledger      *ledger.Ledger
	ParseErrors ledger.ParseErrors
	ReadError   string
	Notices     []string
}

// SessionStart returns the brief.
func SessionStart(in Input) string { return "" }
