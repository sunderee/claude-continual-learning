package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/capture"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// failed sends the PostToolUseFailure of a shell command in session s-1.
func (h *hooks) failed(command, errText string, interrupted bool) {
	h.t.Helper()
	fields := `,"tool_name":"Bash","tool_input":{"command":` + quote(command) + `},"error":` + quote(errText)
	if interrupted {
		fields += `,"is_interrupt":true`
	}
	h.send("PostToolUseFailure", fields)
}

// succeeded sends the PostToolUse of a shell command that worked, in
// session s-1.
func (h *hooks) succeeded(command string) {
	h.t.Helper()
	h.send("PostToolUse", `,"tool_name":"Bash","tool_input":{"command":`+quote(command)+`},"tool_response":{"stdout":"ok","stderr":"","interrupted":false}`)
}

// session reads the session file of s-1, and whether it exists.
func (h *hooks) session() (state.Session, bool) {
	h.t.Helper()
	_, err := os.Lstat(filepath.Join(h.project, ".claude", "continual-learning", "sessions", "s-1.json"))
	s, rerr := state.NewFolder(h.project, h.environ, nil).Session(h.t.Context(), "s-1")
	if rerr != nil {
		h.t.Fatal(rerr)
	}
	return s, err == nil
}

// sessionFile returns the text of the session file of s-1.
func (h *hooks) sessionFile() string {
	h.t.Helper()
	data, err := os.ReadFile(filepath.Join(h.project, ".claude", "continual-learning", "sessions", "s-1.json"))
	if err != nil && !os.IsNotExist(err) {
		h.t.Fatal(err)
	}
	return string(data)
}

const pnpmError = "Exit code 1\nError: this project's tests run only under pnpm, which sets up its workspace links."

// TestFailureThenSuccessAsksOnce: a failed command and another that then
// worked are paired; the next Stop asks once whether it is a lesson,
// naming both and the error; the next Stop does not ask again.
func TestFailureThenSuccessAsksOnce(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("npm test", pnpmError, false)
	s, _ := h.session()
	if len(s.Failures) != 1 || s.Failures[0].Command != "npm test" || !strings.Contains(s.Failures[0].Excerpt, "only under pnpm") || s.Failures[0].At.IsZero() {
		t.Fatalf("after the failure the session holds %+v", s.Failures)
	}
	// Stopping before anything worked asks nothing, and keeps the failure.
	if out, _ := h.stop(false); out != "" {
		t.Errorf("a Stop before a success answered %q", out)
	}
	h.succeeded("git status")
	h.succeeded("pnpm test")
	if s, _ := h.session(); len(s.Failures) != 1 || !slices.Equal(s.Failures[0].Then, []string{"pnpm test"}) {
		t.Fatalf("after the success the session holds %+v", s.Failures)
	}
	_, a := h.stop(false)
	if a.Decision != "block" {
		t.Fatalf("the Stop after a failure and a success got %+v, want it to go on", a)
	}
	for _, want := range []string{"`npm test`", "`pnpm test`", "only under pnpm", "kind lesson", "applies_to commands"} {
		if !strings.Contains(a.Reason, want) {
			t.Errorf("the ask lacks %q:\n%s", want, a.Reason)
		}
	}
	if s, _ := h.session(); len(s.Failures) != 0 {
		t.Errorf("after the ask the session still holds %+v", s.Failures)
	}
	if out, _ := h.stop(false); out != "" {
		t.Errorf("the next Stop asked again: %q", out)
	}
}

