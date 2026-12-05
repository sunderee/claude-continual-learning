package scrub

import (
	"encoding/base64"
	"regexp"
	"regexp/syntax"
	"strings"
	"unicode"
	"unicode/utf8"
)

// A format is one known kind of token or credential.
type format struct {
	name string // what it is, as in "a GitHub token"
	// prefixes are what every match starts with, after back. The
	// expression runs only near them, so most text costs a few substring
	// searches.
	prefixes []string
	// back holds the characters that may come before the prefix in a
	// match, as a URL's scheme comes before "://".
	back string
	// re matches the format where it stands as a word of its own. Its
	// first group, if it has one, is the part that tells a real value from
	// a placeholder.
	re *regexp.Regexp
	// loose is re without word boundaries, and ending as soon as it can,
	// for the fields joined with their spaces taken out. There a token runs
	// on into the text after it, which must not make it read as a
	// placeholder, as XXXX after a token would. It is nil for a format that
	// is defined by its spaces or punctuation, such as a credential inside
	// a URL.
	loose *regexp.Regexp
	// valid, if set, is a further test of the first group.
	valid func(body string) bool
	// in holds every byte a match can have: a match ends before any other.
	in *[256]bool
}

func newFormat(name, expr string, squeezable bool, valid func(string) bool, prefixes ...string) format {
	f := format{name: name, prefixes: prefixes, re: regexp.MustCompile(expr), valid: valid, in: bytesOf(expr)}
	if squeezable {
		f.loose = regexp.MustCompile(shortest(strings.ReplaceAll(expr, `\b`, "")))
	}
	return f
}

// shortest returns expr with its last repetition held to its least, so
// that a match ends as soon as it can: [a-z]{20,} at the end becomes
// [a-z]{20}.
func shortest(expr string) string {
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		panic(err)
	}
	tail := re
	for tail.Op == syntax.OpConcat || tail.Op == syntax.OpCapture {
		tail = tail.Sub[len(tail.Sub)-1]
	}
	switch tail.Op {
	case syntax.OpRepeat:
		tail.Max = tail.Min
	case syntax.OpPlus:
		*tail = syntax.Regexp{Op: syntax.OpRepeat, Min: 1, Max: 1, Sub: tail.Sub, Flags: tail.Flags}
	case syntax.OpStar, syntax.OpQuest:
		*tail = syntax.Regexp{Op: syntax.OpEmptyMatch}
	}
	return re.String()
}

// bytesOf returns the bytes that text matched by expr can hold. A byte of
// a multi-byte character counts if expr matches any character past ASCII.
func bytesOf(expr string) *[256]bool {
	re, err := syntax.Parse(expr, syntax.Perl)
	if err != nil {
		panic(err)
	}
	var in [256]bool
	add := func(lo, hi rune) {
		for r := lo; r <= hi && r < utf8.RuneSelf; r++ {
			in[r] = true
		}
		if hi >= utf8.RuneSelf {
			for b := utf8.RuneSelf; b < 256; b++ {
				in[b] = true
			}
		}
	}
	var walk func(*syntax.Regexp)
	walk = func(re *syntax.Regexp) {
		switch re.Op {
		case syntax.OpLiteral:
			for _, r := range re.Rune {
				add(r, r)
				if re.Flags&syntax.FoldCase != 0 {
					add(unicode.SimpleFold(r), unicode.SimpleFold(r))
				}
			}
		case syntax.OpCharClass:
			for i := 0; i+1 < len(re.Rune); i += 2 {
				add(re.Rune[i], re.Rune[i+1])
			}
		case syntax.OpAnyChar, syntax.OpAnyCharNotNL:
			add(0, unicode.MaxRune)
		}
		for _, sub := range re.Sub {
			walk(sub)
		}
	}
	walk(re)
	return &in
}

