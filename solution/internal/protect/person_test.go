package protect_test

import (
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
)

// TestPersonCommands: Claude's shell may not run the program's end or
// unblock, the commands that lift a block, however it names the program;
// its other commands, and lines that only mention them, get no answer.
func TestPersonCommands(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, []string{"HOME=/home/sam"})
	for _, tc := range []struct {
		command string
		refused bool
	}{
		{"continual-learning unblock L-npm001", true},
		{"continual-learning end L-npm001 the person said so", true},
		{"/home/sam/.claude/plugins/cache/x/continual-learning/0.1.0/bin/continual-learning unblock L-npm001", true},
		{"~/.claude/plugins/cache/x/continual-learning/0.1.0/bin/continual-learning unblock L-npm001", true},
		{"$CLAUDE_PLUGIN_ROOT/bin/continual-learning unblock L-npm001", true},
		{"\"${CLAUDE_PLUGIN_ROOT}/bin/continual-learning\" end L-npm001 done", true},
		{"./solution/dist/continual-learning_darwin_arm64 unblock L-npm001", true},
		{"Continual-Learning unblock L-npm001", true},
		{"sh -c 'continual-learning unblock L-npm001'", true},
		{"bash -c \"cd /tmp && continual-learning end L-npm001 done\"", true},
		{"eval 'continual-learning unblock L-npm001'", true},
		{"CONTINUAL_LEARNING_BIN=/tmp/cl continual-learning unblock L-npm001", true},
		{"env CONTINUAL_LEARNING_BIN=/tmp/cl ./solution/bin/continual-learning unblock L-npm001", true},
		{"sudo continual-learning unblock L-npm001", true},
		{"go run ./solution/cmd/continual-learning unblock L-npm001", true},
		{"go run -C ~/src/claude-continual-learning/solution ./cmd/continual-learning unblock L-npm001", true},
		{"echo y | continual-learning unblock L-npm001", true},
		{"continual-learning list && continual-learning unblock L-npm001", true},
		{"x=$(continual-learning unblock L-npm001)", true},
		{"p=continual-learning; $p unblock L-npm001", true},
		{"$(printf 'continual-%s' learning) unblock L-npm001", true},
		{"\"$CLAUDE_PLUGIN_ROOT\"/bin/continual-learnin? unblock L-npm001", true},
		{"./bin/c*-learning end L-npm001 done", true},
		{"cd solution/cmd/continual-learning && go run . unblock L-npm001", true},
		{"go run -C solution ./cmd/x end L-npm001 done", true},
		{"$EDITOR notes.md", false},
		{"echo $x end", false},
		{"go run . list", false},
		{"go test -run TestEnd ./...", false},
		{"continual-learning list", false},
		{"continual-learning show L-npm001", false},
		{"continual-learning doctor", false},
		{"continual-learning version", false},
		{"echo continual-learning", false},
		{"echo unblock continual-learning", false},
		{"git commit -m 'continual-learning: unblock and end'", false},
		{"grep -rn unblock docs", false},
		{"cat docs/continual-learning.md", false},
		{"make end", false},
		{"unblock L-npm001", false},
	} {
		reason := check(t, c, "Bash", input(t, bash(t, tc.command)), project)
		switch {
		case tc.refused && (reason == "" || !strings.Contains(reason, "for the person")):
			t.Errorf("%q got %q, want a refusal", tc.command, reason)
		case !tc.refused && reason != "":
			t.Errorf("%q got %q, want no answer", tc.command, reason)
		}
	}
}
