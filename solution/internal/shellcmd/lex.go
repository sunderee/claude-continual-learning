package shellcmd

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

type tokenKind int

const (
	tEOF      tokenKind = iota
	tWord               // a word
	tNumber             // a file descriptor written before a redirection, as in 2>
	tRedirect           // a redirection operator
	tSep                // ; & && || | |& ;; ;& ;;& or a newline
	tOpen               // (
	tClose              // )
)

type token struct {
	kind   tokenKind
	op     string // the operator, for tRedirect, tSep, tOpen and tClose
	word   Word
	quoted bool // some part of the word was quoted or escaped
}

// The operators, longest first among those that share a start.
var (
	redirectOps = []string{
		"&>>|", "&>>!", "&>>", "&>|", "&>!", "&>",
		">>|", ">>!", ">>", ">|", ">!", ">&", ">",
		"<<<", "<<-", "<<", "<>", "<&", "<",
	}
	sepOps = []string{";;&", ";;", ";&", ";", "&&", "&", "||", "|&", "|"}
)

// next reads the next token.
func (p *parser) next() token {
	p.skipBlanks()
	if p.pos >= len(p.src) {
		return token{kind: tEOF}
	}
	switch c := p.src[p.pos]; c {
	case '\n':
		p.pos++
		p.readHeredocs()
		return token{kind: tSep, op: "\n"}
	case '(':
		p.pos++
		return token{kind: tOpen, op: "("}
	case ')':
		p.pos++
		return token{kind: tClose, op: ")"}
	case '<', '>':
		if p.pos+1 < len(p.src) && p.src[p.pos+1] == '(' {
			return p.readWord()
		}
	case '&', ';', '|':
	default:
		return p.readWord()
	}
	for _, op := range redirectOps {
		if strings.HasPrefix(p.src[p.pos:], op) {
			p.pos += len(op)
			return token{kind: tRedirect, op: op}
		}
	}
	for _, op := range sepOps {
		if strings.HasPrefix(p.src[p.pos:], op) {
			p.pos += len(op)
			return token{kind: tSep, op: op}
		}
	}
	return p.readWord()
}

// skipBlanks skips blanks, line continuations and a comment.
func (p *parser) skipBlanks() {
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; {
		case c == ' ' || c == '\t' || c == '\r':
			p.pos++
		case c == '\\' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '\n':
			p.pos += 2
		case c == '#':
			if i := strings.IndexByte(p.src[p.pos:], '\n'); i >= 0 {
				p.pos += i
			} else {
				p.pos = len(p.src)
			}
			return
		default:
			return
		}
	}
}

// readHeredocs reads the bodies of the here-documents waiting for this
// line to end. The shell expands a body whose delimiter is not quoted, so
// the commands of its substitutions are taken; any other body is skipped.
func (p *parser) readHeredocs() {
	for _, h := range p.heredocs {
		start, bodyEnd := p.pos, len(p.src)
		for p.pos < len(p.src) {
			lineStart := p.pos
			end := strings.IndexByte(p.src[p.pos:], '\n')
			var line string
			if end < 0 {
				line, p.pos = p.src[p.pos:], len(p.src)
			} else {
				line, p.pos = p.src[p.pos:p.pos+end], p.pos+end+1
			}
			line = strings.TrimSuffix(line, "\r")
			if h.strip {
				line = strings.TrimLeft(line, "\t")
			}
			if line == h.delim {
				bodyEnd = lineStart
				break
			}
		}
		if !h.quoted && !*p.stop {
			p.heredocBody(p.src[start:bodyEnd])
		}
	}
	p.heredocs = p.heredocs[:0]
}

// heredocBody takes the commands the shell runs when it expands body, the
// body of a here-document: those of its $( ) and backticks, and of the
// substitutions inside its ${ } and $(( )). A \ escapes what follows it.
func (p *parser) heredocBody(body string) {
	q := &parser{src: body, depth: p.depth, yield: p.yield, stop: p.stop, budget: p.budget, words: p.words, dirs: p.dirs}
	var b builder
	for q.pos < len(q.src) && !*q.stop {
		switch q.src[q.pos] {
		case '\\':
			q.pos = min(q.pos+2, len(q.src))
		case '$':
			q.dollar(&b, true)
		case '`':
			q.backticks(&b)
		default:
			q.pos++
		}
	}
}

