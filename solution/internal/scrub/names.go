package scrub

import (
	"net/url"
	"regexp"
	"strings"
	"unicode"
)

// strength is how sure a name is to hold a secret.
type strength int

const (
	notSecret strength = iota
	// weak names, such as cache_key, often hold no secret, so their value
	// counts only when it looks random.
	weak
	// strong names, such as password or api_key, hold secrets, so any
	// value that is not a placeholder counts.
	strong
)

// strongParts are the words of a name that make it a strong one.
var strongParts = map[string]bool{
	"password": true, "passwd": true, "passphrase": true, "pwd": true, "pass": true,
	"secret": true, "secrets": true, "token": true, "tokens": true,
	"credential": true, "credentials": true, "apikey": true, "privatekey": true, "accesskey": true,
}

// keyQualifiers make "key" after them a strong word, as in api_key.
var keyQualifiers = map[string]bool{
	"api": true, "access": true, "private": true, "secret": true, "signing": true, "encryption": true,
	"session": true, "master": true, "auth": true, "license": true, "deploy": true, "ssh": true, "client": true,
}

// notValueParts end names that hold something about a secret, not the
// secret: TOKEN_URL, PASSWORD_FILE, API_KEY_ID.
var notValueParts = map[string]bool{
	"url": true, "uri": true, "host": true, "hostname": true, "port": true, "path": true, "file": true,
	"dir": true, "id": true, "name": true, "type": true, "region": true, "endpoint": true, "length": true,
	"size": true, "count": true, "ttl": true, "expiry": true, "expires": true, "expiration": true,
	"header": true, "field": true, "env": true, "mode": true, "enabled": true, "algorithm": true,
	"method": true, "user": true, "username": true, "prefix": true, "format": true, "kind": true,
	"version": true, "timeout": true, "policy": true, "rotation": true, "store": true, "sock": true,
}

// strengthOf says how sure the name, such as DB_PASSWORD, apiKey or
// x-api-key, is to hold a secret.
func strengthOf(name string) strength {
	if name == "PWD" || name == "OLDPWD" {
		return notSecret // the shell's working folder
	}
	parts := nameParts(name)
	if len(parts) == 0 || notValueParts[parts[len(parts)-1]] {
		return notSecret
	}
	s := notSecret
	for i, p := range parts {
		switch {
		case strongParts[p]:
			return strong
		case p == "key" && i > 0 && keyQualifiers[parts[i-1]]:
			return strong
		case p == "key":
			s = weak
		}
	}
	return s
}

// nameParts splits a name into lowercase words at punctuation and at
// changes of case: "x-api-key", "API_KEY" and "apiKey" all give api, key.
func nameParts(name string) []string {
	var parts []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			parts = append(parts, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		switch {
		case !unicode.IsLetter(r) && !unicode.IsDigit(r):
			flush()
			continue
		case unicode.IsUpper(r) && i > 0 && unicode.IsLower(runes[i-1]):
			flush()
		case unicode.IsUpper(r) && i > 0 && unicode.IsUpper(runes[i-1]) && i+1 < len(runes) && unicode.IsLower(runes[i+1]):
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	return parts
}

// nameBytes are the bytes of a name: letters, digits and _ . -
var nameBytes = byteSet("_.-")

// nameWords are what a secret-looking name holds, to skip most names
// quickly.
var nameWords = []string{"pass", "pwd", "secret", "token", "key", "credential"}

// findName reports whether text gives a secret-looking name a value that
// looks real.
func findName(text string) bool {
	for start, name := range runs(text, nameBytes, 3) {
		if !containsAny(strings.ToLower(name), nameWords) {
			continue
		}
		value, prose, ok := assigned(text[start+len(name):])
		if !ok {
			continue
		}
		// "API key is ..." names the key in two words.
		if before := lastWord(text[:start]); before != "" && strengthOf(before+"_"+name) > strengthOf(name) {
			name = before + "_" + name
		}
		switch strengthOf(name) {
		case strong:
			if realValue(value, prose) {
				return true
			}
		case weak:
			if v := trimValue(value); uuid.MatchString(v) || randomLooking(v, 16) {
				return true
			}
		}
	}
	return false
}

// assigned reads, from the start of rest, which follows a name, how the
// name is given a value: =, :, :=, => or, in prose, is, was or are, with
// quotes and spaces around. It returns the value, up to a space, quote,
// comma or semicolon, and whether it was given in prose.
func assigned(rest string) (value string, prose bool, ok bool) {
	i := 0
	if i < len(rest) && isQuote(rest[i]) {
		i++
	}
	j := skipBlanks(rest, i)
	switch {
	case strings.HasPrefix(rest[j:], "=>"), strings.HasPrefix(rest[j:], ":="):
		j += 2
	case strings.HasPrefix(rest[j:], "="), strings.HasPrefix(rest[j:], ":"):
		j++
	case j > i:
		for _, w := range []string{"is", "was", "are"} {
			if k := j + len(w); strings.HasPrefix(rest[j:], w) && k < len(rest) && (rest[k] == ' ' || rest[k] == '\t') {
				j, prose = k, true
				break
			}
		}
		if !prose {
			return "", false, false
		}
	default:
		return "", false, false
	}
	j = skipBlanks(rest, j)
	if j < len(rest) && isQuote(rest[j]) {
		j++
	}
	k := j
	for k < len(rest) && !valueEnds[rest[k]] {
		k++
	}
	return rest[j:k], prose, k > j
}

// valueEnds holds the bytes that end a value: a space, a quote, a comma or
// a semicolon.
var valueEnds = [256]bool{' ': true, '\t': true, '\n': true, '\f': true, '\r': true, '"': true, '\'': true, '`': true, ',': true, ';': true}

func isQuote(c byte) bool { return c == '"' || c == '\'' || c == '`' }

// skipBlanks returns the index of the first byte from i on that is not a
// space or a tab.
func skipBlanks(s string, i int) int {
	for i < len(s) && (s[i] == ' ' || s[i] == '\t') {
		i++
	}
	return i
}

// lastWord returns the word that ends text, if text ends with a word and
// one space.
func lastWord(text string) string {
	text, ok := strings.CutSuffix(text, " ")
	if !ok {
		return ""
	}
	i := strings.LastIndexFunc(text, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) })
	return text[i+1:]
}

