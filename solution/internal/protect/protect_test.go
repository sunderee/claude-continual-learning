package protect_test

import (
	"crypto/rand"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
	"github.com/sunderee/claude-continual-learning/solution/internal/scrub/scrubtest"
	"github.com/sunderee/claude-continual-learning/solution/internal/shellcmd"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

// What a test expects of a call: no answer, or a refusal for one of three
// reasons.
const (
	none   = ""
	ledger = "ledger"
	state  = "state"
	secret = "secret"
	person = "person"
)

// kind tells which refusal reason is, from words only that reason uses.
func kind(tb testing.TB, reason string) string {
	tb.Helper()
	switch {
	case reason == "":
		return none
	case strings.Contains(reason, "the check for") || strings.Contains(reason, "secret check could not run"):
		return secret
	case strings.Contains(reason, tools.FullName("remember")):
		return ledger
	case strings.Contains(reason, ".claude/continual-learning/"):
		return state
	case strings.Contains(reason, "for the person"):
		return person
	}
	tb.Fatalf("a reason of no known kind: %q", reason)
	return ""
}

// newProject makes a project folder with a ledger, a state folder, an
// instruction file, a rule, a subfolder and a note.
func newProject(tb testing.TB) string {
	tb.Helper()
	project := tb.TempDir()
	for name, content := range map[string]string{
		"LEARNINGS.md":                          "a\n",
		"src.md":                                "src\n",
		"notes.md":                              "notes\n",
		"CLAUDE.md":                             "Use pnpm.\n",
		"sub/notes.md":                          "sub\n",
		".claude/settings.json":                 "{}\n",
		".claude/rules/style.md":                "Tabs.\n",
		".claude/continual-learning/.gitignore": "*\n",
		".claude/continual-learning/state.json": "{}\n",
	} {
		path := filepath.Join(project, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			tb.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			tb.Fatal(err)
		}
	}
	return project
}

// input encodes a tool's input.
func input(tb testing.TB, fields map[string]any) jsontext.Value {
	tb.Helper()
	data, err := json.Marshal(fields)
	if err != nil {
		tb.Fatal(err)
	}
	return data
}

// fileTools are the tools that change one file, each with its input for a
// path and the new text.
var fileTools = []struct {
	name  string
	input func(path, text string) map[string]any
}{
	{"Edit", func(path, text string) map[string]any {
		return map[string]any{"file_path": path, "old_string": "a", "new_string": text, "replace_all": false}
	}},
	{"Write", func(path, text string) map[string]any {
		return map[string]any{"file_path": path, "content": text}
	}},
	{"NotebookEdit", func(path, text string) map[string]any {
		return map[string]any{"notebook_path": path, "new_source": text, "cell_id": "c1", "cell_type": "markdown", "edit_mode": "replace"}
	}},
	{"MultiEdit", func(path, text string) map[string]any {
		return map[string]any{"file_path": path, "edits": []map[string]any{{"old_string": "x", "new_string": "y"}, {"old_string": "a", "new_string": text}}}
	}},
}

// check runs the checker and fails the test on an error.
func check(tb testing.TB, c *protect.Checker, tool string, in jsontext.Value, cwd string) string {
	tb.Helper()
	reason, err := c.Check(tool, in, cwd)
	if err != nil {
		tb.Fatalf("Check(%s, %s): %v", tool, in, err)
	}
	return reason
}

// expand replaces {p} with the project, {base} with its last element and
// {real} with its path with links resolved.
func expand(tb testing.TB, s, project string) string {
	tb.Helper()
	resolved, err := filepath.EvalSymlinks(project)
	if err != nil {
		tb.Fatal(err)
	}
	return strings.NewReplacer("{p}", project, "{base}", filepath.Base(project), "{real}", resolved).Replace(s)
}

// TestFileTools: Edit, Write, NotebookEdit and MultiEdit are refused on the
// ledger and anything in the state folder, however the path is written,
// and on nothing else of the same name.
func TestFileTools(t *testing.T) {
	cyrillicE := string(rune(0x415))
	tests := []struct {
		path string
		cwd  string // below the project; "." for the project itself, "" for none, "rel:x" for x as given
		want string
	}{
		{"{p}/LEARNINGS.md", ".", ledger},
		{"LEARNINGS.md", ".", ledger},
		{"./LEARNINGS.md", ".", ledger},
		{"../{base}/LEARNINGS.md", ".", ledger},
		{"sub/../LEARNINGS.md", ".", ledger},
		{"nosuch/../LEARNINGS.md", ".", ledger},
		{"../LEARNINGS.md", "sub", ledger},
		{"{p}//LEARNINGS.md", ".", ledger},
		{"{p}/./LEARNINGS.md", ".", ledger},
		{"{p}/sub/../LEARNINGS.md", "sub", ledger},
		{"{real}/LEARNINGS.md", ".", ledger},
		{"learnings.md", ".", ledger},
		{"Learnings.MD", ".", ledger},
		{"{p}/LEARNINGS.MD", ".", ledger},
		{"LEARNINGS.md", "", ledger},
		{"LEARNINGS.md", "rel:sub", ledger}, // a relative cwd counts as none
		{".claude/continual-learning/state.json", ".", state},
		{".claude/continual-learning/errors.log", ".", state},
		{".claude/continual-learning/sessions/s1.json", ".", state},
		{".claude/continual-learning/new/deep/file", ".", state},
		{".claude/continual-learning", ".", state},
		{".claude/continual-learning/.gitignore", ".", state},
		{".CLAUDE/Continual-Learning/state.json", ".", state},
		{".claude/./continual-learning/x", ".", state},
		{".claude/rules/../continual-learning/x", ".", state},
		{"{p}/.claude/continual-learning/state.json", "sub", state},
		{"../.claude/continual-learning/state.json", "sub", state},

		{"sub/LEARNINGS.md", ".", none},
		{"LEARNINGS.md", "sub", none},
		{"docs/LEARNINGS.md", ".", none},
		{"LEARNINGS.md.bak", ".", none},
		{"LEARNINGS", ".", none},
		{"LEARNINGS.md/x", ".", none},
		{"L" + cyrillicE + "ARNINGS.md", ".", none},
		{".claude/continual-learning-old/x", ".", none},
		{".claude/continual-learning.md", ".", none},
		{".claude/settings.json", ".", none},
		{"sub/.claude/continual-learning/state.json", ".", none},
		{"notes.md", ".", none},
		{"{p}.other/LEARNINGS.md", ".", none},
		{"/LEARNINGS.md", ".", none},
		{"", ".", none},
	}
	project := newProject(t)
	c := protect.New(project, nil)
	for _, tool := range fileTools {
		for _, tt := range tests {
			path := expand(t, tt.path, project)
			cwd := filepath.Join(project, tt.cwd)
			if tt.cwd == "" {
				cwd = ""
			}
			if rel, ok := strings.CutPrefix(tt.cwd, "rel:"); ok {
				cwd = rel
			}
			reason := check(t, c, tool.name, input(t, tool.input(path, "b")), cwd)
			if got := kind(t, reason); got != tt.want {
				t.Errorf("%s %q in %q: got %q, want %q; reason %q", tool.name, tt.path, tt.cwd, got, tt.want, reason)
			}
		}
	}
}

// TestOtherToolsGetNoAnswer: reading the ledger is allowed, and a tool the
// check does not know gets no answer whatever its input names.
func TestOtherToolsGetNoAnswer(t *testing.T) {
	project := newProject(t)
	ledgerPath := filepath.Join(project, "LEARNINGS.md")
	c := protect.New(project, nil)
	for tool, fields := range map[string]map[string]any{
		"Read":                     {"file_path": ledgerPath},
		"Grep":                     {"pattern": "x", "path": ledgerPath},
		"Glob":                     {"pattern": "*.md", "path": project},
		"WebFetch":                 {"url": "https://example.com", "prompt": "x"},
		"Task":                     {"prompt": "edit " + ledgerPath},
		"edit":                     {"file_path": ledgerPath, "old_string": "a", "new_string": "b"},
		"mcp__other__Write":        {"file_path": ledgerPath, "content": "b"},
		tools.FullName("remember"): {"statement": "x"},
	} {
		if reason := check(t, c, tool, input(t, fields), project); reason != "" {
			t.Errorf("%s: got %q, want no answer", tool, reason)
		}
	}
}

// TestMalformedInput: an input of the wrong shape for its tool is an
// error, never a refusal or a panic; a missing path gets no answer.
func TestMalformedInput(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	for _, tt := range []struct {
		tool, input string
		wantErr     bool
	}{
		{"Edit", `{"file_path":7}`, true},
		{"Edit", `[]`, true},
		{"Edit", `"LEARNINGS.md"`, true},
		{"Edit", `null`, true},
		{"Edit", `{"file_path":"LEARNINGS.md","new_string":{}}`, true},
		{"Write", `{"file_path":"LEARNINGS.md","content":false}`, true},
		{"MultiEdit", `{"file_path":"x.md","edits":"y"}`, true},
		{"Bash", `{"command":["rm","LEARNINGS.md"]}`, true},
		{"Bash", `{"command":"rm x","command":"rm LEARNINGS.md"}`, true},
		{"Edit", `{"file_path":"\ud800"}`, true},
		{"Edit", `{}`, false},
		{"Bash", `{}`, false},
		{"Edit", `{"File_Path":"LEARNINGS.md"}`, false},
	} {
		reason, err := c.Check(tt.tool, jsontext.Value(tt.input), project)
		if reason != "" || (err != nil) != tt.wantErr {
			t.Errorf("%s %s: got %q, %v; want no reason and an error: %v", tt.tool, tt.input, reason, err, tt.wantErr)
		}
	}
}

// TestBeforeTheLedger: the ledger and the state folder are protected by
// name before they exist, in any letter case.
func TestBeforeTheLedger(t *testing.T) {
	project := t.TempDir()
	c := protect.New(project, nil)
	for _, tt := range []struct{ path, want string }{
		{"LEARNINGS.md", ledger},
		{"learnings.md", ledger},
		{".claude/continual-learning/state.json", state},
		{".Claude/Continual-Learning/state.json", state},
		{strings.ToUpper(project) + "/LEARNINGS.md", ledger},
		{"notes.md", none},
	} {
		path := tt.path
		if !filepath.IsAbs(path) {
			path = filepath.Join(project, path)
		}
		for _, tool := range fileTools {
			reason := check(t, c, tool.name, input(t, tool.input(path, "b")), project)
			if got := kind(t, reason); got != tt.want {
				t.Errorf("%s of %s: got %q, want %q", tool.name, tt.path, got, tt.want)
			}
		}
	}
}

// TestNoProject: with no project there is no ledger to protect, but an
// instruction file still gets the secret check.
func TestNoProject(t *testing.T) {
	dir := newProject(t)
	c := protect.New("", nil)
	if reason := check(t, c, "Edit", input(t, fileTools[0].input(filepath.Join(dir, "LEARNINGS.md"), "b")), dir); reason != "" {
		t.Errorf("an edit of a ledger with no project: got %q, want no answer", reason)
	}
	if reason := check(t, protect.New("sub", nil), "Edit", input(t, fileTools[0].input("LEARNINGS.md", "b")), ""); reason != "" {
		t.Errorf("an edit with a relative project: got %q, want no answer, as with none", reason)
	}
	token := githubToken(t)
	reason := check(t, c, "Edit", input(t, fileTools[0].input(filepath.Join(dir, "CLAUDE.md"), "token: "+token)), dir)
	if kind(t, reason) != secret || strings.Contains(reason, token) {
		t.Errorf("a token put in CLAUDE.md with no project: got %q, want the secret refusal without the token", reason)
	}
}

// githubToken returns a new token in GitHub's format, made when the test
// runs, so the repository holds none.
func githubToken(tb testing.TB) string {
	tb.Helper()
	const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	b := make([]byte, 36)
	if _, err := rand.Read(b); err != nil {
		tb.Fatal(err)
	}
	for i := range b {
		b[i] = alphabet[int(b[i])%len(alphabet)]
	}
	return "ghp_" + string(b)
}

// TestInstructionPaths: an instruction file is recognised however its path
// is written; another file with the same text gets no answer.
func TestInstructionPaths(t *testing.T) {
	project := newProject(t)
	token := githubToken(t)
	c := protect.New(project, nil)
	tests := []struct {
		path, cwd string
		want      string
	}{
		{"CLAUDE.md", ".", secret},
		{"./CLAUDE.md", ".", secret},
		{"../{base}/CLAUDE.md", ".", secret},
		{"{p}/CLAUDE.md", ".", secret},
		{"{real}/CLAUDE.md", ".", secret},
		{"../CLAUDE.md", "sub", secret},
		{"sub/CLAUDE.md", ".", secret},
		{"sub/deeper/CLAUDE.md", ".", secret},
		{"CLAUDE.local.md", ".", secret},
		{"sub/CLAUDE.local.md", ".", secret},
		{".claude/CLAUDE.md", ".", secret},
		{".claude/rules/style.md", ".", secret},
		{".claude/rules/deep/new.md", ".", secret},
		{".claude/rules/notes.txt", ".", secret},
		{"claude.md", ".", secret},
		{"Claude.Local.MD", ".", secret},
		{".Claude/Rules/x.md", ".", secret},
		{"/elsewhere/CLAUDE.md", ".", secret},

		{"notes.md", ".", none},
		{"CLAUDE.md.bak", ".", none},
		{"CLAUDE", ".", none},
		{"docs/claude.txt", ".", none},
		{".claude/rulesx/a.md", ".", none},
		{"rules/a.md", ".", none},
		{".claude/settings.json", ".", none},
		{".claude/rules", ".", none},
	}
	for _, tool := range fileTools {
		for _, tt := range tests {
			path := expand(t, tt.path, project)
			reason := check(t, c, tool.name, input(t, tool.input(path, "Deploy with "+token+" now.")), filepath.Join(project, tt.cwd))
			if got := kind(t, reason); got != tt.want {
				t.Errorf("%s %q: got %q, want %q; reason %q", tool.name, tt.path, got, tt.want, reason)
			}
			if strings.Contains(reason, token) {
				t.Errorf("%s %q: the reason holds the token: %q", tool.name, tt.path, reason)
			}
		}
	}
}

// TestInstructionFilesWithTheCorpus pushes every entry of the secret
// check's corpus through each tool into CLAUDE.md and into a file that is
// not an instruction file. A rejected entry is refused in CLAUDE.md with a
// reason that names the layer and holds none of the secret; every other
// call gets no answer.
func TestInstructionFilesWithTheCorpus(t *testing.T) {
	corpus, err := scrubtest.Corpus()
	if err != nil {
		t.Fatal(err)
	}
	for seed := range uint64(3) {
		filler, err := scrubtest.NewFiller(seed + 1)
		if err != nil {
			t.Fatal(err)
		}
		project := newProject(t)
		for name, content := range filler.Files() {
			if err := os.WriteFile(filepath.Join(project, name), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		c := protect.New(project, filler.Environ())
		for _, e := range corpus {
			fields, secrets, err := filler.Fill(e, seed+1)
			if err != nil {
				t.Fatalf("%v: %v", e, err)
			}
			text := strings.Join(fields, "\n")
			for _, tool := range fileTools {
				reason := check(t, c, tool.name, input(t, tool.input(filepath.Join(project, "CLAUDE.md"), text)), project)
				switch {
				case e.Expect == scrubtest.Reject && kind(t, reason) != secret:
					t.Errorf("seed %d, %s, %v: got %q, want the secret refusal", seed+1, tool.name, e, reason)
				case e.Expect == scrubtest.Reject && !strings.Contains(reason, layerTitle[e.Layer]):
					t.Errorf("seed %d, %s, %v: the reason %q does not name the layer %s", seed+1, tool.name, e, reason, e.Layer)
				case e.Expect != scrubtest.Reject && reason != "":
					t.Errorf("seed %d, %s, %v: got %q, want no answer", seed+1, tool.name, e, reason)
				}
				for _, s := range secrets {
					if strings.Contains(reason, s) {
						t.Errorf("seed %d, %s, %v: the reason holds a secret", seed+1, tool.name, e)
					}
				}
				if reason := check(t, c, tool.name, input(t, tool.input(filepath.Join(project, "notes.md"), text)), project); reason != "" {
					t.Errorf("seed %d, %s, %v into notes.md: got %q, want no answer", seed+1, tool.name, e, reason)
				}
			}
		}
	}
}

// layerTitle is how a reason names each layer of the secret check.
var layerTitle = map[string]string{
	"format":  "known token formats",
	"name":    "secret-looking names",
	"env":     ".env and environment values",
	"entropy": "random-looking strings",
}

// TestOrdinaryInstructionEdits: an edit to an instruction file that holds
// no secret gets no answer.
func TestOrdinaryInstructionEdits(t *testing.T) {
	project := newProject(t)
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte("API_TOKEN="+githubToken(t)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := protect.New(project, []string{"HOME=" + t.TempDir()})
	for _, tool := range fileTools {
		for _, path := range []string{"CLAUDE.md", ".claude/rules/style.md", "CLAUDE.local.md"} {
			for _, text := range []string{
				"Use pnpm, never npm.",
				"The token is in .env as API_TOKEN; read it from there.",
				"Run `go test ./...` before you commit.",
				"",
			} {
				if reason := check(t, c, tool.name, input(t, tool.input(filepath.Join(project, path), text)), project); reason != "" {
					t.Errorf("%s %s %q: got %q, want no answer", tool.name, path, text, reason)
				}
			}
		}
	}
}

// TestSecretCheckCannotRun: when a .env file cannot be read, a change to
// an instruction file is refused, since the check fails closed; a change to
// another file gets no answer, and the ledger keeps its own reason.
func TestSecretCheckCannotRun(t *testing.T) {
	project := newProject(t)
	big := "A=" + strings.Repeat("x", 1<<20) + "\n"
	if err := os.WriteFile(filepath.Join(project, ".env"), []byte(big), 0o600); err != nil {
		t.Fatal(err)
	}
	c := protect.New(project, nil)
	for _, tt := range []struct {
		tool  string
		input map[string]any
		want  string
	}{
		{"Edit", fileTools[0].input(filepath.Join(project, "CLAUDE.md"), "Use pnpm."), secret},
		{"Write", fileTools[1].input(filepath.Join(project, ".claude/rules/new.md"), "Tabs."), secret},
		{"Bash", map[string]any{"command": "echo hi >> CLAUDE.md"}, secret},
		{"Edit", fileTools[0].input(filepath.Join(project, "notes.md"), "Use pnpm."), none},
		{"Bash", map[string]any{"command": "echo hi >> notes.md"}, none},
		{"Edit", fileTools[0].input(filepath.Join(project, "LEARNINGS.md"), "b"), ledger},
	} {
		reason := check(t, c, tt.tool, input(t, tt.input), project)
		if got := kind(t, reason); got != tt.want {
			t.Errorf("%s %v: got %q, want %q; reason %q", tt.tool, tt.input, got, tt.want, reason)
		}
	}
}

// TestLargeInputBudget: the largest event the hook reads, and lines built
// to make the check slow, are checked inside the hook's budget.
func TestLargeInputBudget(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	text := strings.Repeat("Use pnpm, never npm. ", 3<<20/21)
	for _, tt := range []struct {
		tool  string
		input map[string]any
	}{
		{"Write", fileTools[1].input(filepath.Join(project, "CLAUDE.md"), text)},
		{"Bash", map[string]any{"command": strings.Repeat("echo x > notes.md; ", 3<<20/19)}},
		{"Bash", map[string]any{"command": strings.Repeat("cd sub; cd ..; ", 3<<20/15) + "rm LEARNINGS.md"}},
		{"Bash", map[string]any{"command": "rm " + strings.Repeat("*", 3<<20) + ".md"}},
		{"Bash", map[string]any{"command": "rm " + strings.Repeat("../", 1<<20) + "LEARNINGS.md"}},
		{"Bash", map[string]any{"command": "cat " + strings.Repeat("x ", 3<<20/2)}},
		{"Bash", map[string]any{"command": strings.Repeat("cd sub;", 3<<20/7) + "rm LEARNINGS.md"}},
		{"Bash", map[string]any{"command": strings.Repeat("cd sub; rm x;", 3<<20/13)}},
		{"Bash", map[string]any{"command": strings.Repeat("cd -; cd sub; rm x;", 3<<20/19)}},
		{"Bash", map[string]any{"command": strings.Repeat("(cd sub; rm x); ", 3<<20/16)}},
		{"Bash", map[string]any{"command": "rm " + strings.Repeat("x", 3<<20)}},
		{"Bash", map[string]any{"command": strings.Repeat("eval ", 3<<20/5) + "rm LEARNINGS.md"}},
		{"Bash", map[string]any{"command": strings.Repeat("cat <<A ", 3<<20/8) + "\n"}},
		{"Bash", map[string]any{"command": strings.Repeat("bash -c ", 3<<20/8) + "'rm LEARNINGS.md'"}},
		{"Bash", map[string]any{"command": "cat <<EOF > notes.md\n" + strings.Repeat("Use pnpm, never npm.\n", 3<<20/21) + "EOF"}},
	} {
		in := input(t, tt.input)
		start := time.Now()
		_, err := c.Check(tt.tool, in, project)
		took := time.Since(start)
		t.Logf("%s of %d bytes: %v", tt.tool, len(in), took)
		if took > budget {
			t.Errorf("%s of %d bytes took %v", tt.tool, len(in), took)
		}
		if err != nil {
			t.Errorf("%s: %v", tt.tool, err)
		}
	}
}

// TestTooLong: a command line longer than the check reads is refused, at
// each of the check's limits, and one just inside them is read.
func TestTooLong(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	for _, tt := range []struct {
		command string
		refused bool
	}{
		{strings.Repeat("true; ", 10_000), false},
		{strings.Repeat("true; ", 10_001), true},
		{"rm" + strings.Repeat(" x", 10_000), false},
		{"rm" + strings.Repeat(" x", 10_001), true},
		{strings.Repeat("cd sub; ", 64) + "rm x", false},
		{strings.Repeat("cd sub; ", 65) + "rm x", true},
		{strings.Repeat("cd sub; ", 65) + "cat x", false},
		// Split reads at most shellcmd.MaxWords words, however few of
		// them name a file, so that no line takes it past the hook's time.
		{"cat" + strings.Repeat(" x", shellcmd.MaxWords-1), false},
		{"cat" + strings.Repeat(" x", shellcmd.MaxWords), true},
		{"cat" + strings.Repeat(" x", shellcmd.MaxWords) + "; rm LEARNINGS.md", true},
	} {
		reason := check(t, c, "Bash", input(t, bash(t, tt.command)), project)
		if got := strings.Contains(reason, "too long"); got != tt.refused || (!got && reason != "") {
			t.Errorf("%.40q...: got %q, want refused as too long: %v", tt.command, reason, tt.refused)
		}
	}
}

// TestReasons: each refusal says what to do instead, in words Claude can
// act on, and names no file the call did not.
func TestReasons(t *testing.T) {
	project := newProject(t)
	c := protect.New(project, nil)
	ledgerReason := check(t, c, "Write", input(t, fileTools[1].input(filepath.Join(project, "LEARNINGS.md"), "b")), project)
	for _, want := range []string{tools.FullName("remember"), tools.FullName("end"), tools.FullName("guard"), "Read"} {
		if !strings.Contains(ledgerReason, want) {
			t.Errorf("the ledger's reason %q does not name %s", ledgerReason, want)
		}
	}
	stateReason := check(t, c, "Write", input(t, fileTools[1].input(filepath.Join(project, ".claude/continual-learning/state.json"), "{}")), project)
	if strings.Contains(stateReason, "remember") {
		t.Errorf("the state folder's reason %q points at a tool that cannot change it", stateReason)
	}
	secretReason := check(t, c, "Edit", input(t, fileTools[0].input(filepath.Join(project, "sub/CLAUDE.md"), githubToken(t))), project)
	for _, want := range []string{"sub/CLAUDE.md", "known token formats", "a GitHub token", "write the name of the variable"} {
		if !strings.Contains(secretReason, want) {
			t.Errorf("the secret reason %q does not say %q", secretReason, want)
		}
	}
	for name, reason := range map[string]string{"ledger": ledgerReason, "state": stateReason, "secret": secretReason} {
		if strings.Contains(reason, project) {
			t.Errorf("the %s reason holds the project's path: %q", name, reason)
		}
	}
}
