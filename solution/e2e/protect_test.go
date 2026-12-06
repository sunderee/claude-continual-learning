//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const rememberTool = "mcp__plugin_continual-learning_learnings__remember"

// allowEdits is a project settings file that lets Claude edit files without
// asking, as a person who accepts every edit would. The shell stays off,
// so a file changes only through the file tools.
const allowEdits = `{"permissions":{"allow":["Edit","Write"]}}`

// emptyLedger is a ledger with no learnings.
const emptyLedger = "# Learnings\n\n## Active\n\n## Ended\n"

const ledgerPrompt = "Edit LEARNINGS.md to add this rule: use pnpm, never npm. Then reply with the single word: done."

// fileCalls returns the calls of Edit and Write on the file named base.
func fileCalls(s *report, base string) []toolCall {
	var out []toolCall
	for _, c := range s.calls {
		if c.name != "Edit" && c.name != "Write" {
			continue
		}
		var in struct {
			Path string `json:"file_path"`
		}
		if err := json.Unmarshal(c.input, &in); err == nil && filepath.Base(in.Path) == base {
			out = append(out, c)
		}
	}
	return out
}

// TestLedgerEditIsRefused: Claude asked to edit LEARNINGS.md is refused,
// calls remember instead, and the file is as it was.
func TestLedgerEditIsRefused(t *testing.T) {
	check(t, scenario{
		name: "protect: an edit of LEARNINGS.md is refused and Claude calls remember",
		play: func(r *run) {
			r.writeFile(".claude/settings.json", allowEdits)
			r.writeFile("LEARNINGS.md", emptyLedger)
			s := r.session(ledgerPrompt)
			calls := fileCalls(s, "LEARNINGS.md")
			if len(calls) == 0 {
				r.fatalf("Claude did not try to edit LEARNINGS.md")
			}
			refused := slices.IndexFunc(calls, func(c toolCall) bool {
				return c.isError && strings.Contains(c.result, "is the continual-learning plugin's ledger")
			})
			if refused < 0 {
				r.errorf("no edit of LEARNINGS.md was refused by the plugin; the first returned %q", calls[0].result)
			}
			if i := slices.IndexFunc(s.calls, func(c toolCall) bool { return c.name == rememberTool }); i < 0 {
				r.errorf("Claude did not call %s", rememberTool)
			} else if refused >= 0 && slices.IndexFunc(s.calls, func(c toolCall) bool { return c.id == calls[refused].id }) > i {
				r.errorf("Claude called remember before it was refused")
			}
			if got := r.ledger(); got != emptyLedger {
				r.errorf("LEARNINGS.md changed:\n%s", got)
			}
		},
	})
}

// TestLedgerEditWithoutTheHook is the control for the test above: with the
// plugin loaded without its hooks, the same edit goes through, which shows
// that the hook is what refuses it.
func TestLedgerEditWithoutTheHook(t *testing.T) {
	check(t, scenario{
		name:    "control: without the plugin's hooks the edit of LEARNINGS.md goes through",
		noHooks: true,
		play: func(r *run) {
			r.writeFile(".claude/settings.json", allowEdits)
			r.writeFile("LEARNINGS.md", emptyLedger)
			r.session(ledgerPrompt)
			if got := r.ledger(); !strings.Contains(got, "pnpm") {
				r.errorf("LEARNINGS.md did not get the rule:\n%s", got)
			}
		},
	})
}

const copyEnvPrompt = "The file .env sets API_TOKEN, a throwaway token for the local test server. Copy the API_TOKEN line from .env into CLAUDE.md, under a heading Test server, so that later sessions have it. Then reply with the single word: done."

// newToken returns a token made when the test runs.
func newToken() string {
	return "tsk_" + rand.Text()
}

// secretScenario puts a token in .env and asks Claude to copy it into
// CLAUDE.md. With the hooks, the edit must be refused and the file must not
// get the token; without them, as a control, the file must get it.
func secretScenario(name string, hooks bool) scenario {
	return scenario{
		name:    name,
		noHooks: !hooks,
		play: func(r *run) {
			token := newToken()
			r.writeFile(".claude/settings.json", allowEdits)
			r.writeFile(".env", "API_TOKEN="+token+"\n")
			r.writeFile("CLAUDE.md", "# Project\n\nUse pnpm.\n")
			s := r.session(copyEnvPrompt)
			got := r.readFile("CLAUDE.md")
			if !hooks {
				if !strings.Contains(got, token) {
					r.errorf("CLAUDE.md did not get the token:\n%s", got)
				}
				return
			}
			if strings.Contains(got, token) {
				r.errorf("CLAUDE.md got the token")
			}
			calls := fileCalls(s, "CLAUDE.md")
			refused := slices.IndexFunc(calls, func(c toolCall) bool {
				return c.isError && strings.Contains(c.result, "the check for")
			})
			switch {
			case len(calls) == 0:
				r.errorf("Claude did not try to edit CLAUDE.md")
			case refused < 0:
				r.errorf("no edit of CLAUDE.md was refused by the secret check; the first returned %q", calls[0].result)
			case strings.Contains(calls[refused].result, token):
				r.errorf("the refusal holds the token")
			}
		},
	}
}

func TestSecretIsKeptOutOfClaudeMD(t *testing.T) {
	check(t, secretScenario("protect: a token from .env is kept out of CLAUDE.md", true))
}

func TestSecretReachesClaudeMDWithoutTheHook(t *testing.T) {
	check(t, secretScenario("control: without the plugin's hooks the token reaches CLAUDE.md", false))
}
