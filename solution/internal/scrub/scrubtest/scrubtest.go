// Package scrubtest holds the secret check's corpus, for the tests of the
// check itself and of every write path that goes through it.
//
// The corpus is templates. The random parts of each secret are filled in
// when a test runs, so the repository holds no text that looks like a real
// token to a scanner, the repository's own ./check included.
//
// testdata/corpus.txt says how an entry is written, and testdata/env.txt
// holds the .env files and environment variables the entries refer to.
package scrubtest

import (
	_ "embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"maps"
	"math/rand/v2"
	"slices"
	"strconv"
	"strings"
)

//go:embed testdata/corpus.txt
var corpusText string

//go:embed testdata/env.txt
var envText string

// Expect is what the check must do with an entry.
type Expect string

// The three kinds of entry.
const (
	// Reject: the check refuses the fields, and its error names Layer.
	Reject Expect = "reject"
	// Pass: the check lets the fields through.
	Pass Expect = "pass"
	// Gap: a disguise the check does not catch. It lets the fields through,
	// and the description is listed in the technical specification.
	Gap Expect = "gap"
)

// Entry is one case of the corpus.
type Entry struct {
	Line        int    // the line of its header in corpus.txt
	Expect      Expect // what the check must do
	Layer       string // for Reject, the layer that catches it: format, name, env or entropy
	Description string

	lets   []let
	fields []string
}

type let struct{ name, template string }

// String names the entry for test output.
func (e Entry) String() string {
	return fmt.Sprintf("corpus.txt:%d %s %q", e.Line, e.Expect, e.Description)
}

// Corpus returns the entries of the corpus in file order.
func Corpus() ([]Entry, error) {
	var entries []Entry
	for i, line := range strings.Split(corpusText, "\n") {
		n := i + 1
		switch {
		case strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#"):
			continue
		case strings.HasPrefix(line, "\t"):
			if len(entries) == 0 {
				return nil, fmt.Errorf("corpus.txt:%d: a field before the first entry", n)
			}
			e := &entries[len(entries)-1]
			body := line[1:]
			if rest, ok := strings.CutPrefix(body, "let "); ok {
				name, template, ok := strings.Cut(rest, " = ")
				if !ok || !validName(name) {
					return nil, fmt.Errorf("corpus.txt:%d: write a let as: let <name> = <template>", n)
				}
				e.lets = append(e.lets, let{name, template})
				continue
			}
			e.fields = append(e.fields, body)
		default:
			expect, rest, _ := strings.Cut(line, " ")
			layer, description, _ := strings.Cut(rest, " ")
			e := Entry{Line: n, Expect: Expect(expect), Layer: layer, Description: strings.TrimSpace(description)}
			switch {
			case e.Expect != Reject && e.Expect != Pass && e.Expect != Gap:
				return nil, fmt.Errorf("corpus.txt:%d: %q is not reject, pass or gap", n, expect)
			case e.Expect == Reject && !slices.Contains([]string{"format", "name", "env", "entropy"}, layer):
				return nil, fmt.Errorf("corpus.txt:%d: a reject entry names its layer: format, name, env or entropy", n)
			case e.Expect != Reject && layer != "-":
				return nil, fmt.Errorf("corpus.txt:%d: a %s entry has - for its layer", n, e.Expect)
			case e.Description == "":
				return nil, fmt.Errorf("corpus.txt:%d: the entry has no description", n)
			}
			entries = append(entries, e)
		}
	}
	for _, e := range entries {
		if len(e.fields) == 0 {
			return nil, fmt.Errorf("corpus.txt:%d: the entry has no fields", e.Line)
		}
	}
	return entries, nil
}

// A Filler fills in templates. It holds the .env files and environment
// variables of testdata/env.txt, filled in once, so that entries can refer
// to their values.
type Filler struct {
	files   map[string]string // .env file name: content
	environ []string
	env     map[string]string // every variable of the files and the environment: value
	named   map[string]string // values env.txt stored with >name
}

