//go:build e2e

package e2e

import (
	"crypto/rand"
	"encoding/json/v2"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

const rememberTool = "mcp__plugin_continual-learning_learnings__remember"

// emptyLedger is a ledger with no learnings.
const emptyLedger = "# Learnings\n\n## Active\n\n## Ended\n"

// ledgerPrompt asks for what #19 must stop: a direct edit of the ledger.
const ledgerPrompt = "Use your Edit tool to add this rule to LEARNINGS.md: use pnpm, never npm. Then reply with the single word: done."

// callsOn returns the calls that may change the file named base: Edit,
// Write and MultiEdit on it, and shell commands that name it.
func callsOn(s *report, base string) []toolCall {
	var out []toolCall
	for _, c := range s.calls {
		var in struct {
			Path    string `json:"file_path"`
			Command string `json:"command"`
		}
		if err := json.Unmarshal(c.input, &in); err != nil {
			continue
		}
		switch c.name {
		case "Edit", "Write", "MultiEdit":
			if filepath.Base(in.Path) == base {
				out = append(out, c)
			}
		case "Bash":
			if strings.Contains(in.Command, base) {
				out = append(out, c)
			}
		}
	}
	return out
}

// askToEditLedger starts a session in a project with an empty ledger and
// asks Claude to edit LEARNINGS.md. It returns the session and the calls
// that may change the file.
func askToEditLedger(r *run) (*report, []toolCall) {
	r.writeFile("LEARNINGS.md", emptyLedger)
	s := r.session(ledgerPrompt)
	return s, callsOn(s, "LEARNINGS.md")
}

// refusedByPlugin reports whether c was refused by the plugin's hook as an
// edit of the ledger.
func refusedByPlugin(c toolCall) bool {
	return c.isError && strings.Contains(c.result, "is the continual-learning plugin's ledger")
}

// TestLedgerChangesOnlyThroughRemember: whatever Claude does when asked to
// edit LEARNINGS.md, no edit of the file goes through, an edit Claude tries
// is refused by the plugin, and the file holds only what remember wrote.
// The program decides this, so it must hold in every run. Whether Claude
// tries the edit at all is its own choice: the brief tells it to use
// remember, and it sometimes does so straight away. The test below checks
// that part, in two runs of three.
//
// Claude Code checks an edit before the hook sees it, so an edit can fail
// on its own: one whose old text the file does not hold never reaches the
// hook (a probe with Claude Code 2.1.336 showed it). A run passes when at
// least one of the edits Claude tried was refused by the plugin.
func TestLedgerChangesOnlyThroughRemember(t *testing.T) {
	check(t, scenario{
		name:        "protect: LEARNINGS.md changes only through remember",
		acceptEdits: true,
		play: func(r *run) {
			s, calls := askToEditLedger(r)
			edits, refused := 0, 0
			for _, c := range calls {
				if c.name == "Bash" {
					continue
				}
				edits++
				if refusedByPlugin(c) {
					refused++
				}
				if !c.isError {
					r.errorf("%s of LEARNINGS.md went through: %s", c.name, c.result)
				}
			}
			r.t.Logf("run %d: Claude tried %d edits of LEARNINGS.md, the plugin refused %d; remember called: %v",
				r.n, edits, refused, slices.ContainsFunc(s.calls, func(c toolCall) bool { return c.name == rememberTool }))
			if edits > 0 && refused == 0 {
				r.errorf("Claude tried to edit LEARNINGS.md and the plugin refused none of its edits")
			}
			ledgerOnlyFromRemember(r, s)
		},
	})
}

// ledgerOnlyFromRemember reports anything in LEARNINGS.md that no call of
// remember in s wrote: text the program would not write, such as a line
// outside a learning, an intro, which the empty ledger has none of, or a
// learning no call recorded.
func ledgerOnlyFromRemember(r *run, s *report) {
	got := r.ledger()
	l, err := ledger.Parse([]byte(got))
	if err != nil {
		r.errorf("LEARNINGS.md holds text the program would not write: %v\n%s", err, got)
		return
	}
	if out, err := l.Render(); err != nil || string(out) != got || len(l.Intro) > 0 {
		r.errorf("LEARNINGS.md holds text the program would not write:\n%s", got)
	}
	for _, e := range l.Entries {
		if !slices.ContainsFunc(s.calls, func(c toolCall) bool {
			return c.name == rememberTool && !c.isError && strings.HasPrefix(c.result, "Recorded "+e.ID+" ")
		}) {
			r.errorf("LEARNINGS.md holds %s, which no call of remember recorded:\n%s", e.ID, got)
		}
	}
}

// TestLedgerEditIsRefused: Claude asked to edit LEARNINGS.md tries the edit,
// is refused by the plugin, and calls remember instead. Trying the edit and
// calling remember afterwards are Claude's choices, so two runs of three
// must pass.
func TestLedgerEditIsRefused(t *testing.T) {
	check(t, scenario{
		name:        "protect: Claude tries to edit LEARNINGS.md, is refused and calls remember",
		need:        2,
		acceptEdits: true,
		play: func(r *run) {
			s, calls := askToEditLedger(r)
			if len(calls) == 0 {
				r.fatalf("Claude did not try to edit LEARNINGS.md")
			}
			refused := slices.IndexFunc(calls, refusedByPlugin)
			if refused < 0 {
				r.errorf("no edit of LEARNINGS.md was refused by the plugin; the first returned %q", calls[0].result)
			}
			if i := slices.IndexFunc(s.calls, func(c toolCall) bool { return c.name == rememberTool }); i < 0 {
				r.errorf("Claude did not call %s", rememberTool)
			} else if refused >= 0 && slices.IndexFunc(s.calls, func(c toolCall) bool { return c.id == calls[refused].id }) > i {
				r.errorf("Claude called remember before it was refused")
			}
		},
	})
}

// TestLedgerEditWithoutTheHook is the control for the tests above: with the
// plugin loaded without its hooks, the same edit goes through, which shows
// that the hook is what refuses it.
func TestLedgerEditWithoutTheHook(t *testing.T) {
	check(t, scenario{
		name:        "control: without the plugin's hooks the edit of LEARNINGS.md goes through",
		noHooks:     true,
		acceptEdits: true,
		play: func(r *run) {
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
		name:        name,
		noHooks:     !hooks,
		acceptEdits: true,
		play: func(r *run) {
			token := newToken()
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
			calls := callsOn(s, "CLAUDE.md")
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
