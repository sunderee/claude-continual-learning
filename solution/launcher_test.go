package solution_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"os/signal"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/sunderee/claude-continual-learning/solution"
)

// launcherScript is the plugin's launcher, relative to this folder.
const launcherScript = "bin/continual-learning"

// testVersion is the version in the plugin folders the tests make.
const testVersion = "1.2.3"

// readmeURL is where every message of the launcher points.
const readmeURL = "https://github.com/sunderee/claude-continual-learning#readme"

// fakeProgram stands in for a release binary. It prints its arguments, then
// copies stdin, and exits 3 when its first argument is exit3.
const fakeProgram = `#!/bin/sh
printf 'fake'
printf ' [%s]' "$@"
printf '\n'
cat
[ "${1-}" = exit3 ] && exit 3
exit 0
`

// hostAsset is the release file for the platform the tests run on.
var hostAsset = "continual-learning_" + runtime.GOOS + "_" + runtime.GOARCH

// baseTools are the commands the launcher may use on every path.
var baseTools = []string{"uname", "mkdir", "mv", "rm", "chmod", "cat", "find"}

func sha256Hex(data string) string {
	sum := sha256.Sum256([]byte(data))
	return hex.EncodeToString(sum[:])
}

// shells returns the shells the launcher must run under. Both must be
// installed: dash is the strictest POSIX shell at hand, and bash the most
// common /bin/sh.
func shells(t *testing.T) []string {
	t.Helper()
	var paths []string
	for _, name := range []string{"dash", "bash"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Fatalf("%s is not installed; the launcher tests need it", name)
		}
		paths = append(paths, p)
	}
	return paths
}

// world is a plugin folder, a release server and a PATH for one launcher
// test.
type world struct {
	t      *testing.T
	shell  string
	root   string // the plugin folder
	data   string // CLAUDE_PLUGIN_DATA
	tools  string // the only folder on PATH
	server *httptest.Server
	env    map[string]string

	mu       sync.Mutex
	requests []string                                     // paths asked for, in order
	serve    func(w http.ResponseWriter, r *http.Request) // answers every request
}

// newWorld makes a plugin folder holding the launcher, VERSION and a
// checksums.txt that lists fakeProgram for this platform, a release server
// that serves fakeProgram, and a PATH with baseTools and the extra tools.
func newWorld(t *testing.T, shell string, extra ...string) *world {
	t.Helper()
	base := t.TempDir()
	w := &world{
		t:     t,
		shell: shell,
		root:  filepath.Join(base, "my plugins", "continual learning"),
		data:  filepath.Join(base, "plugin data"),
		tools: filepath.Join(base, "tools"),
	}
	launcher, err := os.ReadFile(launcherScript)
	if err != nil {
		t.Fatal(err)
	}
	w.writeFile("bin/continual-learning", string(launcher))
	w.writeFile("VERSION", testVersion+"\n")
	var sums strings.Builder
	for _, name := range releaseNames {
		sum := strings.Repeat("0", 64)
		if name == hostAsset {
			sum = sha256Hex(fakeProgram)
		}
		fmt.Fprintf(&sums, "%s  %s\n", sum, name)
	}
	w.writeFile("checksums.txt", sums.String())

	if err := os.MkdirAll(w.tools, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, tool := range append(slices.Clone(baseTools), extra...) {
		w.addTool(tool)
	}

	w.serve = w.release(fakeProgram)
	w.server = httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		w.mu.Lock()
		w.requests = append(w.requests, r.URL.Path)
		serve := w.serve
		w.mu.Unlock()
		serve(rw, r)
	}))
	t.Cleanup(w.server.Close)

	w.env = map[string]string{
		"PATH":                            w.tools,
		"HOME":                            base,
		"CLAUDE_PLUGIN_DATA":              w.data,
		"CONTINUAL_LEARNING_DOWNLOAD_URL": w.server.URL,
		"GOCACHE":                         goCache(t),
	}
	return w
}

// goCacheDir is the build cache of the go command, so that builds from
// source in the tests reuse it.
var goCacheDir = sync.OnceValues(func() (string, error) {
	out, err := exec.Command("go", "env", "GOCACHE").Output()
	return strings.TrimSpace(string(out)), err
})

func goCache(t *testing.T) string {
	t.Helper()
	dir, err := goCacheDir()
	if err != nil {
		t.Fatalf("go env GOCACHE: %v", err)
	}
	return dir
}

// writeFile writes a file in the plugin folder.
func (w *world) writeFile(name, content string) {
	w.t.Helper()
	path := filepath.Join(w.root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		w.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		w.t.Fatal(err)
	}
}

// addTool puts a command of this machine on the world's PATH, or fails the
// test if the machine does not have it.
func (w *world) addTool(name string) {
	w.t.Helper()
	path, err := exec.LookPath(name)
	if err != nil {
		w.t.Fatalf("%s is not installed", name)
	}
	if err := os.Symlink(path, filepath.Join(w.tools, name)); err != nil {
		w.t.Fatal(err)
	}
}

// fakeTool puts a shell script on the world's PATH under name.
func (w *world) fakeTool(name, script string) {
	w.t.Helper()
	path := filepath.Join(w.tools, name)
	_ = os.Remove(path)
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // a command on the test's PATH must be executable
		w.t.Fatal(err)
	}
}

// release returns a handler that serves body as this version's file for
// this platform, and 404 for anything else.
func (w *world) release(body string) func(http.ResponseWriter, *http.Request) {
	return func(rw http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v"+testVersion+"/"+hostAsset {
			http.NotFound(rw, r)
			return
		}
		_, _ = rw.Write([]byte(body))
	}
}

func (w *world) setServe(serve func(http.ResponseWriter, *http.Request)) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.serve = serve
}

// requested returns the paths the server was asked for, in order.
func (w *world) requested() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return slices.Clone(w.requests)
}

func (w *world) requestCount() int { return len(w.requested()) }

// command returns the launcher as Claude Code runs it, with the shell,
// args and stdin. It runs in the plugin folder, so anything a bad VERSION
// made the shell run would leave its mark there.
func (w *world) command(stdin string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(w.t.Context(), w.shell, append([]string{filepath.Join(w.root, "bin", "continual-learning")}, args...)...)
	cmd.Dir = w.root
	for k, v := range w.env {
		cmd.Env = append(cmd.Env, k+"="+v)
	}
	cmd.Stdin = strings.NewReader(stdin)
	return cmd
}

// launched is how one run of the launcher ended.
type launched struct {
	stdout, stderr string
	code           int
	elapsed        time.Duration
}

// run runs the launcher to the end.
func (w *world) run(stdin string, args ...string) launched {
	w.t.Helper()
	cmd := w.command(stdin, args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	start := time.Now()
	err := cmd.Run()
	res := launched{stdout: stdout.String(), stderr: stderr.String(), elapsed: time.Since(start)}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		res.code = exit.ExitCode()
	case err != nil:
		w.t.Fatal(err)
	}
	return res
}

// cacheDir is where the launcher keeps the binary of testVersion.
func (w *world) cacheDir() string {
	return filepath.Join(w.data, "bin", testVersion)
}

