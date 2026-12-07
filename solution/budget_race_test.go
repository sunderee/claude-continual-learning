//go:build race

package solution_test

import "time"

// fastPathBudget is how long the launcher may take to start a cached
// binary while make test runs every package with the race detector. The
// launcher is a shell script, which the race detector does not slow, but
// the other packages' tests share the processor: on a loaded runner the
// fastest of three runs took 77 ms. So this bound only catches a launcher
// gone badly wrong. The bound that matters, 50 ms, is checked without the
// race detector, one package at a time, as make test does.
const fastPathBudget = 500 * time.Millisecond
