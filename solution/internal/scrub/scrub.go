package scrub

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Layer is one of the check's four layers: docs/technical-spec.md, "Secret
// checks".
type Layer int

// The layers, in the order the check runs them.
const (
	Format  Layer = iota + 1 // a known token format
	Name                     // a value given to a name that looks secret
	Env                      // a value from the project's .env files or the environment
	Entropy                  // a long string that looks random
)

// String returns the layer's short name: format, name, env or entropy.
func (l Layer) String() string {
	switch l {
	case Format:
		return "format"
	case Name:
		return "name"
	case Env:
		return "env"
	case Entropy:
		return "entropy"
	}
	return fmt.Sprintf("Layer(%d)", int(l))
}

// title names each layer in a rejection message.
var title = map[Layer]string{
	Format:  "known token formats",
	Name:    "secret-looking names",
	Env:     ".env and environment values",
	Entropy: "random-looking strings",
}

// what says what each layer found, for the layers that have no more
// specific word for it.
var what = map[Layer]string{
	Name:    "a value given to a name such as password or token",
	Env:     "a value from the project's .env files or from a secret-looking environment variable",
	Entropy: "a long string that looks random",
}

// ErrSecret is the error every rejection wraps, so errors.Is(err,
// ErrSecret) tells a rejection from a failure to run the check.
var ErrSecret = errors.New("scrub: the text holds what looks like a secret")

// SecretError is the error for text that holds what looks like a secret.
// It says which layer caught it and what it looks like, and never holds any
// of the text.
type SecretError struct {
	Layer Layer
	What  string // what it looks like, such as "a GitHub token"
}

func (f *SecretError) Error() string {
	return fmt.Sprintf("scrub: the check for %s refused it: it holds what looks like %s", title[f.Layer], f.What)
}

// Unwrap returns ErrSecret.
func (f *SecretError) Unwrap() error { return ErrSecret }

// Advice says how to restate the text so that it can be written.
func (f *SecretError) Advice() string {
	if f.Layer == Entropy {
		return "Leave the value out. If it is a commit hash, write the word commit before it; if it is an id or another hash, shorten it to 12 characters or describe it instead."
	}
	return "Leave the value out, and write the name of the variable or file that holds it instead."
}

func found(l Layer, w string) *SecretError {
	if w == "" {
		w = what[l]
	}
	return &SecretError{Layer: l, What: w}
}

// allSecretErrors returns every rejection the check can make.
func allSecretErrors() []*SecretError {
	var out []*SecretError
	for _, f := range formats {
		out = append(out, found(Format, f.name))
	}
	for _, l := range []Layer{Name, Env, Entropy} {
		out = append(out, found(l, ""))
	}
	return out
}

// Checker checks text for secrets. It holds the values of a project's .env
// files and of secret-looking environment variables, in memory only.
type Checker struct {
	values   []string // known secret values
	squeezed []string // the same values with their spaces taken out
}

// New returns a checker that knows the values in the .env and .env.* files
// at the root of project, an absolute path, and in the variables of
// environ, as NAME=value, whose names look secret. With project "", it
// reads no files.
//
// A .env file that cannot be read is an error, so the caller writes
// nothing rather than text the check could not judge in full.
func New(project string, environ []string) (*Checker, error) {
	c := &Checker{}
	seen := map[string]bool{}
	add := func(values []string) {
		for _, v := range values {
			if !seen[v] {
				seen[v] = true
				c.values = append(c.values, v)
				c.squeezed = append(c.squeezed, squeeze(v))
			}
		}
	}
	for _, kv := range environ {
		if name, value, ok := strings.Cut(kv, "="); ok && strengthOf(name) != notSecret {
			add(secretValues(name, value))
		}
	}
	if project != "" {
		vars, err := readDotEnvs(project)
		if err != nil {
			return nil, err
		}
		for _, v := range vars {
			add(secretValues(v.name, v.value))
		}
	}
	return c, nil
}

// view is one way of reading the text.
type view struct {
	text string
	// squeezed is true for the fields joined and their spaces taken out. It
	// is read only by the format and value layers, without word
	// boundaries: spaces put into a token, and a token split over two
	// fields, come together there.
	squeezed bool
}

