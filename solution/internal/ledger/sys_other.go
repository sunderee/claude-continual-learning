//go:build !unix

package ledger

// nonBlock is 0 where there is no O_NONBLOCK.
const nonBlock = 0