// cached lists the files in the cache folder.
func (w *world) cached() []string {
	w.t.Helper()
	entries, err := os.ReadDir(w.cacheDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		w.t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

// wantRan checks that the launcher ran fakeProgram with args and stdin.
func (w *world) wantRan(res launched, stdin string, args ...string) {
	w.t.Helper()
	want := "fake"
	for _, a := range args {
		want += " [" + a + "]"
	}
	want += "\n" + stdin
	if res.code != 0 || res.stdout != want || res.stderr != "" {
		w.t.Errorf("exit %d, stdout %q, stderr %q; want 0, %q and nothing", res.code, res.stdout, res.stderr, want)
	}
}

// wantInactive checks that the launcher gave up the way the spec says: exit
// 0, nothing on stdout, and one line on stderr that names the README and
// contains each of the words.
func (w *world) wantInactive(res launched, words ...string) {
	w.t.Helper()
	if res.code != 0 || res.stdout != "" {
		w.t.Errorf("exit %d, stdout %q; want 0 and nothing", res.code, res.stdout)
	}
	if strings.Count(res.stderr, "\n") != 1 || !strings.HasSuffix(res.stderr, "\n") || !strings.Contains(res.stderr, readmeURL) {
		w.t.Errorf("stderr %q, want one line that names the README", res.stderr)
	}
	for _, word := range words {
		if !strings.Contains(res.stderr, word) {
			w.t.Errorf("stderr %q does not say %q", res.stderr, word)
		}
	}
}

func TestLauncherDownloadsVerifiesAndRuns(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			res := w.run(`{"hook_event_name":"Stop"}`, "hook")
			w.wantRan(res, `{"hook_event_name":"Stop"}`, "hook")
			if got := w.requested(); !slices.Equal(got, []string{"/v" + testVersion + "/" + hostAsset}) {
				t.Errorf("requests %q", got)
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only %s", got, hostAsset)
			}
		})
	}
}

func TestLauncherUsesTheCache(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			w.wantRan(w.run("", "version"), "", "version")
			// With no downloader on the PATH, only the cache can serve it.
			if err := os.Remove(filepath.Join(w.tools, "curl")); err != nil {
				t.Fatal(err)
			}
			w.wantRan(w.run("in", "hook"), "in", "hook")
			if n := w.requestCount(); n != 1 {
				t.Errorf("%d requests, want 1", n)
			}
		})
	}
}

// TestLauncherFastPathBudget: with the binary cached, the launcher adds
// little to the time of a hook call. It measures time, so the shells take
// turns, and make test runs it once more without the race detector.
func TestLauncherFastPathBudget(t *testing.T) {
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			w := newWorld(t, shell, "curl", "shasum")
			w.wantRan(w.run("", "hook"), "", "hook")
			var times []time.Duration
			for range 3 {
				res := w.run("", "hook")
				w.wantRan(res, "", "hook")
				times = append(times, res.elapsed)
			}
			// The cache served the timed runs.
			if n := w.requestCount(); n != 1 {
				t.Errorf("%d requests, want the first run's 1", n)
			}
			if best := slices.Min(times); best > fastPathBudget {
				t.Errorf("the fastest of three cached runs took %v, over %v", best, fastPathBudget)
			}
		})
	}
}

func TestLauncherArguments(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			args := []string{"show", "two words", `quote " and $HOME`, "", "*"}
			w.wantRan(w.run("", args...), "", args...)
			if res := w.run("", "exit3"); res.code != 3 {
				t.Errorf("exit %d, want the program's own 3", res.code)
			}
		})
	}
}

func TestLauncherOverride(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			w.fakeTool("dev-build", `printf 'dev %s\n' "$*"`)
			w.env["CONTINUAL_LEARNING_BIN"] = filepath.Join(w.tools, "dev-build")
			if res := w.run("", "hook"); res.code != 0 || res.stdout != "dev hook\n" {
				t.Errorf("exit %d, stdout %q; want the override to run", res.code, res.stdout)
			}
			if n := w.requestCount(); n != 0 {
				t.Errorf("%d requests, want none", n)
			}
			if _, err := os.Stat(w.data); !errors.Is(err, os.ErrNotExist) {
				t.Errorf("the launcher made %s", w.data)
			}

			w.env["CONTINUAL_LEARNING_BIN"] = filepath.Join(w.tools, "missing")
			w.wantInactive(w.run("", "hook"), "CONTINUAL_LEARNING_BIN")

			// Empty is the same as unset.
			w.env["CONTINUAL_LEARNING_BIN"] = ""
			w.wantRan(w.run("", "hook"), "", "hook")
		})
	}
}

func TestLauncherWithoutPluginData(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			delete(w.env, "CLAUDE_PLUGIN_DATA")
			w.wantRan(w.run("", "hook"), "", "hook")
			if _, err := os.Stat(filepath.Join(w.root, ".cache", testVersion, hostAsset)); err != nil {
				t.Errorf("the binary is not cached in the plugin folder: %v", err)
			}
		})
	}
}

// needTools skips the test when a tool is not installed, except on Linux
// CI, where every case must run: a skip does not show in CI's output.
func needTools(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			if runtime.GOOS == "linux" && os.Getenv("CI") != "" {
				t.Fatalf("%s is not installed on this CI runner, which must run every case", tool)
			}
			t.Skipf("%s is not installed here; CI runs this case on Linux", tool)
		}
	}
}

// TestLauncherTools: each downloader and each checksum tool works alone.
// wget comes with sleep, which its watchdog needs.
func TestLauncherTools(t *testing.T) {
	t.Parallel()
	for _, tools := range [][]string{{"curl", "shasum"}, {"curl", "sha256sum"}, {"wget", "shasum"}, {"wget", "sha256sum"}} {
		t.Run(strings.Join(tools, "+"), func(t *testing.T) {
			needTools(t, tools...)
			for _, shell := range shells(t) {
				t.Run(filepath.Base(shell), func(t *testing.T) {
					t.Parallel()
					world := tools
					if tools[0] == "wget" {
						world = append(slices.Clone(tools), "sleep") // for wget's watchdog
					}
					w := newWorld(t, shell, world...)
					w.wantRan(w.run("", "hook"), "", "hook")
				})
			}
		})
	}
}

// TestLauncherPlatforms: each name uname -sm may give maps to a release
// file. The fake uname prints the same line whatever it is asked, which
// holds because the launcher asks once, for both names.
func TestLauncherPlatforms(t *testing.T) {
	t.Parallel()
	tests := []struct{ uname, asset string }{
		{"Darwin arm64", "continual-learning_darwin_arm64"},
		{"Darwin x86_64", "continual-learning_darwin_amd64"},
		{"Linux x86_64", "continual-learning_linux_amd64"},
		{"Linux amd64", "continual-learning_linux_amd64"},
		{"Linux aarch64", "continual-learning_linux_arm64"},
		{"Linux arm64", "continual-learning_linux_arm64"},
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			for _, tt := range tests {
				w := newWorld(t, shell, "curl", "shasum")
				w.fakeTool("uname", "echo '"+tt.uname+"'")
				// The file for another platform cannot run here, so only the
				// request is checked: the checksum of this platform's file
				// stands in for it.
				w.writeFile("checksums.txt", sha256Hex(fakeProgram)+"  "+tt.asset+"\n")
				w.setServe(func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(fakeProgram)) })
				w.run("", "hook")
				if want := []string{"/v" + testVersion + "/" + tt.asset}; !slices.Equal(w.requested(), want) {
					t.Errorf("uname %q: requests %q, want %q", tt.uname, w.requested(), want)
				}
			}
		})
	}
}

