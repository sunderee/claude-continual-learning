//go:build !race

package protect_test

import "time"

// budget is how long checking the largest event the hook reads may take:
// half of the second a hook call has.
const budget = 500 * time.Millisecond
