package shellcmd

import (
	"iter"
	"slices"
	"strings"
)

// MaxDepth is how deep Split follows nesting: a command substitution
// inside another, the script of sh -c or eval, a subshell's backticks.
// Commands nested deeper are not read.
const MaxDepth = 8

// MaxWords is how many words Split reads in a line: its arguments and
// redirection targets, here-document delimiters, and the words of nested
// scripts and of here-document bodies. Past it, Split gives one command
// marked TooLong and stops, so that no line takes it long to read.
const MaxWords = 100_000

// nestedBudget is how many bytes of nested scripts Split reads beyond the
// length of the line: enough for any command a person writes, and too few
// for a line built to make it read the same text again and again.
const nestedBudget = 64 << 10

// A Word is one word of a command, with its quotes and escapes removed.
// Expansions stay as written: $HOME, $(date), `date`.
type Word struct {
	Text string
	// Dynamic: part of the word is known only when the command runs, from
	// a parameter, a command or process substitution, arithmetic, a brace
	// expansion, or a ~ that names another user's home folder.
	Dynamic bool
	// Pattern is set when the word holds an unquoted *, ? or [: the word
	// as a path.Match pattern, its quoted characters escaped.
	Pattern string
	// Home: the word starts with a ~ that stands for the home folder, as
	// in ~ or ~/x. Text starts with the ~.
	Home bool
}

// A Redirect is a redirection of a command to or from a file. Duplicated
// file descriptors, here-documents and here-strings are left out.
type Redirect struct {
	Op     string // as written, without a file descriptor: >, >>, >|, <, <>, &>, >& and the like
	Target Word
}

// Writes reports whether the redirection writes to its target.
func (r Redirect) Writes() bool {
	return r.Op != "<"
}

// A Command is a simple command: its words, wrappers such as sudo, env
// and leading variable assignments removed, and its redirections.
type Command struct {
	Args      []Word
	Redirects []Redirect
	// Dirs are the folders that cd, pushd and popd moved to before the
	// command, in order, each relative to the one before. A dynamic word
	// stands for a folder Split cannot know, such as cd - or popd.
	Dirs []Word
	// TooLong marks the last command of a line of more than MaxWords
	// words. It holds nothing else: Split did not read the rest, and a
	// caller that must see every command cannot know what the line does.
	TooLong bool
}

// Name returns the command's name: the last element of its first word,
// or "" when it has none or the name is dynamic.
func (c Command) Name() string {
	if len(c.Args) == 0 || c.Args[0].Dynamic {
		return ""
	}
	t := c.Args[0].Text
	return t[strings.LastIndexByte(t, '/')+1:]
}

// Split splits a shell command line into its simple commands, in the
// order they run as far as the text tells: those inside a command or
// process substitution come before the command that holds them, and those
// in the script of sh -c or eval after it. It takes any input and never
// fails: an unclosed quote, substitution or here-document runs to the end.
// It reads the line as the commands are taken, so a caller that stops
// early does not pay for the rest.
//
// Split follows the syntax of bash, and of zsh where the two differ in
// a way that matters for writing files. It does not run anything, and
// expands nothing but ~ and the scripts it reads.
func Split(line string) iter.Seq[Command] {
	return func(yield func(Command) bool) {
		budget, words := len(line)+nestedBudget, MaxWords
		stop := false
		p := &parser{src: line, yield: yield, stop: &stop, budget: &budget, words: &words}
		p.list(false)
	}
}

type parser struct {
	src   string
	pos   int
	depth int
	yield func(Command) bool
	stop  *bool // the caller took no more commands
	// budget is how many more bytes of nested scripts may be read, so that
	// no line makes Split read much more than the line itself.
	budget *int
	words  *int // how many more words may be read
	dirs   []Word
	// caseDepth counts the case commands open, inside which a ) ends a
	// pattern rather than a subshell.
	caseDepth int
	heredocs  []heredoc // here-documents whose bodies start after the next newline
}

type heredoc struct {
	delim  string
	strip  bool // <<-: leading tabs are removed
	quoted bool // the delimiter was quoted, so the body is taken as it is
}

// list reads commands up to the end of the input or, when sub is set, up
// to the ) that closes a substitution.
func (p *parser) list(sub bool) {
	var saved [][]Word // the folders at each ( still open
	prev := ""
	for {
		args, redirects, end := p.simple()
		next := end.op
		p.finish(args, redirects, prev, next)
		if *p.stop {
			return
		}
		switch end.kind {
		case tEOF:
			return
		case tOpen:
			saved = append(saved, slices.Clone(p.dirs))
		case tClose:
			switch {
			case p.caseDepth > 0:
			case len(saved) > 0:
				p.dirs = saved[len(saved)-1]
				saved = saved[:len(saved)-1]
			case sub:
				return
			}
		}
		prev = next
	}
}