// isMeta reports whether c ends an unquoted word.
func isMeta(c byte) bool {
	switch c {
	case ' ', '\t', '\r', '\n', ';', '&', '|', '(', ')', '<', '>':
		return true
	}
	return false
}

// A builder builds a word from its parts.
type builder struct {
	text    strings.Builder
	pattern strings.Builder
	glob    bool // an unquoted * or ?, or [ closed by an unquoted ]
	bracket bool // an unquoted [ is open
	dynamic bool
	home    bool
	quoted  bool // some part was quoted or escaped
	// For brace expansion: an unquoted { was seen, and after it an
	// unquoted , or ..; prevDot: the last character was an unquoted dot.
	brace, braceSep, prevDot bool
}

// literal adds s, which the shell takes as it is when quoted is set.
func (b *builder) literal(s string, quoted bool) {
	b.text.WriteString(s)
	if quoted {
		b.quoted, b.prevDot = true, false
		for i := range len(s) {
			switch s[i] {
			case '*', '?', '[', '\\':
				b.pattern.WriteByte('\\')
			}
			b.pattern.WriteByte(s[i])
		}
		return
	}
	b.pattern.WriteString(s)
	for i := range len(s) {
		c := s[i]
		switch {
		case c == '*' || c == '?':
			b.glob = true
		case c == '[':
			b.bracket = true
		case c == ']' && b.bracket:
			b.glob, b.bracket = true, false
		case c == '{':
			b.brace = true
		case c == ',' && b.brace, c == '.' && b.brace && b.prevDot:
			b.braceSep = true
		case c == '}' && b.brace && b.braceSep:
			b.dynamic = true
		}
		b.prevDot = c == '.'
	}
}

// expansion adds raw, the text of an expansion, as it was written.
func (b *builder) expansion(raw string) {
	b.text.WriteString(raw)
	b.dynamic, b.prevDot = true, false
}

func (b *builder) word() Word {
	w := Word{Text: b.text.String(), Dynamic: b.dynamic, Home: b.home && !b.dynamic}
	if b.glob && !b.dynamic {
		w.Pattern = b.pattern.String()
		if _, err := path.Match(w.Pattern, ""); err != nil {
			w.Pattern = escapeBrackets(w.Pattern)
		}
	}
	return w
}

