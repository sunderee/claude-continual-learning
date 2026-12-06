//go:build race

package shellcmd_test

import "time"

// budget is how long Split may take on a line of 1 MiB with the race
// detector on, which makes it about ten times slower. It only catches
// Split gone badly wrong, such as taking time that grows with the square
// of the line. The bound that matters is checked without the detector.
const budget = 20 * time.Second
