package solution_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// modulePath is the path in go.mod. Every package in the build must live under it
// or in the standard library.
const modulePath = "github.com/sunderee/claude-continual-learning/solution"

// goModFile is the part of `go mod edit -json` output that this test reads.
// See `go help mod edit` for the full shape.
type goModFile struct {
	Module    struct{ Path string }
	Go        string
	Toolchain string
	Require   []struct{ Path, Version string }
	Exclude   []struct{ Path, Version string }
	Replace   []struct {
		Old, New struct{ Path, Version string }
	}
	Tool []struct{ Path string }
}

// readGoMod parses the go.mod file at path with the go command's own parser,
// so formatting tricks cannot hide a directive from the check.
//
// The test reads the file itself and hands the parser a copy. go test caches
// a result by the files the test opened, and a file read only by a
// subprocess would leave a stale PASS in place after go.mod changed.
func readGoMod(t *testing.T, path string) (goModFile, error) {
	t.Helper()
	content, err := os.ReadFile(path)
	if err != nil {
		return goModFile{}, err
	}
	parsed := filepath.Join(t.TempDir(), "go.mod")
	if err := os.WriteFile(parsed, content, 0o600); err != nil {
		return goModFile{}, err
	}
	var stderr bytes.Buffer
	cmd := exec.CommandContext(t.Context(), "go", "mod", "edit", "-json", parsed)
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return goModFile{}, fmt.Errorf("go mod edit -json %s: %w: %s", path, err, strings.TrimSpace(stderr.String()))
	}
	var m goModFile
	if err := json.Unmarshal(out, &m); err != nil {
		return goModFile{}, fmt.Errorf("decoding go mod edit -json output: %w", err)
	}
	return m, nil
}

// errDependency marks a go.mod that brings in, swaps or pins another module.
var errDependency = errors.New("go.mod depends on another module")

// checkNoDependencies fails when the go.mod file at path cannot be parsed or
// has any directive that brings in another module: require, replace, exclude
// or tool. Development tools are installed on their own and never enter go.mod.
func checkNoDependencies(t *testing.T, path string) error {
	t.Helper()
	m, err := readGoMod(t, path)
	if err != nil {
		return err
	}
	var found []string
	for _, r := range m.Require {
		found = append(found, "require "+r.Path+" "+r.Version)
	}
	for _, r := range m.Replace {
		found = append(found, "replace "+r.Old.Path)
	}
	for _, e := range m.Exclude {
		found = append(found, "exclude "+e.Path+" "+e.Version)
	}
	for _, tool := range m.Tool {
		found = append(found, "tool "+tool.Path)
	}
	if len(found) > 0 {
		return fmt.Errorf("%w: %s", errDependency, strings.Join(found, "; "))
	}
	return nil
}

func TestCheckNoDependencies(t *testing.T) {
	const head = "module example.com/m\n\ngo 1.27.0\n"
	tests := []struct {
		name    string
		gomod   string
		wantErr bool
	}{
		// Positive: what this module may contain.
		{"module and go line only", head, false},
		{"toolchain line", head + "\ntoolchain go1.27.4\n", false},
		{"godebug line", head + "\ngodebug default=go1.27\n", false},
		{"retract of our own version", head + "\nretract v0.0.1\n", false},
		{"require in a comment", head + "\n// require example.com/dep v1.2.3\n", false},
		{"empty require block", head + "\nrequire ()\n", false},
		{"require block holding only a comment", head + "\nrequire (\n\t// example.com/dep v1.2.3\n)\n", false},
		// An empty file declares nothing. TestModulePinsGoAndToolchain is what
		// catches an emptied go.mod.
		{"empty file", "", false},

		// Negative: each way a dependency can be declared.
		{"single require", head + "\nrequire example.com/dep v1.2.3\n", true},
		{"indirect require", head + "\nrequire example.com/dep v1.2.3 // indirect\n", true},
		{"require block", head + "\nrequire (\n\texample.com/a v1.0.0\n\texample.com/b v0.1.0\n)\n", true},
		{"replace without require", head + "\nreplace example.com/dep => ../dep\n", true},
		{"exclude", head + "\nexclude example.com/dep v1.2.3\n", true},
		{"tool from another module", head + "\ntool golang.org/x/tools/cmd/stringer\n", true},

		// Adversarial: formatting that a line-based grep could miss, and files
		// the parser rejects. Either way the check must fail, never pass.
		{"tabs between fields", head + "\nrequire\texample.com/dep\tv1.2.3\n", true},
		{"CRLF line endings", strings.ReplaceAll(head+"\nrequire example.com/dep v1.2.3\n", "\n", "\r\n"), true},
		{"require after a block comment line", head + "\n// note\nrequire example.com/dep v1.2.3 // looks like a comment\n", true},
		{"quoted module path", head + "\nrequire \"example.com/dep\" v1.2.3\n", true},
		{"require squeezed into one line block", head + "\nrequire ( example.com/dep v1.2.3 )\n", true},
		{"uppercase directive", head + "\nREQUIRE example.com/dep v1.2.3\n", true},
		{"no module line", "go 1.27.0\nrequire example.com/dep v1.2.3\n", true},
		{"binary garbage", "\x00\xff\xfe require", true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "go.mod")
			if err := os.WriteFile(path, []byte(tt.gomod), 0o600); err != nil {
				t.Fatal(err)
			}
			err := checkNoDependencies(t, path)
			if gotErr := err != nil; gotErr != tt.wantErr {
				t.Errorf("checkNoDependencies() error = %v, want error: %t", err, tt.wantErr)
			}
		})
	}
}