// TestNoFailureToPair: an interrupted command is no failure, nor is one
// that did not run, as when it was refused or timed out; a failure with
// no later success, or only one that is a retry, an unrelated command, a
// look around or a command put in the background, asks nothing.
func TestNoFailureToPair(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps func(h *hooks)
	}{
		{"an interrupted command", func(h *hooks) {
			h.failed("npm test", "Exit code 130\nInterrupted by user", true)
			h.succeeded("pnpm test")
		}},
		{"a refused command", func(h *hooks) {
			h.failed("git push --force", "Permission to use Bash with command git push --force has been denied.", false)
			h.succeeded("git push --force-with-lease")
		}},
		{"a command that timed out", func(h *hooks) {
			h.failed("npm run e2e", "Command timed out after 2m 0.0s", false)
			h.succeeded("npm run e2e -- --shard 1")
		}},
		{"a success in the background", func(h *hooks) {
			h.failed("npm test", pnpmError, false)
			h.send("PostToolUse", `,"tool_name":"Bash","tool_input":{"command":"pnpm test","run_in_background":true},"tool_response":{"stdout":"","stderr":"","interrupted":false,"backgroundTaskId":"b1"}`)
		}},
		{"a look around in the same folder", func(h *hooks) {
			h.failed("cd app && npm test", pnpmError, false)
			h.succeeded("cd app && git status")
		}},
		{"no later success", func(h *hooks) {
			h.failed("npm test", pnpmError, false)
		}},
		{"a retry that worked", func(h *hooks) {
			h.failed("./scripts/fetch-rates.sh", "Exit code 28\ncurl: (28) Connection timed out after 10001 milliseconds", false)
			h.succeeded("./scripts/fetch-rates.sh")
		}},
		{"an unrelated success", func(h *hooks) {
			h.failed("npm test", pnpmError, false)
			h.succeeded("git status")
		}},
		{"a failed look around", func(h *hooks) {
			h.failed("grep -rn TODO src", "Exit code 1", false)
			h.succeeded("grep -rn FIXME src")
		}},
		{"another tool's failure", func(h *hooks) {
			h.send("PostToolUseFailure", `,"tool_name":"Read","tool_input":{"file_path":"/x"},"error":"File does not exist."`)
			h.succeeded("cat x")
		}},
		{"another tool's command that worked", func(h *hooks) {
			h.failed("npm test", pnpmError, false)
			h.send("PostToolUse", `,"tool_name":"mcp__plugin_other_shell__run","tool_input":{"command":"pnpm test"},"tool_response":"4 tests passed"`)
		}},
		{"another tool's failed command", func(h *hooks) {
			h.send("PostToolUseFailure", `,"tool_name":"mcp__plugin_other_shell__run","tool_input":{"command":"npm test"},"error":`+quote(pnpmError))
			h.succeeded("pnpm test")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHooks(t, "Sam")
			tc.steps(h)
			if out, _ := h.stop(false); out != "" {
				t.Errorf("Stop answered %q", out)
			}
		})
	}

	// An interrupt leaves no session file behind.
	h := newHooks(t, "Sam")
	h.failed("npm test", "Exit code 130\nInterrupted by user", true)
	if _, exists := h.session(); exists {
		t.Error("an interrupt created a session file")
	}
	// A retry that worked drops the failure.
	h.failed("npm test", pnpmError, false)
	h.succeeded("npm  test")
	if s, _ := h.session(); len(s.Failures) != 0 {
		t.Errorf("a retry that worked kept %+v", s.Failures)
	}
}

// TestFailureKeepsWhatWorked: a command that fails twice is kept once,
// with its last error and what worked after the first; a failure keeps
// the last commands that worked after it, so the way round it is there
// though commands that set it up came first.
func TestFailureKeepsWhatWorked(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("npm test", "Exit code 1\nfirst", false)
	h.failed("npm test", "Exit code 1\nsecond", false)
	s, _ := h.session()
	if len(s.Failures) != 1 || !strings.Contains(s.Failures[0].Excerpt, "second") {
		t.Fatalf("a command that failed twice is kept as %+v", s.Failures)
	}
	h.succeeded("npm install")
	h.succeeded("pnpm test")
	if s, _ := h.session(); len(s.Failures) != 1 || !slices.Equal(s.Failures[0].Then, []string{"npm install", "pnpm test"}) {
		t.Fatalf("after two commands that worked the session holds %+v", s.Failures)
	}
	// The same mistake again keeps what worked.
	h.failed("npm test", "Exit code 1\nthird", false)
	if s, _ := h.session(); len(s.Failures) != 1 || !slices.Equal(s.Failures[0].Then, []string{"npm install", "pnpm test"}) || !strings.Contains(s.Failures[0].Excerpt, "third") {
		t.Fatalf("after the same failure again the session holds %+v", s.Failures)
	}
	h.failed("npm run lint", "Exit code 1\nsh: eslint: command not found", false)
	h.succeeded("pnpm run lint")
	h.succeeded("pnpm test -- --ci")
	s, _ = h.session()
	if len(s.Failures) != 2 || !slices.Equal(s.Failures[0].Then, []string{"npm install", "pnpm test", "pnpm test -- --ci"}) ||
		!slices.Equal(s.Failures[1].Then, []string{"pnpm run lint"}) {
		t.Errorf("after the second pair the session holds %+v", s.Failures)
	}
	_, a := h.stop(false)
	if !strings.Contains(a.Reason, "Then `npm install`, then `pnpm test`, then `pnpm test -- --ci` worked.") {
		t.Errorf("the ask does not list what worked:\n%s", a.Reason)
	}
}

