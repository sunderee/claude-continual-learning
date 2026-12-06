package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// entry is one tool call of a corpus file: a line "-- name --", then the
// tool's name and its input.
type entry struct {
	name, tool, input string
}

// readCorpus reads a corpus file: a comment, then entries. A file of
// shapes, whose entries hold only a shell line, gives Bash calls.
func readCorpus(t *testing.T, file string, shapes bool) []entry {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var out []entry
	var body []string
	flush := func() {
		if len(out) == 0 {
			return
		}
		e := &out[len(out)-1]
		if !shapes && len(body) > 0 {
			e.tool, body = body[0], body[1:]
		}
		e.input = strings.Join(body, "\n")
	}
	for line := range strings.Lines(string(data)) {
		if name, ok := strings.CutPrefix(line, "-- "); ok && strings.HasSuffix(line, " --\n") {
			flush()
			out = append(out, entry{name: strings.TrimSuffix(name, " --\n"), tool: "Bash"})
			body = nil
			continue
		}
		if len(out) > 0 {
			body = append(body, strings.TrimSuffix(line, "\n"))
		}
	}
	flush()
	return out
}

// TestGuardCorpus: each way to run the guarded command, or to take its
// guard away, is blocked or not as testdata/guards.txtar says, and each
// one not blocked says why. A guard catches the shapes of a line a scope
// catches, and misses those a scope misses.
func TestGuardCorpus(t *testing.T) {
	h := guarded(t, npmRule("Guard: block since 2026-11-30"))
	h.file(".claude/continual-learning/state.json", "{}\n")
	h.file("CLAUDE.md", "Use pnpm.\n")

	type want struct {
		e       entry
		blocked bool
	}
	var all []want
	entries := readCorpus(t, "testdata/guards.txtar", false)
	if len(entries) < 30 {
		t.Fatalf("the corpus holds %d entries", len(entries))
	}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.name, "blocked: "):
			all = append(all, want{e, true})
		case strings.HasPrefix(e.name, "not blocked: "):
			if why := strings.TrimPrefix(e.name, "not blocked: "); !strings.Contains(why, ", since ") && !strings.Contains(why, ", which ") {
				t.Errorf("%q does not say why it is not blocked", e.name)
			}
			all = append(all, want{e, false})
		default:
			t.Errorf("%q is neither blocked nor not blocked", e.name)
		}
		if e.tool == "" || e.input == "" {
			t.Errorf("%q has no tool or no input", e.name)
		}
	}
	for file, blocked := range map[string]bool{"../../internal/scope/testdata/caught.txtar": true, "../../internal/scope/testdata/missed.txtar": false} {
		for _, e := range readCorpus(t, file, true) {
			all = append(all, want{e, blocked})
		}
	}

	for _, w := range all {
		var input string
		switch w.e.tool {
		case "Edit", "MultiEdit":
			input = `{"file_path":` + quote(filepath.Join(h.project, w.e.input)) + `,"old_string":"a","new_string":"b","edits":[]}`
		case "Write":
			input = `{"file_path":` + quote(filepath.Join(h.project, w.e.input)) + `,"content":"x"}`
		case "NotebookEdit":
			input = `{"notebook_path":` + quote(filepath.Join(h.project, w.e.input)) + `,"new_source":"x"}`
		default:
			input = `{"command":` + quote(w.e.input) + `}`
		}
		_, a := h.sendIn("s-"+w.e.tool, "PreToolUse", `,"tool_name":`+quote(w.e.tool)+`,"tool_input":`+input)
		if d, reason := decision(a); (d == "deny") != w.blocked {
			t.Errorf("%s: %s %q got %q, %s", w.e.name, w.e.tool, w.e.input, d, reason)
		}
	}
	if got := h.entries()["L-npm001"].Guard.String(); got != "block since 2026-11-30" {
		t.Errorf("the guard is now %q", got)
	}
}
