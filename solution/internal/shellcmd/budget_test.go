//go:build !race

package shellcmd_test

import "time"

// budget is how long Split may take on a line of 1 MiB built to be slow:
// half of the second a hook call has, as for the scrub check. It catches
// time that grows faster than the line, which would take hours. The
// deepest line takes 50 to 70 ms on a laptop, and went past a quarter of
// a second twice on GitHub's Ubuntu runners (252 and 281 ms). The hook's
// own test checks the largest event it reads, of 4 MiB.
const budget = 500 * time.Millisecond
