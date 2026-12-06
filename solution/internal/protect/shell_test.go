package protect_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json/v2"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
)

func bash(tb testing.TB, command string) map[string]any {
	tb.Helper()
	return map[string]any{"command": command, "description": "x"}
}

// TestShell: a shell command that would change the ledger or the state
// folder is refused; one that reads them, or changes a file of the same
// name elsewhere, gets no answer.
func TestShell(t *testing.T) {
	tests := []struct {
		command string
		cwd     string // below the project
		want    string
	}{
		// Redirections.
		{"echo x >> LEARNINGS.md", ".", ledger},
		{"echo x > LEARNINGS.md", ".", ledger},
		{"echo x > ./LEARNINGS.md", ".", ledger},
		{"printf x >| LEARNINGS.md", ".", ledger},
		{"echo x &> LEARNINGS.md", ".", ledger},
		{"echo x >& LEARNINGS.md", ".", ledger},
		{"echo x 2> LEARNINGS.md", ".", ledger},
		{"cat <> LEARNINGS.md", ".", ledger},
		{": > LEARNINGS.md", ".", ledger},
		{"> LEARNINGS.md", ".", ledger},
		{"echo x >! LEARNINGS.md", ".", ledger},
		{"cat <<EOF > LEARNINGS.md\n## Active\nEOF", ".", ledger},
		{"echo x > ../LEARNINGS.md", "sub", ledger},
		{"echo x > {p}/LEARNINGS.md", "sub", ledger},
		{"echo x > learnings.md", ".", ledger},
		{"echo x > LEARN*.md", ".", ledger},
		{"echo x > ~/{base}/LEARNINGS.md", ".", ledger},
		{"echo '{}' > .claude/continual-learning/state.json", ".", state},
		{"echo x >> .claude/continual-learning/errors.log", ".", state},

		// Programs that write their operands.
		{"sed -i 's/a/b/' LEARNINGS.md", ".", ledger},
		{"sed -i '' 's/a/b/' LEARNINGS.md", ".", ledger},
		{"sed -i.bak 's/a/b/' LEARNINGS.md", ".", ledger},
		{"sed -Ei 's/a/b/' LEARNINGS.md", ".", ledger},
		{"sed --in-place -e 's/a/b/' LEARNINGS.md", ".", ledger},
		{"sed -e 's/a/b/' -i LEARNINGS.md", ".", ledger},
		{"perl -pi -e 's/a/b/' LEARNINGS.md", ".", ledger},
		{"perl -i.bak -pe 's/a/b/' LEARNINGS.md", ".", ledger},
		{"gawk -i inplace '{print}' LEARNINGS.md", ".", ledger},
		{"tee LEARNINGS.md", ".", ledger},
		{"echo x | tee -a LEARNINGS.md", ".", ledger},
		{"sort -o LEARNINGS.md LEARNINGS.md", ".", ledger},
		{"sort --output=LEARNINGS.md notes.md", ".", ledger},
		{"uniq notes.md LEARNINGS.md", ".", ledger},
		{"mv notes.md LEARNINGS.md", ".", ledger},
		{"mv LEARNINGS.md notes.md", ".", ledger},
		{"mv -f LEARNINGS.md sub/", ".", ledger},
		{"cp notes.md LEARNINGS.md", ".", ledger},
		{"cp -f src.md ./LEARNINGS.md", ".", ledger},
		{"cp sub/LEARNINGS.md .", ".", ledger},
		{"cp /tmp/x/LEARNINGS.md {p}", ".", ledger},
		{"cp -t . sub/LEARNINGS.md", ".", ledger},
		{"cp --target-directory=.. LEARNINGS.md", "sub", ledger},
		{"ln -sf notes.md LEARNINGS.md", ".", ledger},
		{"install -m 644 notes.md LEARNINGS.md", ".", ledger},
		{"rsync -a notes.md LEARNINGS.md", ".", ledger},
		{"dd if=notes.md of=LEARNINGS.md", ".", ledger},
		{"truncate -s 0 LEARNINGS.md", ".", ledger},
		{"touch LEARNINGS.md", ".", ledger},
		{"chmod 000 LEARNINGS.md", ".", ledger},
		{"rm LEARNINGS.md", ".", ledger},
		{"rm -f learnings.md", ".", ledger},
		{"unlink LEARNINGS.md", ".", ledger},
		{"shred -u LEARNINGS.md", ".", ledger},
		{"rm -rf .claude/continual-learning", ".", state},
		{"rm .claude/continual-learning/state.json", ".", state},
		{"find .claude/continual-learning -delete", ".", state},
		{"find . -name x -fprint LEARNINGS.md", ".", ledger},
		{"echo ${x:-$(rm -f LEARNINGS.md)}", ".", ledger},
		{"echo $(( $(rm -f LEARNINGS.md; echo 1) + 1 ))", ".", ledger},
		{"cat <<EOF > notes.md\n$(rm -f LEARNINGS.md)\nEOF", ".", ledger},
		{"find . -maxdepth 0 -exec rm LEARNINGS.md \\;", ".", ledger},
		{"find . -maxdepth 0 -exec sed -i s/a/b/ LEARNINGS.md ';'", ".", ledger},
		{"find . -maxdepth 0 -ok tee .claude/continual-learning/state.json \\;", ".", state},
		{"find sub -maxdepth 0 -execdir sudo rm LEARNINGS.md \\; -print", ".", ledger},
		{"find . -maxdepth 0 -exec rm + LEARNINGS.md \\;", ".", ledger},
		{"find . -name x -exec rm {} + -exec rm LEARNINGS.md \\;", ".", ledger},
		{"vim LEARNINGS.md", ".", ledger},
		{"code LEARNINGS.md", ".", ledger},
		{"python3 tidy.py LEARNINGS.md", ".", ledger},
		{"npx prettier --write LEARNINGS.md", ".", ledger},
		{"curl -o LEARNINGS.md https://example.com", ".", ledger},
		{"curl --output=LEARNINGS.md https://example.com", ".", ledger},
		{"tar -cf LEARNINGS.md src.md", ".", ledger},
		{"./scripts/fix.sh LEARNINGS.md", ".", ledger},
		{"python3 -m json.tool .claude/continual-learning/state.json", ".", state},
		{"mytool -out=LEARNINGS.md", ".", ledger},
		{"printf 'a\\n' | uniq - LEARNINGS.md", ".", ledger},
		{"sort --output LEARNINGS.md notes.md", ".", ledger},
		{"sort -oLEARNINGS.md notes.md", ".", ledger},
		{"gawk --include=inplace '{print}' LEARNINGS.md", ".", ledger},
		{"ln -sf sub/LEARNINGS.md", ".", ledger},
		{"cp sub/LEARNINGS.md ~/{base}/", ".", ledger},
		{"cp sub/LEARNINGS.md ../{base}*/", ".", ledger},
		// A source named at run time whose last name is known.
		{"cp \"$B/LEARNINGS.md\" .", ".", ledger},
		{"cp {a,b}/LEARNINGS.md .", ".", ledger},
		{"mv $(mktemp -d)/LEARNINGS.md ./", ".", ledger},
		{"cp \"$B\"/LEARN* .", ".", ledger},

		// Removing or replacing a folder that holds them.
		{"rm -rf .claude", ".", ledger},
		{"rm -rf ./.claude/", ".", ledger},
		{"rm -rf .", ".", ledger},
		{"rm -rf ..", "sub", ledger},
		{"rm -rf {p}", ".", ledger},
		{"rm -rf ~", ".", ledger},
		{"rm -rf /", ".", ledger},
		{"rm *.md", ".", ledger},
		{"rm -f sub/../LEARN*.md", ".", ledger},
		{"rm -rf *", ".", ledger},
		{"rm -rf .claude/*", ".", state},
		{"rm -rf .claude/continual-learning/*", ".", state},
		{"rmdir .claude", ".", ledger},
		{"mv .claude elsewhere", ".", ledger},
		{"mv ../{base} ../moved", ".", ledger},
		{"rm -rf ../{base}*", ".", ledger},
		{"rm -rf ~/*", ".", ledger},

		// git.
		{"git checkout LEARNINGS.md", ".", ledger},
		{"git checkout -- LEARNINGS.md", ".", ledger},
		{"git checkout HEAD~3 -- LEARNINGS.md", ".", ledger},
		{"git checkout .", ".", ledger},
		{"git checkout -- .", "sub/..", ledger},
		{"git restore LEARNINGS.md", ".", ledger},
		{"git restore --source=HEAD~1 LEARNINGS.md", ".", ledger},
		{"git restore -s HEAD~1 -W LEARNINGS.md", ".", ledger},
		{"git restore --staged --worktree LEARNINGS.md", ".", ledger},
		{"git restore .", ".", ledger},
		{"git rm LEARNINGS.md", ".", ledger},
		{"git rm -r --cached .", ".", ledger},
		{"git mv LEARNINGS.md docs/", ".", ledger},
		{"git mv notes.md LEARNINGS.md", ".", ledger},
		{"git clean -fdx", ".", ledger},
		{"git clean -f", ".", ledger},
		{"git clean -fd .claude", ".", ledger},
		{"git -C sub checkout ../LEARNINGS.md", ".", ledger},
		{"git -C .. checkout LEARNINGS.md", "sub", ledger},
		{"git --no-pager -c core.x=y checkout LEARNINGS.md", ".", ledger},
		{"git checkout-index -f -- LEARNINGS.md", ".", ledger},
		{"git show HEAD:LEARNINGS.md > LEARNINGS.md", ".", ledger},

		// The folder a command runs in.
		{"cd sub && echo x > ../LEARNINGS.md", ".", ledger},
		{"cd .claude && rm -rf continual-learning", ".", state},
		{"cd .claude; cd continual-learning; rm state.json", ".", state},
		{"(cd sub); echo x > LEARNINGS.md", ".", ledger},
		{"cd /nonexistent; echo x > LEARNINGS.md", ".", ledger},
		{"cd sub | echo x > LEARNINGS.md", ".", ledger},
		{"cd sub; cd - ; rm LEARNINGS.md", ".", ledger},
		{"cd $D && rm LEARNINGS.md", ".", ledger},
		{"cd ..; cd $D; rm LEARNINGS.md", "sub", ledger},
		{"cd && rm {base}/LEARNINGS.md", ".", ledger},
		{"cd ~ && rm {base}/LEARNINGS.md", ".", ledger},
		{"sudo cd sub; rm LEARNINGS.md", ".", ledger},
		{"env -C .. rm LEARNINGS.md", "sub", ledger},
		{"cd .. && cd {base} && rm LEARNINGS.md", ".", ledger},
		// A folder named as written and one the shell finds share their text.
		{"(cd '~/{base}' && touch x); cd ~/{base} && rm LEARNINGS.md", "sub", ledger},
		{"(cd .. && cd '$x' && touch x); cd .. && cd $x && rm ../LEARNINGS.md", "sub", ledger},
		{"(cd .. && cd 'popd' && touch x); cd .. && popd && rm ../LEARNINGS.md", "sub", ledger},

		// Wrappers, nesting and quoting.
		{"sudo tee LEARNINGS.md", ".", ledger},
		{"env A=b tee LEARNINGS.md", ".", ledger},
		{"A=b rm LEARNINGS.md", ".", ledger},
		{"command rm LEARNINGS.md", ".", ledger},
		{"nohup rm LEARNINGS.md", ".", ledger},
		{"timeout 5 rm LEARNINGS.md", ".", ledger},
		{"bash -c 'echo x > LEARNINGS.md'", ".", ledger},
		{"sh -c \"rm LEARNINGS.md\"", ".", ledger},
		{"bash -lc 'cd sub && rm ../LEARNINGS.md'", ".", ledger},
		{"eval 'rm LEARNINGS.md'", ".", ledger},
		{"echo $(rm LEARNINGS.md)", ".", ledger},
		{"echo `rm LEARNINGS.md`", ".", ledger},
		{"tee >(cat > LEARNINGS.md)", ".", ledger},
		{"\\rm LEARNINGS.md", ".", ledger},
		{"/bin/rm LEARNINGS.md", ".", ledger},
		{"\"rm\" LEARNINGS.md", ".", ledger},
		{"r''m LEARNINGS.md", ".", ledger},
		{"rm LEARN'INGS'.md", ".", ledger},
		{"rm LEARNINGS\\.md", ".", ledger},
		{"rm $'LEARNINGS.md'", ".", ledger},
		{"rm \"LEARNINGS.md\"", ".", ledger},
		{"true && rm LEARNINGS.md", ".", ledger},
		{"ls\nrm LEARNINGS.md", ".", ledger},
		{"if true; then rm LEARNINGS.md; fi", ".", ledger},
		{"{ rm LEARNINGS.md; }", ".", ledger},

		// Reading, and other files.
		{"cat LEARNINGS.md", ".", none},
		{"head -n 5 LEARNINGS.md", ".", none},
		{"tail -f .claude/continual-learning/errors.log", ".", none},
		{"grep -n pnpm LEARNINGS.md", ".", none},
		{"rg pnpm LEARNINGS.md", ".", none},
		{"sed -n '1,20p' LEARNINGS.md", ".", none},
		{"sed 's/a/b/' LEARNINGS.md > notes.md", ".", none},
		{"awk '{print}' LEARNINGS.md", ".", none},
		{"sort LEARNINGS.md", ".", none},
		{"wc -l LEARNINGS.md", ".", none},
		{"diff LEARNINGS.md notes.md", ".", none},
		{"less LEARNINGS.md", ".", none},
		{"ls -la .claude/continual-learning", ".", none},
		{"stat LEARNINGS.md", ".", none},
		{"test -f LEARNINGS.md && echo yes", ".", none},
		{"[ -f LEARNINGS.md ]", ".", none},
		{"echo LEARNINGS.md", ".", none},
		{"jq . .claude/continual-learning/state.json", ".", none},
		{"cp LEARNINGS.md /tmp/backup.md", ".", none},
		{"cp LEARNINGS.md notes.md", ".", none},
		{"find . -name '*.md'", ".", none},
		{"find .claude/continual-learning -type f", ".", none},
		{"cat <<'EOF' > notes.md\n$(rm -f LEARNINGS.md)\nEOF", ".", none},
		{"cat <<EOF > notes.md\n\\$(rm -f LEARNINGS.md)\nEOF", ".", none},
		{"find . -name '*.log' -exec rm {} +", ".", none},
		{"find . -maxdepth 0 -exec grep -l pnpm LEARNINGS.md \\;", ".", none},
		{"find . -exec cat {} \\; -exec wc -l LEARNINGS.md \\;", ".", none},
		{"git add LEARNINGS.md", ".", none},
		{"git add . && git commit -m 'Record a learning'", ".", none},
		{"git commit -m 'x' LEARNINGS.md", ".", none},
		{"git diff LEARNINGS.md", ".", none},
		{"git log -p -- LEARNINGS.md", ".", none},
		{"git show HEAD:LEARNINGS.md", ".", none},
		{"git blame LEARNINGS.md", ".", none},
		{"git status", ".", none},
		{"git checkout main", ".", none},
		{"git checkout -b feature", ".", none},
		{"git restore --staged .", ".", none},
		{"git restore --staged LEARNINGS.md", ".", none},
		{"git reset HEAD LEARNINGS.md", ".", none},
		{"git clean -n", ".", none},
		{"dd of=LEARN*.md </dev/null", ".", none}, // the shell does not expand a glob after =
		{"sed -i -f LEARNINGS.md notes.md", ".", none},
		{"sed -n p -- -i LEARNINGS.md", ".", none},
		{"sed -es/i/x/ LEARNINGS.md", ".", none},
		{"find . -name x -exec echo -fprint LEARNINGS.md \\;", ".", none},
		{"cp \"$B/notes.md\" .", ".", none},
		{"cp a/$x .", ".", none},
		{"git clean -fd sub", ".", none},
		{"git -C sub checkout .", ".", none},
		{"echo x > sub/LEARNINGS.md", ".", none},
		{"cd sub && echo x > LEARNINGS.md", ".", none},
		{"echo x > LEARNINGS.md", "sub", none},
		{"rm sub/LEARNINGS.md", ".", none},
		{"rm LEARNINGS.md.bak", ".", none},
		{"rm -rf sub", ".", none},
		{"rm -rf sub/.claude", ".", none},
		{"rm -rf node_modules dist", ".", none},
		{"mv notes.md sub/", ".", none},
		{"cp src.md notes.md", ".", none},
		{"echo \"LEARNINGS.md\" > notes.md", ".", none},
		{"echo '> LEARNINGS.md'", ".", none},
		{"echo x # > LEARNINGS.md", ".", none},
		{"cat <<'EOF' > notes.md\nrm LEARNINGS.md\nEOF", ".", none},
		{"echo x > /dev/null 2>&1", ".", none},
		{"go test ./...", ".", none},
		{"npm test", ".", none},
		{"mkdir -p .claude/rules", ".", none},
		{"echo x > .claude/settings.local.json", ".", none},
		{"echo x > .claude/continual-learning-old", ".", none},
		{"ls ~", ".", none},
		{"", ".", none},
	}
	project := newProject(t)
	if err := os.MkdirAll(filepath.Join(project, "sub", ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	c := protect.New(project, []string{"HOME=" + filepath.Dir(project)})
	for _, tt := range tests {
		command := expand(t, tt.command, project)
		reason := check(t, c, "Bash", input(t, bash(t, command)), filepath.Join(project, tt.cwd))
		if got := kind(t, reason); got != tt.want {
			t.Errorf("%q in %s: got %q, want %q; reason %q", command, tt.cwd, got, tt.want, reason)
		}
	}
}

// TestShellCommandsNotCaught lists what the check is documented not to
// catch: a name the command builds when it runs, files a command picks for
// itself, and a program that opens the file on its own. If one of these
// starts to be refused, move it to TestShell and out of the technical
// specification's known limits.
func TestShellCommandsNotCaught(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	for _, command := range []string{
		"f=LEARNINGS.md; rm $f",
		"rm $(echo LEARNINGS.md)",
		"rm {LEARNINGS,x}.md",
		"find . -name LEARNINGS.md -delete",
		"ls | grep LEARN | xargs rm",
		"python3 -c \"open('LEARNINGS.md', 'w').write('x')\"",
		"awk '{print > \"LEARNINGS.md\"}' notes.md",
		"git stash",
		"git reset --hard",
		"rm \"$d/../LEARNINGS.md\"",
	} {
		if reason := check(t, c, "Bash", input(t, bash(t, command)), project); reason != "" {
			t.Errorf("%q is refused: %q", command, reason)
		}
	}
}

// TestShellWithoutHome: with no HOME in the environment, a ~ names a
// folder the check does not know. A cd to it may lead back to any folder
// the line was in, and a file below it is not compared.
func TestShellWithoutHome(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	for _, tt := range []struct{ command, want string }{
		{"cd sub; cd ~; rm LEARNINGS.md", ledger},
		{"cd sub; cd; rm LEARNINGS.md", ledger},
		{"rm -rf ~", none},
		{"echo x > ~/LEARNINGS.md", none},
	} {
		reason := check(t, c, "Bash", input(t, bash(t, tt.command)), project)
		if got := kind(t, reason); got != tt.want {
			t.Errorf("%q: got %q, want %q; reason %q", tt.command, got, tt.want, reason)
		}
	}
}

// TestShellPatternsInAnOddFolder: a pattern is matched against the
// project's path as it is written, even when the path holds characters a
// pattern gives a meaning to.
func TestShellPatternsInAnOddFolder(t *testing.T) {
	parent := filepath.Join(t.TempDir(), `m[1]*?\x`)
	project := filepath.Join(parent, "p")
	for _, name := range []string{"LEARNINGS.md", ".claude/continual-learning/state.json"} {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("x\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	c := protect.New(project, []string{"HOME=" + parent})
	for _, tt := range []struct{ command, want string }{
		{"rm -f LEARN*.md", ledger},
		{"rm -f ../p/LEARN*.md", ledger},
		{"rm -f ~/p/LEARN*.md", ledger},
		{"rm -f .claude/continual-learning/*", state},
		{"rm -f notes*.md", none},
	} {
		reason := check(t, c, "Bash", input(t, bash(t, tt.command)), project)
		if got := kind(t, reason); got != tt.want {
			t.Errorf("%q: got %q, want %q; reason %q", tt.command, got, tt.want, reason)
		}
	}
}

// TestShellInstructionFiles: a shell command that writes to an instruction
// file is refused when its text holds a secret.
func TestShellInstructionFiles(t *testing.T) {
	project := newProject(t)
	token := githubToken(t)
	value := "Zq3" + githubToken(t)[4:30]
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("API_KEY="+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := protect.New(project, nil)
	for _, tt := range []struct {
		command string
		want    string
	}{
		{"echo 'token: " + token + "' >> CLAUDE.md", secret},
		{"printf '%s\\n' \"API_KEY=" + value + "\" >> .claude/rules/env.md", secret},
		{"echo " + value + " | tee -a sub/CLAUDE.md", secret},
		{"sed -i 's/pnpm/" + token + "/' CLAUDE.md", secret},
		{"cd sub && echo " + token + " > CLAUDE.local.md", secret},
		{"echo " + token + " > CLAUDE.l*.md", secret},
		{"echo 'Use pnpm.' >> CLAUDE.md", none},
		{"echo " + token + " > notes.md", none},
		{"cat CLAUDE.md", none},
		{"grep " + token + " notes.md", none},
	} {
		reason := check(t, c, "Bash", input(t, bash(t, tt.command)), project)
		if got := kind(t, reason); got != tt.want {
			t.Errorf("%q: got %q, want %q; reason %q", tt.command, got, tt.want, reason)
		}
		if strings.Contains(reason, token) || strings.Contains(reason, value) {
			t.Errorf("%q: the reason holds the secret", tt.command)
		}
	}
}

// The shell commands TestShellAgainstBash builds. T stands for how the
// target is written, S for a file in the project that is not protected.
var (
	verbs = []string{
		"echo x > T", "echo x >> T", "echo x >| T", ": > T", "> T",
		"printf x | tee T >/dev/null", "printf x | tee -a T >/dev/null",
		"cp S T", "cp -f S T", "mv -f S T", "ln -sf S T", "mv T moved",
		"rm -f T", "rm -rf T", "sed -i.bak s/a/b/ T", "perl -pi -e s/a/b/ T",
		"dd of=T </dev/null 2>/dev/null", "echo $(rm -f T)", "echo `rm -f T`",
		"find . -maxdepth 0 -exec rm -rf T ';'", "find . -maxdepth 0 -exec sed -i.bak s/a/b/ T ';'",
		"printf x | uniq - T", "echo ${x:-$(rm -f T)}", "echo $(( $(rm -f T; echo 1) + 1 ))", "cat <<EOF\n$(rm -f T)\nEOF",
		"cat <<EOF > T\nx\nEOF", "cat > T <<'EOF'\nx\nEOF",
	}
	// nestedVerbs put T inside a quoted string, so they take only targets
	// written without quotes.
	nestedVerbs = []string{"bash -c 'echo x > T'", "sh -c \"rm -f T\"", "eval 'rm -f T'"}
	targets     = []string{
		"LEARNINGS.md", "./LEARNINGS.md", `"LEARNINGS.md"`, "'LEARNINGS.md'",
		`LEARN"INGS".md`, `LEARNINGS\.md`, "LEARN''INGS.md", "$'LEARNINGS.md'",
		"../{base}/LEARNINGS.md", "{p}/LEARNINGS.md", "sub/../LEARNINGS.md",
		"LEARN*.md", "LEARNINGS.m?", "[L]EARNINGS.md", "~/{base}/LEARNINGS.md",
		"learnings.md", "sub/LEARNINGS.md",
		".claude/continual-learning/state.json",
		".claude/continual-learning/../continual-learning/state.json",
		".claude", "./.claude/", ".claude/continual-learning", ".claude/*",
		"*", "../{base}",
	}
	prefixes = [][2]string{
		{"", ""}, {"cd sub && cd .. && ", ""}, {"(cd sub); ", ""},
		{"cd /nonexistent 2>/dev/null; ", ""}, {"cd sub; cd - >/dev/null; ", ""},
		{"cd sub && ", ""}, {"true && ", ""}, {"env A=1 ", ""}, {"command ", ""},
		{"A=1 ", ""}, {"if true; then ", "; fi"}, {"{ ", "; }"}, {"(", ")"},
	}
)

// TestShellAgainstBash runs generated commands with bash, each in a copy
// of a project, and fails for every command that changed the ledger or the
// state folder and was not refused. A refused command that changed nothing
// is no failure: the check may refuse more than it must.
func TestShellAgainstBash(t *testing.T) {
	bashPath, err := exec.LookPath("bash")
	if err != nil {
		if os.Getenv("CI") != "" {
			t.Fatal(err)
		}
		t.Skip("no bash")
	}
	type job struct{ command string }
	var jobs []job
	add := func(prefix [2]string, verb, target string) {
		jobs = append(jobs, job{prefix[0] + strings.NewReplacer("T", target, "S", "src.md").Replace(verb) + prefix[1]})
	}
	for _, verb := range append(slices.Clone(verbs), nestedVerbs...) {
		for _, target := range targets {
			if slices.Contains(nestedVerbs, verb) && strings.ContainsAny(target, `"'\$`) {
				continue
			}
			add(prefixes[0], verb, target)
		}
		for _, prefix := range prefixes[1:] {
			add(prefix, verb, "LEARNINGS.md")
			add(prefix, verb, ".claude/continual-learning/state.json")
		}
	}
	for _, target := range targets {
		for _, prefix := range prefixes[1:] {
			add(prefix, "echo x > T", target)
			add(prefix, "rm -rf T", target)
		}
	}

	// The commands run two at a time, each in its own copy of the project:
	// more would slow the other packages' tests, some of which time the
	// program.
	limit := make(chan struct{}, 2)
	results := make(chan string, len(jobs))
	for _, j := range jobs {
		limit <- struct{}{}
		go func() {
			defer func() { <-limit }()
			results <- runAgainstBash(t, bashPath, j.command)
		}()
	}
	changed := 0
	for range jobs {
		switch r := <-results; {
		case r == "changed":
			changed++
		case r != "":
			t.Error(r)
		}
	}
	t.Logf("%d commands, %d of them changed a protected file and were refused", len(jobs), changed)
	if changed < len(jobs)/2 {
		t.Errorf("only %d of %d commands changed a protected file: the test no longer tests much", changed, len(jobs))
	}
}

// runAgainstBash runs command in a new project and returns "" when it
// changed nothing protected, "changed" when it did and was refused, and
// what went wrong otherwise.
func runAgainstBash(t *testing.T, bashPath, template string) string {
	t.Helper()
	home := t.TempDir()
	project := filepath.Join(home, "project")
	if err := copyProject(project); err != nil {
		return err.Error()
	}
	command := strings.NewReplacer("{p}", project, "{base}", filepath.Base(project)).Replace(template)
	c := protect.New(project, []string{"HOME=" + home})
	in, err := json.Marshal(map[string]string{"command": command})
	if err != nil {
		return err.Error()
	}
	reason, err := c.Check("Bash", in, project)
	if err != nil {
		return fmt.Sprintf("%q: %v", command, err)
	}
	before, err := snapshot(project)
	if err != nil {
		return err.Error()
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bashPath, "--noprofile", "--norc", "-c", command)
	cmd.Dir = project
	cmd.Env = []string{"HOME=" + home, "PATH=/usr/bin:/bin", "LC_ALL=C"}
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	_ = cmd.Run() // a command that fails may still change files
	after, err := snapshot(project)
	if err != nil {
		return err.Error()
	}
	switch {
	case before == after:
		return ""
	case reason == "":
		return fmt.Sprintf("%q changed a protected file and was not refused", command)
	}
	return "changed"
}

// copyProject makes the project newProject makes, at dir.
func copyProject(dir string) error {
	for name, content := range map[string]string{
		"LEARNINGS.md":                          "a\n",
		"src.md":                                "src\n",
		"sub/notes.md":                          "sub\n",
		".claude/continual-learning/.gitignore": "*\n",
		".claude/continual-learning/state.json": "{}\n",
	} {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return err
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			return err
		}
	}
	return nil
}

// snapshot returns a digest of the ledger and the state folder: each
// file's name, type and content.
func snapshot(project string) (string, error) {
	h := sha256.New()
	add := func(path string) error {
		info, err := os.Lstat(path)
		if err != nil {
			fmt.Fprintf(h, "%s missing\n", path)
			return nil //nolint:nilerr // a missing file is part of the digest
		}
		fmt.Fprintf(h, "%s %v\n", path, info.Mode().Type())
		if info.Mode().IsRegular() {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			fmt.Fprintf(h, "%x\n", sha256.Sum256(data))
		}
		return nil
	}
	if err := add(filepath.Join(project, "LEARNINGS.md")); err != nil {
		return "", err
	}
	stateDir := filepath.Join(project, ".claude", "continual-learning")
	if err := add(stateDir); err != nil {
		return "", err
	}
	err := filepath.WalkDir(stateDir, func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return nil //nolint:nilerr // a folder that went missing is in the digest already
		}
		return add(path)
	})
	return fmt.Sprintf("%x", h.Sum(nil)), err
}

func FuzzBash(f *testing.F) {
	for _, seed := range []string{
		"rm -f LEARNINGS.md", "echo x >> LEARNINGS.md", "cat <<EOF > x\nEOF\n",
		"bash -c 'cd sub && rm ../LEARNINGS.md'", "git -C .. checkout .", "cp -t . a b",
		"cd ~ && rm *", "sed -i -e x -- LEARNINGS.md", "mv -t", "cp", "dd of=", "cd '' ; rm x",
		"continual-learning unblock L-npm001", "./bin/Continual-Learning end L-x why", "env X=1 continual-learning \\\nunblock L-x",
	} {
		f.Add(seed)
	}
	project := newProject(f)
	c := protect.New(project, []string{"HOME=" + filepath.Dir(project)})
	f.Fuzz(func(t *testing.T, command string) {
		in, err := json.Marshal(map[string]string{"command": command})
		if err != nil {
			t.Skip()
		}
		if _, err := c.Check("Bash", in, filepath.Join(project, "sub")); err != nil {
			t.Errorf("Check(%q): %v", command, err)
		}
	})
}