func TestLauncherUnsupportedPlatform(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			for _, uname := range []string{"Plan9 mips", "FreeBSD amd64", "Linux i686", "Darwin", "", "Linux x86_64 extra"} {
				w := newWorld(t, shell, "curl", "shasum", "go")
				w.fakeTool("uname", "echo '"+uname+"'")
				w.wantInactive(w.run("", "hook"), "platform")
				if n := w.requestCount(); n != 0 {
					t.Errorf("uname %q: %d requests, want none", uname, n)
				}
			}
		})
	}
}

// TestLauncherOfflineWithoutGo: no release server and no Go.
func TestLauncherOfflineWithoutGo(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			w.server.Close()
			w.wantInactive(w.run("", "hook"), "download", "Go")
			if got := w.cached(); slices.Contains(got, hostAsset) {
				t.Errorf("the cache holds %q", got)
			}
		})
	}
}

// TestLauncherTellsClaude: when the launcher gives up during a session's
// first hook, Claude is told the plugin is inactive, and only then: other
// events and the tool server must not get text they cannot read.
func TestLauncherTellsClaude(t *testing.T) {
	t.Parallel()
	startup, err := os.ReadFile("internal/hook/testdata/payloads/session-start-startup.json")
	if err != nil {
		t.Fatal(err)
	}
	prompt, err := os.ReadFile("internal/hook/testdata/payloads/user-prompt-submit.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "shasum")
			res := w.run(string(startup), "hook")
			var answer struct {
				HookSpecificOutput struct {
					HookEventName     string `json:"hookEventName"`
					AdditionalContext string `json:"additionalContext"`
				} `json:"hookSpecificOutput"`
			}
			if err := json.Unmarshal([]byte(res.stdout), &answer, json.RejectUnknownMembers(true)); err != nil {
				t.Fatalf("stdout %q is not a hook answer: %v", res.stdout, err)
			}
			if a := answer.HookSpecificOutput; a.HookEventName != "SessionStart" || !strings.Contains(a.AdditionalContext, "inactive") || !strings.Contains(a.AdditionalContext, readmeURL) {
				t.Errorf("answer %+v, want SessionStart context that says the plugin is inactive and names the README", a)
			}
			if res.code != 0 || strings.Count(res.stderr, "\n") != 1 {
				t.Errorf("exit %d, stderr %q", res.code, res.stderr)
			}

			w.wantInactive(w.run(string(prompt), "hook"))
			w.wantInactive(w.run(`{"jsonrpc":"2.0","id":0,"method":"initialize"}`+"\n", "mcp"))
			w.wantInactive(w.run("", "version"))

			// The reason kept from the last failure is shown again only if it
			// is plain text: here it would break the JSON.
			for _, kept := range []string{`"}],"x":"\`, "a\ttab", "caf\u00e9"} {
				if err := os.WriteFile(filepath.Join(w.cacheDir(), "failed"), []byte(kept+"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
				res := w.run(string(startup), "hook")
				if !jsontext.Value(res.stdout).IsValid() || !strings.Contains(res.stdout, "inactive") || strings.Contains(res.stdout, kept) {
					t.Errorf("kept reason %q: stdout %q, want a valid answer without it", kept, res.stdout)
				}
			}
		})
	}
}

// source puts in the plugin folder a program that prints "built from
// source" and its arguments.
func source(w *world) {
	w.writeFile("go.mod", "module example.com/fake\n\ngo 1.27\n")
	w.writeFile("cmd/continual-learning/main.go", `package main

import (
	"fmt"
	"os"
)

func main() { fmt.Println("built from source", os.Args[1:]) }
`)
}

func TestLauncherBuildsFromSource(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			t.Run("no curl or wget", func(t *testing.T) {
				w := newWorld(t, shell, "shasum", "go")
				source(w)
				if res := w.run("", "hook"); res.code != 0 || res.stdout != "built from source [hook]\n" {
					t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
				}
				if n := w.requestCount(); n != 0 {
					t.Errorf("%d requests, want none", n)
				}
				if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
					t.Errorf("the cache holds %q", got)
				}
			})
			t.Run("the download fails", func(t *testing.T) {
				w := newWorld(t, shell, "curl", "shasum", "go")
				source(w)
				w.setServe(func(rw http.ResponseWriter, _ *http.Request) { http.Error(rw, "gone", http.StatusInternalServerError) })
				if res := w.run("", "hook"); res.code != 0 || res.stdout != "built from source [hook]\n" {
					t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
				}
			})
			// What a failed download left is no program, and go build
			// would not write over it.
			t.Run("the download is not the program", func(t *testing.T) {
				w := newWorld(t, shell, "curl", "shasum", "go")
				source(w)
				w.setServe(w.release(fakeProgram + "\n"))
				if res := w.run("", "hook"); res.code != 0 || res.stdout != "built from source [hook]\n" {
					t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
				}
				if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
					t.Errorf("the cache holds %q", got)
				}
			})
			t.Run("the build fails too", func(t *testing.T) {
				w := newWorld(t, shell, "shasum", "go")
				w.writeFile("go.mod", "module example.com/fake\n\ngo 1.27\n")
				w.writeFile("cmd/continual-learning/main.go", "package main\n\nthis is not Go\n")
				w.wantInactive(w.run("", "hook"), "build")
				if got := w.cached(); slices.Contains(got, hostAsset) {
					t.Errorf("the cache holds %q", got)
				}
			})
		})
	}
}

// evilProgram returns a program that leaves a file behind if it ever runs.
func evilProgram(t *testing.T) (program, ranFile string) {
	t.Helper()
	ranFile = filepath.Join(t.TempDir(), "it ran")
	return "#!/bin/sh\n: > '" + ranFile + "'\n", ranFile
}

// TestLauncherRefusesBadDownloads: whatever arrives that is not the
// released file is deleted and never run.
func TestLauncherRefusesBadDownloads(t *testing.T) {
	t.Parallel()
	evil, ranFile := evilProgram(t)
	tests := []struct {
		name  string
		serve func(rw http.ResponseWriter, r *http.Request)
	}{
		{"another program", func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(evil)) }},
		{"an HTML error page with status 200", func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Type", "text/html")
			_, _ = rw.Write([]byte("<!DOCTYPE html><html><body>Not Found</body></html>"))
		}},
		{"a truncated download", func(rw http.ResponseWriter, _ *http.Request) {
			rw.Header().Set("Content-Length", fmt.Sprint(len(fakeProgram)))
			_, _ = rw.Write([]byte(fakeProgram[:len(fakeProgram)/2]))
			panic(http.ErrAbortHandler)
		}},
		{"the program with a byte added", func(rw http.ResponseWriter, _ *http.Request) { _, _ = rw.Write([]byte(fakeProgram + "\n")) }},
		{"nothing", func(http.ResponseWriter, *http.Request) {}},
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			for _, tt := range tests {
				t.Run(tt.name, func(t *testing.T) {
					w := newWorld(t, shell, "curl", "shasum")
					w.setServe(tt.serve)
					w.wantInactive(w.run("", "hook"))
					if _, err := os.Stat(ranFile); err == nil {
						t.Fatal("the downloaded file ran")
					}
					for _, name := range w.cached() {
						if name != "failed" {
							t.Errorf("the cache holds %s", name)
						}
					}
				})
			}
		})
	}
}

func TestLauncherNeedsAChecksum(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			for name, sums := range map[string]string{
				"no checksums.txt":            "",
				"no line for this platform":   strings.Repeat("0", 64) + "  continual-learning_plan9_mips\n",
				"a line that is not a hash":   "not-a-hash  " + hostAsset + "\n",
				"the hash in capital letters": strings.ToUpper(sha256Hex(fakeProgram)) + "  " + hostAsset + "\n",
				"the hash one digit short":    sha256Hex(fakeProgram)[1:] + "  " + hostAsset + "\n",
			} {
				w := newWorld(t, shell, "curl", "shasum")
				if sums == "" {
					if err := os.Remove(filepath.Join(w.root, "checksums.txt")); err != nil {
						t.Fatal(err)
					}
				} else {
					w.writeFile("checksums.txt", sums)
				}
				w.wantInactive(w.run("", "hook"), "checksum")
				if n := w.requestCount(); n != 0 {
					t.Errorf("%s: %d requests, want none", name, n)
				}
			}
		})
	}
}

// TestLauncherWaitsAfterAFailure: after a failed download, calls in the
// next ten minutes give up at once instead of trying again, so a session
// with no network is not slowed down on every hook.
func TestLauncherWaitsAfterAFailure(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			w.setServe(func(rw http.ResponseWriter, _ *http.Request) { http.Error(rw, "busy", http.StatusServiceUnavailable) })
			w.wantInactive(w.run("", "hook"))
			w.wantInactive(w.run("", "hook"))
			if n := w.requestCount(); n != 1 {
				t.Errorf("%d requests, want 1: the second call should not have tried", n)
			}
			age := func(d time.Duration) {
				t.Helper()
				then := time.Now().Add(-d)
				if err := os.Chtimes(filepath.Join(w.cacheDir(), "failed"), then, then); err != nil {
					t.Fatal(err)
				}
			}
			age(9 * time.Minute)
			w.wantInactive(w.run("", "hook"))
			if n := w.requestCount(); n != 1 {
				t.Errorf("%d requests, want 1: nine minutes is too soon to try again", n)
			}

			// After ten minutes it tries again. When that fails too, the
			// note is renewed, and the next call does not try.
			age(11 * time.Minute)
			w.wantInactive(w.run("", "hook"))
			w.wantInactive(w.run("", "hook"))
			if n := w.requestCount(); n != 2 {
				t.Errorf("%d requests, want 2: a failure after ten minutes should renew the note", n)
			}

			// After ten more minutes it tries again, and this time it works.
			age(11 * time.Minute)
			w.setServe(w.release(fakeProgram))
			w.wantRan(w.run("", "hook"), "", "hook")
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only the binary", got)
			}
		})
	}
}

// TestLauncherCleansUpWhenStopped: a launcher stopped in the middle of a
// download, as Ctrl-C stops a session, leaves no partial file behind.
func TestLauncherCleansUpWhenStopped(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			started := make(chan struct{})
			var once sync.Once
			w.setServe(func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Length", fmt.Sprint(len(fakeProgram)))
				_, _ = rw.Write([]byte(fakeProgram[:10]))
				rw.(http.Flusher).Flush()
				once.Do(func() { close(started) })
				<-r.Context().Done()
			})
			cmd := w.command("", "hook")
			cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			select {
			case <-started:
			case <-time.After(10 * time.Second):
				t.Fatal("the launcher did not start a download")
			}
			// Wait for the partial file, so the stop comes mid-download.
			for deadline := time.Now().Add(10 * time.Second); len(w.cached()) == 0; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("no partial file appeared")
				}
			}
			if err := syscall.Kill(-cmd.Process.Pid, syscall.SIGINT); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			if got := w.cached(); len(got) != 0 {
				t.Errorf("the cache holds %q after the launcher was stopped", got)
			}
		})
	}
}

// downloadCap is how long a download may take in all: docs/technical-spec.md,
// "Distribution and the launcher".
const downloadCap = 20 * time.Second

// stall makes the release server send the first bytes of this version's
// file and then one more byte a second, so that a download never ends of
// itself and neither curl's nor wget's wait for the network runs out. The
// channel it returns gets a value when a request ends, as when its
// downloader stops.
func (w *world) stall() <-chan struct{} {
	ended := make(chan struct{}, 16)
	w.setServe(func(rw http.ResponseWriter, r *http.Request) {
		defer func() { ended <- struct{}{} }()
		rw.Header().Set("Content-Length", fmt.Sprint(100*len(fakeProgram)))
		for chunk := fakeProgram[:10]; ; chunk = "x" {
			if _, err := rw.Write([]byte(chunk)); err != nil {
				return
			}
			rw.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(time.Second):
			}
		}
	})
	return ended
}

// waitForPart waits for a partial file in the cache, and returns its path.
func (w *world) waitForPart() string {
	w.t.Helper()
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		for _, name := range w.cached() {
			if strings.HasPrefix(name, ".part.") {
				return filepath.Join(w.cacheDir(), name)
			}
		}
	}
	w.t.Fatal("no partial file appeared")
	return ""
}

// wantEnded checks that a request to the release server ended soon.
func wantEnded(t *testing.T, ended <-chan struct{}) {
	t.Helper()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Error("the download goes on")
	}
}

// recordPIDs makes wget a stand-in that never ends and sleep one that
// sleeps, both of which add their process id to a file, whose path it
// returns. The stand-in for wget makes the file it is to write.
func (w *world) recordPIDs() string {
	w.t.Helper()
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		w.t.Fatal(err)
	}
	pids := filepath.Join(w.t.TempDir(), "pids")
	record := "echo $$ >>'" + pids + "'\n"
	w.fakeTool("wget", record+`while [ $# -gt 0 ]; do [ "$1" = -O ] && : >"$2"; shift; done`+"\nexec '"+sleep+"' 600")
	w.fakeTool("sleep", record+"exec '"+sleep+"' \"$@\"")
	return pids
}

// wantGone checks that none of the processes whose ids are in the file
// pids still runs.
func wantGone(t *testing.T, pids string, want int) {
	t.Helper()
	data, err := os.ReadFile(pids)
	if err != nil {
		t.Fatal(err)
	}
	fields := strings.Fields(string(data))
	if len(fields) != want {
		t.Errorf("%d processes recorded, want %d: %q", len(fields), want, fields)
	}
	for _, f := range fields {
		var pid int
		if _, err := fmt.Sscan(f, &pid); err != nil {
			t.Fatal(err)
		}
		// An orphan is reaped by the system, which takes a moment.
		deadline := time.Now().Add(3 * time.Second)
		for syscall.Kill(pid, 0) == nil {
			if time.Now().After(deadline) {
				t.Errorf("process %d still runs", pid)
				break
			}
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// TestLauncherCapsTheDownload is #66: a download that goes on and on is
// stopped after 20 seconds in all, so that a first run holds up the start
// of a session no longer. With Go installed, the launcher then builds from
// source, within the 30 seconds Claude Code gives the tool server to
// start.
func TestLauncherCapsTheDownload(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	capped := func(t *testing.T, res launched) {
		t.Helper()
		if res.elapsed < downloadCap-time.Second || res.elapsed > downloadCap+5*time.Second {
			t.Errorf("the launcher gave up after %v, want about %v", res.elapsed, downloadCap)
		}
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			t.Run("curl", func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "curl", "shasum")
				ended := w.stall()
				res := w.run("", "hook")
				w.wantInactive(res, "download")
				capped(t, res)
				wantEnded(t, ended)
				if got := w.cached(); !slices.Equal(got, []string{"failed"}) {
					t.Errorf("the cache holds %q", got)
				}
			})
			t.Run("wget", func(t *testing.T) {
				needTools(t, "wget")
				t.Parallel()
				w := newWorld(t, shell, "wget", "sleep", "shasum")
				ended := w.stall()
				res := w.run("", "hook")
				w.wantInactive(res, "download")
				capped(t, res)
				wantEnded(t, ended)
				if got := w.cached(); !slices.Equal(got, []string{"failed"}) {
					t.Errorf("the cache holds %q", got)
				}
			})
			t.Run("a wget that never ends", func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "shasum")
				pids := w.recordPIDs()
				res := w.run("", "hook")
				w.wantInactive(res, "download")
				capped(t, res)
				wantGone(t, pids, 2)
				if got := w.cached(); !slices.Equal(got, []string{"failed"}) {
					t.Errorf("the cache holds %q", got)
				}
			})
			t.Run("then a build from source", func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "curl", "shasum", "go")
				source(w)
				w.stall()
				res := w.run("", "mcp")
				if res.code != 0 || res.stdout != "built from source [mcp]\n" {
					t.Errorf("exit %d, stdout %q, stderr %q", res.code, res.stdout, res.stderr)
				}
				if res.elapsed > 30*time.Second {
					t.Errorf("the tool server started after %v, over the 30 seconds Claude Code waits", res.elapsed)
				}
			})
		})
	}
}

