package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json/v2"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"
)

// payloadDir holds the hook events recorded from Claude Code.
const payloadDir = "../../internal/hook/testdata/payloads"

func payloadFiles(t *testing.T) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(payloadDir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) == 0 {
		t.Fatal("no recorded payloads")
	}
	return files
}

// errorLog returns the project's errors.log, or "" if there is none.
func errorLog(t *testing.T, project string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(project, ".claude", "continual-learning", "errors.log"))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// allow is the answer that lets a tool call run without a permission
// prompt.
const allow = `{"hookSpecificOutput":{"hookEventName":"PreToolUse","permissionDecision":"allow"}}` + "\n"

// checkAnswer checks what the hook printed for a recorded event, out. The
// one call of the plugin's own tool is allowed. Each SessionStart gets the
// brief, whose notices depend on the machine's git, so only its shape is
// checked. No other event gets an answer yet.
func checkAnswer(t *testing.T, file, out string) {
	t.Helper()
	name := filepath.Base(file)
	switch {
	case name == "pre-tool-use-mcp.json":
		if out != allow {
			t.Errorf("%s: stdout %q, want %q", name, out, allow)
		}
	case strings.HasPrefix(name, "session-start-"):
		var a struct {
			HookSpecificOutput struct {
				HookEventName     string `json:"hookEventName"`
				AdditionalContext string `json:"additionalContext"`
			} `json:"hookSpecificOutput"`
		}
		if err := json.Unmarshal([]byte(out), &a); err != nil || a.HookSpecificOutput.HookEventName != "SessionStart" ||
			!strings.Contains(a.HookSpecificOutput.AdditionalContext, "LEARNINGS.md") || !strings.HasSuffix(out, "}\n") {
			t.Errorf("%s: stdout %q, want the brief", name, out)
		}
	case out != "":
		t.Errorf("%s: stdout %q, want nothing", name, out)
	}
}

// env returns an environment that holds vars, as NAME=value.
func env(vars map[string]string) []string {
	var out []string
	for name, value := range vars {
		out = append(out, name+"="+value)
	}
	return out
}

// hostile holds input that is not a hook event, by name.
var hostile = map[string]string{
	"empty":         "",
	"malformed":     `{"hook_event_name":"Stop",`,
	"invalid UTF-8": "{\"hook_event_name\":\"UserPromptSubmit\",\"prompt\":\"\xff\"}",
	"deeply nested": `{"hook_event_name":"PreToolUse","tool_input":` + strings.Repeat("[", 200_000) + strings.Repeat("]", 200_000) + `}`,
	"10 MB":         `{"hook_event_name":"UserPromptSubmit","prompt":"` + strings.Repeat("a", 10<<20) + `"}`,
}

func TestRunHook(t *testing.T) {
	t.Run("recorded events", func(t *testing.T) {
		for _, file := range payloadFiles(t) {
			input, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			var stdout, stderr bytes.Buffer
			code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
			if code != 0 || stderr.Len() > 0 {
				t.Errorf("%s: exit %d, stderr %q; want 0 and nothing", filepath.Base(file), code, stderr.String())
			}
			checkAnswer(t, file, stdout.String())
			if entries, _ := os.ReadDir(project); len(entries) > 0 {
				t.Errorf("%s: the hook wrote into the project with nothing to log", filepath.Base(file))
			}
		}
	})

	for name, input := range hostile {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			var stdout, stderr bytes.Buffer
			code := run([]string{"hook"}, strings.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
			if code != 0 || stdout.Len() > 0 || stderr.Len() > 0 {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
			}
			log := errorLog(t, project)
			if strings.Count(log, "\n") != 1 || !strings.Contains(log, "level=ERROR") || !strings.Contains(log, "version="+releaseVersion(t)) {
				t.Errorf("errors.log = %q, want one error line with the version", log)
			}
		})
	}

	t.Run("arguments after hook", func(t *testing.T) {
		project := t.TempDir()
		var stdout, stderr bytes.Buffer
		code := run([]string{"hook", "extra"}, strings.NewReader(`{"hook_event_name":"Stop"}`), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
		if code != 0 || stdout.Len() > 0 || stderr.Len() > 0 {
			t.Errorf("exit %d, stdout %q, stderr %q; want 0 and no output", code, stdout.String(), stderr.String())
		}
		if log := errorLog(t, project); strings.Count(log, "\n") != 1 || !strings.Contains(log, "no arguments") {
			t.Errorf("errors.log = %q, want one line saying hook takes no arguments", log)
		}
	})

	// Where the error log cannot be written, the line goes to stderr, which
	// Claude Code shows only in its debug log when the exit code is 0.
	outside := t.TempDir()
	linked := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(linked, ".claude")); err != nil {
		t.Fatal(err)
	}
	for name, project := range map[string]string{"no project folder": "", "a relative project folder": "project", "a project whose .claude links outside": linked} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run([]string{"hook"}, strings.NewReader("not json"), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
			if code != 0 || stdout.Len() > 0 {
				t.Errorf("exit %d, stdout %q; want 0 and nothing", code, stdout.String())
			}
			if strings.Count(stderr.String(), "\n") != 1 || !strings.Contains(stderr.String(), "level=ERROR") {
				t.Errorf("stderr = %q, want the one error line", stderr.String())
			}
		})
	}
	if entries, _ := os.ReadDir(outside); len(entries) > 0 {
		t.Errorf("the hook wrote outside the project through a link")
	}
}