// TestAskNamesTheSimpleCommand: a lesson about a failed command line is
// to apply to its simple command that failed, which a pattern can match,
// not to the line.
func TestAskNamesTheSimpleCommand(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("cd app && npm test", pnpmError, false)
	h.succeeded("cd app && pnpm test")
	_, a := h.stop(false)
	if !strings.Contains(a.Reason, "`cd app && npm test` failed") || !strings.Contains(a.Reason, "applies to commands `npm test`.") {
		t.Errorf("the ask is\n%s", a.Reason)
	}
}

// TestStopKeepsUnpairedFailures: Stop asks about the failure a command
// worked round, not about one still waiting, which it keeps for a later
// Stop.
func TestStopKeepsUnpairedFailures(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("make deploy", "Exit code 2\nmake deploy is retired", false)
	h.failed("npm test", pnpmError, false)
	h.succeeded("pnpm test")
	_, a := h.stop(false)
	if a.Decision != "block" || !strings.Contains(a.Reason, "`npm test`") || strings.Contains(a.Reason, "make deploy") {
		t.Errorf("Stop got %+v", a)
	}
	if s, _ := h.session(); len(s.Failures) != 1 || s.Failures[0].Command != "make deploy" {
		t.Errorf("after the ask the session holds %+v", s.Failures)
	}
	h.succeeded("make release")
	if _, a := h.stop(false); a.Decision != "block" || !strings.Contains(a.Reason, "`make release`") {
		t.Errorf("the next Stop got %+v", a)
	}
}

// TestFailureKeepsNoSecret: an error that holds a secret is kept without
// its excerpt; a command that holds one is not kept at all; a 1 MB error
// is cut to the excerpt's length.
func TestFailureKeepsNoSecret(t *testing.T) {
	token := "gh" + "p_" + "Zq8vLmN3pX2wRt5yKb7cQe4sWd6fHj9gTu0i"
	h := newHooks(t, "Sam")
	h.failed("npm publish", "Exit code 1\nnpm ERR! 401 Unauthorized: token "+token+" is not valid", false)
	s, _ := h.session()
	if len(s.Failures) != 1 || s.Failures[0].Command != "npm publish" || s.Failures[0].Excerpt != "" {
		t.Errorf("a failure with a secret in its error is kept as %+v", s.Failures)
	}
	h.failed("curl -H 'Authorization: Bearer "+token+"' https://api.example.com", "Exit code 22\n403", false)
	if s, _ := h.session(); len(s.Failures) != 1 {
		t.Errorf("a command with a secret was kept: %+v", s.Failures)
	}
	// A command that worked and holds a secret is not kept with a
	// failure, which waits for another.
	h.failed("npm whoami", "Exit code 1\nnpm ERR! code ENEEDAUTH", false)
	h.succeeded("npm whoami --//registry.npmjs.org/:_authToken=" + token)
	if s, _ := h.session(); len(s.Failures) != 2 || len(s.Failures[1].Then) != 0 || strings.Contains(h.sessionFile(), "Zq8vLmN3") {
		t.Errorf("a command with a secret that worked is kept as %+v", s.Failures)
	}
	// It is not kept at all: in a new session it leaves no file.
	h2 := newHooks(t, "Sam")
	h2.failed("curl -H 'Authorization: Bearer "+token+"' https://api.example.com", "Exit code 22\n403", false)
	if _, exists := h2.session(); exists {
		t.Error("a command with a secret made a session file")
	}
	if strings.Contains(h.sessionFile(), "Zq8vLmN3") {
		t.Errorf("the session file holds the secret:\n%s", h.sessionFile())
	}

	// No start of a secret is kept where the excerpt cuts a word.
	h = newHooks(t, "Sam")
	h.failed("npm publish", "Exit code 1\n"+strings.Repeat("output ", 40)+"token "+token, false)
	if s, _ := h.session(); len(s.Failures) != 1 || !strings.HasPrefix(s.Failures[0].Excerpt, "Exit code 1 output") || strings.Contains(h.sessionFile(), "gh"+"p_") {
		t.Errorf("a token across the cut is kept as %+v", s.Failures)
	}

	h = newHooks(t, "Sam")
	h.failed("npm test", "Exit code 1\n"+strings.Repeat("Error: a long line of output. ", 1<<20/30), false)
	s, _ = h.session()
	if len(s.Failures) != 1 || len(s.Failures[0].Excerpt) > 300 {
		t.Errorf("a 1 MB error is kept as %+v", s.Failures)
	}
	if n := len(h.sessionFile()); n > 2000 {
		t.Errorf("the session file has %d bytes", n)
	}
}

// TestFailuresKeptAreFew: a session keeps its last failures, not every
// one.
func TestFailuresKeptAreFew(t *testing.T) {
	h := newHooks(t, "Sam")
	for i := range 30 {
		h.failed("npm run task"+strings.Repeat("x", i), pnpmError, false)
	}
	s, _ := h.session()
	if len(s.Failures) != 10 || !strings.HasSuffix(s.Failures[9].Command, strings.Repeat("x", 29)) {
		t.Errorf("the session keeps %d failures: %+v", len(s.Failures), s.Failures)
	}
}