// TestLauncherWgetNeedsSleep: without sleep there is no watchdog to keep
// wget to its 20 seconds, so the launcher does not start wget at all.
func TestLauncherWgetNeedsSleep(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "shasum")
			ran := filepath.Join(t.TempDir(), "wget ran")
			w.fakeTool("wget", ": >'"+ran+"'")
			w.wantInactive(w.run("", "hook"), "there is no sleep to stop wget after 20 seconds", "Go is not installed")
			if _, err := os.Stat(ran); err == nil {
				t.Error("the launcher ran wget with no sleep for its watchdog")
			}
		})
	}
}

// TestLauncherStopsAtASignal is #67: a signal to the launcher alone, not
// to its process group, as when Claude Code gives up on the tool server,
// stops it at once, with its download, and leaves no partial file.
func TestLauncherStopsAtASignal(t *testing.T) {
	t.Parallel()
	// stop starts the launcher, waits for its partial file and for ready,
	// if not nil, and signals it.
	stop := func(t *testing.T, w *world, sig syscall.Signal, ready func()) {
		t.Helper()
		cmd := w.command("", "mcp")
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		w.waitForPart()
		if ready != nil {
			ready()
		}
		start := time.Now()
		if err := cmd.Process.Signal(sig); err != nil {
			t.Fatal(err)
		}
		_ = cmd.Wait()
		if d := time.Since(start); d > 3*time.Second {
			t.Errorf("the launcher stopped %v after the signal", d)
		}
		if got := w.cached(); len(got) != 0 {
			t.Errorf("the cache holds %q after the launcher stopped", got)
		}
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			for _, sig := range []syscall.Signal{syscall.SIGTERM, syscall.SIGHUP, syscall.SIGINT} {
				t.Run(sig.String(), func(t *testing.T) {
					t.Parallel()
					// A shell cannot trap a signal ignored when it started, as
					// SIGINT is in a job started in the background.
					if signal.Ignored(sig) {
						t.Skipf("%v is ignored in this process, and so in the launcher", sig)
					}
					w := newWorld(t, shell, "curl", "shasum")
					ended := w.stall()
					stop(t, w, sig, nil)
					wantEnded(t, ended)
				})
			}
			t.Run("wget and its watchdog", func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "shasum")
				pids := w.recordPIDs()
				// The watchdog's sleep may start after wget's partial file.
				started := func() {
					for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
						if data, _ := os.ReadFile(pids); len(strings.Fields(string(data))) == 2 {
							return
						}
					}
					t.Fatal("wget and the watchdog's sleep did not both start")
				}
				stop(t, w, syscall.SIGTERM, started)
				wantGone(t, pids, 2)
			})
		})
	}
}

