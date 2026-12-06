package main

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain gives the check of end conditions a minute for git, so that a
// test of what it answers does not fail on a busy machine; the tests of
// the budget take until's own back, with realBudget. A guard takes a
// repeat for a breach however soon it comes, so that a test need not
// wait; TestGuardCallsSentTogether takes the real window.
func TestMain(m *testing.M) {
	checkBudget = time.Minute
	alongside = 0
	os.Exit(m.Run())
}

// releaseVersion reads VERSION at the module root, the file the binary embeds.
func releaseVersion(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "VERSION"))
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(raw))
}

func TestRun(t *testing.T) {
	version := releaseVersion(t)
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string // exact; checked only when wantUsage is empty
		wantUsage  string // "stdout" or "stderr": where the usage text must appear
		wantStderr string // a substring stderr must contain
	}{
		// Positive.
		{name: "version", args: []string{"version"}, wantCode: 0, wantStdout: version + "\n"},
		{name: "help", args: []string{"help"}, wantCode: 0, wantUsage: "stdout"},
		{name: "-h", args: []string{"-h"}, wantCode: 0, wantUsage: "stdout"},
		{name: "--help", args: []string{"--help"}, wantCode: 0, wantUsage: "stdout"},

		// Negative.
		{name: "no command", args: nil, wantCode: 2, wantUsage: "stderr"},
		{name: "unknown command", args: []string{"frobnicate"}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command "frobnicate"`},
		{name: "commands are case-sensitive", args: []string{"VERSION"}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command "VERSION"`},
		{name: "version with an argument", args: []string{"version", "extra"}, wantCode: 2, wantStderr: "version takes no arguments"},
		{name: "mcp with an argument", args: []string{"mcp", "extra"}, wantCode: 2, wantStderr: "mcp takes no arguments"},
		{name: "empty command", args: []string{""}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command ""`},

		// Adversarial: a command name is echoed quoted, so it cannot write
		// terminal escapes or fake lines into the person's terminal.
		{name: "escape sequence in command", args: []string{"\x1b[2J\x1b[31mred"}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command "\x1b[2J\x1b[31mred"`},
		{name: "newline in command", args: []string{"x\nversion"}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command "x\nversion"`},
		{name: "invalid UTF-8 in command", args: []string{"\xff\xfe"}, wantCode: 2, wantUsage: "stderr", wantStderr: `unknown command "\xff\xfe"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := run(tt.args, strings.NewReader(""), &stdout, &stderr, noEnv)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			switch tt.wantUsage {
			case "stdout":
				if stdout.String() != usage {
					t.Errorf("stdout = %q, want the usage text", stdout.String())
				}
			case "stderr":
				if !strings.Contains(stderr.String(), usage) {
					t.Errorf("stderr = %q, want it to contain the usage text", stderr.String())
				}
				if stdout.Len() > 0 {
					t.Errorf("stdout = %q, want nothing on a usage error", stdout.String())
				}
			default:
				if stdout.String() != tt.wantStdout {
					t.Errorf("stdout = %q, want %q", stdout.String(), tt.wantStdout)
				}
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
			if tt.wantCode == 0 && stderr.Len() > 0 {
				t.Errorf("stderr = %q, want nothing on success", stderr.String())
			}
			if strings.ContainsAny(stderr.String(), "\x1b\r\x00") {
				t.Errorf("stderr holds a raw control character: %q", stderr.String())
			}
		})
	}
}

// noEnv is an environment with nothing in it.
var noEnv []string

// failingWriter stands in for a closed stdout, such as a pipe whose reader exited.
type failingWriter struct{}

var errClosed = errors.New("write on closed pipe")

func (failingWriter) Write([]byte) (int, error) { return 0, errClosed }

