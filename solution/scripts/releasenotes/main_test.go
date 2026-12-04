package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// closed is what gh issue list --state closed --json
// number,title,milestone,closedAt,stateReason prints, in its own order:
// newest first.
const closed = `[
{"closedAt":"2026-12-20T10:00:00Z","milestone":{"number":2,"title":"M1 Ledger and secrets","description":"","dueOn":null},"number":13,"stateReason":"COMPLETED","title":"Ledger format: parser and canonical renderer for LEARNINGS.md"},
{"closedAt":"2026-12-19T10:00:00Z","milestone":null,"number":70,"stateReason":"COMPLETED","title":"Fix a typo in the README"},
{"closedAt":"2026-12-18T10:00:00Z","milestone":{"number":1,"title":"M0 Foundations","description":"x","dueOn":null},"number":12,"stateReason":"COMPLETED","title":"Spike: install from the marketplace end to end"},
{"closedAt":"2026-12-17T11:00:00Z","milestone":null,"number":71,"stateReason":"DUPLICATE","title":"Same as the typo"},
{"closedAt":"2026-12-17T10:00:00Z","milestone":{"number":1,"title":"M0 Foundations","description":"x","dueOn":null},"number":66,"stateReason":"NOT_PLANNED","title":"Ship a Windows build"},
{"closedAt":"2026-12-05T10:00:00Z","milestone":{"number":1,"title":"M0 Foundations","description":"x","dueOn":null},"number":10,"stateReason":"COMPLETED","title":"Launcher: fetch the binary from GitHub Releases"},
{"closedAt":"2026-12-04T10:00:00Z","milestone":{"number":1,"title":"M0 Foundations","description":"x","dueOn":null},"number":1,"stateReason":"COMPLETED","title":"Repository layout"}
]`

func runNotes(t *testing.T, input string, args ...string) (stdout, stderr string, code int) {
	t.Helper()
	var out, errOut bytes.Buffer
	code = run(args, strings.NewReader(input), &out, &errOut)
	return out.String(), errOut.String(), code
}

