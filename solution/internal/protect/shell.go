package protect

import (
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
)

// how says what a command does with a word that names a file.
type how int

const (
	reads   how = iota
	writes      // may change the file
	removes     // may remove or replace the file, or a folder that holds it
)

// A use is a word of a command that may name a file, and what the command
// does with it.
type use struct {
	word shellcmd.Word
	how  how
}

// The most simple commands, words naming a file, and changes of folder
// before one command, the check reads in one command line. A line with
// more is refused: no person writes one, and reading it all could take
// longer than a hook call may.
const (
	maxCommands = 10_000
	maxWords    = 10_000
	maxDirs     = 64
)

// readers are commands that only read the files they name, and commands
// that open no file at all.
var readers = set(
	"cat", "tac", "head", "tail", "less", "more", "grep", "egrep", "fgrep", "zgrep", "rg", "ag", "ack",
	"wc", "diff", "cmp", "comm", "ls", "stat", "file", "du", "md5", "md5sum", "shasum", "sha1sum",
	"sha224sum", "sha256sum", "sha384sum", "sha512sum", "b2sum", "cksum", "od", "xxd", "hexdump",
	"strings", "cut", "nl", "fold", "column", "paste", "join", "rev", "jq", "tree", "exa", "eza", "bat",
	"realpath", "readlink", "basename", "dirname", "test", "[", "[[", "echo", "printf", "cd", "pushd",
	"popd", "pwd", "type", "which", "whereis", "true", "false", ":", "for", "case", "select", "in",
	"sleep", "date",
)

