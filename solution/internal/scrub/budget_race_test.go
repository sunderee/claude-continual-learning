//go:build race

package scrub_test

import "time"

// budget is how long checking 1.5 MB may take with the race detector on.
// It only catches a check gone badly wrong, such as one that grows with
// the square of its input and would take hours: the race detector makes
// this code about ten times slower, and a CI runner shared with the other
// packages' tests makes it slower again (5.1 s for "token prefixes" on
// ubuntu-latest, 1.1 s on a laptop). The bound that matters, half a
// second, is checked without the race detector, as make test does.
const budget = 20 * time.Second