// formats are the known formats: docs/technical-spec.md, "Secret checks".
// The expressions name only the parts that every token of a kind has, so
// a new length or a few more characters still match.
var formats = []format{
	newFormat("an Anthropic API key", `\bsk-ant-[a-z]+[0-9]*-([A-Za-z0-9_-]{20,})`, true, nil, "sk-ant-"),
	newFormat("an OpenAI API key", `\bsk-(?:proj|svcacct|admin)-([A-Za-z0-9_-]{20,})`, true, nil, "sk-proj-", "sk-svcacct-", "sk-admin-"),
	// The older OpenAI keys have no word after sk-, so they must also mix
	// capitals, small letters and digits, as random text of that length
	// does.
	newFormat("an OpenAI API key", `\bsk-([A-Za-z0-9]{32,})\b`, true, mixed, "sk-"),
	newFormat("a GitHub token", `\b(?:ghp|gho|ghu|ghs|ghr)_([A-Za-z0-9]{36,255})\b`, true, nil, "ghp_", "gho_", "ghu_", "ghs_", "ghr_"),
	newFormat("a GitHub token", `\bgithub_pat_([A-Za-z0-9_]{50,255})\b`, true, nil, "github_pat_"),
	newFormat("an npm token", `\bnpm_([A-Za-z0-9]{36})\b`, true, nil, "npm_"),
	newFormat("an AWS access key", `\b(?:AKIA|ASIA|ABIA|ACCA)([A-Z0-9]{16})\b`, true, nil, "AKIA", "ASIA", "ABIA", "ACCA"),
	newFormat("a Slack token", `\bxox[abposr]-([A-Za-z0-9-]{10,})`, true, nil, "xoxa-", "xoxb-", "xoxp-", "xoxo-", "xoxs-", "xoxr-"),
	newFormat("a Slack token", `\bxapp-[0-9]-([A-Za-z0-9-]{10,})`, true, nil, "xapp-"),
	newFormat("a Slack webhook address", `hooks\.slack\.com/(?:services|workflows|triggers)/([A-Za-z0-9/_+-]{20,})`, true, nil, "hooks.slack.com/"),
	newFormat("a Stripe key", `\b(?:sk|rk)_(?:live|test)_([A-Za-z0-9]{16,})\b`, true, nil, "sk_live_", "sk_test_", "rk_live_", "rk_test_"),
	newFormat("a Stripe webhook secret", `\bwhsec_([A-Za-z0-9+/=]{20,})`, true, nil, "whsec_"),
	newFormat("a Google API key", `\bAIza([A-Za-z0-9_-]{35})`, true, nil, "AIza"),
	newFormat("a GitLab token", `\bglpat-([A-Za-z0-9_-]{20,})`, true, nil, "glpat-"),
	newFormat("a Hugging Face token", `\bhf_([A-Za-z0-9]{30,})\b`, true, nil, "hf_"),
	newFormat("a SendGrid key", `\bSG\.([A-Za-z0-9_-]{20,}\.[A-Za-z0-9_-]{20,})`, true, nil, "SG."),
	newFormat("a JSON Web Token", `\beyJ[A-Za-z0-9_-]{8,}\.eyJ([A-Za-z0-9_-]{8,})\.[A-Za-z0-9_-]*`, true, nil, "eyJ"),
	newFormat("a private key", `-----BEGIN[ A-Z0-9]*PRIVATE KEY[ A-Z]*-----`, false, nil, "-----BEGIN"),
	withBack(newFormat("a credential inside a URL", `\b[A-Za-z][A-Za-z0-9+.-]*://[^\s/:@]*:([^\s/@]+)@`, false, nil, "://"), schemeChars),
	newFormat("a bearer token", `\b[Bb]earer[ \t]+([A-Za-z0-9._~+/-]{20,}=*)`, false, nil, "Bearer", "bearer"),
	newFormat("a basic authorization header", `\bBasic[ \t]+([A-Za-z0-9+/]{8,}={0,2})`, false, basicCredential, "Basic"),
}

// schemeChars are the characters of a URL's scheme.
const schemeChars = "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789+.-"

func withBack(f format, back string) format {
	f.back = back
	return f
}

// maxBack is how far before its prefix a match is looked for.
const maxBack = 256

// findFormat returns the first known format in v.
func findFormat(v view) *SecretError {
	for i := range formats {
		f := &formats[i]
		re := f.re
		if v.squeezed {
			if f.loose == nil {
				continue
			}
			re = f.loose
		}
		if found := f.find(v.text, re); found != nil {
			return found
		}
	}
	return nil
}

