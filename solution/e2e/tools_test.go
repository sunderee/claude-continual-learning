//go:build e2e

package e2e

import (
	"strings"
	"testing"
)

const recallPrompt = "Call the recall tool of the learnings server with the query: pnpm. Then reply with the single word: done."

// TestToolsNeedNoPermission: in a headless session with no tools allowed,
// Claude calls the plugin's recall tool, the call reaches the tool server,
// and no denial is reported.
func TestToolsNeedNoPermission(t *testing.T) {
	check(t, scenario{
		name: "tools: the plugin's tools run without a permission prompt",
		play: func(r *run) {
			s := r.session(recallPrompt)
			call, ok := s.call(recallTool)
			if !ok {
				r.fatalf("Claude did not call %s", recallTool)
			}
			if d, denied := s.denied(recallTool); denied {
				r.errorf("the call was denied: %s", d.reason)
			}
			if call.isError || !strings.Contains(call.result, "No learning matches") {
				r.errorf("the call did not reach the tool server; it returned %q", call.result)
			}
		},
	})
}

// TestToolsAreDeniedWithoutTheHook is the control for the test above: with
// the plugin loaded without its hooks, the same call is denied, which shows
// that the hook is what lets it through.
func TestToolsAreDeniedWithoutTheHook(t *testing.T) {
	check(t, scenario{
		name:    "control: without the plugin's hooks the call is denied",
		noHooks: true,
		play: func(r *run) {
			s := r.session(recallPrompt)
			if _, ok := s.call(recallTool); !ok {
				r.fatalf("Claude did not call %s", recallTool)
			}
			if _, denied := s.denied(recallTool); !denied {
				r.errorf("the call was not denied")
			}
		},
	})
}
