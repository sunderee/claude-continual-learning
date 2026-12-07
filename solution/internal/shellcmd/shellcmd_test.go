package shellcmd_test

import (
	"fmt"
	"iter"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
)

// plain matches a word that renders without quotes: printable ASCII
// without spaces, double quotes and backslashes.
var plain = regexp.MustCompile(`^[!#-\[\]-~]+$`)

// word renders w for a test table: its text, quoted unless plain, inside
// {{ }} when it is dynamic, glob( ) around its pattern when it is one, and
// home( ) around that when it starts with the home folder.
func word(w shellcmd.Word) string {
	s := w.Text
	if !plain.MatchString(s) {
		s = strconv.Quote(s)
	}
	if w.Dynamic {
		return "{{" + s + "}}"
	}
	if w.Pattern != "" {
		s = "glob(" + w.Pattern + ")"
	}
	if w.Home {
		s = "home(" + s + ")"
	}
	return s
}

// render renders a command for a test table: an @ before each folder it
// runs in, then its words, then its redirections.
func render(c shellcmd.Command) string {
	var parts []string
	for _, d := range c.Dirs {
		parts = append(parts, "@"+word(d))
	}
	for _, a := range c.Args {
		parts = append(parts, word(a))
	}
	for _, r := range c.Redirects {
		parts = append(parts, r.Op+word(r.Target))
	}
	return strings.Join(parts, " ")
}

func renderAll(cmds iter.Seq[shellcmd.Command]) []string {
	out := []string{}
	for c := range cmds {
		out = append(out, render(c))
	}
	return out
}

// contains reports whether cmds has a command that renders as want.
func contains(cmds iter.Seq[shellcmd.Command], want string) bool {
	return slices.Contains(renderAll(cmds), want)
}

type splitCase struct {
	line string
	want []string
}

func checkSplit(t *testing.T, tests []splitCase) {
	t.Helper()
	for _, tt := range tests {
		got := renderAll(shellcmd.Split(tt.line))
		if !slices.Equal(got, tt.want) {
			t.Errorf("Split(%q)\n got %q\nwant %q", tt.line, got, tt.want)
		}
		for c := range shellcmd.Split(tt.line) {
			if err := checkWords(c); err != nil {
				t.Errorf("Split(%q): %v", tt.line, err)
			}
		}
	}
}

// checkWords returns an error for a word of c that breaks what Word
// promises: a word made when the line runs has no pattern and does not
// start with the home folder.
func checkWords(c shellcmd.Command) error {
	words := slices.Concat(c.Args, c.Dirs)
	for _, r := range c.Redirects {
		words = append(words, r.Target)
	}
	for _, w := range words {
		if w.Dynamic && (w.Pattern != "" || w.Home) {
			return fmt.Errorf("word %q is dynamic and has a pattern %q or home %v", w.Text, w.Pattern, w.Home)
		}
	}
	return nil
}

func TestSplitWords(t *testing.T) {
	checkSplit(t, []splitCase{
		{"", []string{}},
		{" \t\n ", []string{}},
		{"rm -f LEARNINGS.md", []string{"rm -f LEARNINGS.md"}},
		{`echo "a b" 'c d' e\ f`, []string{`echo "a b" "c d" "e f"`}},
		{`r''m x`, []string{"rm x"}},
		{`\rm x`, []string{"rm x"}},
		{`"r"m x`, []string{"rm x"}},
		{`rm LEARN'INGS'.md`, []string{"rm LEARNINGS.md"}},
		{`rm LEARNINGS\.md`, []string{"rm LEARNINGS.md"}},
		{"rm LEARN\\\nINGS.md", []string{"rm LEARNINGS.md"}},
		{"rm \\\n  x", []string{"rm x"}},
		{"rm x{1..3} y{a,b} z{a}", []string{"rm {{x{1..3}}} {{y{a,b}}} z{a}"}},
		{"rm ~/$x*.md", []string{"rm {{~/$x*.md}}"}},
		{"echo \"LEARN\\\nINGS.md\"", []string{"echo LEARNINGS.md"}},
		{"echo \"$'a'\" \"x$\"y", []string{"echo $'a' x$y"}},
		{"rm $$.tmp $1 $@", []string{"rm {{$$.tmp}} {{$1}} {{$@}}"}},
		{"rm $'\\x4cEARNINGS.md' $'\\x4CEARNINGS.md' $'\\114EARNINGS.md'", []string{"rm LEARNINGS.md LEARNINGS.md LEARNINGS.md"}},
		{`echo "a\"b" "a\$b" "a\\b" "a\xb"`, []string{`echo "a\"b" a$b "a\\b" "a\\xb"`}},
		{`echo 'it'"'"'s'`, []string{`echo it's`}},
		{`echo 'a\b'`, []string{`echo "a\\b"`}},
		{`echo $'a\'b' $'a\nb' $"c"`, []string{`echo a'b "a\nb" c`}},
		{`echo '$x' \$x`, []string{`echo $x $x`}},
		{`echo $ a$`, []string{`echo $ a$`}},
		{`echo ""`, []string{`echo ""`}},
		{"echo x # > LEARNINGS.md", []string{"echo x"}},
		{"echo a#b", []string{"echo a#b"}},
		{"# rm x\nls", []string{"ls"}},
		{"echo x;#c\nls", []string{"echo x", "ls"}},
		{`echo '#' "#"`, []string{`echo # #`}},
	})
}