func set(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

// uses returns the words of c that may name a file, with what c does with
// each, and the folder c runs in when it names one of its own, as git -C
// does.
func uses(c shellcmd.Command) (out []use, dir *shellcmd.Word) {
	for _, r := range c.Redirects {
		if r.Writes() {
			out = append(out, use{r.Target, writes})
		}
	}
	if len(c.Args) == 0 {
		return out, nil
	}
	args := c.Args[1:]
	switch name := c.Name(); {
	case c.Args[0].Dynamic:
		out = append(out, generic(args)...)
	case readers[name]:
	case name == "sed":
		if sedInPlace(args) {
			out = append(out, all(operands(args, set("-e", "-f", "-l", "--expression", "--file", "--line-length")), writes)...)
		}
	case name == "perl":
		if code, inPlace := perlInPlace(args); inPlace {
			out = append(out, all(code, writes)...)
		} else {
			out = append(out, generic(args)...)
		}
	case name == "awk" || name == "gawk" || name == "mawk" || name == "nawk":
		if awkInPlace(args) {
			out = append(out, all(operands(args, set("-f", "-v", "-F", "-i", "--include", "--file", "--assign", "--field-separator")), writes)...)
		}
	case name == "sort":
		out = append(out, all(optionValues(args, "-o", "--output"), writes)...)
	case name == "uniq":
		if ops := operands(args, set("-f", "-s", "-w", "--skip-fields", "--skip-chars", "--check-chars")); len(ops) > 1 {
			out = append(out, use{ops[1], writes})
		}
	case name == "tee":
		out = append(out, all(operands(args, nil), writes)...)
	case name == "cp" || name == "install" || name == "rsync" || name == "scp" || name == "ln":
		out = append(out, copies(name, args, reads)...)
	case name == "mv":
		out = append(out, copies(name, args, removes)...)
	case name == "rm" || name == "rmdir" || name == "unlink" || name == "shred" || name == "srm" || name == "trash" || name == "trash-put":
		out = append(out, all(operands(args, nil), removes)...)
	case name == "dd":
		for _, a := range args {
			if v, ok := strings.CutPrefix(a.Text, "of="); ok {
				out = append(out, use{value(a, v), writes})
			}
		}
	case name == "find":
		out = append(out, findUses(args)...)
	case name == "git":
		return gitUses(args, out)
	default:
		out = append(out, generic(args)...)
	}
	return out, nil
}

// generic is what a command the check does not know does: it may change
// any file it names, as an operand or as the value of an option.
func generic(args []shellcmd.Word) []use {
	var out []use
	for _, a := range args {
		out = append(out, use{a, writes})
		if opt, v, ok := strings.Cut(a.Text, "="); ok && strings.HasPrefix(opt, "-") {
			out = append(out, use{value(a, v), writes})
		}
	}
	return out
}

// value returns the word for v, the part of a after its first =. Bash
// expands a ~ there, in a word that looks like an assignment, such as
// dd's of=~/x.
func value(a shellcmd.Word, v string) shellcmd.Word {
	w := shellcmd.Word{Text: v, Dynamic: a.Dynamic, Home: v == "~" || strings.HasPrefix(v, "~/")}
	if _, p, ok := strings.Cut(a.Pattern, "="); ok {
		w.Pattern = p
	}
	return w
}

func all(words []shellcmd.Word, h how) []use {
	out := make([]use, len(words))
	for i, w := range words {
		out[i] = use{w, h}
	}
	return out
}

// operands returns the words of args that are not options, nor the values
// of the options in valued, which take the next word as their value.
func operands(args []shellcmd.Word, valued map[string]bool) []shellcmd.Word {
	var out []shellcmd.Word
	for i := 0; i < len(args); i++ {
		a := args[i].Text
		switch {
		case a == "--":
			return append(out, args[i+1:]...)
		case strings.HasPrefix(a, "-") && a != "-":
			if valued[a] {
				i++
			}
		default:
			out = append(out, args[i])
		}
	}
	return out
}

// optionValues returns the values of an option given as -o X, -oX,
// --output=X or --output X.
func optionValues(args []shellcmd.Word, short, long string) []shellcmd.Word {
	var out []shellcmd.Word
	for i, a := range args {
		switch t := a.Text; {
		case t == short || t == long:
			if i+1 < len(args) {
				out = append(out, args[i+1])
			}
		case strings.HasPrefix(t, long+"="):
			out = append(out, value(a, t[len(long)+1:]))
		case strings.HasPrefix(t, short) && len(t) > len(short) && !strings.HasPrefix(t, "--"):
			out = append(out, shellcmd.Word{Text: t[len(short):], Dynamic: a.Dynamic})
		}
	}
	return out
}

// sedInPlace reports whether sed's arguments ask it to change its files.
func sedInPlace(args []shellcmd.Word) bool {
	for _, a := range args {
		t := a.Text
		if t == "--" {
			return false
		}
		if t == "--in-place" || strings.HasPrefix(t, "--in-place=") {
			return true
		}
		if !strings.HasPrefix(t, "-") || strings.HasPrefix(t, "--") {
			continue
		}
		for _, l := range t[1:] {
			if l == 'i' {
				return true
			}
			if strings.ContainsRune("efl", l) {
				break // the rest is the option's value
			}
		}
	}
	return false
}

// perlInPlace reports whether perl's arguments ask it to change its files,
// and returns the words that may name them.
func perlInPlace(args []shellcmd.Word) (files []shellcmd.Word, inPlace bool) {
	for i := 0; i < len(args); i++ {
		t := args[i].Text
		if t == "--" {
			return append(files, args[i+1:]...), inPlace
		}
		if !strings.HasPrefix(t, "-") || t == "-" || strings.HasPrefix(t, "--") {
			files = append(files, args[i])
			continue
		}
		for j, l := range t[1:] {
			if l == 'i' {
				inPlace = true
				break // the rest is the suffix for the backup
			}
			if strings.ContainsRune("eEIMmFdDxlC0", l) {
				if (l == 'e' || l == 'E') && j == len(t)-2 {
					i++ // the program is the next word
				}
				break
			}
		}
	}
	return files, inPlace
}

// awkInPlace reports whether awk's arguments load gawk's inplace library.
func awkInPlace(args []shellcmd.Word) bool {
	for i, a := range args {
		switch t := a.Text; {
		case t == "-iinplace" || t == "--include=inplace":
			return true
		case (t == "-i" || t == "--include") && i+1 < len(args) && args[i+1].Text == "inplace":
			return true
		}
	}
	return false
}

// copies returns the uses of a command that copies, links or moves its
// sources to a destination: the destination, and the file each source
// would become inside it, are written; the sources are read, or removed
// when they move.
func copies(name string, args []shellcmd.Word, sources how) []use {
	takesTarget := set("cp", "mv", "ln", "install") // -t names the destination folder
	opts := set("-t", "-S", "--target-directory", "--suffix")
	switch name {
	case "install":
		opts = set("-t", "-S", "-m", "-o", "-g", "--target-directory", "--suffix", "--mode", "--owner", "--group")
	case "rsync":
		opts = set("-e", "--rsh", "-f", "--filter", "--exclude", "--include", "--exclude-from", "--include-from",
			"--files-from", "--log-file", "--password-file", "-T", "--temp-dir", "--partial-dir", "--backup-dir",
			"--compare-dest", "--copy-dest", "--link-dest", "-M", "--remote-option", "--chmod", "--chown", "-B", "--block-size")
	case "scp":
		opts = set("-P", "-i", "-o", "-F", "-c", "-l", "-S", "-J")
	}
	var target *shellcmd.Word
	if takesTarget[name] {
		if ts := optionValues(args, "-t", "--target-directory"); len(ts) > 0 {
			target = &ts[len(ts)-1]
		}
	}
	ops := operands(args, opts)
	if target == nil {
		switch {
		case len(ops) >= 2:
			target, ops = &ops[len(ops)-1], ops[:len(ops)-1]
		case len(ops) == 1 && name == "ln":
			target = &shellcmd.Word{Text: "."}
		default:
			return all(ops, sources)
		}
	}
	out := []use{{*target, writes}}
	for _, src := range ops {
		out = append(out, use{src, sources})
		if into, ok := inside(*target, src); ok {
			out = append(out, use{into, writes})
		}
	}
	return out
}

// inside returns the word for the file src would become inside the
// folder dir.
func inside(dir, src shellcmd.Word) (shellcmd.Word, bool) {
	if dir.Dynamic || src.Dynamic {
		return shellcmd.Word{}, false
	}
	base := path.Base(strings.TrimRight(src.Text, "/"))
	w := shellcmd.Word{Text: strings.TrimRight(dir.Text, "/") + "/" + base, Home: dir.Home}
	if src.Pattern != "" || dir.Pattern != "" {
		w.Pattern = strings.TrimRight(patternOf(dir), "/") + "/" + path.Base(strings.TrimRight(patternOf(src), "/"))
	}
	return w, true
}

// patternOf returns w as a pattern.
func patternOf(w shellcmd.Word) string {
	if w.Pattern != "" {
		return w.Pattern
	}
	return escapeMeta(w.Text)
}

// escapeMeta escapes the characters a pattern gives a meaning to.
func escapeMeta(s string) string {
	var b strings.Builder
	for i := range len(s) {
		if strings.IndexByte(`*?[\`, s[i]) >= 0 {
			b.WriteByte('\\')
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// findUses returns the uses of a find command: the folders it starts
// from, when it deletes or runs a command on what it finds; the files it
// prints to; and the uses of each command it runs, read as if it ran in
// the folder find runs in. -execdir runs its command in the folder of each
// file found, which the check does not know.
func findUses(args []shellcmd.Word) []use {
	var starts []shellcmd.Word
	var out []use
	acts := false
	expr := false
	for i := 0; i < len(args); i++ {
		t := args[i].Text
		if !expr && (strings.HasPrefix(t, "-") || t == "(" || t == "!" || t == ",") {
			expr = true
		}
		if !expr {
			starts = append(starts, args[i])
			continue
		}
		switch t {
		case "-delete":
			acts = true
		case "-exec", "-execdir", "-ok", "-okdir":
			acts = true
			// The command ends at a ;, or at a + right after {}.
			end := i + 1
			for end < len(args) && args[end].Text != ";" && (args[end].Text != "+" || args[end-1].Text != "{}") {
				end++
			}
			run, _ := uses(shellcmd.Command{Args: args[i+1 : end]})
			out = append(out, run...)
			i = end
		case "-fprint", "-fprint0", "-fprintf", "-fls":
			if i+1 < len(args) {
				out = append(out, use{args[i+1], writes})
			}
		}
	}
	if acts {
		out = append(out, all(starts, writes)...)
	}
	return out
}

// gitUses returns the uses of a git command, added to out, and the folder
// -C gives it.
func gitUses(args []shellcmd.Word, out []use) ([]use, *shellcmd.Word) {
	var dir *shellcmd.Word
	i := 0
	for i < len(args) {
		t := args[i].Text
		switch {
		case t == "-C" && i+1 < len(args):
			dir = &args[i+1]
			i += 2
			continue
		case t == "-c" || t == "--git-dir" || t == "--work-tree" || t == "--namespace" || t == "--exec-path" && i+1 < len(args) && !strings.HasPrefix(args[i+1].Text, "-"):
			i += 2
			continue
		case strings.HasPrefix(t, "-"):
			i++
			continue
		}
		break
	}
	if i >= len(args) {
		return out, dir
	}
	sub, rest := args[i].Text, args[i+1:]
	has := func(opts ...string) bool {
		return slices.ContainsFunc(rest, func(w shellcmd.Word) bool { return slices.Contains(opts, w.Text) })
	}
	switch sub {
	case "checkout", "checkout-index":
		out = append(out, all(operands(rest, set("-b", "-B", "--orphan")), removes)...)
	case "restore":
		if has("--staged", "-S") && !has("--worktree", "-W") {
			break // only the index changes
		}
		out = append(out, all(operands(rest, set("-s", "--source")), removes)...)
	case "rm":
		out = append(out, all(operands(rest, nil), removes)...)
	case "mv":
		out = append(out, copies("mv", rest, removes)...)
	case "clean":
		if has("-n", "--dry-run") {
			break
		}
		ops := operands(rest, set("-e", "--exclude"))
		if len(ops) == 0 {
			ops = []shellcmd.Word{{Text: "."}}
		}
		out = append(out, all(ops, removes)...)
	}
	return out, dir
}

// checkBash returns why command must not run in cwd, or "".
func (c *Checker) checkBash(command, cwd string) string {
	var instruction string // an instruction file the command writes
	commands, words := 0, 0
	for cmd := range shellcmd.Split(command) {
		if commands++; commands > maxCommands {
			return tooLong
		}
		us, gitDir := uses(cmd)
		if len(us) == 0 {
			continue
		}
		dirs := cmd.Dirs
		if gitDir != nil {
			dirs = append(slices.Clone(dirs), *gitDir)
		}
		if len(dirs) > maxDirs {
			return tooLong
		}
		for _, base := range c.folders(cwd, dirs) {
			for _, u := range us {
				for _, p := range c.paths(base, u.word) {
					if words++; words > maxWords {
						return tooLong
					}
					switch pl := c.placeOf(p); {
					case pl == isLedger && u.how >= writes:
						return shellLedgerReason
					case pl == inState && u.how >= writes:
						return shellStateReason
					case pl == above && u.how == removes:
						return shellAboveReason
					}
					if instruction == "" && u.how == writes && c.isInstruction(p) {
						instruction = c.display(p)
					}
				}
			}
		}
	}
	if instruction != "" {
		return c.checkSecret("this command, which writes to "+instruction, command)
	}
	return ""
}

// paths returns the absolute paths word may name, run in the folder base:
// none when it is built when the command runs, and for a pattern, those
// of the protected files and folders it matches.
func (c *Checker) paths(base string, w shellcmd.Word) []string {
	if w.Dynamic {
		return nil
	}
	text, pattern := w.Text, w.Pattern
	if w.Home {
		if c.home == "" {
			return nil
		}
		text = c.home + text[1:]
		if pattern != "" {
			pattern = escapeMeta(c.home) + pattern[1:]
		}
	}
	if pattern == "" {
		if !filepath.IsAbs(text) && base != "" {
			text = base + string(filepath.Separator) + text
		}
		return []string{text}
	}
	if !filepath.IsAbs(text) {
		if base == "" {
			return nil
		}
		pattern = escapeMeta(base) + "/" + pattern
	}
	pattern = filepath.Clean(pattern)
	var out []string
	for _, t := range c.globTargets() {
		if ok, _ := filepath.Match(pattern, t); ok {
			out = append(out, t)
		}
	}
	return out
}

// folders returns the folders a command may run in, from cwd and the
// folders cd moved to before it. A cd to a folder that does not exist
// fails, and the shell stays where it was. A cd to a folder the check
// cannot know may have led back to any folder the shell was in before.
func (c *Checker) folders(cwd string, dirs []shellcmd.Word) []string {
	if len(dirs) == 0 {
		return []string{cwd}
	}
	// The key holds how each folder was written, not only its text: '~/x'
	// and ~/x, or '$x' and $x, lead to different folders.
	var b strings.Builder
	b.WriteString(cwd)
	for _, d := range dirs {
		b.WriteByte(0)
		switch {
		case d.Dynamic:
			b.WriteByte('d')
		case d.Home:
			b.WriteByte('h')
		default:
			b.WriteByte('w')
		}
		b.WriteString(d.Text)
	}
	key := b.String()
	if f, ok := c.folderCache[key]; ok {
		return f
	}
	current := []string{cwd}
	seen := []string{cwd}
	for _, d := range dirs {
		text := d.Text
		if d.Home && c.home != "" {
			text = c.home + text[1:]
		}
		if d.Dynamic || d.Home && c.home == "" {
			current = slices.Clone(seen)
			continue
		}
		var next []string
		for _, f := range current {
			to := text
			if !filepath.IsAbs(to) {
				to = filepath.Join(f, to)
			}
			if isDir(to) {
				f = to
			}
			if !slices.Contains(next, f) {
				next = append(next, f)
			}
		}
		current = next
		for _, f := range current {
			if !slices.Contains(seen, f) {
				seen = append(seen, f)
			}
		}
	}
	c.folderCache[key] = current
	return current
}
