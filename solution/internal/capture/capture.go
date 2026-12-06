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
	"a correction of which command to run is a lesson, with applies_to commands and the command it corrects. " +
	"If it is a one-off request or a question, record nothing."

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

// leadCues are the cues that count only where an order starts: at the
// start of a sentence or clause, or after one of leads. "Don't push to
// main" is a rule; "I don't know why" is not.
var leadCues = map[string]bool{"don't": true, "dont": true, "do not": true}

// leads are the words an order may follow, and "," for the start of a
// clause.
var leads = map[string]bool{",": true, "please": true, "we": true, "but": true, "and": true, "so": true,
	"also": true, "just": true, "then": true, "oh": true}

// notCues are phrases with a cue word in them that state nothing to keep.
var notCues = [][]string{{"never", "mind"}, {"as", "always"}}

// phrase is a cue split into words.
type phrase struct {
	words []string
	lead  bool // it counts only where an order starts
}

// phrases holds the cues by their first word.
var phrases = func() map[string][]phrase {
	m := map[string][]phrase{}
	for _, c := range cues {
		w := strings.Fields(c)
		m[w[0]] = append(m[w[0]], phrase{words: w, lead: leadCues[c]})
	}
	return m
}()

// HasCue reports whether prompt has a sentence that states a decision, a
// rule, a preference, a condition or a correction. A sentence that ends
// in a question mark is a question, whatever words it holds. Fenced code
// blocks are skipped. A word is matched whole: "always-on" and
// "nevermind.js" are not "always" and "never".
func HasCue(prompt string) bool {
	fence := "" // the mark of the open fence, ``` or ~~~
	var words []string
	for line := range strings.Lines(prompt) {
		trimmed := strings.TrimSpace(line)
		if mark := trimmed[:min(len(trimmed), 3)]; mark == "```" || mark == "~~~" {
			switch fence {
			case "":
				fence = mark
			case mark:
				fence = ""
			}
			continue
		}
		if fence != "" {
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
	// correction is set when the sentence starts with "No" or "Nope" and
	// a comma, a colon, a semicolon or a dash, as in "No, we use pnpm" and
	// "No - we use pnpm".
	correction bool
}

// clause marks the break between two clauses of s: a "," among its words.
// After a "No" that opens the sentence, the break makes it a correction.
func (s *sentence) clause() {
	if len(s.words) == 1 && (s.words[0] == "no" || s.words[0] == "nope") {
		s.correction = true
	}
	s.words = append(s.words, ",")
}

// next reads the first sentence of line and returns it and the rest of
// the line. A sentence ends at a run of ., ! and ? followed by a space, a
// closing mark or the end of the line, so the dots of .env, ./build.sh
// and v1.2 end nothing. It appends the words to words, and "," for each
// break between clauses.
func next(line string, words []string) (sentence, string) {
	s := sentence{words: words}
	i := 0
	for i < len(line) {
		r, size := utf8.DecodeRuneInString(line[i:])
		switch {
		case isWordRune(r):
			start := i
			i = wordEnd(line, i)
			switch w := normalize(line[start:i]); {
			case w == "":
				// Only quote marks.
			case strings.Trim(w, "-") == "":
				// A dash, or the - of a list item, breaks a clause.
				s.clause()
			default:
				s.words = append(s.words, w)
			}
			continue
		case r == ',' || r == ';' || r == ':' || r == '–' || r == '—':
			s.clause()
		case r == '?' || r == '!' || r == '.':
			end, question := i, false
			for end < len(line) && strings.IndexByte("?!.", line[end]) >= 0 {
				question = question || line[end] == '?'
				end++
			}
			if after, _ := utf8.DecodeRuneInString(line[end:]); end == len(line) || unicode.IsSpace(after) ||
				strings.ContainsRune(")]}\"'`*_”’", after) {
				s.question = question
				return s, line[end:]
			}
			i = end
			continue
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

// normalize returns w in lowercase, with ' for ’, and without the
// apostrophes at either end, which are quote marks: 'always is always.
func normalize(w string) string {
	w = strings.ToLower(w)
	if strings.Contains(w, "’") {
		w = strings.ReplaceAll(w, "’", "'")
	}
	return strings.Trim(w, "'")
}

// hasPhrase reports whether words hold a cue.
func hasPhrase(words []string) bool {
	i := 0
scan:
	for i < len(words) {
		for _, n := range notCues {
			if startsWith(words[i:], n) {
				i += len(n)
				continue scan
			}
		}
		for _, p := range phrases[words[i]] {
			if startsWith(words[i:], p.words) && (!p.lead || i == 0 || leads[words[i-1]]) {
				return true
			}
		}
		i++
	}
	return false
}

func startsWith(words, prefix []string) bool {
	return len(words) >= len(prefix) && slices.Equal(words[:len(prefix)], prefix)
}