// Check returns a *SecretError when any of the texts holds what looks
// like a secret, and nil when none does. The texts are what one write stores,
// such as the fields of a learning: each is read on its own, with its
// backslash escapes undone, decoded from percent-encoding and base64, and
// all of them joined.
func (c *Checker) Check(texts ...string) error {
	views := make([]view, 0, 4*len(texts)+1)
	for _, t := range texts {
		views = append(views, view{text: t})
		if d := unescape(t); d != t {
			views = append(views, view{text: d})
		}
		if d := percentDecode(t); d != t {
			views = append(views, view{text: d})
		}
		if d := base64Decode(t); d != "" {
			views = append(views, view{text: d})
		}
	}
	views = append(views, view{text: squeeze(unescape(strings.Join(texts, ""))), squeezed: true})

	for _, v := range views {
		if f := findFormat(v); f != nil {
			return f
		}
	}
	switch {
	case slices.ContainsFunc(views, func(v view) bool { return !v.squeezed && findName(v.text) }):
		return found(Name, "")
	case slices.ContainsFunc(views, c.findValue):
		return found(Env, "")
	case slices.ContainsFunc(views, func(v view) bool { return !v.squeezed && findRandom(v.text) }):
		return found(Entropy, "")
	}
	return nil
}

// findValue reports whether the view holds a known secret value.
func (c *Checker) findValue(v view) bool {
	values := c.values
	if v.squeezed {
		values = c.squeezed
	}
	for _, value := range values {
		if value != "" && strings.Contains(v.text, value) {
			return true
		}
	}
	return false
}

// squeeze takes out spaces, line breaks and invisible format characters,
// such as a zero-width space.
func squeeze(s string) string {
	return strings.Map(func(r rune) rune {
		if r < utf8.RuneSelf {
			if asciiSpace[r] {
				return -1
			}
			return r
		}
		if unicode.IsSpace(r) || unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
}

// asciiSpace holds the ASCII bytes that unicode.IsSpace reports.
var asciiSpace = [utf8.RuneSelf]bool{'\t': true, '\n': true, '\v': true, '\f': true, '\r': true, ' ': true}

// escapes are the backslash escapes of JSON strings, Go strings and log
// records, such as \n and \", and what each stands for.
var escapes = strings.NewReplacer(`\\`, `\`, `\n`, "\n", `\t`, "\t", `\r`, "\r", `\"`, `"`, `\'`, `'`, `\/`, `/`)

// unescape undoes the backslash escapes in s, which a log record or a JSON
// string puts around a secret.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	return escapes.Replace(s)
}

// percentDecode decodes every %XX in s and leaves anything else as it is.
func percentDecode(s string) string {
	if !strings.Contains(s, "%") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b.WriteByte(unhex(s[i+1])<<4 | unhex(s[i+2]))
			i += 2
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isHex(c byte) bool {
	return '0' <= c && c <= '9' || 'a' <= c && c <= 'f' || 'A' <= c && c <= 'F'
}

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// minBase64 is the shortest stretch of text read as base64: enough for a
// secret of eight characters.
const minBase64 = 12

// base64Decode decodes each stretch of s that is base64 of readable text,
// and returns the decoded texts one per line, or "" if there are none.
func base64Decode(s string) string {
	var b strings.Builder
	for _, run := range runs(s, base64Bytes, minBase64) {
		enc := base64.RawStdEncoding
		if strings.ContainsAny(run, "-_") {
			enc = base64.RawURLEncoding
		}
		if len(run)%4 == 1 {
			run = run[:len(run)-1]
		}
		data, err := enc.DecodeString(run)
		if err != nil || !readable(data) {
			continue
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	return b.String()
}

// readable reports whether data is UTF-8 text of printable characters,
// spaces and line breaks.
func readable(data []byte) bool {
	if !utf8.Valid(data) {
		return false
	}
	for _, r := range string(data) {
		if !unicode.IsPrint(r) && r != '\n' && r != '\t' && r != '\r' {
			return false
		}
	}
	return true
}
