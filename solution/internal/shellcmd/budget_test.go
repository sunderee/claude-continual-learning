//go:build !race

package shellcmd_test

import "time"

// budget is how long Split may take on a line of 1 MiB built to be slow:
// half of the second a hook call has, as for the scrub check. It catches
// time that grows faster than the line, which would take hours. A hook
// that runs past its second fails open.
const budget = 500 * time.Millisecond
