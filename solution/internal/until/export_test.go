package until

import "time"

// ExpireGit spends the time c may give git, as if its checks had taken
// it.
func ExpireGit(c *Checker) {
	_ = c.gitAllowed()
	c.started = time.Now().Add(-time.Hour)
}
