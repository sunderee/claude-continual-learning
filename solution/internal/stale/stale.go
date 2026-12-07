package stale

import (
	"bufio"
	"bytes"
	"encoding/json/v2"
	"errors"
	"io"
	"io/fs"
	"iter"
	"os"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// maxFile is the most bytes of an instruction file, package.json or
// Makefile that are read; a larger file is skipped.
const maxFile = 1 << 20

// maxRules is the most files under .claude/rules that are scanned.
const maxRules = 200

// Finding is a line of an instruction file that names what no longer
// exists.
type Finding struct {
	File string // the instruction file, relative to the project's root
	Line int    // counted from 1
	Ref  string // the text in backticks
	Why  string // what is missing, naming Ref
}

// Project holds what references are checked against: the files under the
// project's root, the scripts of its package.json and the targets of its
// Makefile. Nothing outside the root is looked at.
type Project struct {
	root *os.Root
	// scripts holds package.json's scripts; nil when there is no
	// package.json, and unknown when one cannot be read.
	scripts map[string]bool
	// targets holds the Makefile's targets; nil when there is no
	// Makefile, and unknown when any target may exist.
	targets map[string]bool
	unknown struct{ scripts, targets bool }
}

// Open reads the project whose root folder is dir.
func Open(dir string) (*Project, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	p := &Project{root: root}
	p.readScripts()
	p.readTargets()
	return p, nil
}

// Close releases the project's root folder.
func (p *Project) Close() error { return p.root.Close() }

// readFile returns the file name under the root, or nil and an error.
func (p *Project) readFile(name string) ([]byte, error) {
	f, err := p.root.Open(name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxFile+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxFile {
		return nil, errors.New("too large")
	}
	return data, nil
}

func (p *Project) readScripts() {
	data, err := p.readFile("package.json")
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	var pkg struct {
		Scripts map[string]any `json:"scripts"`
	}
	if err != nil || json.Unmarshal(data, &pkg) != nil {
		p.unknown.scripts = true
		return
	}
	p.scripts = map[string]bool{}
	for name := range pkg.Scripts {
		p.scripts[name] = true
	}
}

// target is a line of a Makefile that makes targets: names, then a colon
// that does not start an assignment.
var target = regexp.MustCompile(`^([^\s:#=][^:=]*?)\s*::?(?:[^=]|$)`)

func (p *Project) readTargets() {
	var data []byte
	var err error
	for _, name := range []string{"GNUmakefile", "makefile", "Makefile"} {
		if data, err = p.readFile(name); !errors.Is(err, fs.ErrNotExist) {
			break
		}
	}
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		p.unknown.targets = true
		return
	}
	p.targets = map[string]bool{}
	for line := range strings.Lines(string(data)) {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "include ") || strings.HasPrefix(trimmed, "-include ") || strings.HasPrefix(trimmed, "sinclude ") {
			p.unknown.targets = true // the included file may make any target
		}
		if strings.HasPrefix(line, "\t") {
			continue // a recipe
		}
		m := target.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		for name := range strings.FieldsSeq(m[1]) {
			if strings.ContainsAny(name, "%$") {
				p.unknown.targets = true // a pattern or a variable may make any target
			}
			p.targets[name] = true
		}
	}
}

// Check returns why ref, the text of a reference such as a path or a
// command, no longer holds, and true; or "" and false when it holds, or is
// not something of the project's the program checks. Paths are read from
// the project's root and never outside it; commands are checked when they
// run a script of package.json through npm, pnpm or yarn, or a target of
// the Makefile through make.
func (p *Project) Check(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if words := strings.Fields(ref); len(words) > 1 {
		return p.command(ref, words)
	}
	if !isPath(ref) {
		return "", false
	}
	name := strings.TrimPrefix(ref, "./")
	_, err := p.root.Stat(strings.TrimSuffix(name, "/"))
	if !errors.Is(err, fs.ErrNotExist) {
		return "", false // there, or not to be looked at
	}
	if !strings.Contains(name, "/") || hasExtension(path.Base(strings.TrimSuffix(name, "/"))) {
		return "`" + ref + "` does not exist", true
	}
	// A path without an extension, such as and/or or feature/x, counts as
	// the project's only when its first folder is there.
	first, _, _ := strings.Cut(name, "/")
	if _, err := p.root.Stat(first); err != nil {
		return "", false
	}
	return "`" + ref + "` does not exist", true
}

