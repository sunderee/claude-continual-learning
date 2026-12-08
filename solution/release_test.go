package solution_test

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution"
)

// releaseNames are the four release binaries, in the order checksums.txt lists them.
var releaseNames = []string{
	"continual-learning_darwin_amd64",
	"continual-learning_darwin_arm64",
	"continual-learning_linux_amd64",
	"continual-learning_linux_arm64",
}

// checksumLine is one line of checksums.txt, as sha256sum and shasum -a 256
// print it and check it.
var checksumLine = regexp.MustCompile(`\A([0-9a-f]{64})  (\S+)\z`)

func skipIfShort(t *testing.T) {
	t.Helper()
	if testing.Short() {
		t.Skip("builds the release targets; run without -short")
	}
}

// copyModule copies the module, without its build output, into a new folder
// at sub below t.TempDir, and returns that folder. Both sides go through
// os.Root, so a symbolic link cannot lead the copy outside either folder.
func copyModule(t *testing.T, sub string) string {
	t.Helper()
	dst := filepath.Join(t.TempDir(), sub)
	if err := os.MkdirAll(dst, 0o750); err != nil {
		t.Fatal(err)
	}
	src, err := os.OpenRoot(".")
	if err != nil {
		t.Fatal(err)
	}
	defer src.Close()
	out, err := os.OpenRoot(dst)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()

	err = fs.WalkDir(src.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path == "dist":
			return fs.SkipDir
		case d.IsDir():
			return out.MkdirAll(path, 0o750)
		case !d.Type().IsRegular():
			return fmt.Errorf("%s is not a regular file", path)
		}
		data, err := src.ReadFile(path)
		if err != nil {
			return err
		}
		return out.WriteFile(path, data, 0o600)
	})
	if err != nil {
		t.Fatalf("copying the module: %v", err)
	}
	return dst
}

// runMake runs make -s in dir and returns its combined output. env is added
// to the test's environment, minus anything an outer make passes down.
func runMake(t *testing.T, dir string, env []string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "make", append([]string{"-s"}, args...)...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		key, _, _ := strings.Cut(kv, "=")
		switch key {
		case "MAKEFLAGS", "MFLAGS", "MAKELEVEL", "MAKEOVERRIDES", "VERSION", "DIST", "TAG":
			continue
		}
		cmd.Env = append(cmd.Env, kv)
	}
	cmd.Env = append(cmd.Env, env...) // the last value of a key wins
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// readChecksums parses a checksums.txt, checks that it lists exactly the four
// release binaries in order and that each hash is that of the file in dist,
// and returns the hashes by name.
func readChecksums(t *testing.T, path, dist string) map[string]string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasSuffix(raw, []byte("\n")) {
		t.Fatalf("%s does not end in a newline", path)
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	sums := make(map[string]string, len(lines))
	var names []string
	for _, line := range lines {
		m := checksumLine.FindStringSubmatch(line)
		if m == nil {
			t.Fatalf("%s: line %q is not \"<sha256>  <name>\"", path, line)
		}
		sums[m[2]] = m[1]
		names = append(names, m[2])
	}
	if !slices.Equal(names, releaseNames) {
		t.Fatalf("%s lists %q, want %q", path, names, releaseNames)
	}
	for _, name := range names {
		data, err := os.ReadFile(filepath.Join(dist, name))
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(data); hex.EncodeToString(sum[:]) != sums[name] {
			t.Fatalf("%s: the hash for %s does not match the file", path, name)
		}
	}
	return sums
}

// buildChecksums runs make cross checksums in dir with extra environment
// variables, into a fresh output folder, and returns the checked hashes.
func buildChecksums(t *testing.T, dir string, env []string) map[string]string {
	t.Helper()
	dist := t.TempDir()
	if out, err := runMake(t, dir, env, "cross", "checksums", "DIST="+dist); err != nil {
		t.Fatalf("make cross checksums in %s: %v\n%s", dir, err, out)
	}
	return readChecksums(t, filepath.Join(dist, "checksums.txt"), dist)
}

func assertSameChecksums(t *testing.T, got, want map[string]string) {
	t.Helper()
	for _, name := range releaseNames {
		if got[name] != want[name] {
			t.Errorf("%s: sha256 %s, want %s", name, got[name], want[name])
		}
	}
}

// emptyBuildCache makes go compile everything again instead of reusing what
// an earlier build left in the cache.
func emptyBuildCache(t *testing.T) []string {
	t.Helper()
	return []string{"GOCACHE=" + t.TempDir()}
}

