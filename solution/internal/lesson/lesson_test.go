package lesson_test

import (
	"slices"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/sunderee/claude-continual-learning/solution/internal/lesson"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
)

func TestExcerpt(t *testing.T) {
	for _, tc := range []struct {
		name, in, want string
	}{
		{"an exit code and a message", "Exit code 1\nError: this project's tests run only under pnpm.\n", "Exit code 1 Error: this project's tests run only under pnpm."},
		{"runs of white space", "  a\t\tb\r\n\nc  ", "a b c"},
		{"nothing", "", ""},
		{"bytes that are not UTF-8", "bad \xff byte", "bad \uFFFD byte"},
	} {
		if got := lesson.Excerpt(tc.in); got != tc.want {
			t.Errorf("%s: Excerpt(%q) = %q, want %q", tc.name, tc.in, got, tc.want)
		}
	}

	// A 1 MB error is cut to the excerpt's length, before the word that
	// crosses it, and says it was cut.
	huge := "Exit code 2\n" + strings.Repeat("Error: é not found. ", 1<<20/20)
	got := lesson.Excerpt(huge)
	whole := strings.Join(strings.Fields(huge), " ")
	if kept, cut := strings.CutSuffix(got, " …"); len(got) > lesson.ExcerptMax || len(got) < lesson.ExcerptMax-30 || !utf8.ValidString(got) ||
		!cut || !strings.HasPrefix(whole, kept+" ") || !strings.HasPrefix(got, "Exit code 2 Error: é not found.") {
		t.Errorf("a 1 MB error gave %d bytes: %q", len(got), got)
	}
	// No part of a word is kept: a token that crosses the cut goes whole,
	// so no start of a secret is kept where the check cannot see it.
	token := "gh" + "p_" + "Zq8vLmN3pX2wRt5yKb7cQe4sWd6fHj9gTu0i"
	got = lesson.Excerpt("Exit code 1\n" + strings.Repeat("output ", 40) + "token " + token)
	if strings.Contains(got, "gh"+"p_") || !strings.HasSuffix(got, " …") {
		t.Errorf("a token across the cut gave %q", got)
	}
	// One word longer than the excerpt leaves nothing.
	if got := lesson.Excerpt(strings.Repeat("é", 1<<10)); got != "" {
		t.Errorf("one long word gave %q", got)
	}
}

func TestCommand(t *testing.T) {
	if got := lesson.Command("  npm\ttest \n -- --watch "); got != "npm test -- --watch" {
		t.Errorf("Command = %q", got)
	}
	long := lesson.Command("echo " + strings.Repeat("x", 10_000))
	if long != "echo …" {
		t.Errorf("a long command is kept as %q", long)
	}
}

func TestExited(t *testing.T) {
	for errText, want := range map[string]bool{
		"Exit code 1\nError: this project's tests run only under pnpm.": true,
		"Exit code 127\nsh: pnpm: command not found":                    true,
		"Command timed out after 2m 0.0s":                               false,
		"Permission to use Bash with command git push has been denied.": false,
		"Interrupted by user":                                           false,
		"":                                                              false,
	} {
		if got := lesson.Exited(errText); got != want {
			t.Errorf("Exited(%q) = %v, want %v", errText, got, want)
		}
	}
}

func TestOnlyProbes(t *testing.T) {
	for cmd, want := range map[string]bool{
		"grep -rn TODO src":              true,
		"ls missing-file":                true,
		"cat .env.example | grep PORT":   true,
		"test -f dist/app.js":            true,
		"cd app && ls":                   true,
		"git status":                     true,
		"git -C app log -1":              true,
		"git --no-pager diff":            true,
		"cd app && git diff --stat":      true,
		"git push":                       false,
		"git commit -m wip":              false,
		"$GIT status":                    false,
		"$BIN/cat notes.txt":             false,
		"npm test":                       false,
		"cd app && npm test":             false,
		"make deploy":                    false,
		"":                               false,
		"curl https://rates.example.com": false,
	} {
		if got := lesson.OnlyProbes(cmd); got != want {
			t.Errorf("OnlyProbes(%q) = %v, want %v", cmd, got, want)
		}
	}
}

func TestFollows(t *testing.T) {
	for _, tc := range []struct {
		failed, worked string
		want           bool
	}{
		{"npm test", "pnpm test", true},
		{"npm install", "pnpm install --frozen-lockfile", true},
		{"make deploy", "make release", true},
		{"cd app && npm test", "cd app && pnpm test", true},
		{"python manage.py test", "uv run python manage.py test", true},
		{"/usr/local/bin/npm test", "npm run test:unit", true},
		// The same command again is a retry: the failure passed by itself.
		{"npm test", "npm test", false},
		{"npm  test", "npm test", false},
		// A command with no word in common is about something else.
		{"npm test", "git status", false},
		{"npm test", "", false},
		// A command that only reads is a look around, not what worked.
		{"npm test", "cat package.json | grep test", false},
		{"git push", "git log -1", false},
		// Looking around and options are no words in common.
		{"cd app && npm test", "cd app && git status", false},
		{"cd app && npm test", "cd app && make build", false},
		{"npm test --watch", "jest --watch", false},
		{"git push", "git pull --rebase", true},
	} {
		if got := lesson.Follows(tc.failed, tc.worked); got != tc.want {
			t.Errorf("Follows(%q, %q) = %v, want %v", tc.failed, tc.worked, got, tc.want)
		}
	}
}

