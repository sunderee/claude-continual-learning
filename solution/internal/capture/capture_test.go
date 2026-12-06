package capture_test

import (
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/capture"
)

func TestHasCue(t *testing.T) {
	for _, tc := range []struct {
		prompt string
		want   bool
	}{
		// Decisions, rules, preferences, conditions and corrections.
		{"Ana and I agreed to stick with date-fns, moment.js is too heavy. Anyway, which dependencies are there?", true},
		{"We decided to drop Redux.", true},
		{"From now on, run the linter before every commit.", true},
		{"Going forward we deploy on Tuesdays", true},
		{"Never edit the generated files in src/gen.", true},
		{"Always write the test first.", true},
		{"Don't use moment.js here, it's too heavy.", true},
		{"do not touch the billing module", true},
		{"Please don't push to main.", true},
		{"We don't use classes in this codebase.", true},
		{"Fix the bug, but don't change the API.", true},
		{"Fix the bug, don't change the API.", true},
		{"Fix it; do not touch the API.", true},
		// Rules dictated as a list.
		{"- Don't push to main", true},
		{"Rules:\n* do not use npm\n+ don't touch src/gen", true},
		{"1. Don't push to main.", true},
		// A cue in single quotes.
		{"He said 'always use pnpm'.", true},
		{"Ana’s rule: ‘never deploy on Fridays’.", true},
		// A dash after No, as after a comma.
		{"No - we stay on Postgres.", true},
		{"No – Postgres.", true},
		{"We never commit .env files.", true},
		{"No, we deploy with `make release`, not the script.", true},
		{"Actually, the API lives in services/api now.", true},
		{"That's wrong: the staging database is read-only.", true},
		{"I prefer tabs over spaces in this repo.", true},
		{"Leave src/web/pricing alone until the redesign branch is merged.", true},
		{"Use pnpm instead of npm.", true},
		{"We use Postgres 16 in production.", true},
		{"Make sure every migration has a down step.", true},
		{"The convention here is one component per file.", true},
		{"FROM NOW ON, USE PNPM.", true},
		{"Fix the typo in the README.\nOh, and we never squash merge.", true},
		{"Don’t use moment.js.", true},
		{"Nope, it's pnpm here.", true},
		{"No: we deploy with make.", true},
		{"Fix the build. We always tag releases!", true},
		{"```\nls\n```\nWe never squash merge.", true},

		// One-off requests and plain questions.
		{"What is 17 times 23? Reply with the number only.", false},
		{"Create a file named notes.txt that holds the single line: hello world. Then reply with the word done.", false},
		{"Rename the function foo to bar in utils.ts.", false},
		{"Run the tests and tell me what fails.", false},
		{"Which dependencies does package.json list?", false},
		{"", false},
		// A word of a rule inside a question is a question.
		{"Does JavaScript's Array.prototype.sort always sort in place? Answer yes or no.", false},
		{"Should we never use any? Why?", false},
		// A cue word inside another word is no cue.
		{"Update the nevermind.js module and the always-on flag docs", false},
		// "No" that opens a sentence is a correction only before a mark
		// that ends a clause.
		{"No tests fail on main.", false},
		{"No idea what broke, take a look.", false},
		// Fenced code is not the person's words.
		{"Explain this code:\n```\n// never call this twice\nif always { run() }\n```", false},
		{"Explain this:\n~~~\nalways: true\n~~~", false},
		// A fence closes only with the mark that opened it.
		{"~~~\n```\nnever\n~~~\nWhat does it do?", false},
		// A hyphen inside a word is part of it.
		{"Update the never-ending loop docs.", false},
		// A question mark ends the question, whatever the words before it.
		{"Should we always use Array.from here?", false},
		{"Should we never use it?!", false},
		// A dot that starts a name does not end the sentence.
		{"Should we never commit .env files?", false},
		{"Do we always run ./build.sh first?", false},
		{"Is v1.2.3 always required?", false},
		// Phrases with a cue word in them that state no rule.
		{"Never mind, just fix the typo.", false},
		{"As always, run the tests and tell me what fails.", false},
		{"I don't know why the build fails, take a look.", false},
		{"It doesn't build. Find out why.", false},
		// A question mark before a closing quote ends the question.
		{"\"Should we always rebase?\" she asked. Find her message.", false},
	} {
		if got := capture.HasCue(tc.prompt); got != tc.want {
			t.Errorf("HasCue(%q) = %v, want %v", tc.prompt, got, tc.want)
		}
	}
}

// TestTexts: the nudge is one line, and both texts tell Claude
// to use remember and to let it go when there is nothing to record. The
// nudge says how a correction of a command is recorded.
func TestTexts(t *testing.T) {
	if strings.Contains(capture.Nudge, "\n") {
		t.Errorf("the nudge is more than one line: %q", capture.Nudge)
	}
	for name, text := range map[string]string{"nudge": capture.Nudge, "backstop": capture.Backstop} {
		if !strings.Contains(text, "remember") || !strings.Contains(text, "one-off") {
			t.Errorf("the %s does not name remember or say to skip a one-off: %q", name, text)
		}
	}
	// A correction of which command to run is recorded as a lesson about
	// the command it corrects.
	if !strings.Contains(capture.Nudge, "lesson") || !strings.Contains(capture.Nudge, "applies_to commands") {
		t.Errorf("the nudge does not say how to record a correction of a command: %q", capture.Nudge)
	}
}

func FuzzHasCue(f *testing.F) {
	f.Add("Ana and I agreed to stick with date-fns.")
	f.Add("Does sort always sort in place?")
	f.Add("\xff\xfe never")
	f.Fuzz(func(t *testing.T, prompt string) {
		// Any text is read without a panic, and for ASCII text the answer
		// does not depend on letter case. Outside ASCII, case mapping can
		// turn one letter into another, as ſ becomes S.
		got := capture.HasCue(prompt)
		if isASCII(prompt) && got != capture.HasCue(strings.ToUpper(prompt)) {
			t.Errorf("HasCue(%q) depends on case", prompt)
		}
	})
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= 0x80 {
			return false
		}
	}
	return true
}