func trimValue(v string) string {
	return strings.TrimRight(v, ".,:;)!?")
}

var (
	uuid          = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)
	dottedName    = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(?:\.[A-Za-z_][A-Za-z0-9_]*)+$`)
	variableName  = regexp.MustCompile(`^[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$`)
	words         = regexp.MustCompile(`^[A-Za-z]+(?:[-_. ][A-Za-z]+)*$`)
	hyphenedWords = regexp.MustCompile(`^[a-z][a-z0-9]*(?:-[a-z][a-z0-9]*)+$`)
)

// realValue reports whether v, given to a strong name, looks like the
// secret itself: not a placeholder, a reference such as process.env.X or
// GITHUB_TOKEN, code, or a word. In prose, after "is", it must also have
// a digit and a letter, or a symbol, since "the token is stored" is no
// secret.
func realValue(v string, prose bool) bool {
	v = trimValue(v)
	switch {
	case len(v) < 6:
		return false
	case uuid.MatchString(v):
		return true
	case placeholder(v), strings.ContainsAny(v, "([{"), strings.Contains(v, "->"),
		dottedName.MatchString(v), variableName.MatchString(v):
		return false
	case plainWords(v):
		// A passphrase of joined words is long; a word on its own is not
		// a secret.
		return !prose && len(v) >= 16
	case prose:
		return !hyphenedWords.MatchString(v) &&
			(strings.ContainsAny(v, "0123456789") && strings.IndexFunc(v, unicode.IsLetter) >= 0 ||
				strings.ContainsAny(v, "!@#$%^&*+=?~"))
	}
	return true
}

// plainWords reports whether v is words of letters, written as words are:
// small letters, capitals, or each word capitalised.
func plainWords(v string) bool {
	if !words.MatchString(v) {
		return false
	}
	if v == strings.ToLower(v) || v == strings.ToUpper(v) {
		return true
	}
	for _, w := range strings.FieldsFunc(v, func(r rune) bool { return !unicode.IsLetter(r) }) {
		if w[1:] != strings.ToLower(w[1:]) {
			return false
		}
	}
	return true
}

// secretValues returns the parts of value, the value of the variable name,
// that the check must refuse wherever they appear: the value, each line of
// it, the password in a URL, and the random-looking strings in it. Values
// that are short, words, numbers or placeholders are left out, so that a
// .env holding PORT=3000 or POSTGRES_PASSWORD=postgres does not make
// ordinary text unwritable.
func secretValues(name, value string) []string {
	s := strengthOf(name)
	var out []string
	consider := func(v string, sure bool) {
		v = strings.TrimSpace(v)
		switch {
		case len(v) < 8, placeholder(v), plainWords(v) && len(v) < 16, !sure && numberLike(v):
			return
		case sure, randomLooking(v, 16), generated(v):
			out = append(out, v)
		}
	}
	consider(value, s == strong)
	if lines := strings.Split(value, "\n"); len(lines) > 1 {
		for _, line := range lines {
			consider(line, s == strong)
		}
	}
	if u, err := url.Parse(strings.TrimSpace(value)); err == nil && u.User != nil {
		if p, ok := u.User.Password(); ok && len(p) >= 6 && !placeholder(p) {
			out = append(out, p)
		}
	}
	// The random part of an address, such as a webhook's, is a secret of
	// its own.
	for _, run := range runs(value, tokenBytes, 1) {
		for _, piece := range append(strings.FieldsFunc(run, func(r rune) bool { return r == '/' || r == '+' || r == '=' }), run) {
			if len(piece) >= 16 && piece != value && randomLooking(piece, 16) {
				out = append(out, piece)
			}
		}
	}
	return out
}

// generated reports whether v looks made by a program rather than
// written: token characters only, letters with digits or in both cases,
// high entropy for its alphabet, and pieces shorter than words. It is
// looser than randomLooking, and serves only values from .env and the
// environment, which are refused only where they appear whole: it lets
// through 0.2% of random 20- and 28-character base62 values, and would
// hold back 13% of the Go standard library's identifiers of 16 characters
// or more, had one of them been such a value.
func generated(v string) bool {
	if len(v) < 16 {
		return false
	}
	upper, lower, digit := false, false, false
	for i := range len(v) {
		switch c := v[i]; {
		case !tokenBytes[c]:
			return false
		case 'A' <= c && c <= 'Z':
			upper = true
		case 'a' <= c && c <= 'z':
			lower = true
		case '0' <= c && c <= '9':
			digit = true
		}
	}
	return (upper && lower || digit && (upper || lower)) &&
		normEntropy(v, alphabetOf(v)) >= 0.8 && meanSegment(v) < 3.5
}

// numberLike reports whether v is a number, a version, an IP address or a
// date: digits and punctuation only.
func numberLike(v string) bool {
	return strings.IndexFunc(v, unicode.IsLetter) < 0
}