// builtins are the commands of pnpm and yarn that run no script of the
// same name.
var builtins = map[string]bool{
	"add": true, "audit": true, "bin": true, "cache": true, "config": true, "create": true, "dedupe": true,
	"deploy": true, "dlx": true, "env": true, "exec": true, "fetch": true, "help": true, "i": true, "import": true,
	"info": true, "init": true, "install": true, "licenses": true, "link": true, "list": true, "login": true,
	"logout": true, "ls": true, "node": true, "outdated": true, "pack": true, "patch": true, "prune": true,
	"publish": true, "rebuild": true, "remove": true, "rm": true, "root": true, "run": true, "self-update": true,
	"setup": true, "store": true, "unlink": true, "up": true, "update": true, "upgrade": true, "version": true,
	"why": true, "workspace": true, "workspaces": true,
}

// command checks a command that runs a script or a target.
func (p *Project) command(ref string, words []string) (string, bool) {
	tool, rest := words[0], words[1:]
	var script string
	switch {
	case tool == "make":
		return p.target(ref, rest)
	case tool != "npm" && tool != "pnpm" && tool != "yarn":
		return "", false
	case rest[0] == "run" || rest[0] == "run-script":
		if len(rest) < 2 {
			return "", false
		}
		script = rest[1]
	case tool == "npm" && (rest[0] == "test" || rest[0] == "t"):
		script = "test"
	case tool != "npm" && !builtins[rest[0]] && !strings.HasPrefix(rest[0], "-"):
		script = rest[0]
	default:
		return "", false
	}
	switch {
	case strings.HasPrefix(script, "-") || p.unknown.scripts || p.scripts == nil:
		// With no package.json at the root, the script may be a
		// subfolder's, as in a monorepo.
		return "", false
	case !p.scripts[script]:
		return "`" + ref + "` runs the script " + script + ", which package.json does not have", true
	}
	return "", false
}

// target checks the target a make command names: its first argument that
// is no option, no option's value and no assignment. A command that reads
// another folder's Makefile, or another Makefile, is not checked, since
// that file may have any target.
func (p *Project) target(ref string, args []string) (string, bool) {
	name := ""
	for i := 0; i < len(args) && name == ""; i++ {
		a := args[i]
		option, _, _ := strings.Cut(a, "=")
		switch {
		case makeElsewhere[option] || strings.HasPrefix(a, "-C") || strings.HasPrefix(a, "-f") && !strings.HasPrefix(a, "--"):
			return "", false
		case makeValued[a]:
			i++ // the value
		case (a == "-j" || a == "-l") && i+1 < len(args) && isNumber(args[i+1]):
			i++
		case strings.HasPrefix(a, "-") || strings.Contains(a, "="):
		default:
			name = a
		}
	}
	switch {
	case name == "" || p.unknown.targets || p.targets == nil:
		// With no Makefile at the root, the target may be a subfolder's.
		return "", false
	case !p.targets[name]:
		return "`" + ref + "` runs the target " + name + ", which the Makefile does not have", true
	}
	return "", false
}

// makeElsewhere are the options of make that name another folder or
// Makefile; makeValued, those that take a value in the next word.
var (
	makeElsewhere = map[string]bool{"--directory": true, "--file": true, "--makefile": true}
	makeValued    = map[string]bool{"-I": true, "-o": true, "-W": true, "--include-dir": true, "--old-file": true,
		"--assume-old": true, "--what-if": true, "--new-file": true, "--assume-new": true}
)

