//go:build race

package scrub_test

import "time"

// budget is how long checking 1.5 MB may take with the race detector on,
// which makes this code several times slower. Without it, the bound is
// half a second.
const budget = 5 * time.Second