// otherMachine stands in for another person's machine: another home folder,
// user name, temporary folder, GOPATH and empty build cache, plus Go settings
// that would change the binaries if a release build let them through.
func otherMachine(t *testing.T) []string {
	t.Helper()
	root := t.TempDir()
	dirs := map[string]string{}
	for _, name := range []string{"home", "tmp", "gopath", "gocache"} {
		dirs[name] = filepath.Join(root, name)
		if err := os.Mkdir(dirs[name], 0o750); err != nil {
			t.Fatal(err)
		}
	}
	goenv := filepath.Join(root, "go.env")
	if err := os.WriteFile(goenv, []byte("GOFLAGS=-gcflags=all=-l\nGOAMD64=v2\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return []string{
		"HOME=" + dirs["home"],
		"USER=someone-else",
		"LOGNAME=someone-else",
		"TMPDIR=" + dirs["tmp"],
		"GOPATH=" + dirs["gopath"],
		"GOCACHE=" + dirs["gocache"],
		"GOENV=" + goenv,
		"GOFLAGS=-gcflags=all=-N",
		"GOAMD64=v3",
		"GOARM64=v8.2",
		"CGO_ENABLED=1",
		"GOTOOLCHAIN=local",
	}
}

// git runs git in dir without the user's or the system's git configuration.
func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_GLOBAL="+os.DevNull, "GIT_CONFIG_NOSYSTEM=1")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
}

// TestReleaseBuildsAreReproducible proves that the release binaries depend on
// the source and nothing else: docs/technical-spec.md, "Distribution and the launcher".
func TestReleaseBuildsAreReproducible(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	want := buildChecksums(t, ".", nil)

	t.Run("built again with an empty build cache", func(t *testing.T) {
		t.Parallel()
		assertSameChecksums(t, buildChecksums(t, ".", emptyBuildCache(t)), want)
	})

	t.Run("built on another machine from a dirty git tree", func(t *testing.T) {
		t.Parallel()
		dir := copyModule(t, filepath.Join("somewhere", "else", "entirely", "solution"))
		git(t, dir, "init", "-q")
		git(t, dir, "add", "-A")
		git(t, dir, "-c", "user.name=Someone Else", "-c", "user.email=someone@example.invalid",
			"-c", "commit.gpgsign=false", "commit", "-q", "-m", "a commit of its own")
		// One tracked file changed and one untracked file added.
		if err := os.WriteFile(filepath.Join(dir, ".golangci.yml"), []byte("# edited\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("not committed\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		assertSameChecksums(t, buildChecksums(t, dir, otherMachine(t)), want)
	})
}

// TestReleaseChecksumsFollowTheSource is the negative case: a build that
// ignored its source would pass the test above.
func TestReleaseChecksumsFollowTheSource(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	base := buildChecksums(t, ".", nil)

	nextDigit := func(_ *testing.T, b []byte) []byte {
		out := bytes.Clone(b)
		out[0] = '0' + (out[0]-'0'+1)%10
		return out
	}
	tests := []struct {
		name   string
		file   string
		change func(*testing.T, []byte) []byte
	}{
		{"one byte of Go source", "cmd/continual-learning/main.go", func(t *testing.T, b []byte) []byte {
			t.Helper()
			// A byte of the usage text, which is compiled into the binary.
			const from, to = "Usage: continual-learning <command>", "Usage: continual-learning <Command>"
			if bytes.Count(b, []byte(from)) != 1 {
				t.Fatalf("main.go no longer holds %q once; pick another byte to change", from)
			}
			return bytes.Replace(b, []byte(from), []byte(to), 1)
		}},
		{"one byte of VERSION", "VERSION", nextDigit},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			dir := copyModule(t, "solution")
			path := filepath.Join(dir, tt.file)
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(path, tt.change(t, data), 0o600); err != nil {
				t.Fatal(err)
			}
			got := buildChecksums(t, dir, nil)
			for _, name := range releaseNames {
				if got[name] == base[name] {
					t.Errorf("%s: sha256 unchanged after changing %s", name, tt.file)
				}
			}
		})
	}
}

// moduleFiles reads the files release-prep may change, keyed by path; a
// missing file is recorded as nil.
func moduleFiles(t *testing.T, dir string) map[string][]byte {
	t.Helper()
	files := map[string][]byte{}
	for _, name := range []string{"VERSION", ".claude-plugin/plugin.json", "checksums.txt"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			t.Fatal(err)
		}
		files[name] = data
	}
	return files
}

