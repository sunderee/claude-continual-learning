package solution_test

import "testing"

// TestCIGoesRed fails on purpose, to show that a failing test turns the ci
// workflow red (#4). The next commit removes it.
func TestCIGoesRed(t *testing.T) {
	t.Fatal("deliberate failure: the ci workflow must turn red")
}