// isNumber reports whether s is a run of digits.
func isNumber(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// extensions are those of the files a project's instructions name. A dot
// followed by anything else, as in fmt.Println or user.name, is no file.
var extensions = map[string]bool{}

func init() {
	for e := range strings.FieldsSeq(`md mdx txt rst json jsonc yaml yml toml ini cfg conf xml csv env lock
		js mjs cjs jsx ts mts cts tsx vue svelte astro css scss sass less html htm
		go mod sum py rb rs java kt kts swift c h cc cpp hpp m mm cs fs php ex exs erl dart lua r scala clj
		sh bash zsh fish ps1 bat sql graphql gql proto tf tfvars hcl gradle ipynb dockerfile example sample`) {
		extensions[e] = true
	}
}

// hasExtension reports whether name ends in the extension of a file:
// .md in README.md. A capitalised name ending in .js, such as Node.js, is
// a product.
func hasExtension(name string) bool {
	base, ext, ok := strings.CutLast(name, ".")
	if !ok || base == "" || !extensions[strings.ToLower(ext)] {
		return false
	}
	return !strings.EqualFold(ext, "js") || !unicode.IsUpper(rune(base[0]))
}

// PathOf returns the path ref names, relative to the project's root and
// without a leading ./ or a trailing /, and true; or "" and false when ref
// does not read as a path of the project, as Check reads it.
func PathOf(ref string) (string, bool) {
	ref = strings.TrimSpace(ref)
	if !isPath(ref) {
		return "", false
	}
	return strings.TrimSuffix(strings.TrimPrefix(ref, "./"), "/"), true
}

// isPath reports whether ref reads as a path of the project: one word,
// relative, no URL, glob, variable or option, with a slash, an extension
// or a leading dot.
func isPath(ref string) bool {
	switch {
	case ref == "" || strings.ContainsAny(ref, " \t*?[]{}<>|;&:=$~@\"'`\\,()!#%^"):
		return false
	case strings.HasPrefix(ref, "/") || strings.HasPrefix(ref, "-") || strings.HasPrefix(ref, "www."):
		return false
	case strings.HasPrefix(ref, "../") || strings.Contains(ref, "/../") || ref == "..":
		return false // outside the root, or not where it reads
	}
	name := strings.TrimSuffix(strings.TrimPrefix(ref, "./"), "/")
	if name == "" || name == "." {
		return false
	}
	last := path.Base(name)
	if strings.HasPrefix(last, ".") && len(last) > 1 && unicode.IsLetter(rune(last[1])) {
		return true // a dotfile, as .env or .github
	}
	return strings.Contains(name, "/") || hasExtension(last)
}

// instructionFiles are the instruction files at fixed places that are
// scanned, besides the .md files under .claude/rules.
var instructionFiles = []string{"CLAUDE.md", "CLAUDE.local.md", ".claude/CLAUDE.md"}

// Instructions returns the lines of the project's instruction files that
// name, in backticks, a path, script or target that no longer exists:
// CLAUDE.md, CLAUDE.local.md, .claude/CLAUDE.md and the .md files under
// .claude/rules, by file and line. Fenced code is skipped, and so is a
// file that is not text.
func (p *Project) Instructions() []Finding {
	var out []Finding
	seen := map[string]checked{}
	for name, data := range p.instructions() {
		out = append(out, p.scan(name, data, seen)...)
	}
	return out
}

// instructions yields the instruction files the project has, by name in
// order, with what each holds: CLAUDE.md, CLAUDE.local.md,
// .claude/CLAUDE.md and the .md files under .claude/rules. A file that is
// not text, or too large, is left out.
func (p *Project) instructions() iter.Seq2[string, []byte] {
	files := slices.Clone(instructionFiles)
	_ = fs.WalkDir(p.root.FS(), ".claude/rules", func(name string, d fs.DirEntry, err error) error {
		if err != nil {
			return fs.SkipDir // a folder that cannot be read is skipped
		}
		if len(files) >= len(instructionFiles)+maxRules {
			return fs.SkipAll
		}
		if d.Type().IsRegular() && strings.HasSuffix(name, ".md") {
			files = append(files, name)
		}
		return nil
	})
	slices.Sort(files)
	return func(yield func(string, []byte) bool) {
		for _, name := range files {
			data, err := p.readFile(name)
			if err != nil || bytes.IndexByte(data, 0) >= 0 {
				continue
			}
			if !yield(name, data) {
				return
			}
		}
	}
}

// A Line is a line of an instruction file.
type Line struct {
	File   string // as Finding names it
	Number int    // counted from 1
	// Text is what the line says: without a list marker such as - or 1.,
	// and with each run of white space made one space.
	Text string
}

// FindLine returns the line of an instruction file that says text, as a
// Line's Text, ignoring letter case, a list marker and how white space is
// laid out. Lines in fenced code are not rules, and are not found.
func (p *Project) FindLine(text string) (Line, bool) {
	want := prose(text)
	if want == "" {
		return Line{}, false
	}
	for name, data := range p.instructions() {
		for n, line := range proseLines(name, data) {
			if t := prose(line); strings.EqualFold(t, want) {
				return Line{File: name, Number: n, Text: t}, true
			}
		}
	}
	return Line{}, false
}

// Lines yields the lines of the project's instruction files that say
// something, outside fenced code, as Line gives them, file by file in
// order.
func (p *Project) Lines() iter.Seq[Line] {
	return func(yield func(Line) bool) {
		for name, data := range p.instructions() {
			for n, line := range proseLines(name, data) {
				if t := prose(line); t != "" && !yield(Line{File: name, Number: n, Text: t}) {
					return
				}
			}
		}
	}
}

// listMarker matches the marker of an item of a Markdown list.
var listMarker = regexp.MustCompile(`^(?:[-*+]|[0-9]{1,9}[.)])\s+`)

// prose returns what line says, as a Line's Text.
func prose(line string) string {
	line = strings.Join(strings.Fields(line), " ")
	return listMarker.ReplaceAllString(line, "")
}

// proseLines yields the lines of data, the file name, that are outside
// fenced code and, in a file under .claude/rules, outside the frontmatter
// it may start with, with their numbers.
func proseLines(name string, data []byte) iter.Seq2[int, string] {
	return func(yield func(int, string) bool) {
		fence := ""
		front := 0
		if strings.HasPrefix(name, ".claude/rules/") {
			front = frontmatter(data)
		}
		sc := bufio.NewScanner(bytes.NewReader(data))
		sc.Buffer(nil, maxFile+1)
		for n := 1; sc.Scan(); n++ {
			line := sc.Text()
			if n <= front {
				continue
			}
			if mark := fenceMark(line); mark != "" {
				switch {
				case fence == "":
					fence = mark
				case strings.HasPrefix(mark, fence[:1]) && len(mark) >= len(fence):
					fence = ""
				}
				continue
			}
			if fence == "" && !yield(n, line) {
				return
			}
		}
	}
}

// frontmatter returns the number of the line that closes the YAML
// frontmatter data starts with, as the paths: of a file under
// .claude/rules, or 0 when it has none: its first line is ---, and a later
// line --- closes it.
func frontmatter(data []byte) int {
	n := 0
	for line := range bytes.Lines(data) {
		n++
		line = bytes.TrimRight(line, " \t\r\n")
		switch {
		case n == 1 && !bytes.Equal(line, []byte("---")):
			return 0
		case n > 1 && bytes.Equal(line, []byte("---")):
			return n
		}
	}
	return 0
}

// A File is an instruction file of the project.
type File struct {
	Name  string // as Finding names it
	Lines int    // how many lines it holds
}

// Files returns the project's instruction files, as Instructions reads
// them, in order, with how many lines each holds.
func (p *Project) Files() []File {
	var out []File
	for name, data := range p.instructions() {
		n := bytes.Count(data, []byte("\n"))
		if len(data) > 0 && data[len(data)-1] != '\n' {
			n++
		}
		out = append(out, File{Name: name, Lines: n})
	}
	return out
}

type checked struct {
	why     string
	missing bool
}

// scan returns the findings of one instruction file.
func (p *Project) scan(name string, data []byte, seen map[string]checked) []Finding {
	var out []Finding
	for n, line := range proseLines(name, data) {
		for _, ref := range spans(line) {
			c, ok := seen[ref]
			if !ok {
				c.why, c.missing = p.Check(ref)
				seen[ref] = c
			}
			if c.missing {
				out = append(out, Finding{File: name, Line: n, Ref: ref, Why: c.why})
			}
		}
	}
	return out
}

// fenceMark returns the run of ``` or ~~~ that opens or closes a fence on
// line, or "".
func fenceMark(line string) string {
	t := strings.TrimLeft(line, " ")
	if len(line)-len(t) > 3 {
		return ""
	}
	for _, c := range []string{"`", "~"} {
		n := len(t) - len(strings.TrimLeft(t, c))
		if n >= 3 {
			return t[:n]
		}
	}
	return ""
}

// spans returns the text of the code spans of line: between runs of
// backticks of the same length, as Markdown reads them.
func spans(line string) []string {
	var out []string
	for {
		i := strings.IndexByte(line, '`')
		if i < 0 {
			return out
		}
		line = line[i:]
		n := len(line) - len(strings.TrimLeft(line, "`"))
		mark := line[:n]
		rest := line[n:]
		j := strings.Index(rest, mark)
		for j >= 0 && j+n < len(rest) && rest[j+n] == '`' {
			k := strings.Index(rest[j+n:], mark)
			if k < 0 {
				j = -1
				break
			}
			j += n + k
		}
		if j < 0 {
			line = rest
			continue
		}
		if text := strings.TrimSpace(rest[:j]); text != "" {
			out = append(out, text)
		}
		line = rest[j+n:]
	}
}
