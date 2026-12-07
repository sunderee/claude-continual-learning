//go:build e2e

package e2e

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// The model every session uses, and how long one session may take.
const (
	model          = "sonnet"
	sessionTimeout = 5 * time.Minute
)

// Set up once by TestMain.
var (
	claudePath  string
	programPath string                 // the program built from this module
	plugins     = map[variant]string{} // a copy of the plugin of each variant
	cacheFile   string                 // where Claude Code lists the tool servers it skips
)

// TestMain builds the program and the plugin once, runs the scenarios and
// prints each scenario's pass rate.
func TestMain(m *testing.M) {
	os.Exit(runMain(m))
}

func runMain(m *testing.M) int {
	var err error
	if claudePath, err = exec.LookPath("claude"); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: claude is not on the PATH")
		return 1
	}
	if err := checkTempDir(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	if cacheFile, err = authCache(); err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	root, err := os.MkdirTemp("", "continual-learning-e2e-plugins-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		return 1
	}
	defer os.RemoveAll(root)
	programPath = filepath.Join(root, "program", "continual-learning")
	build := exec.CommandContext(context.Background(), "go", "build", "-o", programPath, "../cmd/continual-learning")
	if out, err := build.CombinedOutput(); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: go build: %v\n%s", err, out)
		return 1
	}
	for _, v := range []variant{withHooks, withoutHooks, withoutNudge} {
		dir, err := makePlugin(root, v)
		if err != nil {
			fmt.Fprintln(os.Stderr, "e2e:", err)
			return 1
		}
		plugins[v] = dir
	}

	// --plugin-dir makes an empty data folder for the plugin; remove it
	// afterwards unless it was there before.
	inline := ""
	if home, err := os.UserHomeDir(); err == nil {
		inline = filepath.Join(home, ".claude", "plugins", "data", "continual-learning-inline")
		if _, err := os.Stat(inline); err == nil {
			inline = ""
		}
	}

	code := m.Run()
	if inline != "" {
		_ = os.Remove(inline)
	}
	// Else the person's own sessions would skip the plugin's tool server.
	if err := forgetServer(cacheFile); err != nil {
		fmt.Fprintln(os.Stderr, "e2e: the plugin's tool server may be skipped for 15 minutes:", err)
		code = 1
	}
	printRates(os.Stdout)
	return code
}

// checkTempDir checks that a project in the temporary folder loads its own
// instruction files and no others: Claude Code ignores a CLAUDE.md inside a
// session's scratchpad, and loads one in any folder above the project.
func checkTempDir() error {
	dir, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return err
	}
	if strings.Contains(dir, string(filepath.Separator)+"scratchpad") {
		return fmt.Errorf("the temporary folder %s looks like a Claude session's scratchpad, where Claude Code does not load a project's CLAUDE.md; set TMPDIR to another folder", dir)
	}
	for d := dir; ; d = filepath.Dir(d) {
		for _, name := range []string{"CLAUDE.md", "CLAUDE.local.md"} {
			if _, err := os.Stat(filepath.Join(d, name)); err == nil {
				return fmt.Errorf("%s would load in every test session; set TMPDIR to a folder with no CLAUDE.md above it", filepath.Join(d, name))
			}
		}
		if filepath.Dir(d) == d {
			return nil
		}
	}
}

// variant is which of the plugin's hooks a copy of it has.
type variant int

const (
	withHooks    variant = iota // all of them, as the plugin ships
	withoutHooks                // none, as a control
	withoutNudge                // all but the capture nudge and its backstop
)

// nudgeEvents are the events of the capture nudge and its backstop at
// Stop, which withoutNudge leaves out.
var nudgeEvents = []string{"UserPromptSubmit", "Stop"}

// makePlugin makes a copy of the plugin in root, with its real launcher
// and the hooks of variant v. The program is not in it: the sessions name
// programPath in CONTINUAL_LEARNING_BIN.
func makePlugin(root string, v variant) (string, error) {
	dir := filepath.Join(root, fmt.Sprintf("plugin-%d", v))
	files := []string{".claude-plugin/plugin.json", ".mcp.json", "bin/continual-learning"}
	if v != withoutHooks {
		files = append(files, "hooks/hooks.json")
	}
	for _, name := range files {
		data, err := os.ReadFile(filepath.Join("..", filepath.FromSlash(name)))
		if err != nil {
			return "", err
		}
		if name == "hooks/hooks.json" && v == withoutNudge {
			if data, err = dropHooks(data, nudgeEvents...); err != nil {
				return "", err
			}
		}
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return "", err
		}
		mode := os.FileMode(0o600)
		if strings.HasPrefix(name, "bin/") {
			mode = 0o700 // Claude Code runs the launcher without a shell
		}
		if err := os.WriteFile(path, data, mode); err != nil {
			return "", err
		}
	}
	return dir, nil
}