// TestLessonCoversTheFailure: with an active learning scoped to the
// failed command, Stop does not ask; Stop with stop_hook_active never
// asks.
func TestLessonCoversTheFailure(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(strings.Replace(learning("L-l3ss01", "Run the tests with pnpm test; npm test fails here.", "Applies to: commands `npm test`"), "· rule", "· lesson", 1)))
	h.failed("cd app && npm test", pnpmError, false)
	h.succeeded("cd app && pnpm test")
	if out, _ := h.stop(false); out != "" {
		t.Errorf("a failure a lesson covers got %q", out)
	}

	// An ended lesson covers nothing.
	h = newHooks(t, "Sam")
	h.writeLedger(ledgerOf() + "\n" + strings.Replace(learning("L-l3ss01", "Run the tests with pnpm test; npm test fails here.", "Applies to: commands `npm test`", "Ended: 2026-12-01, the project moved back to npm"), "· rule", "· lesson", 1))
	h.failed("npm test", pnpmError, false)
	h.succeeded("pnpm test")
	if _, a := h.stop(false); a.Decision != "block" {
		t.Errorf("a failure only an ended lesson covers got %+v, want the ask", a)
	}

	h = newHooks(t, "Sam")
	h.failed("npm test", pnpmError, false)
	h.succeeded("pnpm test")
	if out, _ := h.stop(true); out != "" {
		t.Errorf("Stop with stop_hook_active asked: %q", out)
	}
	// It asks at the next Stop that may.
	if _, a := h.stop(false); a.Decision != "block" {
		t.Errorf("the next Stop got %+v, want the ask", a)
	}

	// With a ledger it cannot read, Stop cannot tell what is covered: it
	// asks nothing, keeps the failure, and logs why.
	h = newHooks(t, "Sam")
	if err := os.Mkdir(filepath.Join(h.project, "LEARNINGS.md"), 0o700); err != nil {
		t.Fatal(err)
	}
	h.failed("npm test", pnpmError, false)
	h.succeeded("pnpm test")
	if out, _ := h.sendInLogged("s-1", "Stop", `,"stop_hook_active":false`); out != "" {
		t.Errorf("Stop with a ledger it cannot read answered %q", out)
	}
	if s, _ := h.session(); len(s.Failures) != 1 {
		t.Errorf("Stop with a ledger it cannot read left %+v", s.Failures)
	}
	if errorLog(t, h.project) == "" {
		t.Error("nothing was logged")
	}
}

// TestStopAsksForBoth: a prompt with cues and a failure that taught
// something are asked about in one answer.
func TestStopAsksForBoth(t *testing.T) {
	h := newHooks(t, "Sam")
	h.prompt("From now on, use pnpm for everything.")
	h.failed("npm test", pnpmError, false)
	h.succeeded("pnpm test")
	_, a := h.stop(false)
	if a.Decision != "block" || !strings.Contains(a.Reason, capture.Backstop) || !strings.Contains(a.Reason, "`npm test`") {
		t.Errorf("Stop got %+v", a)
	}
}

// TestSessionEndForgetsFailures: nothing from a failure outlives its
// session, unless it became a lesson.
func TestSessionEndForgetsFailures(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("npm test", pnpmError, false)
	h.send("SessionEnd", `,"reason":"other"`)
	if s, _ := h.session(); len(s.Failures) != 0 {
		t.Errorf("after SessionEnd the session holds %+v", s.Failures)
	}
	// A session with no failures gets no file at its end.
	h = newHooks(t, "Sam")
	h.send("SessionEnd", `,"reason":"other"`)
	if _, exists := h.session(); exists {
		t.Error("SessionEnd created a session file")
	}
}

// TestLessonStopsTheCommand: a lesson scoped to a command is given before
// the command, once, as any command-scoped learning is.
func TestLessonStopsTheCommand(t *testing.T) {
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(strings.Replace(learning("L-l3ss01", "Run the tests with pnpm test; npm test fails here.", "Applies to: commands `npm test`"), "· rule", "· lesson", 1)))
	d, reason := decision(h.bash("s-2", "default", "npm test"))
	if d != "deny" || !strings.Contains(reason, "L-l3ss01") || !strings.Contains(reason, "pnpm test") {
		t.Errorf("npm test got %q: %s", d, reason)
	}
	if d, _ := decision(h.bash("s-2", "default", "npm test")); d != "" {
		t.Errorf("the repeat got %q", d)
	}
}
