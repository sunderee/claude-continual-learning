// Package capture decides when Claude is reminded to record a learning:
// it reads a prompt for words that state a decision, a rule, a
// preference, a condition or a correction, and holds the texts of the
// reminders.
package capture

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Nudge is added to the context of a prompt that has cues: one line.
const Nudge = "The person's prompt may state a decision, rule, preference or correction meant to last beyond this task. " +
	"If it does, record it now with the remember tool, in one call, then mention it in one line; " +
	"if it is a one-off request or a question, record nothing."

// Backstop is the reason given at Stop when a prompt had cues and nothing
// was recorded: Claude reads it and goes on once more.
const Backstop = "The person's last prompt looked like it stated a decision, rule, preference or correction meant to last, " +
	"and nothing was recorded. If it did, record it now with the remember tool and say so in one line. " +
	"If it was a one-off request or a question, record nothing and finish without mentioning this check."

// cues are the words and phrases that mark a sentence as a decision, a
// rule, a preference, a condition or a correction, lowercase, with ' for
// every apostrophe.
var cues = []string{
	// Decisions.
	"agree", "agreed", "decide", "decided", "decision", "stick with", "stick to", "go with", "went with",
	// Rules.
	"always", "never", "don't", "dont", "do not", "make sure", "convention", "conventions", "remember",
	"we use", "we only", "no longer", "rather than", "from now on", "going forward", "from here on",
	"in future", "in the future", "next time",
	// Preferences.
	"prefer", "prefers", "preferred", "preference", "instead",
	// Conditions.
	"until",
	// Corrections.
	"actually", "that's wrong", "that is wrong", "that's not right", "that is not right", "that's incorrect",
}

// phrases holds the cues by their first word, each split into words.
var phrases = func() map[string][][]string {
	m := map[string][][]string{}
	for _, c := range cues {
		w := strings.Fields(c)
		m[w[0]] = append(m[w[0]], w)
	}
	return m
}()

// HasCue reports whether prompt has a sentence that states a decision, a
// rule, a preference, a condition or a correction. A sentence that ends
// in a question mark is a question, whatever words it holds. Fenced code
// blocks are skipped. A word is matched whole: "always-on" and
// "nevermind.js" are not "always" and "never".
func HasCue(prompt string) bool {
	fenced := false
	var words []string
	for line := range strings.Lines(prompt) {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			fenced = !fenced
			continue
		}
		if fenced {
			continue
		}
		rest := line
		for rest != "" {
			var s sentence
			s, rest = next(rest, words[:0])
			words = s.words
			if !s.question && (s.correction || hasPhrase(s.words)) {
				return true
			}
		}
	}
	return false
}

// sentence is a sentence of a prompt, read as words.
type sentence struct {
	words []string // lowercase, with ' for every apostrophe
	// question is set when the sentence ends in a question mark.
	question bool
	// correction is set when the sentence starts with "No," or "Nope,".
	correction bool
}

// next reads the first sentence of line, which ends at ., ! or ? when no
// letter or digit follows, or at the end of the line, and returns it and
// the rest of the line. It appends the words to words.
func next(line string, words []string) (sentence, string) {
	s := sentence{words: words}
	i := 0
	for i < len(line) {
		r, size := utf8.DecodeRuneInString(line[i:])
		switch {
		case isWordRune(r):
			start := i
			i = wordEnd(line, i)
			s.words = append(s.words, normalize(line[start:i]))
			continue
		case r == ',' && len(s.words) == 1 && (s.words[0] == "no" || s.words[0] == "nope"):
			s.correction = true
		case r == '?' || r == '!' || r == '.':
			// A run of ?, ! and . ends the sentence; it is a question if
			// a ? is in the run.
			for i < len(line) && strings.IndexByte("?!.", line[i]) >= 0 {
				s.question = s.question || line[i] == '?'
				i++
			}
			return s, line[i:]
		}
		i += size
	}
	return s, ""
}

// wordEnd returns where the word that starts at i in line ends. A word is
// letters, digits, apostrophes, - and _, joined by . or / when a letter or
// digit follows, as in "moment.js" and "src/api".
func wordEnd(line string, i int) int {
	for i < len(line) {
		r, size := utf8.DecodeRuneInString(line[i:])
		if isWordRune(r) {
			i += size
			continue
		}
		if r == '.' || r == '/' {
			if after, _ := utf8.DecodeRuneInString(line[i+size:]); unicode.IsLetter(after) || unicode.IsDigit(after) {
				i += size
				continue
			}
		}
		break
	}
	return i
}

func isWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.IsDigit(r) || r == '\'' || r == '’' || r == '-' || r == '_'
}

// normalize returns w in lowercase, with ' for ’.
func normalize(w string) string {
	w = strings.ToLower(w)
	if strings.Contains(w, "’") {
		w = strings.ReplaceAll(w, "’", "'")
	}
	return w
}

// hasPhrase reports whether words hold a cue.
func hasPhrase(words []string) bool {
	for i, w := range words {
		for _, p := range phrases[w] {
			if len(words)-i >= len(p) && slices.Equal(words[i:i+len(p)], p) {
				return true
			}
		}
	}
	return false
}