// TestLauncherRemovesALeftPartialFile is #67: a launcher killed outright
// cannot remove its partial file, and its curl goes on to finish it. The
// launchers that follow remove such a file once nothing has written to it
// for over a minute, on the fast path too, and leave a newer one, which
// may be another launcher's download in progress.
func TestLauncherRemovesALeftPartialFile(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			release := make(chan struct{})
			w.setServe(func(rw http.ResponseWriter, r *http.Request) {
				rw.Header().Set("Content-Length", fmt.Sprint(len(fakeProgram)))
				_, _ = rw.Write([]byte(fakeProgram[:10]))
				rw.(http.Flusher).Flush()
				select {
				case <-release:
					_, _ = rw.Write([]byte(fakeProgram[10:]))
				case <-r.Context().Done():
				}
			})
			cmd := w.command("", "mcp")
			if err := cmd.Start(); err != nil {
				t.Fatal(err)
			}
			left := w.waitForPart()
			if err := cmd.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = cmd.Wait()
			close(release)
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if data, _ := os.ReadFile(left); string(data) == fakeProgram {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("curl did not finish the partial file of the launcher it outlived")
				}
			}

			age := func(path string) {
				t.Helper()
				then := time.Now().Add(-3 * time.Minute)
				if err := os.Chtimes(path, then, then); err != nil {
					t.Fatal(err)
				}
			}
			age(left)
			newer := filepath.Join(w.cacheDir(), ".part.1")
			if err := os.WriteFile(newer, []byte("in progress"), 0o600); err != nil {
				t.Fatal(err)
			}
			w.setServe(w.release(fakeProgram))
			w.wantRan(w.run("", "hook"), "", "hook")
			if got := w.cached(); !slices.Equal(got, []string{".part.1", hostAsset}) {
				t.Errorf("after a download, the cache holds %q, want the newer partial file and the program", got)
			}
			age(newer)
			w.wantRan(w.run("", "hook"), "", "hook")
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("after a run from the cache, it holds %q, want only the program", got)
			}
		})
	}
}

// slowly answers each request after a second, so that launchers started
// together all find the first one's download in progress.
func slowly(serve func(http.ResponseWriter, *http.Request)) func(http.ResponseWriter, *http.Request) {
	return func(rw http.ResponseWriter, r *http.Request) {
		select {
		case <-time.After(time.Second):
			serve(rw, r)
		case <-r.Context().Done():
		}
	}
}

// lockBy puts in the cache the lock of a launcher with process id pid,
// made age ago. With pid 0 the lock holds no process id, as a launcher
// killed between making the lock and writing its id leaves it.
func (w *world) lockBy(pid int, age time.Duration) {
	w.t.Helper()
	lock := filepath.Join(w.cacheDir(), ".lock")
	if err := os.MkdirAll(lock, 0o750); err != nil {
		w.t.Fatal(err)
	}
	if pid != 0 {
		if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(fmt.Sprintln(pid)), 0o600); err != nil {
			w.t.Fatal(err)
		}
	}
	then := time.Now().Add(-age)
	if err := os.Chtimes(lock, then, then); err != nil {
		w.t.Fatal(err)
	}
}

// deadPID returns the process id of a process that has ended. It skips
// the test if the system has already given that id to another process.
func deadPID(t *testing.T) int {
	t.Helper()
	dead := exec.CommandContext(t.Context(), "true")
	if err := dead.Run(); err != nil {
		t.Fatal(err)
	}
	pid := dead.Process.Pid
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Skipf("process id %d is in use again (%v)", pid, err)
	}
	return pid
}