func TestRunVersionReportsWriteFailure(t *testing.T) {
	var stderr bytes.Buffer
	if code := run([]string{"version"}, strings.NewReader(""), failingWriter{}, &stderr, noEnv); code != 1 {
		t.Errorf("exit code = %d, want 1 when stdout cannot be written", code)
	}
	if !strings.Contains(stderr.String(), errClosed.Error()) {
		t.Errorf("stderr = %q, want it to name the write error", stderr.String())
	}
}

// buildBinary builds the command with the release flags from
// docs/technical-spec.md, so tests cover the real binary, including the
// VERSION file embedded at build time.
func buildBinary(t *testing.T) string {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "continual-learning")
	build := exec.CommandContext(t.Context(), "go", "build",
		"-trimpath", "-buildvcs=false", "-ldflags=-s -w -buildid=", "-o", bin, ".")
	build.Env = append(os.Environ(), "CGO_ENABLED=0")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

func TestBinary(t *testing.T) {
	bin := buildBinary(t)

	t.Run("version", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), bin, "version")
		cmd.Env = []string{} // the version needs nothing from the environment
		var stderr bytes.Buffer
		cmd.Stderr = &stderr
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("%s version: %v: %s", bin, err, stderr.String())
		}
		if want := releaseVersion(t) + "\n"; string(out) != want {
			t.Errorf("stdout = %q, want %q", out, want)
		}
	})

	t.Run("no command", func(t *testing.T) {
		cmd := exec.CommandContext(t.Context(), bin)
		err := cmd.Run()
		var exit *exec.ExitError
		if !errors.As(err, &exit) || exit.ExitCode() != 2 {
			t.Errorf("run with no command: err = %v, want exit code 2", err)
		}
	})
}

// TestLogWithholdsSecrets: a log record that holds a secret reaches neither
// errors.log nor stderr, with a project and without one.
func TestLogWithholdsSecrets(t *testing.T) {
	// Put together at run time, so the source holds nothing a secret
	// scanner, ./check included, would flag.
	token := "gh" + "p_" + "Zq8vLmN3pX2wRt5yKb7cQe4sWd6fHj9gTu0i"
	for name, project := range map[string]string{"a project": t.TempDir(), "no project": ""} {
		t.Run(name, func(t *testing.T) {
			var stderr bytes.Buffer
			var environ []string
			if project != "" {
				environ = []string{"CLAUDE_PROJECT_DIR=" + project}
			}
			newLog(&stderr, environ).Error("call failed", "err", "bad credentials: "+token)
			logged := stderr.String()
			if project != "" {
				logged += errorLog(t, project)
			}
			if strings.Contains(logged, token) {
				t.Errorf("the token was logged: %q", logged)
			}
			if !strings.Contains(logged, "withheld") {
				t.Errorf("logged %q, want a line saying a record was withheld", logged)
			}
		})
	}
}

// TestPersonCommands: the person's commands run from the project's folder,
// and are listed in the usage.
func TestPersonCommands(t *testing.T) {
	h := guarded(t, npmRule("Guard: block since 2026-11-30"))
	t.Chdir(h.project)
	for _, tc := range []struct {
		args []string
		code int
		out  string
	}{
		{[]string{"list"}, 0, "L-npm001"},
		{[]string{"show", "L-npm001"}, 0, "- Guard: block since 2026-11-30"},
		{[]string{"doctor"}, 0, "LEARNINGS.md: 1 active"},
		{[]string{"unblock", "L-npm001"}, 0, "Unblocked L-npm001"},
		{[]string{"end", "L-npm001", "We", "use", "npm", "now."}, 0, "Ended L-npm001"},
		{[]string{"show", "L-zzzzzz"}, 1, ""},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, strings.NewReader(""), &stdout, &stderr, h.environ); code != tc.code || !strings.Contains(stdout.String(), tc.out) {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", tc.args, code, stdout.String(), stderr.String())
		}
	}
	for _, name := range []string{"list", "show <id>", "end <id> <reason>", "unblock <id>", "doctor"} {
		if !strings.Contains(usage, "  "+name+" ") {
			t.Errorf("the usage does not list %q", name)
		}
	}
}
