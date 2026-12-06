package main

import (
	"bytes"
	"encoding/json/v2"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/capture"
	"github.com/sunderee/claude-continual-learning/solution/internal/gitx/gittest"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// hookAnswer is what the hook printed, decoded.
type hookAnswer struct {
	Decision           string `json:"decision"`
	Reason             string `json:"reason"`
	HookSpecificOutput struct {
		HookEventName            string `json:"hookEventName"`
		AdditionalContext        string `json:"additionalContext"`
		PermissionDecision       string `json:"permissionDecision"`
		PermissionDecisionReason string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

// hooks runs hook events in a project, as Claude Code does in one
// session, with git's user.name set to name, or to nothing if name is "".
type hooks struct {
	t       *testing.T
	project string
	environ []string
}

func newHooks(t *testing.T, name string) *hooks {
	t.Helper()
	gittest.Need(t)
	environ, _ := gittest.Env(t)
	project := t.TempDir()
	if name != "" {
		gittest.Run(t, project, environ, "config", "--global", "user.name", name)
	}
	return &hooks{t: t, project: project, environ: append(environ, "CLAUDE_PROJECT_DIR="+project)}
}

// send runs one event, given as its fields after hook_event_name and
// session_id, and returns what the hook printed and its answer decoded.
func (h *hooks) send(event, fields string) (string, hookAnswer) {
	h.t.Helper()
	return h.sendIn("s-1", event, fields)
}

// sendIn is send in the session id.
func (h *hooks) sendIn(session, event, fields string) (string, hookAnswer) {
	h.t.Helper()
	out, a := h.sendInLogged(session, event, fields)
	if log := errorLog(h.t, h.project); log != "" {
		h.t.Fatalf("%s: errors.log = %q", event, log)
	}
	return out, a
}

// sendInLogged is sendIn for an event that may log an error.
func (h *hooks) sendInLogged(session, event, fields string) (string, hookAnswer) {
	h.t.Helper()
	input := `{"hook_event_name":"` + event + `","session_id":"` + session + `","cwd":` + quote(h.project) + fields + `}`
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook"}, strings.NewReader(input), &stdout, &stderr, h.environ); code != 0 || stderr.Len() > 0 {
		h.t.Fatalf("%s: exit %d, stderr %q", event, code, stderr.String())
	}
	var a hookAnswer
	if out := stdout.String(); out != "" {
		if err := json.Unmarshal([]byte(out), &a); err != nil {
			h.t.Fatalf("%s: the hook printed %q: %v", event, out, err)
		}
	}
	return stdout.String(), a
}

func (h *hooks) prompt(text string) (string, hookAnswer) {
	h.t.Helper()
	return h.send("UserPromptSubmit", `,"prompt":`+quote(text))
}

func (h *hooks) stop(active bool) (string, hookAnswer) {
	h.t.Helper()
	if active {
		return h.send("Stop", `,"stop_hook_active":true`)
	}
	return h.send("Stop", `,"stop_hook_active":false`)
}

// remembered sends the PostToolUse event of a call of remember that
// returned text.
func (h *hooks) remembered(text string) {
	h.t.Helper()
	h.send("PostToolUse", `,"tool_name":`+quote(tools.FullName("remember"))+`,"tool_input":{},"tool_response":[{"type":"text","text":`+quote(text)+`}]`)
}

func (h *hooks) writeLedger(content string) {
	h.t.Helper()
	if err := os.WriteFile(filepath.Join(h.project, "LEARNINGS.md"), []byte(content), 0o600); err != nil {
		h.t.Fatal(err)
	}
}

func quote(s string) string {
	data, err := json.Marshal(s)
	if err != nil {
		panic(err)
	}
	return string(data)
}

const briefLedger = "# Learnings\n\n## Active\n\n" +
	"### L-d4t3f5 · decision\nUse date-fns for dates.\n\n- Why: moment.js is too heavy.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-20\n\n" +
	"### L-z0d1v4 · decision\nValidate request bodies with zod.\n\n- Why: joi has no types.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-18\n" +
	"- Applies to: paths `src/api/**`\n\n## Ended\n"

func TestSessionStartGivesTheBrief(t *testing.T) {
	for _, source := range []string{"startup", "resume", "clear", "compact"} {
		t.Run(source, func(t *testing.T) {
			h := newHooks(t, "Sam")
			h.writeLedger(briefLedger)
			_, a := h.send("SessionStart", `,"source":`+quote(source))
			text := a.HookSpecificOutput.AdditionalContext
			if a.HookSpecificOutput.HookEventName != "SessionStart" || !strings.Contains(text, "L-d4t3f5") || !strings.Contains(text, "remember") {
				t.Errorf("the brief lacks the project-wide learning or the tools:\n%s", text)
			}
			if strings.Contains(text, "L-z0d1v4") {
				t.Errorf("the brief holds the learning scoped to src/api:\n%s", text)
			}
			if strings.Contains(text, "Recorded by: unknown") {
				t.Errorf("the brief says the recorder is unknown, with git's user.name set:\n%s", text)
			}
		})
	}
}

func TestSessionStartNotices(t *testing.T) {
	h := newHooks(t, "")
	h.writeLedger(strings.Replace(briefLedger, "- Said by: Ben\n", "- Said by: Ben\n- Owner: nobody\n", 1))
	_, a := h.send("SessionStart", `,"source":"startup"`)
	text := a.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"L-d4t3f5", `"Recorded by: unknown"`, "git config user.name", "line 18"} {
		if !strings.Contains(text, want) {
			t.Errorf("the brief lacks %q:\n%s", want, text)
		}
	}
}

func TestSessionStartWithALinkedLedger(t *testing.T) {
	h := newHooks(t, "Sam")
	outside := filepath.Join(t.TempDir(), "elsewhere.md")
	if err := os.WriteFile(outside, []byte(briefLedger), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(h.project, "LEARNINGS.md")); err != nil {
		t.Fatal(err)
	}
	_, a := h.send("SessionStart", `,"source":"startup"`)
	text := a.HookSpecificOutput.AdditionalContext
	if strings.Contains(text, "L-d4t3f5") || !strings.Contains(text, "symbolic link") {
		t.Errorf("the brief read through the link or does not say why it could not read:\n%s", text)
	}
}

func TestNudge(t *testing.T) {
	h := newHooks(t, "Sam")
	out, _ := h.prompt("Rename foo to bar in utils.ts.")
	if out != "" {
		t.Errorf("a prompt without cues got %q", out)
	}
	if _, err := os.Stat(filepath.Join(h.project, ".claude")); err == nil {
		t.Error("a prompt without cues wrote into the project")
	}
	_, a := h.prompt("Ana and I agreed to stick with date-fns. Anyway, list the files.")
	if a.HookSpecificOutput.HookEventName != "UserPromptSubmit" || a.HookSpecificOutput.AdditionalContext != capture.Nudge {
		t.Errorf("a prompt with a cue got %+v, want the nudge", a)
	}
}

func TestBackstop(t *testing.T) {
	t.Run("asks once after a cue with nothing recorded", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("From now on, use pnpm. Anyway, list the files.")
		_, a := h.stop(false)
		if a.Decision != "block" || a.Reason != capture.Backstop {
			t.Errorf("the first Stop got %+v, want the backstop", a)
		}
		if out, _ := h.stop(true); out != "" {
			t.Errorf("a Stop with stop_hook_active got %q", out)
		}
		if out, _ := h.stop(false); out != "" {
			t.Errorf("a later Stop of the same prompt got %q, want it asked once", out)
		}
	})
	t.Run("silent after a capture", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("From now on, use pnpm.")
		h.remembered("Recorded L-k7q2m9 in LEARNINGS.md: a rule that applies everywhere.")
		if out, _ := h.stop(false); out != "" {
			t.Errorf("Stop after a capture got %q", out)
		}
	})
	t.Run("asks after a refused capture", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("From now on, use pnpm.")
		h.remembered(`not recorded: the argument "kind" unknown kind "preference"`)
		if _, a := h.stop(false); a.Decision != "block" {
			t.Errorf("Stop after a refused capture got %+v, want the backstop", a)
		}
	})
	t.Run("silent with stop_hook_active", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("From now on, use pnpm.")
		if out, _ := h.stop(true); out != "" {
			t.Errorf("a Stop with stop_hook_active got %q", out)
		}
	})
	t.Run("silent without a cue", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("List the files.")
		if out, _ := h.stop(false); out != "" {
			t.Errorf("Stop got %q", out)
		}
	})
	t.Run("silent when a later prompt has no cue", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("From now on, use pnpm.")
		h.prompt("List the files.")
		if out, _ := h.stop(false); out != "" {
			t.Errorf("Stop got %q", out)
		}
	})
	t.Run("a capture before the prompt does not count", func(t *testing.T) {
		h := newHooks(t, "Sam")
		h.prompt("We decided to use pnpm.")
		h.remembered("Recorded L-k7q2m9 in LEARNINGS.md: a rule that applies everywhere.")
		h.stop(false)
		h.prompt("Never squash merge.")
		if _, a := h.stop(false); a.Decision != "block" {
			t.Errorf("Stop after a second cue got %+v, want the backstop", a)
		}
	})
}