// TestModuleHasNoDependencies enforces the rule in docs/technical-spec.md,
// "Dependencies": the program uses the Go standard library and nothing else.
func TestModuleHasNoDependencies(t *testing.T) {
	if err := checkNoDependencies(t, "go.mod"); err != nil {
		t.Fatal(err)
	}
	// A go.sum only appears when a module is downloaded.
	if _, err := os.Stat("go.sum"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("go.sum exists (stat error: %v); a module without dependencies has none", err)
	}
}

func TestModulePinsGoAndToolchain(t *testing.T) {
	m, err := readGoMod(t, "go.mod")
	if err != nil {
		t.Fatal(err)
	}
	if m.Module.Path != modulePath {
		t.Errorf("module path = %q, want %q", m.Module.Path, modulePath)
	}
	if !strings.HasPrefix(m.Go, "1.27.") {
		t.Errorf("go line = %q, want Go 1.27", m.Go)
	}
	if !strings.HasPrefix(m.Toolchain, "go1.27.") {
		t.Errorf("toolchain line = %q, want a pinned go1.27.x", m.Toolchain)
	}
}

// testPackageBase turns the names `go list -test` gives test variants, such
// as "p_test [p.test]", "p [p.test]" and "p.test", back into the import path p.
func testPackageBase(importPath string) string {
	base, _, _ := strings.Cut(importPath, " [")
	base = strings.TrimSuffix(base, ".test")
	return strings.TrimSuffix(base, "_test")
}

// TestBuildUsesOnlyStandardLibrary checks every package the build and the
// tests load, with no build tag and with the e2e or record tag. A package
// outside the standard library and this module means code was copied in or
// vendored.
// go list reads the sources in a subprocess, which the test cache cannot
// see, so make test runs with -count=1.
func TestBuildUsesOnlyStandardLibrary(t *testing.T) {
	for _, tags := range []string{"", "e2e", "record"} {
		t.Run("tags="+tags, func(t *testing.T) {
			var stderr bytes.Buffer
			cmd := exec.CommandContext(t.Context(), "go", "list", "-tags", tags, "-deps", "-test",
				"-f", "{{if not .Standard}}{{.ImportPath}}{{end}}", "./...")
			cmd.Stderr = &stderr
			out, err := cmd.Output()
			if err != nil {
				t.Fatalf("go list: %v: %s", err, stderr.String())
			}
			sc := bufio.NewScanner(bytes.NewReader(out))
			for sc.Scan() {
				line := sc.Text()
				if line == "" {
					continue
				}
				if pkg := testPackageBase(line); pkg != modulePath && !strings.HasPrefix(pkg, modulePath+"/") {
					t.Errorf("package %q is neither standard library nor part of %s", line, modulePath)
				}
			}
			if err := sc.Err(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestTestPackageBase(t *testing.T) {
	tests := []struct{ in, want string }{
		{modulePath, modulePath},
		{modulePath + "/cmd/continual-learning", modulePath + "/cmd/continual-learning"},
		{modulePath + " [" + modulePath + ".test]", modulePath},
		{modulePath + "_test [" + modulePath + ".test]", modulePath},
		{modulePath + ".test", modulePath},
		{"example.com/other_test [example.com/other.test]", "example.com/other"},
		{"example.com/" + modulePath, "example.com/" + modulePath},
	}
	for _, tt := range tests {
		if got := testPackageBase(tt.in); got != tt.want {
			t.Errorf("testPackageBase(%q) = %q, want %q", tt.in, got, tt.want)
		}
	}
}
