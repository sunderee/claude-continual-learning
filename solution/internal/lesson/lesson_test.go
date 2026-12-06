package lesson_test

import (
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

	// A 1 MB error is cut to the excerpt's length, at a whole character,
	// and says it was cut.
	huge := "Exit code 2\n" + strings.Repeat("é", 1<<19)
	got := lesson.Excerpt(huge)
	if len(got) > lesson.ExcerptMax || !utf8.ValidString(got) || !strings.HasSuffix(got, "…") || !strings.HasPrefix(got, "Exit code 2 éé") {
		t.Errorf("a 1 MB error gave %d bytes: %q…", len(got), got[:min(len(got), 40)])
	}
}

func TestCommand(t *testing.T) {
	if got := lesson.Command("  npm\ttest \n -- --watch "); got != "npm test -- --watch" {
		t.Errorf("Command = %q", got)
	}
	long := lesson.Command("echo " + strings.Repeat("x", 10_000))
	if len(long) > lesson.CommandMax || !strings.HasSuffix(long, "…") {
		t.Errorf("a long command kept %d bytes", len(long))
	}
}

func TestOnlyProbes(t *testing.T) {
	for cmd, want := range map[string]bool{
		"grep -rn TODO src":              true,
		"ls missing-file":                true,
		"cat .env.example | grep PORT":   true,
		"test -f dist/app.js":            true,
		"cd app && ls":                   true,
		"npm test":                       false,
		"cd app && npm test":             false,
		"make deploy":                    false,
		"git push":                       false,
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
	} {
		if got := lesson.Follows(tc.failed, tc.worked); got != tc.want {
			t.Errorf("Follows(%q, %q) = %v, want %v", tc.failed, tc.worked, got, tc.want)
		}
	}
}

func TestAsk(t *testing.T) {
	got := lesson.Ask([]state.Failure{
		{Command: "npm test", Excerpt: "Exit code 1 Error: this project's tests run only under pnpm.", Then: "pnpm test"},
		{Command: "make deploy", Then: "make release"},
	})
	for _, want := range []string{
		"`npm test`", "`pnpm test`", "only under pnpm", "`make deploy`", "`make release`",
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
	if got := lesson.Ask([]state.Failure{{Command: "echo `date` x", Then: "echo $(date) x"}}); !strings.Contains(got, "``echo `date` x``") {
		t.Errorf("a command with a backtick: %s", got)
	}
}

// FuzzExcerpt: any error gives one line of valid UTF-8 within the
// excerpt's length.
func FuzzExcerpt(f *testing.F) {
	for _, seed := range []string{"Exit code 1\nfailed", "\xff\xfe", strings.Repeat("ab\n", 400), "é" + strings.Repeat("x", 298) + "é"} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in string) {
		got := lesson.Excerpt(in)
		if len(got) > lesson.ExcerptMax || !utf8.ValidString(got) || strings.ContainsAny(got, "\n\r\t") {
			t.Fatalf("Excerpt(%q) = %q", in, got)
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