func TestSplitSeparators(t *testing.T) {
	checkSplit(t, []splitCase{
		{"a && b || c; d | e |& f & g", []string{"a", "b", "c", "d", "e", "f", "g"}},
		{"a\nb\r\nc", []string{"a", "b", "c"}},
		{"a;;b", []string{"a", "b"}},
		{"rm x|rm y", []string{"rm x", "rm y"}},
		{"a;&b;;&c", []string{"a", "b", "c"}},
		{"a&&b", []string{"a", "b"}},
		{"a ; ; b", []string{"a", "b"}},
		{"! rm x", []string{"rm x"}},
		{"if [ -f x ]; then rm x; elif true; then :; else rm y; fi", []string{"[ -f x ]", "rm x", "true", ":", "rm y"}},
		{"while read l; do rm \"$l\"; done", []string{"read l", "rm {{$l}}"}},
		{"for f in *.md; do cat \"$f\"; done", []string{"for f in glob(*.md)", "cat {{$f}}"}},
		{"{ rm x; }", []string{"rm x"}},
		{"f() { rm x; }", []string{"f", "rm x"}},
		{"case $x in a) rm y;; esac", []string{"case {{$x}} in a", "rm y"}},
	})
}

func TestSplitRedirects(t *testing.T) {
	checkSplit(t, []splitCase{
		{"echo x > out", []string{"echo x >out"}},
		{"echo x>out", []string{"echo x >out"}},
		{"echo x >> out", []string{"echo x >>out"}},
		{"echo x >| out", []string{"echo x >|out"}},
		{"echo x &> out", []string{"echo x &>out"}},
		{"echo x &>> out", []string{"echo x &>>out"}},
		{"cat <> out", []string{"cat <>out"}},
		{"cat < in", []string{"cat <in"}},
		{"cmd 2> err 2>>err2 1>out", []string{"cmd >err >>err2 >out"}},
		{"cmd 2>&1 >&2 <&3 >&- 1>&2", []string{"cmd"}},
		{"cmd >&out", []string{"cmd >&out"}},
		{"echo x '2'>out {x-y}>out2", []string{"echo x 2 {x-y} >out >out2"}},
		{"echo x >& ''", []string{`echo x >&""`}},
		{"cmd {fd}>out", []string{"cmd >out"}},
		{">out echo x", []string{"echo x >out"}},
		{"> out", []string{">out"}},
		{": > out", []string{": >out"}},
		{"echo x 2 > out", []string{"echo x 2 >out"}},
		{"echo x a2>out", []string{"echo x a2 >out"}},
		{`echo x > "a b"`, []string{`echo x >"a b"`}},
		{"echo x > $f", []string{"echo x >{{$f}}"}},
		// zsh writes with these, where bash would read a file named !x.
		{"echo x >! out", []string{"echo x >!out"}},
		{"echo x >>! out", []string{"echo x >>!out"}},
		{"echo x >>| out", []string{"echo x >>|out"}},
		{"echo x &>| out", []string{"echo x &>|out"}},
		{"A=1 > out", []string{">out"}},
		{"A=1", []string{}},
	})
}

