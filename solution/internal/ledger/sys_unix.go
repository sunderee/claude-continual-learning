//go:build unix

package ledger

import "syscall"

// nonBlock opens a file without waiting for a writer, as a named pipe
// would otherwise make the open wait.
const nonBlock = syscall.O_NONBLOCK