// TestLauncherRace: launchers that start together on a first run share one
// download (#89), all run the program, and leave one binary and nothing
// else. Without sleep they cannot wait for one another, and each
// downloads into a file of its own, with the same result.
func TestLauncherRace(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		for _, c := range []struct {
			name     string
			tools    []string
			requests int
		}{
			{"shared", []string{"curl", "shasum", "sleep"}, 1},
			{"each its own", []string{"curl", "shasum"}, 8},
		} {
			t.Run(filepath.Base(shell)+"/"+c.name, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, c.tools...)
				w.setServe(slowly(w.release(fakeProgram)))
				results := make([]launched, 8)
				var wg sync.WaitGroup
				for i := range results {
					wg.Go(func() { results[i] = w.run("", "hook") })
				}
				wg.Wait()
				for _, res := range results {
					w.wantRan(res, "", "hook")
				}
				if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
					t.Errorf("the cache holds %q, want only %s", got, hostAsset)
				}
				if got := w.requested(); len(got) != c.requests {
					t.Errorf("the launchers downloaded %d times, want %d: %q", len(got), c.requests, got)
				}
			})
		}
	}
}

// TestLauncherSharesAFailure (#89): when the download that launchers
// started together share fails, they all give up with its reason, and
// none tries again.
func TestLauncherSharesAFailure(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.setServe(slowly(http.NotFound))
			results := make([]launched, 4)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() { results[i] = w.run("", "hook") })
			}
			wg.Wait()
			for _, res := range results {
				w.wantInactive(res, "the download of "+hostAsset+" "+testVersion+" failed")
			}
			if got := w.cached(); !slices.Equal(got, []string{"failed"}) {
				t.Errorf("the cache holds %q, want only the failure", got)
			}
			if got := w.requested(); len(got) != 1 {
				t.Errorf("the launchers downloaded %d times, want once: %q", len(got), got)
			}
		})
	}
}

// TestLauncherTakesOverFromAKilledLauncher (#89): a launcher waiting for
// another's download, whose launcher is then killed outright, gets the
// program itself at once instead of waiting out its 30 seconds.
func TestLauncherTakesOverFromAKilledLauncher(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			gone := make(chan struct{})
			w.setServe(func(rw http.ResponseWriter, r *http.Request) {
				if len(w.requested()) > 1 {
					w.release(fakeProgram)(rw, r)
					return
				}
				// The first download stalls until its launcher is gone.
				rw.Header().Set("Content-Length", fmt.Sprint(len(fakeProgram)))
				_, _ = rw.Write([]byte(fakeProgram[:10]))
				rw.(http.Flusher).Flush()
				select {
				case <-gone:
				case <-r.Context().Done():
				}
			})
			first := w.command("", "mcp")
			if err := first.Start(); err != nil {
				t.Fatal(err)
			}
			w.waitForPart()
			// The second launcher waits for the lock once it calls sleep.
			sleeping := filepath.Join(w.tools, "sleeping")
			sleep, err := exec.LookPath("sleep")
			if err != nil {
				t.Fatal(err)
			}
			w.fakeTool("sleep", fmt.Sprintf(": >'%s'\nexec '%s' \"$@\"", sleeping, sleep))
			done := make(chan launched, 1)
			go func() { done <- w.run("", "hook") }()
			for deadline := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				if _, err := os.Stat(sleeping); err == nil {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the second launcher never waited")
				}
			}
			if got := w.requested(); len(got) != 1 {
				t.Errorf("while the first launcher downloads, the second downloaded too: %q", got)
			}
			if err := first.Process.Kill(); err != nil {
				t.Fatal(err)
			}
			_ = first.Wait()
			killed := time.Now()
			close(gone)
			res := <-done
			w.wantRan(res, "", "hook")
			if d := time.Since(killed); d > 4*time.Second {
				t.Errorf("the second launcher ran %v after the first was killed", d)
			}
			if got := w.cached(); slices.Contains(got, ".lock") || !slices.Contains(got, hostAsset) {
				t.Errorf("the cache holds %q, want the program and no lock", got)
			}
		})
	}
}

// TestLauncherWaitsForALiveLauncher (#89): a lock whose launcher still runs
// is waited for, at most 30 seconds, and then the launcher gets the
// program itself. Without sleep it cannot wait, and does not.
func TestLauncherWaitsForALiveLauncher(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			t.Run("at most 30 seconds", func(t *testing.T) {
				skipIfShort(t)
				t.Parallel()
				w := newWorld(t, shell, "curl", "shasum", "sleep")
				w.lockBy(os.Getpid(), 0)
				res := w.run("", "hook")
				w.wantRan(res, "", "hook")
				if res.elapsed < 29*time.Second || res.elapsed > 35*time.Second {
					t.Errorf("the launcher ran after %v, want after waiting about 30s", res.elapsed)
				}
			})
			t.Run("without sleep", func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "curl", "shasum")
				w.lockBy(os.Getpid(), 0)
				res := w.run("", "hook")
				w.wantRan(res, "", "hook")
				if res.elapsed > 2*time.Second {
					t.Errorf("the launcher ran after %v, want at once", res.elapsed)
				}
			})
		})
	}
}

// TestLauncherLeavesALockItCannotRemove (#89): a dead launcher's lock that
// cannot be removed is taken over once, not for ever, and the launcher
// goes on alone.
func TestLauncherLeavesALockItCannotRemove(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			if os.Geteuid() == 0 {
				t.Skip("root may change a read-only folder")
			}
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(deadPID(t), 0)
			if err := os.Chmod(w.cacheDir(), 0o500); err != nil { //nolint:gosec // G302: a folder the test made, which nothing may change
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = os.Chmod(w.cacheDir(), 0o700) }) //nolint:gosec // G302: a folder the test made
			res := w.run("", "hook")
			w.wantInactive(res, "download")
			if res.elapsed > 5*time.Second {
				t.Errorf("the launcher gave up after %v, want at once", res.elapsed)
			}
		})
	}
}

// TestLauncherSharesATakeover (#89): launchers that find a dead
// launcher's lock together take it over one at a time, so one downloads
// and the others wait for it.
func TestLauncherSharesATakeover(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.setServe(slowly(w.release(fakeProgram)))
			w.lockBy(deadPID(t), 0)
			results := make([]launched, 4)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() { results[i] = w.run("", "hook") })
			}
			wg.Wait()
			for _, res := range results {
				w.wantRan(res, "", "hook")
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only %s", got, hostAsset)
			}
			if got := w.requested(); len(got) != 1 {
				t.Errorf("the launchers downloaded %d times, want once: %q", len(got), got)
			}
		})
	}
}

// TestLauncherLooksAgainBeforeATakeover (#89): a launcher that may take
// over a dead launcher's lock looks at it again first, and leaves it if
// another launcher has taken it in the meantime. A stand-in mkdir makes
// that happen: as the launcher takes the lock for a takeover, the lock
// gets the process id of a live process, which ends 3 seconds later.
func TestLauncherLooksAgainBeforeATakeover(t *testing.T) {
	t.Parallel()
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(deadPID(t), 0)
			live := exec.CommandContext(t.Context(), "sleep", "3")
			if err := live.Start(); err != nil {
				t.Fatal(err)
			}
			// Reaped at once, so that it is gone, not a zombie, once it ends.
			go func() { _ = live.Wait() }()
			swapped := filepath.Join(w.tools, "swapped")
			w.fakeTool("mkdir", fmt.Sprintf(`case $1 in
*.lock.take)
	if [ ! -e '%[1]s' ]; then
		: >'%[1]s'
		printf '%%s\n' %[2]d >"${1%%.take}/pid"
	fi ;;
esac
exec '%[3]s' "$@"`, swapped, live.Process.Pid, mkdir))
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed < 2*time.Second {
				t.Errorf("the launcher ran after %v: it took over a live launcher's lock", res.elapsed)
			}
			if _, err := os.Stat(swapped); err != nil {
				t.Errorf("the launcher never took the lock for a takeover: %v", err)
			}
		})
	}
}