func TestSplitHereDocuments(t *testing.T) {
	checkSplit(t, []splitCase{
		{"cat <<EOF > out\nrm LEARNINGS.md\nEOF\nls", []string{"cat >out", "ls"}},
		{"cat << EOF\nrm x\nEOF\nls", []string{"cat", "ls"}},
		{"cat <<'EOF'\nrm x $(rm y)\nEOF\nls", []string{"cat", "ls"}},
		{"cat <<\"E O\"\nrm x\nE O\nls", []string{"cat", "ls"}},
		{"cat <<-EOF\n\trm x\n\tEOF\nls", []string{"cat", "ls"}},
		{"cat <<EOF\nrm x\n EOF\nEOF\nls", []string{"cat", "ls"}},
		{"cat <<A <<B\nrm a\nA\nrm b\nB\nls", []string{"cat", "ls"}},
		{"cat <<A; rm x\nbody\nA\nls", []string{"cat", "rm x", "ls"}},
		{"cat <<EOF\nrm x", []string{"cat"}},
		{"cat <<EOF\nit's\nEOF\nrm y", []string{"cat", "rm y"}},
		{`cat <<< "rm x"`, []string{"cat"}},
		{"x=$(cat <<EOF\nrm y\nEOF\n)", []string{"cat"}},
		{"cat <<EOF\r\nrm a\r\nEOF\r\nrm x", []string{"cat", "rm x"}},
		// The shell runs the substitutions in the body when its delimiter is not quoted.
		{"cat <<EOF > out\n$(rm x)\nEOF\nls", []string{"rm x", "cat >out", "ls"}},
		{"cat <<EOF\na `rm x` b\nEOF", []string{"rm x", "cat"}},
		{"cat <<EOF\n${y:-$(rm x)}\nEOF", []string{"rm x", "cat"}},
		{"cat <<EOF\n$(rm x\nrm y)\nEOF", []string{"rm x", "rm y", "cat"}},
		{"cat <<-EOF\n\t$(rm x)\n\tEOF\nls", []string{"rm x", "cat", "ls"}},
		{"cat <<A <<'B'\n$(rm a)\nA\n$(rm b)\nB\nls", []string{"rm a", "cat", "ls"}},
		{"cat <<EOF\n\\$(rm x) \\`rm y\\` \"$(rm z)\"\nEOF", []string{"rm z", "cat"}},
		{"cat <<E\"OF\"\n$(rm x)\nEOF", []string{"cat"}},
		{"cat <<\\EOF\n$(rm x)\nEOF", []string{"cat"}},
		{"cd sub; cat <<EOF\n$(rm x)\nEOF", []string{"cd sub", "@sub rm x", "@sub cat"}},
	})
}

func TestSplitSubstitutions(t *testing.T) {
	checkSplit(t, []splitCase{
		{"echo $(rm x)", []string{"rm x", `echo {{"$(rm x)"}}`}},
		{"echo `rm x`", []string{"rm x", "echo {{\"`rm x`\"}}"}},
		{"echo \"$(rm x)\"", []string{"rm x", `echo {{"$(rm x)"}}`}},
		{"echo \"`rm x`\"", []string{"rm x", "echo {{\"`rm x`\"}}"}},
		{"echo $(echo $(rm x))", []string{"rm x", `echo {{"$(rm x)"}}`, `echo {{"$(echo $(rm x))"}}`}},
		{"echo `echo \\`rm x\\``", []string{"rm x", "echo {{\"`rm x`\"}}", "echo {{\"`echo \\\\`rm x\\\\``\"}}"}},
		{"diff <(cat a) b", []string{"cat a", "diff {{\"<(cat a)\"}} b"}},
		{"tee >(cat > out)", []string{"cat >out", "tee {{\">(cat > out)\"}}"}},
		{"echo $((1+2)) $((x))", []string{"echo {{$((1+2))}} {{$((x))}}"}},
		{"echo ${x:-y} $x/y \"$x\" ${#x}", []string{"echo {{${x:-y}}} {{$x/y}} {{$x}} {{${#x}}}"}},
		{"echo $(rm x", []string{"rm x", "echo {{\"$(rm x\"}}"}},
		{"rm x) ; rm y", []string{"rm x", "rm y"}},
		{"$(rm x) y", []string{"rm x", `{{"$(rm x)"}} y`}},
		{"echo a`rm x`", []string{"rm x", "echo {{\"a`rm x`\"}}"}},
		{"echo `rm \\$x`", []string{"rm {{$x}}", "echo {{\"`rm \\\\$x`\"}}"}},
		{"echo $(case x in a) rm y;; esac)", []string{"case x in a", "rm y", `echo {{"$(case x in a) rm y;; esac)"}}`}},
		// The shell runs the substitutions inside a parameter or an arithmetic expansion.
		{"echo ${x:-$(rm a)}", []string{"rm a", `echo {{"${x:-$(rm a)}"}}`}},
		{"echo \"${x:-`rm a`}\"", []string{"rm a", "echo {{\"${x:-`rm a`}\"}}"}},
		{"echo ${x:-${y:-$(rm a)}}", []string{"rm a", `echo {{"${x:-${y:-$(rm a)}}"}}`}},
		{"echo $(( $(rm a) + 1 ))", []string{"rm a", `echo {{"$(( $(rm a) + 1 ))"}}`}},
		{"echo $(( `rm a` ))", []string{"rm a", "echo {{\"$(( `rm a` ))\"}}"}},
		{"echo $(( $((1)) + $(rm a) ))", []string{"rm a", `echo {{"$(( $((1)) + $(rm a) ))"}}`}},
		{"echo ${x:-\\$(rm a)}", []string{`echo {{"${x:-\\$(rm a)}"}}`}},
	})
}