// escapeBrackets escapes each [ of pattern that is not escaped already,
// for a pattern whose brackets do not pair up: the shell takes those as
// they are.
func escapeBrackets(pattern string) string {
	var b strings.Builder
	for i := 0; i < len(pattern); i++ {
		switch c := pattern[i]; c {
		case '\\':
			b.WriteByte(c)
			if i+1 < len(pattern) {
				i++
				b.WriteByte(pattern[i])
			}
		case '[':
			b.WriteString(`\[`)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// readWord reads a word, or a file descriptor before a redirection.
func (p *parser) readWord() token {
	var b builder
	start := p.pos
	p.tilde(&b)
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		switch {
		case (c == '<' || c == '>') && p.pos == start && p.pos+1 < len(p.src) && p.src[p.pos+1] == '(':
			from := p.pos
			p.pos += 2
			p.substitution()
			b.expansion(p.src[from:p.pos])
		case isMeta(c):
			return p.wordToken(&b, start)
		case c == '\\':
			switch {
			case p.pos+1 >= len(p.src):
				b.literal(`\`, true)
				p.pos++
			case p.src[p.pos+1] == '\n':
				p.pos += 2
			default:
				b.literal(p.src[p.pos+1:p.pos+2], true)
				p.pos += 2
			}
		case c == '\'':
			p.pos++
			end := strings.IndexByte(p.src[p.pos:], '\'')
			if end < 0 {
				end = len(p.src) - p.pos
			}
			b.literal(p.src[p.pos:p.pos+end], true)
			p.pos = min(p.pos+end+1, len(p.src))
		case c == '"':
			p.pos++
			p.doubleQuoted(&b)
		case c == '$':
			p.dollar(&b, false)
		case c == '`':
			p.backticks(&b)
		default:
			end := p.pos + 1
			for end < len(p.src) && !isMeta(p.src[end]) && strings.IndexByte("\\'\"$`", p.src[end]) < 0 {
				end++
			}
			b.literal(p.src[p.pos:end], false)
			p.pos = end
		}
	}
	return p.wordToken(&b, start)
}

// wordToken ends the word in b, read from start.
func (p *parser) wordToken(b *builder, start int) token {
	w := b.word()
	if p.pos < len(p.src) && (p.src[p.pos] == '<' || p.src[p.pos] == '>') && !b.quoted && !w.Dynamic &&
		(isDigits(w.Text) || isBraceName(w.Text)) {
		return token{kind: tNumber, word: w}
	}
	if p.pos == start {
		// A character no rule takes, such as a lone & left over; skip it.
		p.pos++
		return p.next()
	}
	return token{kind: tWord, word: w, quoted: b.quoted}
}

// isBraceName reports whether s is {name}, which bash takes before a
// redirection as a variable to hold a file descriptor.
func isBraceName(s string) bool {
	name, ok := strings.CutPrefix(s, "{")
	if !ok {
		return false
	}
	name, ok = strings.CutSuffix(name, "}")
	return ok && isAssignment(name+"=")
}

// tilde reads a ~ at the start of a word.
func (p *parser) tilde(b *builder) {
	if p.pos >= len(p.src) || p.src[p.pos] != '~' {
		return
	}
	end := p.pos + 1
	for end < len(p.src) && !isMeta(p.src[end]) && p.src[end] != '/' {
		end++
	}
	if end == p.pos+1 {
		b.home = true
		b.text.WriteByte('~')
		b.pattern.WriteByte('~')
		p.pos++
		return
	}
	// ~user, ~+ or ~-: a folder Split does not know.
	b.expansion(p.src[p.pos:end])
	p.pos = end
}

// doubleQuoted reads the rest of a double-quoted string.
func (p *parser) doubleQuoted(b *builder) {
	b.quoted = true
	for p.pos < len(p.src) {
		switch c := p.src[p.pos]; c {
		case '"':
			p.pos++
			return
		case '\\':
			if p.pos+1 < len(p.src) && strings.IndexByte("$`\"\\\n", p.src[p.pos+1]) >= 0 {
				if p.src[p.pos+1] != '\n' {
					b.literal(p.src[p.pos+1:p.pos+2], true)
				}
				p.pos += 2
				continue
			}
			b.literal(`\`, true)
			p.pos++
		case '$':
			p.dollar(b, true)
		case '`':
			p.backticks(b)
		default:
			b.literal(p.src[p.pos:p.pos+1], true)
			p.pos++
		}
	}
}

// dollar reads what starts with a $.
func (p *parser) dollar(b *builder, inQuotes bool) {
	from := p.pos
	p.pos++
	if p.pos >= len(p.src) {
		b.literal("$", inQuotes)
		return
	}
	switch c := p.src[p.pos]; {
	case c == '\'' && !inQuotes:
		p.pos++
		b.literal(p.ansiC(), true)
	case c == '"' && !inQuotes:
		p.pos++
		p.doubleQuoted(b)
	case c == '(' && p.pos+1 < len(p.src) && p.src[p.pos+1] == '(':
		p.pos += 2
		p.skipExpansion('(', ')', 2)
		b.expansion(p.src[from:p.pos])
	case c == '(':
		p.pos++
		p.substitution()
		b.expansion(p.src[from:p.pos])
	case c == '{':
		p.pos++
		p.skipExpansion('{', '}', 1)
		b.expansion(p.src[from:p.pos])
	case c == '_' || isAlnum(c) && (c < '0' || c > '9'):
		for p.pos < len(p.src) && (p.src[p.pos] == '_' || isAlnum(p.src[p.pos])) {
			p.pos++
		}
		b.expansion(p.src[from:p.pos])
	case c >= '0' && c <= '9' || strings.IndexByte("@*#?-$!", c) >= 0:
		p.pos++
		b.expansion(p.src[from:p.pos])
	default:
		b.literal("$", inQuotes)
	}
}

// ansiC reads the rest of a $'...' string and returns its value.
func (p *parser) ansiC() string {
	var out strings.Builder
	for p.pos < len(p.src) {
		c := p.src[p.pos]
		if c == '\'' {
			p.pos++
			break
		}
		if c != '\\' || p.pos+1 >= len(p.src) {
			out.WriteByte(c)
			p.pos++
			continue
		}
		e := p.src[p.pos+1]
		p.pos += 2
		switch e {
		case 'n':
			out.WriteByte('\n')
		case 't':
			out.WriteByte('\t')
		case 'r':
			out.WriteByte('\r')
		case 'a':
			out.WriteByte('\a')
		case 'b':
			out.WriteByte('\b')
		case 'e', 'E':
			out.WriteByte(0x1b)
		case 'f':
			out.WriteByte('\f')
		case 'v':
			out.WriteByte('\v')
		case 'x':
			out.WriteByte(p.number(16, 2, 0))
		case '0', '1', '2', '3', '4', '5', '6', '7':
			p.pos--
			out.WriteByte(p.number(8, 3, 0))
		default:
			out.WriteByte(e) // \\, \', \" and \? stand for themselves
		}
	}
	return out.String()
}

// number reads up to n digits in base and returns their value as a byte,
// or def when there are none or the value is over 255.
func (p *parser) number(base, n int, def byte) byte {
	end := p.pos
	for end < len(p.src) && end-p.pos < n && strings.IndexByte("0123456789abcdefABCDEF"[:base+max(0, base-10)], p.src[end]) >= 0 {
		end++
	}
	v, err := strconv.ParseUint(p.src[p.pos:end], base, 8)
	p.pos = end
	if err != nil {
		return def
	}
	return byte(v)
}

// substitution reads the commands of a $( ), <( ) or >( ), the ( read,
// up to and past the ) that closes it.
func (p *parser) substitution() {
	if p.depth >= MaxDepth {
		p.skipParens(1)
		return
	}
	dirs, cases := p.dirs, p.caseDepth
	p.dirs, p.caseDepth = slices.Clone(dirs), 0
	p.depth++
	p.list(true)
	p.depth--
	p.dirs, p.caseDepth = dirs, cases
}

// skipParens moves past the ) that brings depth open parentheses to none.
func (p *parser) skipParens(depth int) {
	for p.pos < len(p.src) && depth > 0 {
		switch p.src[p.pos] {
		case '(':
			depth++
		case ')':
			depth--
		}
		p.pos++
	}
}

// skipExpansion moves past the right bracket that brings depth open
// brackets to none, in a ${ } or a $(( )), and takes the commands of the
// $( ) and backticks inside, which the shell runs. A \ escapes what
// follows it.
func (p *parser) skipExpansion(left, right byte, depth int) {
	for p.pos < len(p.src) && depth > 0 {
		switch c := p.src[p.pos]; {
		case c == '\\':
			p.pos = min(p.pos+2, len(p.src))
			continue
		case c == '$' && strings.HasPrefix(p.src[p.pos+1:], "(") && !strings.HasPrefix(p.src[p.pos+1:], "(("):
			p.pos += 2
			p.substitution()
			continue
		case c == '`':
			var b builder
			p.backticks(&b)
			continue
		case c == left:
			depth++
		case c == right:
			depth--
		}
		p.pos++
	}
}

// backticks reads a `...` command substitution.
func (p *parser) backticks(b *builder) {
	from := p.pos
	p.pos++
	var inner strings.Builder
	for p.pos < len(p.src) && p.src[p.pos] != '`' {
		if c := p.src[p.pos]; c == '\\' && p.pos+1 < len(p.src) {
			if next := p.src[p.pos+1]; next == '$' || next == '`' || next == '\\' {
				inner.WriteByte(next)
			} else {
				inner.WriteString(p.src[p.pos : p.pos+2])
			}
			p.pos += 2
			continue
		}
		inner.WriteByte(p.src[p.pos])
		p.pos++
	}
	p.pos = min(p.pos+1, len(p.src))
	b.expansion(p.src[from:p.pos])
	p.nested(inner.String(), p.dirs, false)
}
