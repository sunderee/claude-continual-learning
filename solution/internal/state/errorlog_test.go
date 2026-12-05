package state

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"testing"
)

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func write(t *testing.T, l *ErrorLog, line string) {
	t.Helper()
	n, err := l.Write([]byte(line))
	if err != nil {
		t.Fatalf("Write(%q): %v", line, err)
	}
	if n != len(line) {
		t.Fatalf("Write(%q) = %d, want %d", line, n, len(line))
	}
}

func TestErrorLogCreatesASelfIgnoringFolder(t *testing.T) {
	project := t.TempDir()
	git, gitErr := exec.LookPath("git")
	if gitErr == nil {
		cmd := exec.CommandContext(t.Context(), git, "init", "-q", project)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git init: %v\n%s", err, out)
		}
	}

	write(t, NewErrorLog(project, nil, io.Discard), "first\n")

	dir := filepath.Join(project, filepath.FromSlash(Dir))
	if got := read(t, filepath.Join(dir, ".gitignore")); got != "*\n" {
		t.Errorf(".gitignore = %q, want %q", got, "*\n")
	}
	if got := read(t, filepath.Join(dir, "errors.log")); got != "first\n" {
		t.Errorf("errors.log = %q, want %q", got, "first\n")
	}
	if gitErr != nil {
		t.Skip("no git, so git status is not checked")
	}
	cmd := exec.CommandContext(t.Context(), git, "status", "--porcelain", "--untracked-files=all")
	cmd.Dir = project
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 0 {
		t.Errorf("git status shows the state folder:\n%s", out)
	}
}

func TestErrorLogAppends(t *testing.T) {
	project := t.TempDir()
	write(t, NewErrorLog(project, nil, io.Discard), "one\n")
	write(t, NewErrorLog(project, nil, io.Discard), "two\n")
	if got := read(t, filepath.Join(project, filepath.FromSlash(Dir), "errors.log")); got != "one\ntwo\n" {
		t.Errorf("errors.log = %q, want both lines in order", got)
	}
}