func TestSplitDirs(t *testing.T) {
	checkSplit(t, []splitCase{
		{"cd sub && rm x", []string{"cd sub", "@sub rm x"}},
		{"cd a; cd b; rm x", []string{"cd a", "@a cd b", "@a @b rm x"}},
		{"(cd sub; rm x); rm y", []string{"cd sub", "@sub rm x", "rm y"}},
		{"(cd sub && (cd a); rm x); rm y", []string{"cd sub", "@sub cd a", "@sub rm x", "rm y"}},
		{"cd sub | rm x", []string{"cd sub", "rm x"}},
		{"rm x | cd sub; rm y", []string{"rm x", "cd sub", "rm y"}},
		{"cd sub & rm x", []string{"cd sub", "rm x"}},
		{"cd; rm x", []string{"cd", "@home(~) rm x"}},
		{"cd ~/a; rm x", []string{"cd home(~/a)", "@home(~/a) rm x"}},
		{"cd -; rm x", []string{"cd -", "@{{-}} rm x"}},
		{"case x in a) true;; esac; (cd a); rm y", []string{"case x in a", "true", "cd a", "rm y"}},
		{"case x in a) echo $( (cd a); rm y );; esac", []string{"case x in a", "cd a", "rm y", `echo {{"$( (cd a); rm y )"}}`}},
		{"cd sub; echo `rm x`", []string{"cd sub", "@sub rm x", "@sub echo {{\"`rm x`\"}}"}},
		{"cd $D && rm x", []string{"cd {{$D}}", "@{{$D}} rm x"}},
		{"cd -P sub && rm x", []string{"cd -P sub", "@sub rm x"}},
		{"cd -- -x && rm x", []string{"cd -- -x", "@-x rm x"}},
		{"pushd sub; rm x; popd; rm y", []string{"pushd sub", "@sub rm x", "@sub popd", "@sub @{{popd}} rm y"}},
		{"$(cd sub; rm x); rm y", []string{"cd sub", "@sub rm x", "{{\"$(cd sub; rm x)\"}}", "rm y"}},
		{"{ cd sub; rm x; }; rm y", []string{"cd sub", "@sub rm x", "@sub rm y"}},
		{"if cd sub; then rm x; fi", []string{"cd sub", "@sub rm x"}},
		{"env -C sub rm x; rm y", []string{"@sub rm x", "rm y"}},
		// cd through a wrapper that is a program of its own changes no folder.
		{"sudo cd sub; rm x", []string{"cd sub", "rm x"}},
		{"env cd sub; rm x", []string{"cd sub", "rm x"}},
		{"command cd sub; rm x", []string{"cd sub", "@sub rm x"}},
		{"time cd sub; rm x", []string{"cd sub", "@sub rm x"}},
	})
}

