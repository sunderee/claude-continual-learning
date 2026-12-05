package scrub

import (
	"iter"
	"math"
	"strings"
)

// minRandom is the length from which a string that looks random is taken
// for a secret: docs/technical-spec.md, "Secret checks".
const minRandom = 20

// tokenBytes are the bytes tokens are made of: letters, digits and the
// punctuation of base64 and base64url.
var tokenBytes = byteSet("+/=_-")

// base64Bytes are the bytes of base64 and base64url, but for the padding.
var base64Bytes = byteSet("+/_-")

// byteSet returns the ASCII letters and digits and the bytes of extra.
func byteSet(extra string) *[256]bool {
	var set [256]bool
	for c := range 256 {
		set[c] = 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9'
	}
	for i := range len(extra) {
		set[extra[i]] = true
	}
	return &set
}

// runs yields each stretch of s made of the bytes of set that is at least
// minLen long, with the index it starts at.
func runs(s string, set *[256]bool, minLen int) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		for i := 0; i < len(s); {
			if !set[s[i]] {
				i++
				continue
			}
			j := i + 1
			for j < len(s) && set[s[j]] {
				j++
			}
			if j-i >= minLen && !yield(i, s[i:j]) {
				return
			}
			i = j
		}
	}
}

// hashWords, right before a full hash on the same line, say that it is a
// hash and not a key.
var hashWords = map[string]bool{
	"commit": true, "commits": true, "sha": true, "sha1": true, "sha256": true, "sha512": true,
	"hash": true, "revision": true, "rev": true, "checksum": true, "digest": true, "git": true,
	"blob": true, "tree": true,
}

// hashContext is how far before a hash, in bytes, a word for a hash may be.
const hashContext = 32

// findRandom reports whether text holds a string of minRandom characters
// or more that looks random. A full hash with a word for a hash right
// before it passes. A UUID passes without help: its hex and four hyphens
// never reach the entropy randomLooking asks for.
func findRandom(text string) bool {
	for start, run := range runs(text, tokenBytes, minRandom) {
		if len(run) >= 40 {
			run = maskHashes(text, start, run)
		}
		// An = inside a run gives a name a value, as in key=value, rather
		// than ending base64.
		for piece := range strings.FieldsFuncSeq(run, func(r rune) bool { return r == ' ' || r == '=' }) {
			piece = strings.Trim(piece, "+/_-")
			if len(piece) >= minRandom && randomLooking(piece, minRandom) {
				return true
			}
		}
	}
	return false
}

// maskHashes blanks, in run, which starts at start in text, each full
// SHA-1 or SHA-256 in hex that has a word for a hash before it on its
// line. A hash is a word of its own: between the run's ends and the
// punctuation in it.
func maskHashes(text string, start int, run string) string {
	var b []byte
	for i := 0; i < len(run); i++ {
		j := i
		for j < len(run) && isWord(run[j]) {
			j++
		}
		if n := j - i; (n == 40 || n == 64) && allHex(run[i:j]) && hashNamed(text[:start+i]) {
			if b == nil {
				b = []byte(run)
			}
			for k := i; k < j; k++ {
				b[k] = ' '
			}
		}
		i = j
	}
	if b == nil {
		return run
	}
	return string(b)
}

// hashNamed reports whether before, the text before a hash, ends with a
// word for a hash within hashContext bytes on the hash's line.
func hashNamed(before string) bool {
	before = before[max(0, len(before)-hashContext):]
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		before = before[i+1:]
	}
	for w := range strings.FieldsFuncSeq(strings.ToLower(before), func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '0' || r > '9')
	}) {
		if hashWords[w] {
			return true
		}
	}
	return false
}

// isWord reports whether c is a word character, as \b in an expression
// counts them.
func isWord(c byte) bool {
	return 'a' <= c && c <= 'z' || 'A' <= c && c <= 'Z' || '0' <= c && c <= '9' || c == '_'
}

