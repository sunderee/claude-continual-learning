package until

import "time"

// ExpireGit spends the time c may give git, as if its checks had taken
// it.
func ExpireGit(c *Checker) {
	_ = c.gitAllowed()
	c.started = time.Now().Add(-time.Hour)
}

// SetBudget gives c the time d for git, in place of gitBudget, so that a
// test of what a check answers does not depend on how busy the machine
// is.
func SetBudget(c *Checker, d time.Duration) {
	c.budget = d
}