func assertFilesUnchanged(t *testing.T, dir string, before map[string][]byte) {
	t.Helper()
	for name, data := range moduleFiles(t, dir) {
		if !bytes.Equal(data, before[name]) {
			t.Errorf("%s changed:\nbefore %q\nafter  %q", name, before[name], data)
		}
	}
}

func TestReleasePrep(t *testing.T) {
	skipIfShort(t)
	t.Parallel()
	dir := copyModule(t, "solution")
	before := moduleFiles(t, dir)
	oldVersion := strings.TrimSpace(string(before["VERSION"]))

	if out, err := runMake(t, dir, nil, "release-prep", "VERSION=9.8.7"); err != nil {
		t.Fatalf("make release-prep VERSION=9.8.7: %v\n%s", err, out)
	}
	after := moduleFiles(t, dir)

	if got := string(after["VERSION"]); got != "9.8.7\n" {
		t.Errorf("VERSION = %q, want %q", got, "9.8.7\n")
	}
	// plugin.json changes in its version and nowhere else.
	oldField, newField := `"version": "`+oldVersion+`"`, `"version": "9.8.7"`
	if n := bytes.Count(before[".claude-plugin/plugin.json"], []byte(oldField)); n != 1 {
		t.Fatalf("plugin.json holds %s %d times, want once", oldField, n)
	}
	want := bytes.Replace(before[".claude-plugin/plugin.json"], []byte(oldField), []byte(newField), 1)
	if got := after[".claude-plugin/plugin.json"]; !bytes.Equal(got, want) {
		t.Errorf("plugin.json =\n%s\nwant\n%s", got, want)
	}

	dist := filepath.Join(dir, "dist")
	readChecksums(t, filepath.Join(dir, "checksums.txt"), dist)
	if distSums, err := os.ReadFile(filepath.Join(dist, "checksums.txt")); err != nil || !bytes.Equal(distSums, after["checksums.txt"]) {
		t.Errorf("checksums.txt differs from dist/checksums.txt (read error: %v)", err)
	}

	host := "continual-learning_" + runtime.GOOS + "_" + runtime.GOARCH
	if !slices.Contains(releaseNames, host) {
		t.Skipf("no release binary for %s/%s to run", runtime.GOOS, runtime.GOARCH)
	}
	out, err := exec.CommandContext(t.Context(), filepath.Join(dist, host), "version").Output()
	if err != nil {
		t.Fatalf("%s version: %v", host, err)
	}
	if string(out) != "9.8.7\n" {
		t.Errorf("%s version = %q, want %q", host, out, "9.8.7\n")
	}
}

func TestReleasePrepRejectsBadVersions(t *testing.T) {
	t.Parallel()

	// Each case gets its own copy, so one wrongly accepted version cannot
	// change the files the next case starts from.
	refuse := func(t *testing.T, args ...string) {
		t.Helper()
		dir := copyModule(t, "solution")
		before := moduleFiles(t, dir)
		out, err := runMake(t, dir, nil, append([]string{"release-prep"}, args...)...)
		if err == nil {
			t.Errorf("release-prep succeeded; output:\n%s", out)
		}
		if !strings.Contains(out, "VERSION must be") {
			t.Errorf("output does not explain the VERSION rule:\n%s", out)
		}
		assertFilesUnchanged(t, dir, before)
		for _, leftover := range []string{"dist", "pwned"} {
			if _, err := os.Stat(filepath.Join(dir, leftover)); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("%s exists after a refused release-prep (stat error: %v)", leftover, err)
			}
		}
	}

	bad := []string{
		"", "v1.2.3", "1.2", "1.2.3.4", "01.2.3", "1.02.3", "1.2.03",
		// make itself drops the space in "VERSION= 1.2.3", so that one is valid.
		"1.2.3-rc1", "1.2.3+meta", "1.2.3 ", "1.2.3\t", "1.2.3\n", "1.2.3\n4.5.6",
		"../1.2.3", "１.2.3",
		// Shell syntax must reach no shell.
		`1.2.3"; touch pwned; "`, "1.2.3;touch pwned", "`touch pwned`", "$(touch pwned)",
	}
	for _, version := range bad {
		t.Run(fmt.Sprintf("%q", version), func(t *testing.T) {
			t.Parallel()
			refuse(t, "VERSION="+version)
		})
	}
	t.Run("VERSION not given", func(t *testing.T) {
		t.Parallel()
		refuse(t)
	})
}