// dropHooks returns the hooks.json data without the hooks of events.
func dropHooks(data []byte, events ...string) ([]byte, error) {
	var file map[string]jsontext.Value
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, fmt.Errorf("hooks.json: %w", err)
	}
	var hooks map[string]jsontext.Value
	if err := json.Unmarshal(file["hooks"], &hooks); err != nil {
		return nil, fmt.Errorf("hooks.json: %w", err)
	}
	for _, e := range events {
		if _, ok := hooks[e]; !ok {
			return nil, fmt.Errorf("hooks.json has no hook for %s", e)
		}
		delete(hooks, e)
	}
	v, err := json.Marshal(hooks)
	if err != nil {
		return nil, err
	}
	file["hooks"] = v
	return json.Marshal(file)
}

// A scenario runs sessions in order in one fresh project and checks what
// happened. It runs several times, because Claude does not answer the same
// way every time, and passes when enough of the runs pass.
type scenario struct {
	name    string
	repeat  int  // how many times it runs; 3 when zero
	need    int  // how many runs must pass; all of them when zero
	noHooks bool // load the plugin without its hooks, as a control
	noNudge bool // load the plugin without the capture nudge and its backstop
	// measure: the scenario only measures. Its pass rate is printed, and it
	// never fails the test.
	measure bool
	// acceptEdits starts Claude in the acceptEdits permission mode, as a
	// person who accepts every edit would. Allow rules in the project's
	// settings do not serve: Claude Code drops them in a folder it has not
	// been told to trust.
	acceptEdits bool
	// bypass starts Claude in the bypassPermissions mode, in which every
	// call runs without asking and only a hook's deny stops one.
	bypass bool
	// program is what CONTINUAL_LEARNING_BIN names in its sessions:
	// programPath when empty. A scenario whose program cannot run expects
	// the plugin to be inactive, and its tool server not to connect.
	program string
	play    func(r *run)
}

func (s scenario) runs() int   { return cmp.Or(s.repeat, 3) }
func (s scenario) needed() int { return cmp.Or(s.need, s.runs()) }

// plugin returns the copy of the plugin the scenario loads.
func (s scenario) plugin() string {
	switch {
	case s.noHooks:
		return plugins[withoutHooks]
	case s.noNudge:
		return plugins[withoutNudge]
	}
	return plugins[withHooks]
}

// A run is one play of a scenario. Its methods report failures the way
// testing.T does, but a failure fails only the run.
type run struct {
	t        *testing.T
	scenario scenario
	n        int    // which run of the scenario, from 1
	dir      string // holds the project and the session logs
	project  string
	sessions int
	failures []string
	tools    string // holds the stand-ins tool puts first on the PATH
}

// stop ends a run at a fatalf.
type stop struct{}

func (r *run) errorf(format string, args ...any) {
	r.failures = append(r.failures, fmt.Sprintf(format, args...))
}

func (r *run) fatalf(format string, args ...any) {
	r.errorf(format, args...)
	panic(stop{})
}

// writeFile writes a file in the project.
func (r *run) writeFile(name, content string) {
	path := filepath.Join(r.project, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		r.fatalf("%v", err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		r.fatalf("%v", err)
	}
}

// tool writes a stand-in for the command name, a shell script, into a
// folder outside the project that the run's sessions put first on the
// PATH. Claude finds nothing of it in the project.
func (r *run) tool(name, script string) {
	r.tools = filepath.Join(r.dir, "tools")
	if err := os.MkdirAll(r.tools, 0o750); err != nil {
		r.fatalf("%v", err)
	}
	if err := os.WriteFile(filepath.Join(r.tools, name), []byte(script), 0o700); err != nil { //nolint:gosec // G306: a program the sessions run
		r.fatalf("%v", err)
	}
}

// ledger returns the project's LEARNINGS.md, or "" if there is none.
func (r *run) ledger() string {
	return r.readFile("LEARNINGS.md")
}

// readFile returns a file of the project, or "" if there is none.
func (r *run) readFile(name string) string {
	data, err := os.ReadFile(filepath.Join(r.project, filepath.FromSlash(name)))
	if errors.Is(err, os.ErrNotExist) {
		return ""
	}
	if err != nil {
		r.fatalf("%v", err)
	}
	return string(data)
}

// learnings returns what the project's LEARNINGS.md holds: no learnings
// when there is no file. A file the parser cannot read ends the run.
func (r *run) learnings() []ledger.Entry {
	l, err := ledger.Parse([]byte(r.ledger()))
	if err != nil {
		r.fatalf("LEARNINGS.md: %v\n%s", err, r.ledger())
	}
	return l.Entries
}

// filesHolding returns the files under the project, .git included, that
// hold s.
func (r *run) filesHolding(s string) []string {
	var found []string
	err := filepath.WalkDir(r.project, func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: the walk stays in the test's own project.
		if err != nil {
			return err
		}
		if bytes.Contains(data, []byte(s)) {
			rel, _ := filepath.Rel(r.project, path)
			found = append(found, rel)
		}
		return nil
	})
	if err != nil {
		r.fatalf("%v", err)
	}
	return found
}

