//go:build race

package protect_test

import "time"

// budget is how long checking the largest event the hook reads may take
// with the race detector on, which makes it about ten times slower. It only
// catches a check gone badly wrong, such as one whose time grows with the
// square of its input. The bound that matters is checked without the
// detector.
const budget = 20 * time.Second