func TestErrorLogLeavesAnExistingGitignore(t *testing.T) {
	project := t.TempDir()
	dir := filepath.Join(project, filepath.FromSlash(Dir))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte("*\n# kept\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	write(t, NewErrorLog(project, nil, io.Discard), "line\n")
	if got := read(t, filepath.Join(dir, ".gitignore")); got != "*\n# kept\n" {
		t.Errorf(".gitignore = %q, want it unchanged", got)
	}
}

func TestErrorLogKeepsItsSizeCapped(t *testing.T) {
	project := t.TempDir()
	l := NewErrorLog(project, nil, io.Discard)
	l.limit = 100
	for i := range 50 {
		write(t, l, fmt.Sprintf("line %02d of the log, 30 bytes.\n", i))
	}
	dir := filepath.Join(project, filepath.FromSlash(Dir))
	current, old := read(t, filepath.Join(dir, "errors.log")), read(t, filepath.Join(dir, "errors.log.old"))
	for name, content := range map[string]string{"errors.log": current, "errors.log.old": old} {
		if len(content) > 100 {
			t.Errorf("%s holds %d bytes, over the limit of 100", name, len(content))
		}
	}
	if !strings.HasSuffix(current, "line 49 of the log, 30 bytes.\n") {
		t.Errorf("errors.log = %q, want it to end with the last line", current)
	}
	if !strings.HasSuffix(old, "line 47 of the log, 30 bytes.\n") {
		t.Errorf("errors.log.old = %q, want the three lines before", old)
	}
}

func TestErrorLogWritesALineLongerThanTheLimit(t *testing.T) {
	project := t.TempDir()
	l := NewErrorLog(project, nil, io.Discard)
	l.limit = 10
	long := strings.Repeat("x", 50) + "\n"
	write(t, l, long)
	write(t, l, long)
	if got := read(t, filepath.Join(project, filepath.FromSlash(Dir), "errors.log")); got != long {
		t.Errorf("errors.log = %q, want only the last line", got)
	}
}

// TestErrorLogStaysInTheProject: a symbolic link cannot send the log, or
// the folder it goes in, outside the project.
func TestErrorLogStaysInTheProject(t *testing.T) {
	tests := []struct {
		name string
		link string // the path inside the project that links outside
		file bool   // whether the link points at a file rather than a folder
	}{
		{".claude links outside", ".claude", false},
		{"the state folder links outside", Dir, false},
		{"errors.log links outside", Dir + "/errors.log", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			project, outside := t.TempDir(), t.TempDir()
			target := outside
			if tt.file {
				target = filepath.Join(outside, "victim")
				if err := os.WriteFile(target, []byte("untouched\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			link := filepath.Join(project, filepath.FromSlash(tt.link))
			if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(target, link); err != nil {
				t.Fatal(err)
			}

			if _, err := NewErrorLog(project, nil, io.Discard).Write([]byte("line\n")); err == nil {
				t.Error("Write followed a link out of the project")
			}
			entries, err := os.ReadDir(outside)
			if err != nil {
				t.Fatal(err)
			}
			if tt.file {
				if got := read(t, target); got != "untouched\n" || len(entries) != 1 {
					t.Errorf("the file outside holds %q and the folder %d entries", got, len(entries))
				}
			} else if len(entries) != 0 {
				t.Errorf("the folder outside the project has %d entries", len(entries))
			}
		})
	}
}

func TestErrorLogRefusesWhatIsNoProject(t *testing.T) {
	file := filepath.Join(t.TempDir(), "a-file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	blocked := t.TempDir()
	if err := os.WriteFile(filepath.Join(blocked, ".claude"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, project := range map[string]string{
		"empty":                  "",
		"relative":               "some/project",
		"missing":                filepath.Join(t.TempDir(), "missing"),
		"a file":                 file,
		".claude is a file":      blocked,
		"dot dot out of a temp":  filepath.Join(t.TempDir(), "..", "..", "x"),
		"a null byte in the way": "/tmp/a\x00b",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := NewErrorLog(project, nil, io.Discard).Write([]byte("line\n")); err == nil {
				t.Errorf("Write to the project %q succeeded", project)
			}
		})
	}
}

// TestErrorLogConcurrentWriters: lines written at once by many writers stay
// whole, also while the log is being rotated.
func TestErrorLogConcurrentWriters(t *testing.T) {
	for _, limit := range []int64{ErrorLogLimit, 2000} {
		t.Run(fmt.Sprint("limit ", limit), func(t *testing.T) {
			project := t.TempDir()
			var wg sync.WaitGroup
			for w := range 20 {
				wg.Go(func() {
					l := NewErrorLog(project, nil, io.Discard)
					l.limit = limit
					for i := range 50 {
						if _, err := l.Write(fmt.Appendf(nil, "writer %02d line %02d end\n", w, i)); err != nil {
							t.Error(err)
							return
						}
					}
				})
			}
			wg.Wait()

			dir := filepath.Join(project, filepath.FromSlash(Dir))
			all := []byte(read(t, filepath.Join(dir, "errors.log")))
			if old, err := os.ReadFile(filepath.Join(dir, "errors.log.old")); err == nil {
				all = append(old, all...)
			}
			whole := regexp.MustCompile(`\Awriter [0-9]{2} line [0-9]{2} end\z`)
			lines := bytes.Split(bytes.TrimSuffix(all, []byte("\n")), []byte("\n"))
			for _, line := range lines {
				if !whole.Match(line) {
					t.Fatalf("a line is broken: %q", line)
				}
			}
			if limit == ErrorLogLimit && len(lines) != 1000 {
				t.Errorf("%d lines, want all 1000", len(lines))
			}
		})
	}
}

// token is shaped like a GitHub token. It is put together at run time, so
// the source holds nothing a secret scanner, ./check included, would flag.
var token = "gh" + "p_" + "Zq8vLmN3pX2wRt5yKb7cQe4sWd6fHj9gTu0i"

// TestErrorLogWithholdsASecret: a record that holds a secret is replaced by
// a line that says which check caught it, in the file and in the fallback.
func TestErrorLogWithholdsASecret(t *testing.T) {
	for name, environ := range map[string][]string{
		"a known format":        nil,
		"an environment value":  {"DEPLOY_TOKEN=correct-horse-staple-9"},
		"a value given by name": nil,
	} {
		t.Run(name, func(t *testing.T) {
			record := map[string]string{
				"a known format": "level=ERROR msg=\"call failed\" err=\"bad credentials: " + token + "\"\n",
				// Only the environment says that this value is a secret.
				"an environment value":  "level=ERROR msg=\"deploy\" arg=correct-horse-staple-9\n",
				"a value given by name": "level=ERROR msg=\"login\" password=Hunter2024x\n",
			}[name]
			project := t.TempDir()
			var fallback bytes.Buffer
			l := NewErrorLog(project, environ, &fallback)
			n, err := l.Write([]byte(record))
			if err != nil || n != len(record) {
				t.Fatalf("Write = %d, %v; want %d, nil", n, err, len(record))
			}
			got := read(t, filepath.Join(project, filepath.FromSlash(Dir), "errors.log"))
			for _, secret := range []string{token, "correct-horse-staple-9", "Hunter2024x"} {
				if strings.Contains(got, secret) {
					t.Errorf("errors.log holds the secret: %q", got)
				}
			}
			if !strings.Contains(got, "withheld") || strings.Count(got, "\n") != 1 {
				t.Errorf("errors.log = %q, want one line saying a record was withheld", got)
			}
			if fallback.Len() != 0 {
				t.Errorf("the fallback got %q, want nothing", fallback.String())
			}
		})
	}
}

// TestErrorLogWithholdsWhenTheCheckCannotRun: if the project's .env cannot
// be read, the check cannot know its values, so no record is kept.
func TestErrorLogWithholdsWhenTheCheckCannotRun(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any file")
	}
	project := t.TempDir()
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("K=v\n"), 0o000); err != nil {
		t.Fatal(err)
	}
	write(t, NewErrorLog(project, nil, io.Discard), "level=ERROR msg=anything\n")
	got := read(t, filepath.Join(project, filepath.FromSlash(Dir), "errors.log"))
	if strings.Contains(got, "anything") || !strings.Contains(got, "withheld") {
		t.Errorf("errors.log = %q, want only a line saying the record was withheld", got)
	}
}

// TestErrorLogFallsBack: a record that cannot go to errors.log goes to the
// fallback writer, checked the same way, and Write reports the failure.
func TestErrorLogFallsBack(t *testing.T) {
	for name, record := range map[string]string{
		"ordinary": "level=ERROR msg=ordinary\n",
		"a secret": "level=ERROR err=" + token + "\n",
	} {
		t.Run(name, func(t *testing.T) {
			var fallback bytes.Buffer
			_, err := NewErrorLog("", nil, &fallback).Write([]byte(record))
			if err == nil {
				t.Error("Write with no project reported no failure")
			}
			got := fallback.String()
			switch name {
			case "ordinary":
				if got != record {
					t.Errorf("the fallback got %q, want %q", got, record)
				}
			case "a secret":
				if strings.Contains(got, token) || !strings.Contains(got, "withheld") {
					t.Errorf("the fallback got %q, want the record withheld", got)
				}
			}
		})
	}
}
