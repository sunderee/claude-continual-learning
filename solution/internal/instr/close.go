package instr

import (
	"strings"
	"unicode"
)

// Words returns what s is about, for comparing two rules: its words in
// lower case, without the words that say little on their own, such as
// "the", "always" or "use", and with the plural and the endings -ed and
// -ing taken off, roughly. A path, a version or a name with dots or
// dashes, such as moment.js or date-fns, is one word.
func Words(s string) map[string]bool {
	s = strings.ToLower(strings.ReplaceAll(s, "’", "'"))
	out := map[string]bool{}
	for _, w := range strings.FieldsFunc(s, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && !strings.ContainsRune(inWord, r)
	}) {
		w = strings.TrimSuffix(strings.Trim(w, inWord), "'s")
		if w == "" || filler[w] {
			continue
		}
		out[stem(w)] = true
	}
	return out
}

// inWord are the characters, besides letters and digits, that a word may
// hold, as in src/api/, moment.js, date-fns, don't or node@20.
const inWord = "./-_'@:"

// filler are the words that say little about what a rule is about.
// Negations are among them: "always push" and "never push" are about the
// same thing, and which one holds is for Claude to judge.
var filler = func() map[string]bool {
	m := map[string]bool{}
	for w := range strings.FieldsSeq(`a an the and or but nor to of in on at by for with without from into onto as than then so
		if when whenever while is are was were be been being am do does did done doing have has had will would shall
		should must can could may might need needs we i you he she they it its our ours us my me your yours their them
		this that these those there here what which who whom whose not no never always don't dont doesn't isn't aren't
		won't can't cannot shouldn't mustn't please just really actually basically also only all any every each some
		now use using used instead rather anymore more less very too remember note sure going forward future time
		one ones like via per let's lets okay ok yes we've we're i've i'm you're it's that's there's`) {
		m[w] = true
	}
	return m
}()

// stem takes the plural and the endings -ed and -ing off w, and a final
// e, roughly, so that "tabs" and "tab", or "validated" and "validate", are
// one word. Only a word of letters alone is changed.
func stem(w string) string {
	for _, r := range w {
		if !unicode.IsLetter(r) {
			return w
		}
	}
	switch {
	case len(w) >= 6 && strings.HasSuffix(w, "ing"):
		w = w[:len(w)-3]
	case len(w) >= 6 && strings.HasSuffix(w, "ed"):
		w = w[:len(w)-2]
	case len(w) >= 5 && strings.HasSuffix(w, "ies"):
		w = w[:len(w)-3] + "y"
	case len(w) >= 4 && strings.HasSuffix(w, "s") && !strings.HasSuffix(w, "ss"):
		w = w[:len(w)-1]
	}
	if len(w) >= 5 && strings.HasSuffix(w, "e") {
		w = w[:len(w)-1]
	}
	return w
}

// Overlap returns how much of what a and b say, as Words gives them, is
// the same: the words they share, over all their words. Two empty sets
// share nothing.
func Overlap(a, b map[string]bool) float64 {
	shared := 0
	for w := range a {
		if b[w] {
			shared++
		}
	}
	all := len(a) + len(b) - shared
	if all == 0 {
		return 0
	}
	return float64(shared) / float64(all)
}

// Close reports whether a and b, as Words gives them, say much the same
// thing, so that one may repeat or contradict the other: they have the
// same words, or share two or more that are at least half of all their
// words. "Use npm for package management" and "Use pnpm for package
// management" are close; "Run the tests with pnpm test" and "Run the
// linter with pnpm lint" are not.
func Close(a, b map[string]bool) bool {
	shared := 0
	for w := range a {
		if b[w] {
			shared++
		}
	}
	all := len(a) + len(b) - shared
	return all > 0 && (shared == all || shared >= 2 && 2*shared >= all)
}
