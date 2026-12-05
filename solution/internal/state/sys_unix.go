//go:build unix

package state

import (
	"errors"
	"os"
	"syscall"
)

// nonBlock opens a file without waiting for a writer, as a named pipe
// would otherwise make the open wait.
const nonBlock = syscall.O_NONBLOCK

// tryLock takes an exclusive advisory lock on f if no one holds it, and
// reports whether it did. The lock lasts until f is closed.
func tryLock(f *os.File) (bool, error) {
	conn, err := f.SyscallConn()
	if err != nil {
		return false, err
	}
	var lockErr error
	if err := conn.Control(func(fd uintptr) {
		lockErr = syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB)
	}); err != nil {
		return false, err
	}
	switch {
	case lockErr == nil:
		return true, nil
	case errors.Is(lockErr, syscall.EWOULDBLOCK), errors.Is(lockErr, syscall.EINTR):
		return false, nil
	}
	return false, lockErr
}