// TestPromptLeavesNoTrace: whatever the hooks keep of a session, no file in
// the project holds any of the prompt.
func TestPromptLeavesNoTrace(t *testing.T) {
	h := newHooks(t, "Sam")
	const canary = "canary-7c1f0e5b9a"
	h.send("SessionStart", `,"source":"startup"`)
	h.prompt("From now on, never deploy on Fridays, " + canary + ". Anyway, list the files.")
	h.remembered("Recorded L-k7q2m9 in LEARNINGS.md: " + canary)
	h.stop(false)
	h.send("SessionEnd", `,"reason":"other"`)
	err := filepath.WalkDir(h.project, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: the walk stays in the test's own project.
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(canary)) {
			t.Errorf("%s holds the canary", path)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestRecorded(t *testing.T) {
	for _, tc := range []struct {
		response string
		want     bool
	}{
		{`[{"type":"text","text":"Recorded L-k7q2m9 in LEARNINGS.md: a rule."}]`, true},
		{`[{"type":"text","text":"x"},{"type":"text","text":"Recorded L-k7q2m9 in LEARNINGS.md."}]`, true},
		{`"Recorded L-k7q2m9 in LEARNINGS.md."`, true},

		{`[{"type":"text","text":"not recorded: the argument \"why\" is empty"}]`, false},
		{`[{"type":"text","text":"Nothing was Recorded L-k7q2m9"}]`, false},
		{`[{"type":"image","text":"Recorded L-k7q2m9"}]`, false},
		{`[]`, false},
		{`{}`, false},
		{`null`, false},
		{``, false},
		{`[{"type":"text","text":1}]`, false},
	} {
		if got := recorded([]byte(tc.response)); got != tc.want {
			t.Errorf("recorded(%s) = %v, want %v", tc.response, got, tc.want)
		}
	}
}

// TestOtherToolsDoNotCount: a result of another tool that reads like a
// recorded learning leaves the backstop in place.
func TestOtherToolsDoNotCount(t *testing.T) {
	h := newHooks(t, "Sam")
	h.prompt("From now on, use pnpm.")
	h.send("PostToolUse", `,"tool_name":`+quote(tools.FullName("recall"))+`,"tool_input":{},"tool_response":[{"type":"text","text":"Recorded L-k7q2m9 in LEARNINGS.md"}]`)
	h.send("PostToolUse", `,"tool_name":"Bash","tool_input":{"command":"echo"},"tool_response":{"stdout":"Recorded L-k7q2m9"}`)
	if _, a := h.stop(false); a.Decision != "block" {
		t.Errorf("Stop got %+v, want the backstop", a)
	}
}