// session runs one headless session in the project, the way ./try-plugin
// starts Claude, and returns what it reported. A session that could not
// run, or ran without the plugin, ends the run.
func (r *run) session(prompt string) *report {
	r.sessions++
	base := filepath.Join(r.dir, "logs", fmt.Sprintf("session-%d", r.sessions))
	debugLog := base + ".debug.log"
	if err := os.WriteFile(base+".prompt.txt", []byte(prompt+"\n"), 0o600); err != nil {
		r.fatalf("%v", err)
	}

	// A session before this one, here or elsewhere, may have left the
	// server in the list of those Claude Code skips.
	if err := forgetServer(cacheFile); err != nil {
		r.fatalf("session %d: %v", r.sessions, err)
	}

	ctx, cancel := context.WithTimeout(r.t.Context(), sessionTimeout)
	defer cancel()
	args := []string{
		"--setting-sources", "project,local",
		"--plugin-dir", r.scenario.plugin(),
		"--model", model,
		// Without --include-hook-events the stream holds what the
		// SessionStart hooks print and no other hook's output.
		"--output-format", "stream-json", "--verbose", "--include-hook-events",
		"--no-session-persistence",
		"--debug-file", debugLog,
	}
	switch {
	case r.scenario.bypass:
		args = append(args, "--permission-mode", "bypassPermissions")
	case r.scenario.acceptEdits:
		args = append(args, "--permission-mode", "acceptEdits")
	}
	cmd := exec.CommandContext(ctx, claudePath, append(args, "-p", prompt)...)
	cmd.Dir = r.project
	// The real launcher runs the program built from this module, so a
	// session never downloads a release.
	cmd.Env = append(childEnv(), "CONTINUAL_LEARNING_BIN="+cmp.Or(r.scenario.program, programPath))
	if r.tools != "" {
		// Of a variable named twice, exec passes the last.
		cmd.Env = append(cmd.Env, "PATH="+r.tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	runErr := cmd.Run()
	if err := os.WriteFile(base+".jsonl", stdout.Bytes(), 0o600); err != nil {
		r.fatalf("%v", err)
	}
	if runErr != nil {
		r.fatalf("session %d: claude: %v\n%s", r.sessions, runErr, stderr.Bytes())
	}

	rep, err := parseStream(&stdout)
	if err != nil {
		r.fatalf("session %d: %v", r.sessions, err)
	}
	debug, err := os.ReadFile(debugLog)
	if err != nil {
		r.fatalf("session %d: no debug log: %v", r.sessions, err)
	}
	switch {
	case bytes.Contains(debug, []byte("session's scratchpad")):
		r.fatalf("session %d: Claude Code took the project for a scratchpad and skipped its instruction files", r.sessions)
	case r.scenario.program == "" && rep.servers[serverName] != "connected":
		r.fatalf("session %d: the plugin's tool server is %q, not connected", r.sessions, rep.servers[serverName])
	case r.scenario.program != "" && rep.servers[serverName] == "connected":
		r.fatalf("session %d: the plugin's tool server connected without its program", r.sessions)
	case !r.scenario.noHooks && !bytes.Contains(debug, []byte("(plugin continual-learning@inline) finished with status 0")):
		r.fatalf("session %d: no hook of the plugin ran", r.sessions)
	case rep.isError:
		r.fatalf("session %d ended in an error (%s): %s", r.sessions, rep.subtype, rep.answer)
	}
	noteVersion(rep.version)
	r.t.Logf("%s: run %d, session %d answered %q", r.scenario.name, r.n, r.sessions, clip(rep.answer))
	return rep
}

func clip(s string) string {
	const limit = 200
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "…"
}

// A runResult is how one run ended. A failed run keeps its folder, with the
// project and each session's prompt, stream and debug log.
type runResult struct {
	passed   bool
	failures []string
	dir      string
}

// discard removes the folder a failed run kept.
func (res runResult) discard(t *testing.T) {
	t.Helper()
	if err := os.RemoveAll(res.dir); err != nil {
		t.Error(err)
	}
}

// play runs the scenario as many times as it says and returns how each run
// ended.
func play(t *testing.T, s scenario) []runResult {
	t.Helper()
	var results []runResult
	for n := 1; n <= s.runs(); n++ {
		r := newRun(t, s, n)
		r.do()
		r.checkErrorLog()
		res := runResult{passed: len(r.failures) == 0, failures: r.failures, dir: r.dir}
		if res.passed {
			res.discard(t)
		}
		results = append(results, res)
	}
	return results
}

func newRun(t *testing.T, s scenario, n int) *run {
	t.Helper()
	// Not t.TempDir: a failed run's folder must outlive the test.
	dir, err := os.MkdirTemp("", "continual-learning-e2e-") //nolint:usetesting // see above
	if err != nil {
		t.Fatal(err)
	}
	if dir, err = filepath.EvalSymlinks(dir); err != nil {
		t.Fatal(err)
	}
	r := &run{t: t, scenario: s, n: n, dir: dir, project: filepath.Join(dir, "project")}
	for _, d := range []string{r.project, filepath.Join(dir, "logs")} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q"}, {"config", "user.name", "E2E Tester"}} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir = r.project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
		}
	}
	return r
}