// simple reads one simple command, up to the token that ends it.
func (p *parser) simple() (args []Word, redirects []Redirect, end token) {
	for {
		t := p.next()
		switch t.kind {
		case tWord:
			if !p.count() {
				return nil, nil, token{kind: tEOF}
			}
			args = append(args, t.word)
		case tRedirect:
			// A target written as a number before a redirection, as in
			// >2>x, is a syntax error in bash: it ends the command here.
			target := p.next()
			if target.kind != tWord {
				return args, redirects, target // the redirection has no target
			}
			if !p.count() {
				return nil, nil, token{kind: tEOF}
			}
			if r, ok := p.redirect(t.op, target.word, target.quoted); ok {
				redirects = append(redirects, r)
			}
		case tNumber:
			// A file descriptor before a redirection.
		default:
			return args, redirects, t
		}
	}
}

// count counts one more word read. Past MaxWords, it gives the caller a
// command marked TooLong, stops Split and returns false.
func (p *parser) count() bool {
	if *p.words > 0 {
		*p.words--
		return true
	}
	if !*p.stop {
		*p.stop = true
		p.yield(Command{TooLong: true})
	}
	return false
}

// redirect returns the redirection op makes to target, if it is to a file.
// A here-document's delimiter is noted, so its body is read; quoted tells
// whether some of the delimiter was quoted.
func (p *parser) redirect(op string, target Word, quoted bool) (Redirect, bool) {
	switch op {
	case "<<", "<<-":
		p.heredocs = append(p.heredocs, heredoc{delim: target.Text, strip: op == "<<-", quoted: quoted})
		return Redirect{}, false
	case "<<<", "<&":
		return Redirect{}, false
	case ">&":
		if target.Text == "-" || isDigits(target.Text) {
			return Redirect{}, false
		}
	}
	return Redirect{Op: op, Target: target}, true
}

// reserved are the shell's words that start or end a compound command,
// and come before the command they introduce.
var reserved = map[string]bool{
	"!": true, "{": true, "}": true, "if": true, "then": true, "elif": true, "else": true,
	"fi": true, "do": true, "done": true, "while": true, "until": true, "esac": true,
}

// shells are the shells whose -c option takes a script.
var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true, "mksh": true, "ash": true}

// finish records a command read by simple: it removes reserved words,
// assignments and wrappers, notes a change of folder, and reads the script
// of sh -c or eval. prev and next are the separators around it.
func (p *parser) finish(args []Word, redirects []Redirect, prev, next string) {
	for len(args) > 0 && reserved[args[0].Text] {
		if args[0].Text == "esac" && p.caseDepth > 0 {
			p.caseDepth--
		}
		args = args[1:]
	}
	if len(args) > 0 && args[0].Text == "case" {
		p.caseDepth++
	}
	for len(args) > 0 && isAssignment(args[0].Text) {
		args = args[1:]
	}
	// The command shares the list of folders with those after it. Its
	// capacity ends at its length, so that appending to it copies it, and
	// the parser only ever appends past the end of what a command sees.
	dirs := slices.Clip(p.dirs)
	cdWorks := true
	for len(args) > 0 {
		w, ok := unwrap(args)
		if !ok || w.rest == 0 {
			break
		}
		args = args[w.rest:]
		if w.dir != nil {
			dirs = append(dirs, *w.dir)
		}
		cdWorks = cdWorks && w.cdWorks
	}
	if len(args) == 0 && len(redirects) == 0 || *p.stop {
		return
	}
	c := Command{Args: args, Redirects: redirects, Dirs: dirs}
	if !p.yield(c) {
		*p.stop = true
		return
	}

	name := c.Name()
	inPipeline := prev == "|" || prev == "|&" || next == "|" || next == "|&" || next == "&"
	if cdWorks && !inPipeline && len(args) > 0 {
		if dir, ok := cdTarget(name, args[1:]); ok {
			p.dirs = append(p.dirs, dir)
		}
	}
	switch {
	case len(args) == 0:
	case shells[name]:
		if script, ok := shellScript(args[1:]); ok {
			p.nested(script, dirs, false)
		}
	case name == "eval" && len(args) > 1:
		texts := make([]string, len(args)-1)
		for i, a := range args[1:] {
			texts[i] = a.Text
		}
		p.nested(strings.Join(texts, " "), dirs, true)
	}
}

// nested reads script, run in dirs, as a script of its own. With shared,
// as for eval, it runs in this shell, so a cd in it moves this shell too.
func (p *parser) nested(script string, dirs []Word, shared bool) {
	if p.depth >= MaxDepth || len(script) > *p.budget {
		return
	}
	*p.budget -= len(script)
	q := &parser{src: script, depth: p.depth + 1, yield: p.yield, stop: p.stop, budget: p.budget, words: p.words, dirs: slices.Clone(dirs)}
	q.list(false)
	if shared {
		p.dirs = q.dirs
	}
}