func TestReleasePrepRestoresFilesWhenTheBuildFails(t *testing.T) {
	t.Parallel()
	dir := copyModule(t, "solution")
	// An earlier release's checksums must survive a failed run too.
	if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), []byte("from an earlier release\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	broken := "package main\n\nfunc broken() { undefinedFunction() }\n"
	if err := os.WriteFile(filepath.Join(dir, "cmd", "continual-learning", "broken.go"), []byte(broken), 0o600); err != nil {
		t.Fatal(err)
	}
	before := moduleFiles(t, dir)

	out, err := runMake(t, dir, nil, "release-prep", "VERSION=9.8.7")
	if err == nil {
		t.Fatalf("release-prep succeeded with source that does not compile:\n%s", out)
	}
	if !strings.Contains(out, "as they were") {
		t.Errorf("output does not say the files were restored:\n%s", out)
	}
	assertFilesUnchanged(t, dir, before)
}

// TestReleaseVerify: the release workflow publishes only after make
// release-verify passes, which needs the tag to name VERSION and the four
// binaries built from the source to have the checksums in checksums.txt.
func TestReleaseVerify(t *testing.T) {
	skipIfShort(t)
	t.Parallel()

	// A module whose checksums.txt was made from its own source, as
	// release-prep makes it.
	dist := t.TempDir()
	if out, err := runMake(t, ".", nil, "checksums", "DIST="+dist); err != nil {
		t.Fatalf("make checksums: %v\n%s", err, out)
	}
	sums, err := os.ReadFile(filepath.Join(dist, "checksums.txt"))
	if err != nil {
		t.Fatal(err)
	}
	prepared := func(t *testing.T) string {
		t.Helper()
		dir := copyModule(t, "solution")
		if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), sums, 0o600); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	tag := "v" + solution.Version()

	verify := func(t *testing.T, dir string, env ...string) (string, error) {
		t.Helper()
		return runMake(t, dir, env, "release-verify", "DIST="+t.TempDir())
	}
	refuse := func(t *testing.T, dir, why string, env ...string) {
		t.Helper()
		out, err := verify(t, dir, env...)
		if err == nil {
			t.Fatalf("release-verify passed:\n%s", out)
		}
		if !strings.Contains(out, why) {
			t.Errorf("the output does not mention %s:\n%s", why, out)
		}
	}

	t.Run("the source the checksums came from", func(t *testing.T) {
		t.Parallel()
		if out, err := verify(t, prepared(t), "TAG="+tag); err != nil {
			t.Fatalf("release-verify: %v\n%s", err, out)
		}
	})
	t.Run("no tag", func(t *testing.T) {
		t.Parallel()
		refuse(t, prepared(t), "TAG")
	})
	for _, other := range []string{"v9.9.9", solution.Version(), tag + "x", tag + "\n", "$(touch pwned)"} {
		t.Run(fmt.Sprintf("tag %q", other), func(t *testing.T) {
			t.Parallel()
			dir := prepared(t)
			refuse(t, dir, "VERSION", "TAG="+other)
			if _, err := os.Stat(filepath.Join(dir, "pwned")); err == nil {
				t.Error("the tag ran a command")
			}
		})
	}
	t.Run("no checksums.txt", func(t *testing.T) {
		t.Parallel()
		dir := prepared(t)
		if err := os.Remove(filepath.Join(dir, "checksums.txt")); err != nil {
			t.Fatal(err)
		}
		refuse(t, dir, "checksums.txt", "TAG="+tag)
	})
	t.Run("a checksum changed", func(t *testing.T) {
		t.Parallel()
		dir := prepared(t)
		changed := bytes.Clone(sums)
		changed[0] = "123456789abcdef0"[strings.IndexByte("0123456789abcdef", changed[0])]
		if err := os.WriteFile(filepath.Join(dir, "checksums.txt"), changed, 0o600); err != nil {
			t.Fatal(err)
		}
		refuse(t, dir, "checksums.txt", "TAG="+tag)
	})
	t.Run("the source changed", func(t *testing.T) {
		t.Parallel()
		dir := prepared(t)
		path := filepath.Join(dir, "cmd", "continual-learning", "main.go")
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		const from, to = "Usage: continual-learning <command>", "Usage: continual-learning <Command>"
		if err := os.WriteFile(path, bytes.Replace(data, []byte(from), []byte(to), 1), 0o600); err != nil {
			t.Fatal(err)
		}
		refuse(t, dir, "checksums.txt", "TAG="+tag)
	})
}