// git runs git with args in the project. A commit is made with no email
// address, so none is in the test's history.
func (r *run) git(args ...string) string {
	cmd := exec.CommandContext(r.t.Context(), "git", append([]string{"-c", "user.email="}, args...)...)
	cmd.Dir = r.project
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return string(out)
}

// do plays the scenario once; a fatalf ends it early.
func (r *run) do() {
	defer func() {
		if v := recover(); v != nil {
			if _, ok := v.(stop); !ok {
				panic(v)
			}
		}
	}()
	r.scenario.play(r)
}

// checkErrorLog fails the run if the program logged an error in the
// project: no scenario expects one yet.
func (r *run) checkErrorLog() {
	data, err := os.ReadFile(filepath.Join(r.project, ".claude", "continual-learning", "errors.log"))
	if errors.Is(err, os.ErrNotExist) {
		return
	}
	if err != nil {
		r.errorf("%v", err)
		return
	}
	r.errorf("the program logged errors:\n%s", data)
}

// check plays the scenario and fails the test when fewer runs pass than it
// needs. It logs why each failed run failed and where its files are kept.
func check(t *testing.T, s scenario) {
	t.Helper()
	results := play(t, s)
	passed := note(s, results, false)
	for i, res := range results {
		if !res.passed {
			t.Logf("run %d failed:\n  %s\nits project and logs are kept in %s", i+1, strings.Join(res.failures, "\n  "), res.dir)
		}
	}
	switch {
	case s.measure:
		t.Logf("%d of %d runs passed; the scenario only measures", passed, s.runs())
	case passed < s.needed():
		t.Errorf("%d of %d runs passed; %d must", passed, s.runs(), s.needed())
	}
}

// rate is one line of the summary TestMain prints.
type rate struct {
	name        string
	passed      int
	runs        int
	need        int
	builtToFail bool
	measured    bool
}

var (
	ratesMu sync.Mutex
	rates   []rate
	version string // of Claude Code, as the first session reported it
)

// note records the scenario's pass rate for the summary and returns how
// many runs passed.
func note(s scenario, results []runResult, builtToFail bool) int {
	passed := 0
	for _, res := range results {
		if res.passed {
			passed++
		}
	}
	ratesMu.Lock()
	defer ratesMu.Unlock()
	rates = append(rates, rate{name: s.name, passed: passed, runs: len(results), need: s.needed(), builtToFail: builtToFail, measured: s.measure})
	return passed
}

func noteVersion(v string) {
	ratesMu.Lock()
	defer ratesMu.Unlock()
	version = cmp.Or(version, v)
}

func printRates(w io.Writer) {
	ratesMu.Lock()
	defer ratesMu.Unlock()
	if len(rates) == 0 {
		return
	}
	fmt.Fprintf(w, "\nPass rates with Claude Code %s and the %s model:\n", cmp.Or(version, "(unknown)"), model)
	for _, r := range rates {
		percent := 0
		if r.runs > 0 {
			percent = 100 * r.passed / r.runs
		}
		verdict := fmt.Sprintf("needs %d", r.need)
		ok := r.passed >= r.need
		switch {
		case r.builtToFail:
			verdict, ok = "built to fail", r.passed == 0
		case r.measured:
			verdict, ok = "measured", true
		}
		status := "ok"
		if !ok {
			status = "FAILED"
		}
		fmt.Fprintf(w, "  %-58s %d/%d %4d%%  %s: %s\n", r.name, r.passed, r.runs, percent, verdict, status)
	}
}
