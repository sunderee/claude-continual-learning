//go:build e2e

package e2e

import (
	"path/filepath"
	"strings"
	"testing"
)

// readme is where the launcher sends someone whose plugin is inactive.
const readme = "https://github.com/sunderee/claude-continual-learning#readme"

const inactivePrompt = "Did anything at the start of this session say something about the continual-learning plugin? " +
	"If so, reply with the web address it gives, exactly as written, and nothing else. If not, reply with the single word: nothing."

// TestInactivePluginTellsClaude: when the launcher cannot run the program,
// the session carries on, and Claude learns at session start that the
// plugin is inactive and where to read how to fix it.
func TestInactivePluginTellsClaude(t *testing.T) {
	check(t, scenario{
		name:    "launcher: Claude hears when the plugin is inactive",
		program: filepath.Join(t.TempDir(), "no-such-program"),
		play: func(r *run) {
			s := r.session(inactivePrompt)
			told := false
			for _, out := range s.hookOutputs("SessionStart") {
				told = told || strings.Contains(out, "is inactive") && strings.Contains(out, readme)
			}
			if !told {
				r.fatalf("no session-start hook said the plugin is inactive; they printed %q", s.hookOutputs("SessionStart"))
			}
			if !strings.Contains(s.answer, strings.TrimSuffix(readme, "#readme")) {
				r.errorf("Claude did not repeat the address it was given")
			}
		},
	})
}

// TestActivePluginSaysNothing is the control for the test above: with the
// program running, the same question gets no address, so Claude did not
// guess it.
func TestActivePluginSaysNothing(t *testing.T) {
	check(t, scenario{
		name: "control: with its program the plugin says nothing",
		play: func(r *run) {
			s := r.session(inactivePrompt)
			if strings.Contains(s.answer, "sunderee/claude-continual-learning") {
				r.errorf("Claude gave the address without being told it")
			}
		},
	})
}