func TestSplitWrappers(t *testing.T) {
	checkSplit(t, []splitCase{
		{"sudo rm x", []string{"rm x"}},
		{"sudo -u root -E rm x", []string{"rm x"}},
		{"sudo -- rm x", []string{"rm x"}},
		{"env A=1 B=2 rm x", []string{"rm x"}},
		{"env -i -u A rm x", []string{"rm x"}},
		{"env --unset=A -- rm x", []string{"rm x"}},
		{"env --chdir=sub rm x", []string{"@sub rm x"}},
		{"env -Csub rm x", []string{"@sub rm x"}},
		{"sudo -D sub rm x", []string{"@sub rm x"}},
		{"A+=1 rm x", []string{"rm x"}},
		{"A_B=1 rm x", []string{"rm x"}},
		{"1A=1 rm x", []string{"1A=1 rm x"}},
		{"A=1 B=$(rm y) rm x", []string{"rm y", "rm x"}},
		{"command rm x", []string{"rm x"}},
		{"command -p rm x", []string{"rm x"}},
		{"builtin cd sub; rm x", []string{"cd sub", "@sub rm x"}},
		{"exec rm x", []string{"rm x"}},
		{"exec -a name rm x", []string{"rm x"}},
		{"nohup rm x", []string{"rm x"}},
		{"time rm x", []string{"rm x"}},
		{"time -p rm x", []string{"rm x"}},
		{"nice rm x", []string{"rm x"}},
		{"nice -n 5 rm x", []string{"rm x"}},
		{"nice -5 rm x", []string{"rm x"}},
		{"timeout 5 rm x", []string{"rm x"}},
		{"timeout -s KILL -k 1 5 rm x", []string{"rm x"}},
		{"timeout --signal=KILL 5s rm x", []string{"rm x"}},
		{"stdbuf -oL rm x", []string{"rm x"}},
		{"stdbuf -o L rm x", []string{"rm x"}},
		{"doas rm x", []string{"rm x"}},
		{"doas -u root rm x", []string{"rm x"}},
		{"sudo env A=1 nohup command rm x", []string{"rm x"}},
		{"/usr/bin/sudo /bin/rm x", []string{"/bin/rm x"}},
		{"'sudo' rm x", []string{"rm x"}},
		// A wrapper with nothing to run is the command.
		{"env", []string{"env"}},
		{"env A=1", []string{"env A=1"}},
		{"sudo -v", []string{"sudo -v"}},
		{"time", []string{"time"}},
	})
}

func TestSplitNestedScripts(t *testing.T) {
	checkSplit(t, []splitCase{
		{"bash -c 'rm x'", []string{`bash -c "rm x"`, "rm x"}},
		{"sh -c \"rm x\" arg0 arg1", []string{`sh -c "rm x" arg0 arg1`, "rm x"}},
		{"bash -lc 'cd sub && rm x'", []string{`bash -lc "cd sub && rm x"`, "cd sub", "@sub rm x"}},
		{"bash -o pipefail -c 'rm x'", []string{`bash -o pipefail -c "rm x"`, "rm x"}},
		{"bash -e -c 'rm x'", []string{`bash -e -c "rm x"`, "rm x"}},
		{"/bin/zsh -c 'rm x'", []string{`/bin/zsh -c "rm x"`, "rm x"}},
		{"dash -c 'rm x'", []string{`dash -c "rm x"`, "rm x"}},
		{"bash --norc -c 'rm x'", []string{`bash --norc -c "rm x"`, "rm x"}},
		{"bash --rcfile rc -c 'rm x'", []string{`bash --rcfile rc -c "rm x"`, "rm x"}},
		{"bash -c -- 'rm x'", []string{`bash -c -- "rm x"`, "rm x"}},
		{"bash script.sh", []string{"bash script.sh"}},
		{"bash -c", []string{"bash -c"}},
		{"bash -- -c", []string{"bash -- -c"}},
		{"eval 'rm x'", []string{`eval "rm x"`, "rm x"}},
		{"eval rm x", []string{"eval rm x", "rm x"}},
		{"cd sub && bash -c 'rm x'", []string{"cd sub", `@sub bash -c "rm x"`, "@sub rm x"}},
		{"sudo bash -c 'rm x'", []string{`bash -c "rm x"`, "rm x"}},
		{"bash -c 'cd sub'; rm x", []string{`bash -c "cd sub"`, "cd sub", "rm x"}},
		{"eval 'cd sub'; rm x", []string{`eval "cd sub"`, "cd sub", "@sub rm x"}},
	})
}

