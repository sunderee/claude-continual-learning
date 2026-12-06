package main

import (
	"bytes"
	"encoding/json/v2"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// npmRule is a rule against npm install with the guard given, such as
// "Guard: remind".
func npmRule(fields ...string) string {
	return learning("L-npm001", "Never run npm install; this project uses pnpm.",
		append([]string{"Applies to: commands `npm install`"}, fields...)...)
}

// guarded is a project whose ledger holds entries.
func guarded(t *testing.T, entries ...string) *hooks {
	t.Helper()
	h := newHooks(t, "Sam")
	h.writeLedger(ledgerOf(entries...))
	return h
}

// decision returns the permission decision of a PreToolUse answer and its
// reason.
func decision(a hookAnswer) (string, string) {
	return a.HookSpecificOutput.PermissionDecision, a.HookSpecificOutput.PermissionDecisionReason
}

// state reads state.json.
func (h *hooks) state() state.State {
	h.t.Helper()
	s, err := state.NewFolder(h.project, h.environ, nil).State(h.t.Context())
	if err != nil {
		h.t.Fatal(err)
	}
	return s
}

func today() string { return ledger.DateOf(time.Now()).String() }

func TestGuardRemindsThenBlocks(t *testing.T) {
	h := guarded(t, npmRule("Guard: remind"))
	d, reason := decision(h.bash("s-1", "default", "npm install"))
	if d != "deny" {
		t.Fatalf("the first npm install got %q, want it stopped", d)
	}
	for _, want := range []string{"L-npm001", "Never run npm install; this project uses pnpm.", "Ana", "A reason.", "ask the person first"} {
		if !strings.Contains(reason, want) {
			t.Errorf("the reminder lacks %q:\n%s", want, reason)
		}
	}
	if got := h.entries()["L-npm001"].Guard; got.Mode != ledger.Remind {
		t.Errorf("the reminder changed the guard to %v", got)
	}
	if n := h.state().Breaches["L-npm001"]; n != 0 {
		t.Errorf("the reminder counted %d breaches", n)
	}

	// The repeat runs, in another shape, and is a breach.
	if d, reason := decision(h.bash("s-1", "default", "cd app && npm install")); d != "" {
		t.Fatalf("the repeat got %q: %s", d, reason)
	}
	if n := h.state().Breaches["L-npm001"]; n != 1 {
		t.Errorf("the breach count is %d, want 1", n)
	}
	if got, want := h.entries()["L-npm001"].Guard.String(), "block since "+today(); got != want {
		t.Errorf("after the breach the guard is %q, want %q", got, want)
	}

	// From then on every matching call is denied, in every session and
	// every permission mode.
	for i, mode := range []string{"default", "bypassPermissions", "acceptEdits", "plan", "dontAsk"} {
		for _, session := range []string{"s-1", fmt.Sprintf("s-%d", i+2)} {
			d, reason := decision(h.bash(session, mode, "env CI=1 npm install lodash"))
			if d != "deny" || !strings.Contains(reason, "continual-learning unblock L-npm001") || !strings.Contains(reason, "since "+today()) {
				t.Errorf("session %s in %s mode got %q: %s", session, mode, d, reason)
			}
		}
	}
	if n := h.state().Breaches["L-npm001"]; n != 1 {
		t.Errorf("denied calls changed the breach count to %d", n)
	}

	// Other calls are untouched.
	for _, cmd := range []string{"pnpm install", "echo npm install", "npm test", "ls"} {
		if d, _ := decision(h.bash("s-1", "default", cmd)); d != "" {
			t.Errorf("%q got %q", cmd, d)
		}
	}
	_, a := h.send("PreToolUse", `,"tool_name":"Edit","tool_input":{"file_path":`+quote(filepath.Join(h.project, "package.json"))+`,"old_string":"a","new_string":"b"}`)
	if d, _ := decision(a); d != "" {
		t.Errorf("an edit got %q", d)
	}
}

func TestGuardBlockWithoutReminder(t *testing.T) {
	h := guarded(t, npmRule("Guard: block since 2026-11-30"))
	d, reason := decision(h.bash("s-1", "default", "npm install"))
	if d != "deny" || !strings.Contains(reason, "since 2026-11-30") || strings.Contains(reason, "Stopped once") {
		t.Errorf("a blocked rule's first call got %q: %s", d, reason)
	}
	if got := h.entries()["L-npm001"].Guard.String(); got != "block since 2026-11-30" {
		t.Errorf("the block changed to %q", got)
	}
}

func TestGuardOfAnEndedRuleDoesNothing(t *testing.T) {
	ended := strings.Replace(npmRule("Guard: block since 2026-11-30", "Ended: 2026-12-01, the project moved to npm"), "L-npm001", "L-npm002", 1)
	h := newHooks(t, "Sam")
	h.writeLedger("# Learnings\n\n## Active\n\n## Ended\n\n" + ended)
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "" {
		t.Errorf("an ended rule's guard got %q: %s", d, reason)
	}

	// A6.4: a block ends with its rule, here at the next session start.
	h = guarded(t, npmRule("Until: date 2026-01-01", "Guard: block since 2025-12-01"))
	if d, _ := decision(h.bash("s-1", "default", "npm install")); d != "deny" {
		t.Fatalf("before the check, the block got %q", d)
	}
	h.brief("s-2")
	if d, reason := decision(h.bash("s-2", "bypassPermissions", "npm install")); d != "" {
		t.Errorf("after the rule ended, npm install got %q: %s", d, reason)
	}
}

func TestGuardOnPaths(t *testing.T) {
	h := guarded(t, learning("L-gen001", "Never edit the generated client by hand.", "Applies to: paths `src/gen/**`", "Guard: block since 2026-11-30"))
	gen := filepath.Join(h.project, "src", "gen", "client.ts")
	h.file("src/gen/client.ts", "export {};\n")
	for _, tc := range []struct {
		tool, input string
		deny        bool
	}{
		{"Edit", `{"file_path":` + quote(gen) + `,"old_string":"a","new_string":"b"}`, true},
		{"Write", `{"file_path":` + quote(gen) + `,"content":"x"}`, true},
		{"MultiEdit", `{"file_path":` + quote(gen) + `,"edits":[]}`, true},
		{"Write", `{"file_path":"src/gen/new.ts","content":"x"}`, true},
		{"NotebookEdit", `{"notebook_path":` + quote(filepath.Join(h.project, "src", "gen", "n.ipynb")) + `,"new_source":"x"}`, true},
		{"Read", `{"file_path":` + quote(gen) + `}`, false},
		{"Edit", `{"file_path":` + quote(filepath.Join(h.project, "src", "api", "x.ts")) + `,"old_string":"a","new_string":"b"}`, false},
		{"Write", `{"file_path":"/tmp/elsewhere/src/gen/x.ts","content":"x"}`, false},
		{"Bash", `{"command":"echo x > src/gen/client.ts"}`, false},
	} {
		_, a := h.send("PreToolUse", `,"tool_name":`+quote(tc.tool)+`,"tool_input":`+tc.input)
		if d, reason := decision(a); (d == "deny") != tc.deny || tc.deny && !strings.Contains(reason, "L-gen001") {
			t.Errorf("%s %s got %q: %s", tc.tool, tc.input, d, reason)
		}
	}
}

// hookRaw runs one event and returns what the hook printed, or an error,
// so that goroutines can call it.
func (h *hooks) hookRaw(session, event, fields string) (hookAnswer, error) {
	input := `{"hook_event_name":"` + event + `","session_id":"` + session + `","cwd":` + quote(h.project) + fields + `}`
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook"}, strings.NewReader(input), &stdout, &stderr, h.environ); code != 0 || stderr.Len() > 0 {
		return hookAnswer{}, fmt.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	var a hookAnswer
	if stdout.Len() > 0 {
		if err := json.Unmarshal(stdout.Bytes(), &a); err != nil {
			return a, err
		}
	}
	return a, nil
}

func TestGuardBreachesAtOnce(t *testing.T) {
	h := guarded(t, npmRule("Guard: remind"))
	const sessions = 8
	for i := range sessions {
		if d, _ := decision(h.bash(fmt.Sprintf("s-%d", i), "default", "npm install")); d != "deny" {
			t.Fatalf("session %d was not reminded", i)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, sessions)
	for i := range sessions {
		wg.Go(func() {
			a, err := h.hookRaw(fmt.Sprintf("s-%d", i), "PreToolUse", `,"tool_name":"Bash","tool_input":{"command":"npm install"}`)
			if d, _ := decision(a); err == nil && d == "deny" && !strings.Contains(a.HookSpecificOutput.PermissionDecisionReason, "Blocked") {
				err = fmt.Errorf("session %d was reminded again", i)
			}
			errs <- err
		})
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Error(err)
		}
	}
	// Each breach that ran is counted once; one that came after another
	// switched the guard was denied, and counts nothing.
	n := h.state().Breaches["L-npm001"]
	if n < 1 || n > sessions {
		t.Errorf("the breach count is %d after %d sessions breached at once", n, sessions)
	}
	if got := h.entries()["L-npm001"].Guard.String(); got != "block since "+today() {
		t.Errorf("the guard is %q", got)
	}
	data, err := os.ReadFile(filepath.Join(h.project, "LEARNINGS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if c := strings.Count(string(data), "- Guard:"); c != 1 {
		t.Errorf("the ledger holds %d guard lines:\n%s", c, data)
	}
	if log := errorLog(t, h.project); log != "" {
		t.Errorf("errors.log = %q", log)
	}
}

func TestGuardSurvivesALostStateFolder(t *testing.T) {
	h := guarded(t, npmRule("Guard: remind"))
	h.bash("s-1", "default", "npm install")
	h.bash("s-1", "default", "npm install")
	if err := os.RemoveAll(filepath.Join(h.project, ".claude", "continual-learning")); err != nil {
		t.Fatal(err)
	}
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "deny" || !strings.Contains(reason, "Blocked") {
		t.Errorf("with the state folder gone, the block got %q: %s", d, reason)
	}
}

func TestGuardWithoutAStateFolder(t *testing.T) {
	h := guarded(t, npmRule("Guard: remind"))
	elsewhere := t.TempDir()
	if err := os.MkdirAll(filepath.Join(h.project, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, filepath.Join(h.project, ".claude", "continual-learning")); err != nil {
		t.Fatal(err)
	}
	// With no session file to remember the reminder in, every call is
	// reminded, and none is taken for a breach.
	// Its errors go to stderr, since errors.log is in that folder too.
	input := `{"hook_event_name":"PreToolUse","session_id":"s-1","cwd":` + quote(h.project) + `,"tool_name":"Bash","tool_input":{"command":"npm install"}}`
	for range 3 {
		var stdout, stderr bytes.Buffer
		run([]string{"hook"}, strings.NewReader(input), &stdout, &stderr, h.environ)
		var a hookAnswer
		if err := json.Unmarshal(stdout.Bytes(), &a); err != nil {
			t.Fatalf("%q: %v", stdout.String(), err)
		}
		if d, reason := decision(a); d != "deny" || !strings.Contains(reason, "Stopped once") {
			t.Errorf("got %q: %s", d, reason)
		}
		if !strings.Contains(stderr.String(), "symbolic link") {
			t.Errorf("stderr %q does not say why", stderr.String())
		}
	}
	if got := h.entries()["L-npm001"].Guard.String(); got != "remind" {
		t.Errorf("the guard is %q", got)
	}
}

func TestGuardComesBeforeDelivery(t *testing.T) {
	h := guarded(t,
		npmRule("Guard: remind"),
		learning("L-c0md02", "Run pnpm install after pulling.", "Applies to: commands `npm install`, `pnpm install`"))
	// The guard reminds first; the learning it carries is not stopped for
	// again, and the other learning comes with the next matching call.
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "deny" || !strings.Contains(reason, "L-npm001") || strings.Contains(reason, "L-c0md02") {
		t.Errorf("the first call got %q: %s", d, reason)
	}
	if d, reason := decision(h.bash("s-1", "default", "pnpm install")); d != "deny" || !strings.Contains(reason, "L-c0md02") || strings.Contains(reason, "L-npm001") {
		t.Errorf("the delivery got %q: %s", d, reason)
	}
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "" {
		t.Errorf("the breach got %q: %s", d, reason)
	}
	// Protection comes before both.
	if d, reason := decision(h.bash("s-3", "default", "npm install && rm LEARNINGS.md")); d != "deny" || strings.Contains(reason, "L-npm001") {
		t.Errorf("a line that removes the ledger got %q: %s", d, reason)
	}
}

// TestGuardCallsSentTogether: calls Claude sends at once, whose hooks run
// before it has read the reminder, are all reminded, and none is a
// breach; a repeat after the window is.
func TestGuardCallsSentTogether(t *testing.T) {
	old := alongside
	alongside = time.Minute
	t.Cleanup(func() { alongside = old })
	h := guarded(t, npmRule("Guard: remind"))
	for _, cmd := range []string{"npm install", "cd app && npm install", "npm install lodash"} {
		if d, reason := decision(h.bash("s-1", "default", cmd)); d != "deny" || !strings.Contains(reason, "Stopped once") {
			t.Errorf("%q, sent with the first, got %q: %s", cmd, d, reason)
		}
	}
	if n := h.state().Breaches["L-npm001"]; n != 0 || h.entries()["L-npm001"].Guard.Mode != ledger.Remind {
		t.Errorf("calls sent together counted %d breaches; the guard is %v", n, h.entries()["L-npm001"].Guard)
	}
	s, err := state.NewFolder(h.project, h.environ, nil).Session(t.Context(), "s-1")
	if err != nil || strings.Join(s.Reminded, " ") != "L-npm001" {
		t.Errorf("the session was reminded of %v, %v; want L-npm001 once", s.Reminded, err)
	}

	alongside = 0
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "" {
		t.Errorf("the repeat after the window got %q: %s", d, reason)
	}
	if n := h.state().Breaches["L-npm001"]; n != 1 {
		t.Errorf("the repeat after the window counted %d breaches, want 1", n)
	}
}

// TestGuardRemindsAgainAfterClear: compaction and /clear take the reminder
// out of Claude's context, so the next matching call is reminded again,
// not a breach; a resumed session keeps it.
func TestGuardRemindsAgainAfterClear(t *testing.T) {
	for _, tc := range []struct {
		source string
		breach bool
	}{{"clear", false}, {"compact", false}, {"resume", true}} {
		h := guarded(t, npmRule("Guard: remind"))
		if d, _ := decision(h.bash("s-1", "default", "npm install")); d != "deny" {
			t.Fatalf("%s: the first call got %q", tc.source, d)
		}
		h.sendIn("s-1", "SessionStart", `,"source":`+quote(tc.source))
		d, reason := decision(h.bash("s-1", "default", "npm install"))
		breached := h.state().Breaches["L-npm001"] == 1
		if breached != tc.breach || (d == "deny") == tc.breach {
			t.Errorf("after SessionStart from %s, the repeat got %q (breach %v), want a breach %v: %s", tc.source, d, breached, tc.breach, reason)
		}
	}
}

// TestBreachWaitsForTheStopBeforeACommand: a repeat that the stop before a
// command denies, to give an unguarded learning, does not run, so it is
// no breach; the repeat after it is.
func TestBreachWaitsForTheStopBeforeACommand(t *testing.T) {
	h := guarded(t,
		npmRule("Guard: remind"),
		learning("L-c0md02", "Run pnpm install after pulling.", "Applies to: commands `npm install`"))
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "deny" || !strings.Contains(reason, "Stopped once") {
		t.Fatalf("the first call got %q: %s", d, reason)
	}
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "deny" || !strings.Contains(reason, "L-c0md02") {
		t.Fatalf("the second call got %q, want the other learning: %s", d, reason)
	}
	if n := h.state().Breaches["L-npm001"]; n != 0 || h.entries()["L-npm001"].Guard.Mode != ledger.Remind {
		t.Errorf("a call the stop denied counted %d breaches; the guard is %v", n, h.entries()["L-npm001"].Guard)
	}
	if d, reason := decision(h.bash("s-1", "default", "npm install")); d != "" {
		t.Errorf("the third call got %q: %s", d, reason)
	}
	if n := h.state().Breaches["L-npm001"]; n != 1 || h.entries()["L-npm001"].Guard.Mode != ledger.Block {
		t.Errorf("the third call counted %d breaches; the guard is %v", n, h.entries()["L-npm001"].Guard)
	}
}