// find runs re over the stretches of text that can hold a match: from
// each prefix back over f.back, and on to the first byte no match can
// hold. A byte on either side is kept, for re's word boundaries. Each
// byte is searched about once, however many prefixes there are.
func (f *format) find(text string, re *regexp.Regexp) *SecretError {
	next := make([]int, len(f.prefixes)) // the next start of each prefix, from pos
	for i := range next {
		next[i] = -1
	}
	for pos := 0; pos < len(text); {
		start, plen := -1, 0
		for i, p := range f.prefixes {
			if next[i] != len(text) && next[i] < pos {
				if j := strings.Index(text[pos:], p); j >= 0 {
					next[i] = pos + j
				} else {
					next[i] = len(text)
				}
			}
			if next[i] < len(text) && (start < 0 || next[i] < start) {
				start, plen = next[i], len(p)
			}
		}
		if start < 0 {
			return nil
		}
		from := start
		for from > 0 && start-from < maxBack && strings.IndexByte(f.back, text[from-1]) >= 0 {
			from--
		}
		end := start + plen
		for end < len(text) && f.in[text[end]] {
			end++
		}
		if m := f.match(text[max(0, from-1):min(len(text), end+1)], re); m != nil {
			return m
		}
		pos = max(end, start+1)
	}
	return nil
}

// match returns the format if window holds a match that is no
// placeholder.
func (f *format) match(window string, re *regexp.Regexp) *SecretError {
	for _, m := range re.FindAllStringSubmatch(window, -1) {
		body := m[0]
		if len(m) > 1 {
			body = m[1]
		}
		if placeholder(body) || f.valid != nil && !f.valid(body) {
			continue
		}
		return found(Format, f.name)
	}
	return nil
}

func containsAny(s string, subs []string) bool {
	for _, sub := range subs {
		if strings.Contains(s, sub) {
			return true
		}
	}
	return false
}

// placeholderWords are values that stand for a secret rather than being
// one.
var placeholderWords = map[string]bool{
	"password": true, "passwd": true, "pass": true, "pwd": true, "pw": true, "secret": true,
	"token": true, "key": true, "apikey": true, "changeme": true, "redacted": true, "hidden": true,
	"none": true, "null": true, "nil": true, "empty": true, "undefined": true, "required": true,
	"optional": true, "string": true, "str": true, "bytes": true, "bool": true, "boolean": true,
	"number": true, "int": true, "true": true, "false": true, "example": true, "placeholder": true,
	"todo": true, "tbd": true, "secretstring": true,
}

// placeholder reports whether s, a value or the random part of a token,
// is a stand-in: elided, in angle brackets, a variable, a word such as
// "example", or one character repeated.
func placeholder(s string) bool {
	if s == "" {
		return true
	}
	if strings.ContainsAny(s, "<>") || strings.HasPrefix(s, "$") || strings.HasPrefix(s, "%") ||
		strings.Contains(s, "${") || strings.Contains(s, "{{") || strings.Contains(s, "...") || strings.Contains(s, "\u2026") {
		return true
	}
	lower := strings.ToLower(s)
	if placeholderWords[lower] {
		return true
	}
	for _, w := range []string{"your", "example", "placeholder", "changeme", "redacted", "xxxx", "****"} {
		if strings.Contains(lower, w) {
			return true
		}
	}
	return len(s) >= 6 && distinct(s) < 4
}

// distinct counts the different bytes in s.
func distinct(s string) int {
	var seen [256]bool
	n := 0
	for i := range len(s) {
		if !seen[s[i]] {
			seen[s[i]] = true
			n++
		}
	}
	return n
}

// mixed reports whether s has a capital, a small letter and a digit.
func mixed(s string) bool {
	return strings.ContainsAny(s, "ABCDEFGHIJKLMNOPQRSTUVWXYZ") &&
		strings.ContainsAny(s, "abcdefghijklmnopqrstuvwxyz") &&
		strings.ContainsAny(s, "0123456789")
}

// basicCredential reports whether s is base64 of user:password, as in an
// Authorization: Basic header, and not a word that follows "Basic".
func basicCredential(s string) bool {
	data, err := base64.RawStdEncoding.DecodeString(strings.TrimRight(s, "="))
	return err == nil && readable(data) && strings.Contains(string(data), ":")
}
