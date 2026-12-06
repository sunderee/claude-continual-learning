package main

import (
	"os"
	"path/filepath"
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
	if s, _ := h.session(); len(s.Failures) != 1 || s.Failures[0].Then != "pnpm test" {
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

// TestNoFailureToPair: an interrupted command is no failure; a failure
// with no later success, or only one that is a retry, an unrelated
// command or a look around, asks nothing.
func TestNoFailureToPair(t *testing.T) {
	for _, tc := range []struct {
		name  string
		steps func(h *hooks)
	}{
		{"an interrupted command", func(h *hooks) {
			h.failed("npm test", "Interrupted by user", true)
			h.succeeded("pnpm test")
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
	h.failed("npm test", "Interrupted by user", true)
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

// TestFailurePairedOnce: a command that fails twice is kept once, with
// its last error, and a failure keeps the first command that worked
// round it.
func TestFailurePairedOnce(t *testing.T) {
	h := newHooks(t, "Sam")
	h.failed("npm test", "Exit code 1\nfirst", false)
	h.failed("npm test", "Exit code 1\nsecond", false)
	s, _ := h.session()
	if len(s.Failures) != 1 || !strings.Contains(s.Failures[0].Excerpt, "second") {
		t.Fatalf("a command that failed twice is kept as %+v", s.Failures)
	}
	h.succeeded("pnpm test")
	h.succeeded("pnpm run test")
	if s, _ := h.session(); len(s.Failures) != 1 || s.Failures[0].Then != "pnpm test" {
		t.Errorf("after two commands that worked the session holds %+v", s.Failures)
	}
	// A command that works round another failure leaves the first pair as
	// it is.
	h.failed("npm run lint", "Exit code 1\nsh: eslint: command not found", false)
	h.succeeded("npm install && npm run lint")
	s, _ = h.session()
	if len(s.Failures) != 2 || s.Failures[0].Then != "pnpm test" || s.Failures[1].Then != "npm install && npm run lint" {
		t.Errorf("after the second pair the session holds %+v", s.Failures)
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
	if strings.Contains(h.sessionFile(), "Zq8vLmN3") {
		t.Errorf("the session file holds the secret:\n%s", h.sessionFile())
	}

	h = newHooks(t, "Sam")
	h.failed("npm test", "Exit code 1\n"+strings.Repeat("Error: a long line of output. ", 1<<20/30), false)
	s, _ = h.session()
	if len(s.Failures) != 1 || len(s.Failures[0].Excerpt) > 300 {
		t.Errorf("a 1 MB error is kept as %d bytes", len(s.Failures[0].Excerpt))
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
		t.Errorf("the session keeps %d failures, the last %q", len(s.Failures), s.Failures[len(s.Failures)-1].Command)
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