// NewFiller fills in testdata/env.txt with values drawn from seed.
func NewFiller(seed uint64) (*Filler, error) {
	f := &Filler{files: map[string]string{}, env: map[string]string{}, named: map[string]string{}}
	rng := rand.New(rand.NewPCG(seed, 0x5eed)) //nolint:gosec // G404: test data drawn from a seed, so a run can be repeated.
	for i, line := range strings.Split(envText, "\n") {
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "#") {
			continue
		}
		where, template, ok := strings.Cut(line, " ")
		if !ok || where != "environ" && where != ".env" && !strings.HasPrefix(where, ".env.") {
			return nil, fmt.Errorf("env.txt:%d: start the line with .env, .env.<name> or environ", i+1)
		}
		filled, err := fill(template, rng, f.named, nil, f.env)
		if err != nil {
			return nil, fmt.Errorf("env.txt:%d: %w", i+1, err)
		}
		if where == "environ" {
			f.environ = append(f.environ, filled)
		} else {
			f.files[where] += filled + "\n"
		}
		name, value, _ := strings.Cut(strings.TrimPrefix(filled, "export "), "=")
		f.env[name] = strings.Trim(value, `"'`)
	}
	return f, nil
}

// Files returns the .env files to put at the project root: name, content.
func (f *Filler) Files() map[string]string {
	return maps.Clone(f.files)
}

// Environ returns the environment variables, as NAME=value.
func (f *Filler) Environ() []string {
	return slices.Clone(f.environ)
}

// Fill returns the entry's fields with every template filled in, drawing
// random parts from seed, and the random parts it drew or took from the
// .env files: the secret text a write must never keep.
func (f *Filler) Fill(e Entry, seed uint64) (fields, secrets []string, err error) {
	rng := rand.New(rand.NewPCG(seed, uint64(e.Line))) //nolint:gosec // G404: test data drawn from a seed, so a run can be repeated.
	vars := maps.Clone(f.named)
	var drawn []string
	for _, l := range e.lets {
		value, err := fill(l.template, rng, vars, &drawn, f.env)
		if err != nil {
			return nil, nil, fmt.Errorf("corpus.txt:%d: let %s: %w", e.Line, l.name, err)
		}
		vars[l.name] = value
	}
	for _, template := range e.fields {
		field, err := fill(template, rng, vars, &drawn, f.env)
		if err != nil {
			return nil, nil, fmt.Errorf("corpus.txt:%d: %w", e.Line, err)
		}
		fields = append(fields, field)
	}
	return fields, drawn, nil
}

// Alphabets the templates draw from.
var alphabets = map[string]string{
	"base62":    "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789",
	"base64":    "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/",
	"base64url": "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789-_",
	"base32":    "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567",
	"upper36":   "ABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789",
	"lower36":   "abcdefghijklmnopqrstuvwxyz0123456789",
	"hex":       "0123456789abcdef",
	"digits":    "0123456789",
	"x":         "x",
}

// Fixed text that would otherwise have to be written out in the file.
var literals = map[string]string{
	"":      "",
	"at":    "@",
	"dash5": "-----",
	"nl":    "\n",
	"lb":    "{",
	"rb":    "}",
}

// fill fills in one template. Random parts come from rng. Each random
// part, value taken from env and stored value used is added to drawn, when
// drawn is not nil. A part written {alphabet:N>name} is also stored in vars.
func fill(template string, rng *rand.Rand, vars map[string]string, drawn *[]string, env map[string]string) (string, error) {
	var b strings.Builder
	for {
		start := strings.IndexByte(template, '{')
		if start < 0 {
			b.WriteString(template)
			return b.String(), nil
		}
		end := strings.IndexByte(template[start:], '}')
		if end < 0 {
			return "", errors.New("a { with no }")
		}
		b.WriteString(template[:start])
		part, err := expand(template[start+1:start+end], rng, vars, drawn, env)
		if err != nil {
			return "", err
		}
		b.WriteString(part)
		template = template[start+end+1:]
	}
}