func TestFirstRelease(t *testing.T) {
	got, stderr, code := runNotes(t, closed, "-version", "0.1.0")
	if code != 0 || stderr != "" {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	want := `Claude Continual Learning 0.1.0.

To check a file you downloaded, run ` + "`grep <its name> checksums.txt | sha256sum -c -`" + ` in the folder that holds both. Older macOS has ` + "`shasum -a 256 -c -`" + ` instead of ` + "`sha256sum -c -`" + `.

## M0 Foundations

- Repository layout (#1)
- Launcher: fetch the binary from GitHub Releases (#10)
- Spike: install from the marketplace end to end (#12)

## M1 Ledger and secrets

- Ledger format: parser and canonical renderer for LEARNINGS.md (#13)

## Other

- Fix a typo in the README (#70)
`
	if got != want {
		t.Errorf("notes:\n%s\nwant:\n%s", got, want)
	}
}

// TestLaterRelease: only issues closed after the previous release count.
func TestLaterRelease(t *testing.T) {
	got, _, code := runNotes(t, closed, "-version", "0.2.0", "-since", "2026-12-18T10:00:00Z")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{"Claude Continual Learning 0.2.0.", "(#13)", "(#70)"} {
		if !strings.Contains(got, want) {
			t.Errorf("notes do not contain %q:\n%s", want, got)
		}
	}
	for _, old := range []string{"(#12)", "(#10)", "(#1)", "M0 Foundations"} {
		if strings.Contains(got, old) {
			t.Errorf("notes contain %q, closed before the previous release:\n%s", old, got)
		}
	}
}

func TestNothingClosed(t *testing.T) {
	got, _, code := runNotes(t, closed, "-version", "0.2.1", "-since", "2026-12-20T10:00:00Z")
	if code != 0 || !strings.HasSuffix(got, "\nNo issues were closed since the previous release.\n") || strings.Contains(got, "##") {
		t.Errorf("exit %d, notes:\n%s", code, got)
	}
	got, _, code = runNotes(t, "[]", "-version", "0.1.0")
	if code != 0 || !strings.HasSuffix(got, "\nNo issues were closed.\n") {
		t.Errorf("exit %d, notes:\n%s", code, got)
	}
}

func TestNotesRefuse(t *testing.T) {
	tests := []struct {
		name, input string
		args        []string
	}{
		{"no version", closed, nil},
		{"a version with a v", closed, []string{"-version", "v0.1.0"}},
		{"a version that is not one", closed, []string{"-version", "0.1"}},
		{"a since that is not a time", closed, []string{"-version", "0.1.0", "-since", "yesterday"}},
		{"input that is not JSON", "not json", []string{"-version", "0.1.0"}},
		{"input that is not a list", `{"number":1}`, []string{"-version", "0.1.0"}},
		{"an issue with no number", `[{"title":"x","closedAt":"2026-12-04T10:00:00Z"}]`, []string{"-version", "0.1.0"}},
		{"an issue with no time it closed", `[{"number":1,"title":"x"}]`, []string{"-version", "0.1.0"}},
		{"a title over two lines", `[{"number":1,"title":"x\ny","closedAt":"2026-12-04T10:00:00Z"}]`, []string{"-version", "0.1.0"}},
		{"an empty title", `[{"number":1,"title":" ","closedAt":"2026-12-04T10:00:00Z"}]`, []string{"-version", "0.1.0"}},
		{"a milestone title over two lines", `[{"number":1,"title":"x","closedAt":"2026-12-04T10:00:00Z","milestone":{"number":1,"title":"M0\r\n## Injected"}}]`, []string{"-version", "0.1.0"}},
		{"an unknown flag", closed, []string{"-version", "0.1.0", "-draft"}},
		{"an argument left over", closed, []string{"-version", "0.1.0", "extra"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, stderr, code := runNotes(t, tt.input, tt.args...)
			if code == 0 || out != "" || stderr == "" {
				t.Errorf("exit %d, stdout %q, stderr %q; want a failure, nothing on stdout and a reason", code, out, stderr)
			}
		})
	}
}

// TestCheckCommandRuns: the commands the notes give for checking a download
// work, with each of sha256sum and shasum the machine has. They pass the
// file whose checksum is listed and fail a changed one. macOS has its own
// sha256sum, which reads the list from a pipe only when given "-".
func TestCheckCommandRuns(t *testing.T) {
	notes, _, code := runNotes(t, "[]", "-version", "0.1.0")
	if code != 0 {
		t.Fatalf("exit %d", code)
	}
	// The notes name the whole command, then what older macOS has instead
	// of its last part.
	spans := regexp.MustCompile("`([^`]*)`").FindAllStringSubmatch(notes, -1)
	if len(spans) != 3 || !strings.HasSuffix(spans[0][1], spans[2][1]) {
		t.Fatalf("want a command, what older macOS has and what that replaces, in backticks; got %q", spans)
	}
	whole, instead, replaced := spans[0][1], spans[1][1], spans[2][1]
	commands := []struct{ tool, command string }{
		{"sha256sum", whole},
		{"shasum", strings.TrimSuffix(whole, replaced) + instead},
	}

	const name = "continual-learning_linux_amd64"
	binary := []byte("a release binary\n")
	sum := sha256.Sum256(binary)
	dir := t.TempDir()
	write := func(name string, data []byte) {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("checksums.txt", []byte(strings.Repeat("0", 64)+"  continual-learning_darwin_arm64\n"+hex.EncodeToString(sum[:])+"  "+name+"\n"))

	for _, c := range commands {
		t.Run(c.tool, func(t *testing.T) {
			if _, err := exec.LookPath(c.tool); err != nil {
				// A skip does not show in CI's output, so on Linux CI,
				// where both tools are installed, a missing one fails.
				if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
					t.Fatalf("%s is not installed on this CI runner, which must run every case", c.tool)
				}
				t.Skipf("%s is not installed here", c.tool)
			}
			command := strings.ReplaceAll(c.command, "<its name>", name)
			check := func() ([]byte, error) {
				cmd := exec.CommandContext(t.Context(), "sh", "-c", command) //nolint:gosec // The command is the one the notes print.
				cmd.Dir = dir
				return cmd.CombinedOutput()
			}
			write(name, binary)
			if out, err := check(); err != nil {
				t.Errorf("%s on the released file: %v\n%s", command, err, out)
			}
			write(name, append(binary, 'x'))
			if out, err := check(); err == nil {
				t.Errorf("%s passed a changed file:\n%s", command, out)
			}
		})
	}
}

// FuzzNotes: whatever the input, the program writes notes and nothing on
// stderr, or a reason and nothing on stdout, and every line of the notes
// that lists an issue is one line.
func FuzzNotes(f *testing.F) {
	f.Add([]byte(closed), "")
	f.Add([]byte(closed), "2026-12-18T10:00:00Z")
	f.Add([]byte(`[{"number":1,"title":"x","closedAt":"2026-12-04T10:00:00Z","milestone":{"number":1,"title":"M0"}}]`), "")
	f.Fuzz(func(t *testing.T, input []byte, since string) {
		out, stderr, code := runNotes(t, string(input), "-version", "1.2.3", "-since", since)
		if code == 0 {
			if stderr != "" || !strings.HasPrefix(out, "Claude Continual Learning 1.2.3.\n") || !strings.HasSuffix(out, "\n") {
				t.Fatalf("exit 0, stdout %q, stderr %q", out, stderr)
			}
			for line := range strings.Lines(out) {
				if strings.ContainsRune(strings.TrimSuffix(line, "\n"), '\r') {
					t.Fatalf("a line holds a carriage return: %q", line)
				}
			}
			return
		}
		if out != "" || stderr == "" {
			t.Fatalf("exit %d, stdout %q, stderr %q", code, out, stderr)
		}
	})
}
