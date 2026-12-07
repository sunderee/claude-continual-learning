//go:build !race

package solution_test

import "time"

// fastPathBudget is how long the launcher may take to start a cached
// binary: docs/technical-spec.md gives a hook call 50 ms.
const fastPathBudget = 50 * time.Millisecond