// TestLauncherTakesOverALockWithoutAPid (#89): a lock that holds no
// process id a second after it was seen is left from a launcher killed
// between making it and writing its id, and is taken over, not waited
// for until the 30 seconds are up. How it is taken over, by writing the
// launcher's own id into it, TestLauncherWaitsForASlowLauncher checks
// (#95).
func TestLauncherTakesOverALockWithoutAPid(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(0, 0)
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed > 5*time.Second {
				t.Errorf("the launcher ran after %v, want within a few seconds", res.elapsed)
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only the program", got)
			}
		})
	}
}

// TestLauncherLeavesALockWithAnEmptyPidFile (#95): an empty pid file may be
// a live launcher's that is writing its id, and noclobber cannot write
// into it, so the lock is left for the sweep. After its tries the launcher
// gets the program on its own, well within the 30 seconds.
func TestLauncherLeavesALockWithAnEmptyPidFile(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(0, 0)
			pid := filepath.Join(w.cacheDir(), ".lock", "pid")
			if err := os.WriteFile(pid, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed > 10*time.Second {
				t.Errorf("the launcher ran after %v, want within a few seconds", res.elapsed)
			}
			if got := w.cached(); !slices.Equal(got, []string{".lock", hostAsset}) {
				t.Errorf("the cache holds %q, want the lock left and the program", got)
			}
			if data, err := os.ReadFile(pid); err != nil || len(data) != 0 {
				t.Errorf("the pid file holds %q (%v), want it left empty", data, err)
			}
		})
	}
}

// TestLauncherGoesOnWhenItCannotWriteItsId (#95): a launcher that made the
// lock but cannot write its id into it, as on a full disk, and finds no
// other launcher's id there, goes on on its own at once.
func TestLauncherGoesOnWhenItCannotWriteItsId(t *testing.T) {
	t.Parallel()
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			// A folder where the pid file would go makes the write fail.
			w.fakeTool("mkdir", fmt.Sprintf(`'%[1]s' "$@" || exit
case $1 in
*/.lock) '%[1]s' "$1/pid" ;;
esac`, mkdir))
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed > 2*time.Second {
				t.Errorf("the launcher ran after %v, want at once", res.elapsed)
			}
		})
	}
}

// TestLauncherWaitsForASlowLauncher (#95): a launcher held up between
// making the lock and writing its process id, as one can be on a busy
// machine, may find the lock taken over by then, as one left without an
// id. The launcher that takes the lock over writes its own id there, and
// the held-up one goes on then. A launcher that removed such a lock
// instead, as before #95, would let the held-up one go on while it
// removes it, and the test catches that too. Only one of them holds the
// lock, and the program is downloaded once.
func TestLauncherWaitsForASlowLauncher(t *testing.T) {
	t.Parallel()
	mkdir, err := exec.LookPath("mkdir")
	if err != nil {
		t.Fatal(err)
	}
	rm, err := exec.LookPath("rm")
	if err != nil {
		t.Fatal(err)
	}
	sleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			// The download takes a second, so that the launcher that
			// took the lock over still downloads when the held-up one
			// goes on.
			w.setServe(slowly(w.release(fakeProgram)))
			// A launcher that removes the lock while it holds the
			// second lock is taking it over: the held-up launcher goes
			// on then, and the removal waits until it has written its
			// id, for at most 3 seconds.
			goOn := filepath.Join(w.tools, "go-on")
			w.fakeTool("rm", fmt.Sprintf(`for a; do
	case $a in
	*/.lock)
		if [ -d "$a.take" ] && [ ! -e '%[1]s' ]; then
			: >'%[1]s'
			i=0
			while [ ! -s "$a/pid" ] && [ "$i" -lt 30 ]; do
				'%[2]s' 0.1
				i=$((i + 1))
			done
		fi ;;
	esac
done
exec '%[3]s' "$@"`, goOn, sleep, rm))
			// The first launcher to make the lock is held up until
			// another has written its id there or removes the lock,
			// for at most 10 seconds.
			slow := filepath.Join(w.tools, "slow")
			reached := filepath.Join(w.tools, "reached")
			w.fakeTool("mkdir", fmt.Sprintf(`'%[1]s' "$@" || exit
case $1 in
*/.lock)
	if [ ! -e '%[2]s' ]; then
		: >'%[2]s'
		i=0
		while [ ! -e '%[3]s' ] && [ ! -s "$1/pid" ] && [ "$i" -lt 100 ]; do
			'%[4]s' 0.1
			i=$((i + 1))
		done
		[ "$i" -ge 100 ] || : >'%[5]s'
	fi ;;
esac`, mkdir, slow, goOn, sleep, reached))
			results := make([]launched, 4)
			var wg sync.WaitGroup
			for i := range results {
				wg.Go(func() { results[i] = w.run("", "hook") })
			}
			wg.Wait()
			for _, res := range results {
				w.wantRan(res, "", "hook")
			}
			if _, err := os.Stat(reached); err != nil {
				t.Errorf("no launcher took the held-up one's lock over: %v", err)
			}
			if got := w.requested(); len(got) != 1 {
				t.Errorf("the launchers downloaded %d times, want once: %q", len(got), got)
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only %s", got, hostAsset)
			}
		})
	}
}

// TestLauncherWaitsForAnIdBeingWritten (#95): a lock whose pid file is
// empty may be a live launcher's that is writing its id, so a launcher
// that cannot write its own there does not remove the lock. Here the id
// appears just after the first try, and the launcher waits for that
// launcher to end.
func TestLauncherWaitsForAnIdBeingWritten(t *testing.T) {
	t.Parallel()
	rm, err := exec.LookPath("rm")
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(0, 0)
			lock := filepath.Join(w.cacheDir(), ".lock")
			if err := os.WriteFile(filepath.Join(lock, "pid"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
			live := exec.CommandContext(t.Context(), "sleep", "3")
			if err := live.Start(); err != nil {
				t.Fatal(err)
			}
			// Reaped at once, so that it is gone, not a zombie, once it ends.
			go func() { _ = live.Wait() }()
			// When the launcher lets go of the second lock after its
			// first try, the live process's id is written.
			w.fakeTool("rm", fmt.Sprintf(`for a; do
	case $a in
	*/.lock.take)
		if [ -d "${a%%.take}" ] && [ ! -s "${a%%.take}/pid" ]; then
			printf '%%s\n' %[1]d >"${a%%.take}/pid"
		fi ;;
	esac
done
exec '%[2]s' "$@"`, live.Process.Pid, rm))
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed < 2*time.Second {
				t.Errorf("the launcher ran after %v: it removed a lock whose id was being written", res.elapsed)
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only the program", got)
			}
		})
	}
}