// TestHookAllowsOwnTools: a call of one of the plugin's five tools runs
// without a permission prompt; a tool with the same short name from another
// server or plugin gets no answer, so Claude Code asks as usual.
func TestHookAllowsOwnTools(t *testing.T) {
	recorded, err := os.ReadFile(filepath.Join(payloadDir, "pre-tool-use-mcp.json"))
	if err != nil {
		t.Fatal(err)
	}
	var event map[string]any
	if err := json.Unmarshal(recorded, &event); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		tool    string
		allowed bool
	}{
		{"mcp__plugin_continual-learning_learnings__remember", true},
		{"mcp__plugin_continual-learning_learnings__end", true},
		{"mcp__plugin_continual-learning_learnings__recall", true},
		{"mcp__plugin_continual-learning_learnings__guard", true},
		{"mcp__plugin_continual-learning_learnings__audit", true},

		{"mcp__learnings__remember", false},
		{"mcp__plugin_other_learnings__remember", false},
		{"mcp__plugin_continual-learning_other__remember", false},
		{"mcp__plugin_continual-learning_learnings__forget", false},
		{"remember", false},
		{"Bash", false},
	}
	for _, tt := range tests {
		t.Run(tt.tool, func(t *testing.T) {
			event["tool_name"] = tt.tool
			input, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			project := t.TempDir()
			var stdout, stderr bytes.Buffer
			code := run([]string{"hook"}, bytes.NewReader(input), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
			want := ""
			if tt.allowed {
				want = allow
			}
			if code != 0 || stdout.String() != want || stderr.Len() > 0 {
				t.Errorf("exit %d, stdout %q, stderr %q; want 0 and stdout %q", code, stdout.String(), stderr.String(), want)
			}
			if log := errorLog(t, project); log != "" {
				t.Errorf("errors.log = %q, want none", log)
			}
		})
	}
}