// randomLooking reports whether s, a run of token characters at least
// minLen long, looks random rather than made of words. The rules were set
// by measuring random strings against the names and paths of the Go
// standard library: docs/technical-spec.md, "Secret checks".
//
// Hex is judged on its own, since a hash has no words in it. Anything else
// must have high entropy for its length and alphabet, and either break
// into short pieces where an identifier breaks into words, or, written in
// one case, have digits in several places and few vowels.
func randomLooking(s string, minLen int) bool {
	if len(s) < minLen {
		return false
	}
	letters, upper, lower, digits := 0, 0, 0, 0
	for i := range len(s) {
		switch c := s[i]; {
		case 'A' <= c && c <= 'Z':
			letters++
			upper++
		case 'a' <= c && c <= 'z':
			letters++
			lower++
		case '0' <= c && c <= '9':
			digits++
		}
	}
	if allHex(s) {
		return digits > 0 && letters > 0 && normEntropy(s, 16) >= 0.7
	}
	if normEntropy(s, alphabetOf(s)) < 0.8 {
		return false
	}
	if meanSegment(s) < 2.8 {
		return true
	}
	return (upper == 0 || lower == 0) && digitGroups(s) >= 2 && vowelShare(s) < 0.35
}

// alphabetOf is the size of the alphabet s looks drawn from: 36 for
// digits and letters of one case, 62 for both cases, 64 with punctuation.
func alphabetOf(s string) int {
	upper, lower := false, false
	for i := range len(s) {
		switch c := s[i]; {
		case 'A' <= c && c <= 'Z':
			upper = true
		case 'a' <= c && c <= 'z':
			lower = true
		case c < '0' || c > '9':
			return 64
		}
	}
	if upper && lower {
		return 62
	}
	return 36
}

func allHex(s string) bool {
	for i := range len(s) {
		if !isHex(s[i]) {
			return false
		}
	}
	return true
}

// normEntropy is the Shannon entropy of s, in bits per byte, divided by
// the most a string of its length from an alphabet of that size can have.
func normEntropy(s string, alphabet int) float64 {
	var counts [256]int
	for i := range len(s) {
		counts[s[i]]++
	}
	h := 0.0
	for _, c := range counts {
		if c > 0 {
			p := float64(c) / float64(len(s))
			h -= p * math.Log2(p)
		}
	}
	return h / math.Log2(float64(min(len(s), alphabet)))
}

// class sorts a byte: digit, capital, small letter, or anything else.
func class(c byte) int {
	switch {
	case '0' <= c && c <= '9':
		return 0
	case 'A' <= c && c <= 'Z':
		return 1
	case 'a' <= c && c <= 'z':
		return 2
	}
	return 3
}

// meanSegment splits s the way an identifier is read, into words, and
// returns their mean length: at a small letter followed by a capital, at
// the last capital of an acronym followed by a small letter, between
// letters and digits, and at punctuation. PersistentVolumeClaim gives
// words of 7 letters on average; random text, pieces of one or two.
func meanSegment(s string) float64 {
	segments, chars := 0, 0
	start := 0
	cut := func(i int) {
		if i > start {
			segments++
			chars += i - start
		}
		start = i
	}
	for i := 1; i < len(s); i++ {
		a, b := class(s[i-1]), class(s[i])
		switch {
		case a == 3:
			start = i
		case b == 3:
			cut(i)
		case a == 2 && b == 1:
			cut(i)
		case a == 1 && b == 2 && i-1 > start && class(s[i-2]) == 1:
			cut(i - 1)
		case (a == 0) != (b == 0):
			cut(i)
		}
	}
	if class(s[len(s)-1]) != 3 {
		cut(len(s))
	}
	if segments == 0 {
		return math.Inf(1)
	}
	return float64(chars) / float64(segments)
}

// digitGroups counts the runs of digits in s.
func digitGroups(s string) int {
	n, in := 0, false
	for i := range len(s) {
		d := '0' <= s[i] && s[i] <= '9'
		if d && !in {
			n++
		}
		in = d
	}
	return n
}

// vowelShare is the share of the letters of s that are vowels: about 0.4
// in English words, about 0.2 in random letters.
func vowelShare(s string) float64 {
	letters, vowels := 0, 0
	for i := range len(s) {
		c := s[i] | 0x20
		if 'a' <= c && c <= 'z' {
			letters++
			if strings.IndexByte("aeiou", c) >= 0 {
				vowels++
			}
		}
	}
	if letters == 0 {
		return 0
	}
	return float64(vowels) / float64(letters)
}