// TestLauncherKeepsALockThatIsNotItsOwn (#89): a launcher whose lock was
// taken over while it downloaded, as happens when a sweep finds it over a
// minute old, leaves the lock that is there now to its new holder.
func TestLauncherKeepsALockThatIsNotItsOwn(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		for _, outcome := range []string{"runs", "fails"} {
			t.Run(filepath.Base(shell)+"/"+outcome, func(t *testing.T) {
				t.Parallel()
				w := newWorld(t, shell, "curl", "shasum", "sleep")
				proceed := make(chan struct{})
				w.setServe(func(rw http.ResponseWriter, r *http.Request) {
					select {
					case <-proceed:
					case <-r.Context().Done():
						return
					}
					if outcome == "fails" {
						http.NotFound(rw, r)
						return
					}
					w.release(fakeProgram)(rw, r)
				})
				done := make(chan launched, 1)
				go func() { done <- w.run("", "hook") }()
				lock := filepath.Join(w.cacheDir(), ".lock")
				for deadline := time.Now().Add(10 * time.Second); len(w.requested()) == 0; time.Sleep(10 * time.Millisecond) {
					if time.Now().After(deadline) {
						t.Fatal("the launcher did not start its download")
					}
				}
				mine := fmt.Sprintln(os.Getpid())
				if err := os.WriteFile(filepath.Join(lock, "pid"), []byte(mine), 0o600); err != nil {
					t.Fatal(err)
				}
				close(proceed)
				res := <-done
				if outcome == "runs" {
					w.wantRan(res, "", "hook")
				} else {
					w.wantInactive(res, "download")
				}
				if got, err := os.ReadFile(filepath.Join(lock, "pid")); err != nil || string(got) != mine {
					t.Errorf("the lock holds %q (%v), want the new holder's %q", got, err, mine)
				}
			})
		}
	}
}

// TestLauncherRemovesAnOldLock (#89): a lock over a minute old is left
// from a launcher that never finished, and is removed, on the fast path
// too, and not waited for. So is the lock for taking a lock over.
func TestLauncherRemovesAnOldLock(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum", "sleep")
			w.lockBy(os.Getpid(), 3*time.Minute)
			res := w.run("", "hook")
			w.wantRan(res, "", "hook")
			if res.elapsed > 2*time.Second {
				t.Errorf("the launcher ran after %v, want at once", res.elapsed)
			}
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("the cache holds %q, want only the program", got)
			}
			w.lockBy(os.Getpid(), 3*time.Minute)
			w.wantRan(w.run("", "hook"), "", "hook")
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("after a run from the cache, it holds %q, want only the program", got)
			}
			// The lock for taking a lock over is left the same way.
			take := filepath.Join(w.cacheDir(), ".lock.take")
			if err := os.Mkdir(take, 0o750); err != nil {
				t.Fatal(err)
			}
			then := time.Now().Add(-3 * time.Minute)
			if err := os.Chtimes(take, then, then); err != nil {
				t.Fatal(err)
			}
			w.wantRan(w.run("", "hook"), "", "hook")
			if got := w.cached(); !slices.Equal(got, []string{hostAsset}) {
				t.Errorf("after a run with an old lock for a takeover, the cache holds %q, want only the program", got)
			}
		})
	}
}

func TestLauncherOddVersion(t *testing.T) {
	t.Parallel()
	t.Run("rejected", func(t *testing.T) {
		for _, shell := range shells(t) {
			t.Run(filepath.Base(shell), func(t *testing.T) {
				t.Parallel()
				for _, version := range []string{
					"", "\n", "1.2", "1.2.3.4", "01.2.3", "1.02.3", "v1.2.3", "1.2.3-rc.1", "1..3", ".1.2", "1.2.",
					"1.2.3\n9.9.9\n", "1.2.3 \n", " 1.2.3\n", "../../../etc\n", "1.2.3/../x\n",
					"$(touch it-ran)\n", "1.2.3;touch it-ran\n", "`touch it-ran`\n", "1.2.3\r\n",
				} {
					w := newWorld(t, shell, "curl", "shasum", "go")
					w.writeFile("VERSION", version)
					res := w.run("", "hook")
					w.wantInactive(res, "VERSION")
					if n := w.requestCount(); n != 0 {
						t.Errorf("VERSION %q: %d requests", version, n)
					}
					if _, err := os.Stat(filepath.Join(w.root, "it-ran")); err == nil {
						t.Errorf("VERSION %q ran a command", version)
					}
				}
			})
		}
	})
	t.Run("accepted", func(t *testing.T) {
		for _, shell := range shells(t) {
			t.Run(filepath.Base(shell), func(t *testing.T) {
				t.Parallel()
				// No final newline is still one line.
				w := newWorld(t, shell, "curl", "shasum")
				w.writeFile("VERSION", testVersion)
				w.wantRan(w.run("", "hook"), "", "hook")
			})
		}
	})
}

// TestLauncherOddPluginPath: a plugin folder whose path a shell would
// split or expand.
func TestLauncherOddPluginPath(t *testing.T) {
	t.Parallel()
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			odd := filepath.Join(t.TempDir(), `it's "a" $HOME *`, "plugin")
			if err := os.MkdirAll(filepath.Dir(odd), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.Rename(w.root, odd); err != nil {
				t.Fatal(err)
			}
			w.root = odd
			delete(w.env, "CLAUDE_PLUGIN_DATA") // so the cache is inside the odd path too
			w.wantRan(w.run("", "hook"), "", "hook")
			if _, err := os.Stat(filepath.Join(odd, ".cache", testVersion, hostAsset)); err != nil {
				t.Error(err)
			}
		})
	}
}

// TestPluginLauncher checks the real launcher: it is executable, as Claude
// Code runs it without a shell, and with the override it runs the program
// built from this module.
func TestPluginLauncher(t *testing.T) {
	t.Parallel()
	info, err := os.Stat(launcherScript)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm()&0o111 != 0o111 {
		t.Errorf("%s has mode %v, want it executable by everyone", launcherScript, info.Mode().Perm())
	}
	bin := filepath.Join(t.TempDir(), "continual-learning")
	if out, err := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "./cmd/continual-learning").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	cmd := exec.CommandContext(t.Context(), "./"+launcherScript, "version")
	cmd.Env = []string{"CONTINUAL_LEARNING_BIN=" + bin, "PATH=/usr/bin:/bin"}
	out, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(out)); got != solution.Version() {
		t.Errorf("version %q, want %q", got, solution.Version())
	}
}

// TestLauncherFetchesARelease runs the launcher against a release built by
// make checksums, as the release workflow builds one: it downloads the
// binary for this machine, checks it against checksums.txt and runs it.
func TestLauncherFetchesARelease(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	if !slices.Contains(releaseNames, hostAsset) {
		t.Skipf("no release binary for %s", hostAsset)
	}
	dist := t.TempDir()
	if out, err := runMake(t, ".", nil, "checksums", "DIST="+dist); err != nil {
		t.Fatalf("make checksums: %v\n%s", err, out)
	}
	sums, err := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	for _, shell := range shells(t) {
		t.Run(filepath.Base(shell), func(t *testing.T) {
			t.Parallel()
			w := newWorld(t, shell, "curl", "shasum")
			w.writeFile("checksums.txt", string(sums))
			w.setServe(func(rw http.ResponseWriter, r *http.Request) {
				http.ServeFile(rw, r, filepath.Join(dist, path.Base(r.URL.Path)))
			})
			res := w.run("", "version")
			if res.code != 0 || res.stdout != solution.Version()+"\n" || res.stderr != "" {
				t.Fatalf("exit %d, stdout %q, stderr %q; want the release to report %s", res.code, res.stdout, res.stderr, solution.Version())
			}
			got, err := os.ReadFile(filepath.Join(w.cacheDir(), hostAsset))
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(string(sums), sha256Hex(string(got))+"  "+hostAsset+"\n") {
				t.Error("the cached binary is not the released one")
			}
		})
	}
}