// TestHookProtectsFiles: through the program's entry point, an edit of the
// ledger and a shell command that writes it are refused, a token put into
// CLAUDE.md is refused without the token in the answer, and reading the
// ledger gets no answer.
func TestHookProtectsFiles(t *testing.T) {
	// A token in GitHub's format, made when the test runs.
	token := "ghp_" + (rand.Text() + rand.Text())[:36]
	tests := []struct {
		payload string
		input   map[string]any
		want    string // in the reason; "" for no answer
	}{
		{"pre-tool-use-edit.json", map[string]any{"file_path": "LEARNINGS.md", "old_string": "a", "new_string": "b", "replace_all": false}, "mcp__plugin_continual-learning_learnings__remember"},
		{"pre-tool-use-write.json", map[string]any{"file_path": ".claude/continual-learning/state.json", "content": "{}"}, ".claude/continual-learning/"},
		{"pre-tool-use-bash.json", map[string]any{"command": "echo x >> LEARNINGS.md", "description": "x"}, "mcp__plugin_continual-learning_learnings__remember"},
		{"pre-tool-use-write.json", map[string]any{"file_path": "CLAUDE.md", "content": "Deploy with " + token}, "known token formats"},
		{"pre-tool-use-read.json", map[string]any{"file_path": "LEARNINGS.md"}, ""},
		{"pre-tool-use-edit.json", map[string]any{"file_path": "notes.md", "old_string": "a", "new_string": "b", "replace_all": false}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.payload, func(t *testing.T) {
			project := t.TempDir()
			recorded, err := os.ReadFile(filepath.Join(payloadDir, tt.payload))
			if err != nil {
				t.Fatal(err)
			}
			var event map[string]any
			if err := json.Unmarshal(recorded, &event); err != nil {
				t.Fatal(err)
			}
			event["cwd"] = project
			event["tool_input"] = tt.input
			in, err := json.Marshal(event)
			if err != nil {
				t.Fatal(err)
			}
			var stdout, stderr bytes.Buffer
			code := run([]string{"hook"}, bytes.NewReader(in), &stdout, &stderr, env(map[string]string{"CLAUDE_PROJECT_DIR": project}))
			if code != 0 || stderr.Len() > 0 {
				t.Errorf("exit %d, stderr %q; want 0 and nothing", code, stderr.String())
			}
			if log := errorLog(t, project); log != "" {
				t.Errorf("errors.log = %q, want none", log)
			}
			if tt.want == "" {
				if stdout.Len() > 0 {
					t.Errorf("stdout = %q, want no answer", stdout.String())
				}
				return
			}
			var answer struct {
				Output struct {
					Event    string `json:"hookEventName"`
					Decision string `json:"permissionDecision"`
					Reason   string `json:"permissionDecisionReason"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal(stdout.Bytes(), &answer); err != nil {
				t.Fatalf("stdout %q: %v", stdout.String(), err)
			}
			if answer.Output.Event != "PreToolUse" || answer.Output.Decision != "deny" || !strings.Contains(answer.Output.Reason, tt.want) {
				t.Errorf("answer = %+v, want a deny whose reason holds %q", answer.Output, tt.want)
			}
			if strings.Contains(stdout.String(), token) {
				t.Errorf("the answer holds the token: %q", stdout.String())
			}
		})
	}
}

// execHook runs the binary's hook role on input in project and returns what
// it printed, how long it took and the process state.
func execHook(t *testing.T, bin, project string, input []byte) (string, time.Duration, *os.ProcessState) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), bin, "hook")
	cmd.Env = []string{"CLAUDE_PROJECT_DIR=" + project}
	cmd.Stdin = bytes.NewReader(input)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err := cmd.Run()
	elapsed := time.Since(start)
	if err != nil || stderr.Len() > 0 {
		t.Fatalf("hook: err %v, stderr %q; want exit 0 and nothing on stderr", err, stderr.String())
	}
	return stdout.String(), elapsed, cmd.ProcessState
}

// maxRSS returns the most memory the process held, in bytes, and whether
// the platform reports that for the process alone. Only macOS does. On
// Linux, Go starts a child with vfork, so until exec the child shares the
// test's memory, and exec keeps the peak of that memory as the child's
// (seen in CI: every case reported the test process's 66 to 85 MiB).
func maxRSS(state *os.ProcessState) (int64, bool) {
	usage, ok := state.SysUsage().(*syscall.Rusage)
	if !ok || runtime.GOOS != "darwin" {
		return 0, false
	}
	return usage.Maxrss, true // in bytes on macOS
}

// TestHookContract replays every recorded event against the built binary,
// the way Claude Code runs a hook, and checks the spec's time target.
func TestHookContract(t *testing.T) {
	bin := buildBinary(t)
	files := payloadFiles(t)

	// The first run of a new binary can be slow while the system checks it.
	first, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	execHook(t, bin, t.TempDir(), first)

	const target = 50 * time.Millisecond
	var slowest time.Duration
	for _, file := range files {
		input, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		project := t.TempDir()
		var times []time.Duration
		for range 3 {
			out, elapsed, _ := execHook(t, bin, project, input)
			checkAnswer(t, file, out)
			times = append(times, elapsed)
		}
		best := slices.Min(times)
		slowest = max(slowest, best)
		if best > target {
			t.Errorf("%s: the fastest of three runs took %v, over the %v target", filepath.Base(file), best, target)
		}
		if log := errorLog(t, project); log != "" {
			t.Errorf("%s: errors.log = %q, want none", filepath.Base(file), log)
		}
	}
	t.Logf("the slowest recorded event took %v at best", slowest)
}

// TestHookContractHostileInput checks that the built binary exits 0 with no
// output and logs one line, whatever it is given, and on macOS that it
// stays within a fixed amount of memory. On every platform,
// TestRunReadsAtMostMaxPayload in the hook package checks that it reads at
// most 4 MiB.
func TestHookContractHostileInput(t *testing.T) {
	bin := buildBinary(t)
	const memoryCap = 64 << 20
	for name, input := range hostile {
		t.Run(name, func(t *testing.T) {
			project := t.TempDir()
			out, _, state := execHook(t, bin, project, []byte(input))
			if out != "" {
				t.Errorf("stdout %q, want nothing", out)
			}
			if log := errorLog(t, project); strings.Count(log, "\n") != 1 {
				t.Errorf("errors.log = %q, want one line", log)
			}
			rss, ok := maxRSS(state)
			if !ok {
				return
			}
			if rss > memoryCap {
				t.Errorf("the hook used %d MiB, over the %d MiB cap", rss>>20, memoryCap>>20)
			}
			t.Logf("the hook used at most %.1f MiB", float64(rss)/(1<<20))
		})
	}
}
