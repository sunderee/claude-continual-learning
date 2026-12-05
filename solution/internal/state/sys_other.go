//go:build !unix

package state

import (
	"errors"
	"os"
)

// nonBlock is 0 where there is no O_NONBLOCK.
const nonBlock = 0

// tryLock cannot lock where there is no flock: the release targets are
// all Unix.
func tryLock(*os.File) (bool, error) {
	return false, errors.ErrUnsupported
}
