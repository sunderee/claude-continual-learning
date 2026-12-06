//go:build !race

package shellcmd_test

import "time"

// budget is how long Split may take on a line of 1 MiB built to be slow:
// a quarter of the second a hook call has. The hook's own test checks the
// largest event it reads, of 4 MiB.
const budget = 250 * time.Millisecond