// cdTarget returns the folder a cd, pushd or popd command named moves to.
func cdTarget(name string, args []Word) (Word, bool) {
	switch name {
	case "cd", "pushd":
	case "popd":
		return Word{Text: "popd", Dynamic: true}, true
	default:
		return Word{}, false
	}
	for i, a := range args {
		switch {
		case a.Text == "--":
			if i+1 < len(args) {
				return args[i+1], true
			}
			return home(name), true
		case a.Text == "-":
			return Word{Text: "-", Dynamic: true}, true
		case strings.HasPrefix(a.Text, "-") && !a.Dynamic:
			continue
		}
		return a, true
	}
	return home(name), true
}

// home is where cd goes with no folder named. pushd with none swaps the
// top two folders, which Split does not track.
func home(name string) Word {
	if name == "pushd" {
		return Word{Text: "pushd", Dynamic: true}
	}
	return Word{Text: "~", Home: true}
}

// shellScript returns the script a shell's arguments give with -c.
func shellScript(args []Word) (string, bool) {
	sawC := false
	i := 0
loop:
	for i < len(args) {
		w := args[i].Text
		switch {
		case w == "--" || w == "-":
			i++
			break loop
		case w == "--rcfile" || w == "--init-file":
			i += 2
		case strings.HasPrefix(w, "--"):
			i++
		case w == "-o" || w == "+o" || w == "-O" || w == "+O":
			i += 2
		case len(w) > 1 && (w[0] == '-' || w[0] == '+'):
			if w[0] == '-' && strings.ContainsRune(w[1:], 'c') {
				sawC = true
			}
			i++
		default:
			break loop
		}
	}
	if !sawC || i >= len(args) {
		return "", false
	}
	return args[i].Text, true
}

// A wrapping says how a wrapper such as sudo runs the command after it.
type wrapping struct {
	rest    int   // the index of the wrapped command's name; 0 when there is none
	dir     *Word // a folder the wrapper runs the command in
	cdWorks bool  // a cd run through the wrapper moves this shell
}

// unwrap reports how args[0], if it is a wrapper, runs the command after
// it.
func unwrap(args []Word) (wrapping, bool) {
	name := (Command{Args: args}).Name()
	w := wrapping{}
	var argOptions map[string]bool // options whose value is the next word
	switch name {
	case "command", "builtin", "time":
		w.cdWorks = true
		argOptions = map[string]bool{}
	case "exec":
		argOptions = map[string]bool{"-a": true}
	case "nohup":
		argOptions = map[string]bool{}
	case "env":
		argOptions = map[string]bool{"-u": true, "--unset": true, "-C": true, "--chdir": true, "-S": true, "--split-string": true}
	case "sudo":
		argOptions = map[string]bool{"-u": true, "-g": true, "-h": true, "-p": true, "-C": true, "-D": true, "-r": true, "-t": true, "-U": true, "-T": true, "-R": true}
	case "doas":
		argOptions = map[string]bool{"-u": true, "-C": true}
	case "nice":
		argOptions = map[string]bool{"-n": true, "--adjustment": true}
	case "timeout":
		argOptions = map[string]bool{"-s": true, "--signal": true, "-k": true, "--kill-after": true}
	case "stdbuf":
		argOptions = map[string]bool{"-i": true, "-o": true, "-e": true, "--input": true, "--output": true, "--error": true}
	default:
		return w, false
	}
	i := 1
	for i < len(args) {
		a := args[i].Text
		if a == "--" {
			i++
			break
		}
		if !strings.HasPrefix(a, "-") || a == "-" {
			if (name == "env" || name == "sudo") && isAssignment(a) {
				i++
				continue
			}
			break
		}
		opt, value, hasValue := strings.Cut(a, "=")
		switch {
		case argOptions[opt] && !hasValue:
			if i+1 < len(args) && isDirOption(name, opt) {
				w.dir = &args[i+1]
			}
			i += 2
		case hasValue && isDirOption(name, opt):
			w.dir = &Word{Text: value, Dynamic: args[i].Dynamic}
			i++
		case len(opt) > 2 && opt[1] != '-' && argOptions[opt[:2]] && isDirOption(name, opt[:2]):
			w.dir = &Word{Text: a[2:], Dynamic: args[i].Dynamic}
			i++
		default:
			i++
		}
	}
	if name == "timeout" && i < len(args) {
		i++ // the duration
	}
	if i < len(args) {
		w.rest = i
	}
	return w, true
}

// isDirOption reports whether a wrapper's option names the folder the
// command runs in.
func isDirOption(wrapper, opt string) bool {
	return (wrapper == "env" && (opt == "-C" || opt == "--chdir")) || (wrapper == "sudo" && opt == "-D")
}

// isAssignment reports whether w assigns a variable, as in A=1 or A+=1.
func isAssignment(w string) bool {
	name, _, ok := strings.Cut(w, "=")
	name = strings.TrimSuffix(name, "+")
	if !ok || name == "" || name[0] >= '0' && name[0] <= '9' {
		return false
	}
	for i := range len(name) {
		if c := name[i]; c != '_' && !isAlnum(c) {
			return false
		}
	}
	return true
}

func isAlnum(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9'
}

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := range len(s) {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}
