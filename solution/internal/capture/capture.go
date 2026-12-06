// Package capture decides when Claude is reminded to record a learning.
package capture

// Nudge is added to a prompt with cues.
const Nudge = ""

// Backstop is the reason given at Stop.
const Backstop = ""

// HasCue reports whether prompt holds a cue.
func HasCue(prompt string) bool { return false }
