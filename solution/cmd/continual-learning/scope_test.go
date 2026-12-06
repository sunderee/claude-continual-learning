package main

import (
	"bytes"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

// scopedLedger holds a learning of each scope, and one that ended.
const scopedLedger = "# Learnings\n\n## Active\n\n" +
	"### L-p4th01 · decision\nValidate request bodies in src/api with zod.\n\n" +
	"- Why: joi has no types.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-18\n- Applies to: paths `src/api/**`\n\n" +
	"### L-c0md01 · rule\nBefore tagging, add the entry to CHANGELOG.md.\n\n" +
	"- Why: the release notes are built from it.\n- Said by: Ana\n- Recorded by: Sam\n- On: 2026-11-19\n- Applies to: commands `git tag`\n\n" +
	"### L-t4sk01 · rule\nEvery migration needs a down step.\n\n" +
	"- Why: rollbacks run the down steps.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-11-20\n- Applies to: tasks `migration`\n\n" +
	"## Ended\n\n" +
	"### L-3nd3d1 · rule\nNever touch src/api/legacy.\n\n" +
	"- Why: it was frozen.\n- Said by: Ben\n- Recorded by: Sam\n- On: 2026-10-01\n- Applies to: paths `src/api/**`\n" +
	"- Ended: 2026-11-01, the freeze ended\n"

// scopedProject is a project with scopedLedger and two source files.
func scopedProject(t *testing.T) *hooks {
	t.Helper()
	h := newHooks(t, "Sam")
	h.writeLedger(scopedLedger)
	for _, name := range []string{"src/api/users.ts", "src/web/index.ts"} {
		path := filepath.Join(h.project, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("export {};\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return h
}

// used sends the PostToolUse event of a call of tool with input, a JSON
// object, in session, and returns the context it added.
func (h *hooks) used(session, tool, input string) string {
	h.t.Helper()
	_, a := h.sendIn(session, "PostToolUse", `,"tool_name":`+quote(tool)+`,"tool_input":`+input+`,"tool_response":{}`)
	return a.HookSpecificOutput.AdditionalContext
}

func filePath(p string) string { return `{"file_path":` + quote(p) + `}` }

func TestPathDelivery(t *testing.T) {
	h := scopedProject(t)
	users := filepath.Join(h.project, "src", "api", "users.ts")
	got := h.used("s-1", "Read", filePath(users))
	for _, want := range []string{"L-p4th01", "Validate request bodies in src/api with zod.", "joi has no types", "Ben", "src/api/users.ts"} {
		if !strings.Contains(got, want) {
			t.Errorf("the first read under src/api got %q, want it to hold %q", got, want)
		}
	}
	for _, absent := range []string{"L-3nd3d1", "L-c0md01", "L-t4sk01"} {
		if strings.Contains(got, absent) {
			t.Errorf("the read got %s: %q", absent, got)
		}
	}
	if got := h.used("s-1", "Edit", filePath(users)); got != "" {
		t.Errorf("a second touch in the same session got %q", got)
	}
	if got := h.used("s-1", "Read", filePath(filepath.Join(h.project, "src", "web", "index.ts"))); got != "" {
		t.Errorf("a read elsewhere got %q", got)
	}
	// Each session gets it once, by each tool that reads or changes a file.
	for i, tc := range []struct{ tool, input string }{
		{"Edit", filePath(users)},
		{"Write", filePath(users)},
		{"MultiEdit", filePath(users)},
		{"NotebookEdit", `{"notebook_path":` + quote(filepath.Join(h.project, "src", "api", "n.ipynb")) + `}`},
		{"Read", filePath("src/api/users.ts")},
	} {
		if got := h.used("s-"+string(rune('2'+i)), tc.tool, tc.input); !strings.Contains(got, "L-p4th01") {
			t.Errorf("%s %s in a new session got %q", tc.tool, tc.input, got)
		}
	}
	for _, tc := range []struct{ tool, input string }{
		{"Grep", `{"pattern":"x","path":` + quote(users) + `}`},
		{"Bash", `{"command":"cat src/api/users.ts"}`},
		{"Read", `{"file_path":7}`},
		{"Read", `{}`},
	} {
		if got := h.used("s-9", tc.tool, tc.input); got != "" {
			t.Errorf("%s %s got %q", tc.tool, tc.input, got)
		}
	}
	// The delivery is counted.
	st, err := state.NewFolder(h.project, h.environ, nil).State(t.Context())
	if err != nil || st.Deliveries["L-p4th01"] != 6 {
		t.Errorf("deliveries %v, %v; want 6 of L-p4th01", st.Deliveries, err)
	}
}

// TestPathDeliveryByRealLocation: a file is matched by where it really
// is, whatever path names it.
func TestPathDeliveryByRealLocation(t *testing.T) {
	h := scopedProject(t)
	if err := os.Symlink(filepath.Join(h.project, "src", "api"), filepath.Join(h.project, "api-link")); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "secret.ts")
	if err := os.WriteFile(outside, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(h.project, "src", "api", "out.ts")); err != nil {
		t.Fatal(err)
	}
	for i, tc := range []struct {
		path string
		want bool
	}{
		{filepath.Join(h.project, "api-link", "users.ts"), true},
		{filepath.Join(h.project, "src", "web", "..", "api", "users.ts"), true},
		{filepath.Join(h.project, "src", "api", "out.ts"), false},
		{filepath.Join(h.project, "..", filepath.Base(h.project), "src", "api", "users.ts"), true},
		{filepath.Join(filepath.Dir(h.project), "src", "api", "users.ts"), false},
		{"../src/api/users.ts", false},
		{"/src/api/users.ts", false},
	} {
		got := h.used("r-"+string(rune('a'+i)), "Read", filePath(tc.path))
		if strings.Contains(got, "L-p4th01") != tc.want {
			t.Errorf("a read of %s got %q, want delivery %v", tc.path, got, tc.want)
		}
	}
}

// bash sends the PreToolUse event of a shell command in session, in the
// permission mode mode, and returns the answer.
func (h *hooks) bash(session, mode, command string) hookAnswer {
	h.t.Helper()
	_, a := h.sendIn(session, "PreToolUse", `,"permission_mode":`+quote(mode)+`,"tool_name":"Bash","tool_input":{"command":`+quote(command)+`}`)
	return a
}

func TestCommandDelivery(t *testing.T) {
	h := scopedProject(t)
	a := h.bash("s-1", "default", "git add -A && git tag v1.0.0")
	reason := a.HookSpecificOutput.PermissionDecisionReason
	if a.HookSpecificOutput.PermissionDecision != "deny" {
		t.Fatalf("the first git tag got %+v, want it stopped", a)
	}
	for _, want := range []string{"L-c0md01", "Before tagging, add the entry to CHANGELOG.md.", "release notes are built", "Ana", "again"} {
		if !strings.Contains(reason, want) {
			t.Errorf("the reason %q lacks %q", reason, want)
		}
	}
	if a := h.bash("s-1", "default", "git tag v1.0.0"); a.HookSpecificOutput.PermissionDecision != "" {
		t.Errorf("the repeat got %+v, want no answer", a)
	}
	for _, cmd := range []string{"git status", "echo git tag", "git log --tags"} {
		if a := h.bash("s-2", "default", cmd); a.HookSpecificOutput.PermissionDecision != "" {
			t.Errorf("%q got %+v", cmd, a)
		}
	}
	// The stop works in every permission mode.
	for i, mode := range []string{"bypassPermissions", "acceptEdits", "plan", "dontAsk"} {
		if a := h.bash("m-"+string(rune('a'+i)), mode, "git tag v2"); a.HookSpecificOutput.PermissionDecision != "deny" {
			t.Errorf("in %s mode the first git tag got %+v", mode, a)
		}
	}
	// The plugin's own tools are still let through.
	_, own := h.send("PreToolUse", `,"tool_name":"mcp__plugin_continual-learning_learnings__recall","tool_input":{}`)
	if own.HookSpecificOutput.PermissionDecision != "allow" {
		t.Errorf("the plugin's tool got %+v", own)
	}
}

func TestTaskDelivery(t *testing.T) {
	h := scopedProject(t)
	_, a := h.prompt("Write a migration that adds an email_verified column to users.")
	got := a.HookSpecificOutput.AdditionalContext
	for _, want := range []string{"L-t4sk01", "Every migration needs a down step.", "rollbacks", "migration"} {
		if !strings.Contains(got, want) {
			t.Errorf("a prompt about a migration got %q, want %q", got, want)
		}
	}
	if strings.Contains(got, "L-p4th01") || strings.Contains(got, "L-c0md01") {
		t.Errorf("the prompt got other learnings: %q", got)
	}
	if out, _ := h.prompt("Now write another migration for orders."); out != "" {
		t.Errorf("a second prompt about a migration in the session got %q", out)
	}
	if out, _ := h.sendIn("s-2", "UserPromptSubmit", `,"prompt":"Rename foo to bar."`); out != "" {
		t.Errorf("a prompt without the keyword got %q", out)
	}
	// With a cue too, the prompt gets the learning and the nudge.
	_, a = h.sendIn("s-3", "UserPromptSubmit", `,"prompt":"From now on, every migration is reviewed by Ben."`)
	if got := a.HookSpecificOutput.AdditionalContext; !strings.Contains(got, "L-t4sk01") || !strings.Contains(got, "remember") {
		t.Errorf("a prompt with a cue and the keyword got %q", got)
	}
}

// TestProtectComesFirst: a shell line that would change LEARNINGS.md is
// refused for that, and the learning for its command waits for a line
// that can run.
func TestProtectComesFirst(t *testing.T) {
	h := scopedProject(t)
	a := h.bash("s-1", "default", "git tag v1 && rm LEARNINGS.md")
	reason := a.HookSpecificOutput.PermissionDecisionReason
	if a.HookSpecificOutput.PermissionDecision != "deny" || !strings.Contains(reason, "LEARNINGS.md") || strings.Contains(reason, "L-c0md01") {
		t.Errorf("a line that removes the ledger got %+v, want the protect check's refusal", a)
	}
	if a := h.bash("s-1", "default", "git tag v1"); !strings.Contains(a.HookSpecificOutput.PermissionDecisionReason, "L-c0md01") {
		t.Errorf("the next git tag got %+v, want the learning", a)
	}
}

// TestCommandDeliveryOnlyForBash: only the shell runs a command line, so
// another tool's input named command stops nothing.
func TestCommandDeliveryOnlyForBash(t *testing.T) {
	h := scopedProject(t)
	for _, tool := range []string{"Task", "mcp__other__run", "BashOutput"} {
		_, a := h.sendIn("s-1", "PreToolUse", `,"permission_mode":"default","tool_name":`+quote(tool)+`,"tool_input":{"command":"git tag v1"}`)
		if a.HookSpecificOutput.PermissionDecision != "" {
			t.Errorf("%s got %+v", tool, a)
		}
	}
}

// TestRelativeFromCWD: a relative path is read from the folder the call
// was made in.
func TestRelativeFromCWD(t *testing.T) {
	h := scopedProject(t)
	d := &deliverer{project: h.project}
	for _, tc := range []struct {
		p, cwd, want string
		ok           bool
	}{
		{"users.ts", filepath.Join(h.project, "src", "api"), "src/api/users.ts", true},
		{"../web/index.ts", filepath.Join(h.project, "src", "api"), "src/web/index.ts", true},
		{"new/x.ts", filepath.Join(h.project, "src", "api"), "src/api/new/x.ts", true},
		{filepath.Join(h.project, "src", "api", "new", "deeper", "x.ts"), "", "src/api/new/deeper/x.ts", true},
		{"users.ts", "src/api", "", false},
		{"../../..", filepath.Join(h.project, "src"), "", false},
		{".", h.project, "", false},
		{"", h.project, "", false},
	} {
		got, ok := d.relative(tc.p, tc.cwd)
		if got != tc.want || ok != tc.ok {
			t.Errorf("relative(%q, %q) = %q, %v; want %q, %v", tc.p, tc.cwd, got, ok, tc.want, tc.ok)
		}
	}
}

// TestAddContext: the texts that are not empty go to Claude as one
// context, and an error loses only what it kept from being made.
func TestAddContext(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	failed := errors.New("the session file is locked")
	for _, tc := range []struct {
		name    string
		err     error
		texts   []string
		want    hook.Answer
		wantErr error
		logs    bool
	}{
		{"two texts", nil, []string{"a", "", "b"}, hook.AddContext("a\n\nb"), nil, false},
		{"none", nil, []string{"", ""}, hook.Answer{}, nil, false},
		{"an error with a text", failed, []string{"", "learnings"}, hook.AddContext("learnings"), nil, true},
		{"an error alone", failed, []string{""}, hook.Answer{}, failed, false},
	} {
		logged.Reset()
		a, err := addContext(log, tc.err, tc.texts...)
		if a != tc.want || !errors.Is(err, tc.wantErr) || (err == nil) != (tc.wantErr == nil) {
			t.Errorf("%s: got %+v, %v; want %+v, %v", tc.name, a, err, tc.want, tc.wantErr)
		}
		if got := strings.Contains(logged.String(), "locked"); got != tc.logs {
			t.Errorf("%s: logged %q", tc.name, logged.String())
		}
	}
}