func TestWorked(t *testing.T) {
	var then []string
	for _, cmd := range []string{"npm install", "pnpm test", "npm install", "pnpm test -- --ci", "npm run build"} {
		then = lesson.Worked(then, cmd)
	}
	// npm install worked again, so it moved last, and pnpm test went.
	if want := []string{"npm install", "pnpm test -- --ci", "npm run build"}; !slices.Equal(then, want) {
		t.Errorf("Worked kept %q, want %q", then, want)
	}
	// A command that worked again is kept once.
	if got := lesson.Worked([]string{"a", "b"}, "a"); !slices.Equal(got, []string{"b", "a"}) {
		t.Errorf("Worked kept %q, want b and a", got)
	}
	// It does not change the slice it is given.
	given := []string{"a", "b", "c"}
	lesson.Worked(given[:2], "a")
	if !slices.Equal(given, []string{"a", "b", "c"}) {
		t.Errorf("Worked changed its argument to %q", given)
	}
}

func TestScopes(t *testing.T) {
	for cmd, want := range map[string][]string{
		"npm test":                            {"npm test"},
		"cd app && npm test":                  {"npm test"},
		"/usr/local/bin/npm test -- --ci":     {"npm test -- --ci"},
		"FOO=1 make deploy":                   {"make deploy"},
		"npm ci && npm test | tee test.log":   {"npm ci", "npm test", "tee test.log"},
		"npm test && npm test":                {"npm test"},
		"npm run $TASK":                       {"npm run"},
		"$NPM test":                           nil,
		"git commit -m \"two words\" --quiet": {"git commit -m"},
		"cd app && git status":                nil,
	} {
		if got := lesson.Scopes(cmd); !slices.Equal(got, want) {
			t.Errorf("Scopes(%q) = %q, want %q", cmd, got, want)
		}
	}
}

func TestAsk(t *testing.T) {
	got := lesson.Ask([]state.Failure{
		{Command: "cd app && npm test", Excerpt: "Exit code 1 Error: this project's tests run only under pnpm.", Then: []string{"npm install", "pnpm test"}},
		{Command: "make deploy", Then: []string{"make release"}},
	})
	for _, want := range []string{
		"`cd app && npm test`", "Then `npm install`, then `pnpm test` worked.", "only under pnpm",
		"applies to commands `npm test`.", "`make deploy`", "Then `make release` worked.", "applies to commands `make deploy`.",
		"remember", "kind lesson", "applies_to commands", "the one to use instead", "network timeout", "record nothing",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("the ask lacks %q:\n%s", want, got)
		}
	}
	if lesson.Ask(nil) != "" {
		t.Error("no failures gave an ask")
	}
	// A backtick in a command cannot end its code span early.
	if got := lesson.Ask([]state.Failure{{Command: "echo `date` x", Then: []string{"echo $(date) x"}}}); !strings.Contains(got, "``echo `date` x``") {
		t.Errorf("a command with a backtick: %s", got)
	}
}

// FuzzExcerpt: any error gives one line of valid UTF-8 within the
// excerpt's length, made of whole words of the error.
func FuzzExcerpt(f *testing.F) {
	for _, seed := range []string{"Exit code 1\nfailed", "\xff\xfe", strings.Repeat("ab\n", 400), "é" + strings.Repeat("x", 298) + "é"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got := lesson.Excerpt(in)
		if len(got) > lesson.ExcerptMax || !utf8.ValidString(got) || strings.ContainsAny(got, "\n\r\t") {
			t.Fatalf("Excerpt(%q) = %q", in, got)
		}
		whole := strings.Join(strings.Fields(strings.ToValidUTF8(in, "\uFFFD")), " ")
		if kept, cut := strings.CutSuffix(got, " …"); got != whole && got != "" && (!cut || !strings.HasPrefix(whole, kept+" ")) {
			t.Fatalf("Excerpt(%q) = %q, which is not whole words of it", in, got)
		}
		cmd := lesson.Command(in)
		if len(cmd) > lesson.CommandMax || !utf8.ValidString(cmd) || strings.ContainsAny(cmd, "\n\r\t") {
			t.Fatalf("Command(%q) = %q", in, cmd)
		}
		if lesson.Follows(in, in) {
			t.Fatalf("Follows(%q, itself)", in)
		}
	})
}
