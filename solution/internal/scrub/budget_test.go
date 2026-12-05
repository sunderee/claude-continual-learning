//go:build !race

package scrub_test

import "time"

// budget is how long checking 1.5 MB may take: half of the one second a
// hook call has, reading the event included.
const budget = 500 * time.Millisecond