// workflowsDir holds the repository's GitHub Actions workflows.
const workflowsDir = "../.github/workflows"

// pinnedAction is a uses: line that names an action published by GitHub at
// a full commit hash, with the version it stands for.
var pinnedAction = regexp.MustCompile(`\A\s*(- )?uses: actions/[a-z0-9-]+@[0-9a-f]{40} # v[0-9]+\.[0-9]+\.[0-9]+\z`)

// TestWorkflowsPinActions: docs/technical-spec.md, "CI and releases", allows
// only actions published by GitHub, pinned to commit hashes.
func TestWorkflowsPinActions(t *testing.T) {
	t.Parallel()
	files, err := filepath.Glob(filepath.Join(workflowsDir, "*.yml"))
	if err != nil || len(files) < 2 {
		t.Fatalf("found workflows %q (error %v), want ci.yml and release.yml at least", files, err)
	}
	for _, file := range files {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		for n, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "uses:") && !pinnedAction.MatchString(line) {
				t.Errorf("%s:%d: %q is not an action of GitHub's pinned to a commit hash", file, n+1, strings.TrimSpace(line))
			}
		}
	}
}

// TestCIRunners: every job runs on GitHub's runners, the go job on the two
// images of its matrix and every other job on ubuntu-latest. No workflow
// reads a repository variable or names a self-hosted runner, so no setting
// can send a job to someone's machine: the repository is public, and
// anyone's pull request runs CI. ./check also installs Claude Code
// globally. A workflow added later may only run on ubuntu-latest.
// docs/technical-spec.md, "CI and releases".
func TestCIRunners(t *testing.T) {
	t.Parallel()
	const (
		matrix = "        os: [ubuntu-latest, macos-latest]"
		goJob  = "    runs-on: ${{ matrix.os }}"
		github = "    runs-on: ubuntu-latest"
	)
	// Lines that choose a runner, or could: a runner, a matrix entry or
	// include, a repository variable, read as vars.X or vars['X'], and a
	// self-hosted label.
	watched := []string{"runs-on:", "os:", "include:", "vars", "self-hosted"}
	known := map[string]map[string]int{
		"ci.yml":      {matrix: 1, goJob: 1, github: 2},
		"release.yml": {github: 1},
	}
	files, err := filepath.Glob(filepath.Join(workflowsDir, "*.y*ml"))
	if err != nil || len(files) < len(known) {
		t.Fatalf("found workflows %q (error %v), want ci.yml and release.yml at least", files, err)
	}
	for _, path := range files {
		file := filepath.Base(path)
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]int{}
		for line := range strings.Lines(string(data)) {
			line = strings.TrimRight(line, "\n")
			if strings.HasPrefix(strings.TrimSpace(line), "#") {
				continue
			}
			if slices.ContainsFunc(watched, func(w string) bool { return strings.Contains(line, w) }) {
				got[line]++
			}
		}
		want, ok := known[file]
		if !ok {
			// A workflow this test does not know may run on ubuntu-latest
			// only, as often as it likes.
			want = map[string]int{github: got[github]}
		}
		for line, n := range got {
			if want[line] != n {
				t.Errorf("%s holds %q %d times, want %d", file, line, n, want[line])
			}
		}
		for line, n := range want {
			if got[line] != n {
				t.Errorf("%s holds %q %d times, want %d", file, line, got[line], n)
			}
		}
	}
}

// TestReleaseWorkflow: the release workflow runs on v* tags, with no
// permission it does not need, and publishes only after release-verify.
func TestReleaseWorkflow(t *testing.T) {
	t.Parallel()
	data, err := os.ReadFile(filepath.Join(workflowsDir, "release.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{
		"\non:\n  push:\n    tags: ['v*']\n",
		"\npermissions: {}\n",
		"        run: make release-verify\n",
	} {
		if strings.Count(text, want) != 1 {
			t.Errorf("release.yml does not hold %q once", want)
		}
	}
	verify, publish := strings.Index(text, "make release-verify"), strings.Index(text, "gh release create")
	if verify < 0 || publish < 0 || publish < verify {
		t.Errorf("gh release create (at %d) must come after make release-verify (at %d)", publish, verify)
	}
	if n := strings.Count(text, "contents: write"); n != 1 {
		t.Errorf("release.yml asks for contents: write %d times, want once, for the release job", n)
	}
}