func TestSplitPatterns(t *testing.T) {
	checkSplit(t, []splitCase{
		{"rm *.md", []string{"rm glob(*.md)"}},
		{"rm '*'.md", []string{"rm *.md"}},
		{`rm "a"*`, []string{"rm glob(a*)"}},
		{`rm \*x*`, []string{`rm glob(\*x*)`}},
		{`rm '[a]'?`, []string{`rm glob(\[a]?)`}},
		{"rm [ab].md", []string{"rm glob([ab].md)"}},
		{"rm a[*", []string{`rm glob(a\[*)`}},
		{"rm ~/x", []string{"rm home(~/x)"}},
		{"rm ~", []string{"rm home(~)"}},
		{"rm '~/x'", []string{"rm ~/x"}},
		{`rm \~/x`, []string{"rm ~/x"}},
		{"rm ~user/x", []string{"rm {{~user/x}}"}},
		{"rm a~b", []string{"rm a~b"}},
		{"rm ~/*.md", []string{"rm home(glob(~/*.md))"}},
		{"rm {a,b}.md", []string{"rm {{{a,b}.md}}"}},
		{"rm '{a,b}'.md", []string{"rm {a,b}.md"}},
		{"rm $x*", []string{"rm {{$x*}}"}},
	})
}

// TestSplitIsTotal: Split takes any input, ends, and gives words only from
// it. Unclosed quotes, substitutions and here-documents run to the end.
func TestSplitIsTotal(t *testing.T) {
	checkSplit(t, []splitCase{
		{"rm 'x", []string{"rm x"}},
		{`rm "x`, []string{"rm x"}},
		{"rm `x", []string{"x", "rm {{`x}}"}},
		{`rm x\`, []string{`rm "x\\"`}},
		{"rm $'x", []string{"rm x"}},
		{"rm ${x", []string{"rm {{${x}}"}},
		{"rm $((x", []string{"rm {{$((x}}"}},
		{"))) ;; || && rm x", []string{"rm x"}},
		{"rm \x00x \xff", []string{"rm \"\\x00x\" \"\\xff\""}},
	})
}

// TestSplitDepth: nesting is followed to a fixed depth, deeper than any
// command a person writes, and no further, so no input can make Split
// recurse without end.
func TestSplitDepth(t *testing.T) {
	// Shallow nesting is followed.
	line := "rm x"
	for range 4 {
		line = "bash -c " + strconv.Quote(line)
	}
	if got := shellcmd.Split(line); !contains(got, "rm x") {
		t.Errorf("Split did not follow four levels of bash -c: %q", renderAll(got))
	}
	line = strings.Repeat("eval ", 4) + "rm x"
	if got := shellcmd.Split(line); !contains(got, "rm x") {
		t.Errorf("Split did not follow four levels of eval: %q", renderAll(got))
	}
	line = strings.Repeat("echo $(", 4) + "rm x" + strings.Repeat(")", 4)
	if got := shellcmd.Split(line); !contains(got, "rm x") {
		t.Errorf("Split did not follow four levels of $( ): %q", renderAll(got))
	}
	// A nested script as long as the line is read.
	line = "bash -c 'echo " + strings.Repeat("a", 100<<10) + "; rm y'"
	if got := shellcmd.Split(line); !contains(got, "rm y") {
		t.Error("Split did not read a script of 100 KiB in a line of 100 KiB")
	}
	// Nested scripts together are read up to the length of the line and
	// 64 KiB more, and no further, however few levels deep.
	line = `eval 'eval "echo ` + strings.Repeat("a", 20<<10) + `; rm y"'`
	if got := shellcmd.Split(line); !contains(got, "rm y") {
		t.Error("Split did not read two levels of 20 KiB in a line of 20 KiB")
	}
	line = `eval 'eval "echo ` + strings.Repeat("a", 100<<10) + `; rm y"'`
	if got := shellcmd.Split(line); contains(got, "rm y") {
		t.Error("Split read two levels of 100 KiB in a line of 100 KiB")
	}
	// Deeper nesting is not followed.
	line = strings.Repeat("eval ", shellcmd.MaxDepth+1) + "rm x"
	if got := shellcmd.Split(line); contains(got, "rm x") {
		t.Errorf("Split followed eval deeper than MaxDepth: %q", renderAll(got))
	}
	line = strings.Repeat("echo $(", shellcmd.MaxDepth+1) + "rm x" + strings.Repeat(")", shellcmd.MaxDepth+1)
	if got := shellcmd.Split(line); contains(got, "rm x") {
		t.Errorf("Split followed $( ) deeper than MaxDepth: %q", renderAll(got))
	}
}

// TestSplitTooLong: past MaxWords words in all, Split gives one command
// marked TooLong, with nothing else in it, and gives nothing after it.
// Every word counts: arguments, redirection targets, here-document
// delimiters, and the words of nested scripts and here-document bodies.
func TestSplitTooLong(t *testing.T) {
	tests := []struct {
		name    string
		line    string
		tooLong bool
		before  int // commands given before the one marked TooLong, or in all
	}{
		{"MaxWords words", "rm" + strings.Repeat(" x", shellcmd.MaxWords-1), false, 1},
		{"one word more", "rm" + strings.Repeat(" x", shellcmd.MaxWords), true, 0},
		{"over many commands", strings.Repeat("rm x; ", shellcmd.MaxWords/2) + "rm y", true, shellcmd.MaxWords / 2},
		{"redirections", strings.Repeat("> x ", shellcmd.MaxWords+1), true, 0},
		{"here-documents", strings.Repeat("cat <<A ", shellcmd.MaxWords/2+1) + "\n", true, 0},
		{"in bash -c", "bash -c 'rm" + strings.Repeat(" x", shellcmd.MaxWords) + "'", true, 1},
		{"in eval", "eval rm" + strings.Repeat(" x", shellcmd.MaxWords/2), true, 1},
		{"in a substitution", "echo $(rm" + strings.Repeat(" x", shellcmd.MaxWords) + ")", true, 0},
		{"in a here-document body", "cat <<A\n$(rm" + strings.Repeat(" x", shellcmd.MaxWords) + ")\nA\n", true, 0},
		{"a here-document body with its command", "cat" + strings.Repeat(" x", shellcmd.MaxWords/2) + " <<A\n$(rm" + strings.Repeat(" x", shellcmd.MaxWords/2) + ")\nA\n", true, 0},
		{"eval, then more", "eval rm" + strings.Repeat(" x", shellcmd.MaxWords/2) + "; rm y", true, 1},
		{"a quoted here-document body", "cat <<'A'\n$(rm" + strings.Repeat(" x", shellcmd.MaxWords) + ")\nA\n", false, 1},
		{"in quotes, one word", "rm '" + strings.Repeat(" x", shellcmd.MaxWords) + "'", false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var cmds []shellcmd.Command
			for c := range shellcmd.Split(tt.line) {
				cmds = append(cmds, c)
			}
			if len(cmds) == 0 {
				t.Fatal("Split gave no command")
			}
			last := cmds[len(cmds)-1]
			if last.TooLong != tt.tooLong {
				t.Fatalf("the last command's TooLong is %t, want %t", last.TooLong, tt.tooLong)
			}
			given := len(cmds)
			if tt.tooLong {
				given--
				if last.Args != nil || last.Redirects != nil || last.Dirs != nil {
					t.Errorf("the command marked TooLong has %d words, %d redirections and %d folders, want none",
						len(last.Args), len(last.Redirects), len(last.Dirs))
				}
			}
			if given != tt.before {
				t.Errorf("%d commands before the end, want %d", given, tt.before)
			}
			for i, c := range cmds[:given] {
				if c.TooLong {
					t.Errorf("command %d of %d is marked TooLong", i+1, len(cmds))
				}
			}
		})
	}

	// A caller that stops before the limit is not told about it.
	for c := range shellcmd.Split("rm x;" + strings.Repeat(" y", shellcmd.MaxWords)) {
		if c.TooLong {
			t.Error("Split marked a command TooLong before the limit")
		}
		break
	}
}

// TestSplitKeepsCommands: a command Split gave stays as it was while Split
// goes on, so a caller may keep it.
func TestSplitKeepsCommands(t *testing.T) {
	for _, line := range []string{
		"cd z; cd w; cd v; (cd a; rm x); cd b; rm y",
		"cd z; cd w; cd v; env -C a rm x; cd b; rm y",
		"cd z; cd w; cd v; eval 'cd a; rm x'; cd b; rm y",
	} {
		var during []string
		var kept []shellcmd.Command
		for c := range shellcmd.Split(line) {
			during = append(during, render(c))
			kept = append(kept, c)
		}
		var after []string
		for _, c := range kept {
			after = append(after, render(c))
		}
		if !slices.Equal(during, after) {
			t.Errorf("Split(%q): commands changed after Split gave them:\n then %q\n  now %q", line, during, after)
		}
	}
}

// TestSplitBudget: no line, however deep its nesting or many its words,
// makes Split take time that grows faster than the line, or give more
// words than its bytes allow.
func TestSplitBudget(t *testing.T) {
	for name, line := range map[string]string{
		"$( 1M deep":         strings.Repeat("$(", 1<<20) + "rm x",
		"( 1M deep":          strings.Repeat("(", 1<<20) + "rm x",
		"backticks 64K":      strings.Repeat("`", 1<<16),
		"1 MiB of eval":      strings.Repeat("eval ", 1<<20/5) + "rm x",
		"bash -c 64K":        strings.Repeat("bash -c ", 1<<16) + "'rm x'",
		"<( 1M deep":         strings.Repeat("<(", 1<<20),
		"1 MiB of here-docs": strings.Repeat("cat <<A ", 1<<20/8) + "\n",
		"1 MiB of words":     strings.Repeat("rm x ", 1<<20/5),
		"1 MiB of quotes":    strings.Repeat(`"'`, 1<<19),
		"1 MiB of commands":  strings.Repeat("a;", 1<<19),
	} {
		t.Run(name, func(t *testing.T) {
			// A busy machine only makes a try slower, so the best of up to
			// three tries is what Split itself takes.
			best := time.Duration(math.MaxInt64)
			for range 3 {
				start := time.Now()
				words := 0
				for c := range shellcmd.Split(line) {
					words += len(c.Args) + len(c.Redirects)
				}
				best = min(best, time.Since(start))
				if words > maxWords(line) {
					t.Fatalf("Split gave %d words for %d bytes", words, len(line))
				}
				if best <= budget {
					break
				}
			}
			if best > budget {
				t.Errorf("Split took %v at best of three tries, over %v", best, budget)
			}
		})
	}
}

// maxWords is the most words Split may give for line: each byte starts at
// most one word at each depth of nesting it follows.
func maxWords(line string) int {
	return shellcmd.MaxDepth * (len(line) + 1)
}

func TestCommandName(t *testing.T) {
	for line, want := range map[string]string{
		"rm x":           "rm",
		"/bin/rm x":      "rm",
		"./scripts/x.sh": "x.sh",
		"> out":          "",
		"$(x) y":         "",
	} {
		cmds := slices.Collect(shellcmd.Split(line))
		if got := cmds[len(cmds)-1].Name(); got != want {
			t.Errorf("Split(%q): Name() = %q, want %q", line, got, want)
		}
	}
}

func TestRedirectWrites(t *testing.T) {
	for op, want := range map[string]bool{
		">": true, ">>": true, ">|": true, "&>": true, "&>>": true, "<>": true, ">&": true,
		">!": true, ">>!": true, ">>|": true, "&>|": true, "&>!": true, "&>>|": true, "&>>!": true,
		"<": false,
	} {
		if got := (shellcmd.Redirect{Op: op}).Writes(); got != want {
			t.Errorf("Redirect{Op: %q}.Writes() = %v, want %v", op, got, want)
		}
	}
}

func FuzzSplit(f *testing.F) {
	for _, seed := range []string{
		"rm -f LEARNINGS.md", "echo x >> LEARNINGS.md", "cat <<EOF > x\nEOF\n",
		"bash -c 'cd sub && rm x'", "echo $(rm `x`) <(y) >(z)", "env -C a sudo -u r nice -n 1 rm x",
		"case $x in a) b;; esac", "cd ~ && rm *.md {a,b}", "$'\\'' \"\\\"\"",
		"rm ~/$x*.md > ~/$y", "cd ~/$d; rm x",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, line string) {
		cmds := shellcmd.Split(line)
		if !slices.Equal(renderAll(cmds), renderAll(cmds)) {
			t.Fatalf("Split(%q) gave two answers", line)
		}
		for range cmds {
			break // stopping early is allowed
		}
		words := 0
		for c := range cmds {
			words += len(c.Args) + len(c.Redirects)
			if err := checkWords(c); err != nil {
				t.Errorf("Split(%q): %v", line, err)
			}
		}
		if words > maxWords(line) {
			t.Errorf("Split(%q) gave %d words", line, words)
		}
	})
}