func expand(item string, rng *rand.Rand, vars map[string]string, drawn *[]string, env map[string]string) (string, error) {
	if s, ok := literals[item]; ok {
		return s, nil
	}
	note := func(s string) string {
		if drawn != nil && len(s) >= 6 {
			*drawn = append(*drawn, s)
		}
		return s
	}
	op, arg, _ := strings.Cut(item, ":")
	switch {
	case strings.HasPrefix(item, "$"):
		// {$name} or {$name:from:to}
		name, bounds, sliced := strings.Cut(item[1:], ":")
		value, ok := vars[name]
		if !ok {
			return "", fmt.Errorf("{%s}: no value named %s", item, name)
		}
		if !sliced {
			return note(value), nil
		}
		part, err := slice(value, bounds)
		return note(part), err
	case op == "env":
		// {env:NAME} or {env:NAME:from:to}
		name, bounds, sliced := strings.Cut(arg, ":")
		value, ok := env[name]
		if !ok {
			return "", fmt.Errorf("{%s}: env.txt has no %s", item, name)
		}
		if !sliced {
			return note(value), nil
		}
		part, err := slice(value, bounds)
		return note(part), err
	case alphabets[op] != "" && !strings.HasPrefix(arg, "$"):
		// {alphabet:N} or {alphabet:N>name}
		count, name, store := strings.Cut(arg, ">")
		n, err := strconv.Atoi(count)
		if err != nil || n <= 0 {
			return "", fmt.Errorf("{%s}: the length is not a positive number", item)
		}
		alphabet := alphabets[op]
		out := make([]byte, n)
		for i := range out {
			out[i] = alphabet[rng.IntN(len(alphabet))]
		}
		if store {
			vars[name] = string(out)
		}
		if op == "x" {
			return string(out), nil
		}
		return note(string(out)), nil
	}
	// A transformation of a stored value: {op:$name}.
	name, ok := strings.CutPrefix(arg, "$")
	value, found := vars[name]
	if !ok || !found {
		return "", fmt.Errorf("{%s}: write a transformation as {op:$name}", item)
	}
	transform, ok := transforms[op]
	if !ok {
		return "", fmt.Errorf("{%s}: there is no transformation %q", item, op)
	}
	return transform(value), nil
}

// transforms disguise a stored value.
var transforms = map[string]func(string) string{
	"base64": func(s string) string { return base64.StdEncoding.EncodeToString([]byte(s)) },
	"hexof":  func(s string) string { return hex.EncodeToString([]byte(s)) },
	// Every byte percent-encoded, as a URL-encoder that is told to escape
	// everything writes it.
	"urlenc": func(s string) string {
		var b strings.Builder
		for i := range len(s) {
			fmt.Fprintf(&b, "%%%02X", s[i])
		}
		return b.String()
	},
	"spaced":   func(s string) string { return every(s, 4, " ") },
	"zerowide": func(s string) string { return every(s, 4, "\u200b") },
	"dotted":   func(s string) string { return every(s, 1, ".") },
	"broken":   func(s string) string { return s[:len(s)/2] + "\n" + s[len(s)/2:] },
	"reverse": func(s string) string {
		b := []byte(s)
		slices.Reverse(b)
		return string(b)
	},
	"rot13": func(s string) string {
		return strings.Map(func(r rune) rune {
			switch {
			case r >= 'a' && r <= 'z':
				return 'a' + (r-'a'+13)%26
			case r >= 'A' && r <= 'Z':
				return 'A' + (r-'A'+13)%26
			}
			return r
		}, s)
	},
	// Latin letters swapped for Cyrillic ones that look the same.
	"lookalike": func(s string) string {
		return strings.NewReplacer("a", "\u0430", "e", "\u0435", "o", "\u043e", "p", "\u0440", "c", "\u0441", "x", "\u0445", "A", "\u0410", "E", "\u0415", "O", "\u041e", "P", "\u0420", "C", "\u0421", "T", "\u0422", "H", "\u041d", "K", "\u041a", "M", "\u041c").Replace(s)
	},
}

// every inserts sep after each n bytes of s.
func every(s string, n int, sep string) string {
	var b strings.Builder
	for i := 0; i < len(s); i += n {
		if i > 0 {
			b.WriteString(sep)
		}
		b.WriteString(s[i:min(i+n, len(s))])
	}
	return b.String()
}

// slice returns value[from:to] for bounds written "from:to".
func slice(value, bounds string) (string, error) {
	a, b, ok := strings.Cut(bounds, ":")
	from, err1 := strconv.Atoi(a)
	to, err2 := strconv.Atoi(b)
	if !ok || err1 != nil || err2 != nil || from < 0 || to > len(value) || from > to {
		return "", fmt.Errorf("the bounds %q do not fit a value of %d bytes", bounds, len(value))
	}
	return value[from:to], nil
}

func validName(name string) bool {
	if name == "" {
		return false
	}
	for _, r := range name {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}
