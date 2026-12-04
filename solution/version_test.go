package solution_test

import (
	"encoding/json"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution"
)

// versionLine is the only content VERSION may hold. The launcher builds
// download URLs and cache paths from it, so it is one MAJOR.MINOR.PATCH line
// with no "v", no pre-release suffix and nothing around it.
var versionLine = regexp.MustCompile(`\A(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\n\z`)

func readVersionFile(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile("VERSION")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestVersionMatchesFile(t *testing.T) {
	want := strings.TrimSpace(string(readVersionFile(t)))
	if got := solution.Version(); got != want {
		t.Errorf("Version() = %q, want %q from VERSION", got, want)
	}
}

func TestVersionFileFormat(t *testing.T) {
	if raw := readVersionFile(t); !versionLine.Match(raw) {
		t.Errorf("VERSION = %q, want one MAJOR.MINOR.PATCH line such as %q", raw, "0.1.0\n")
	}
}

func TestVersionLinePattern(t *testing.T) {
	tests := []struct {
		in   string
		want bool
	}{
		{"0.1.0\n", true},
		{"1.0.0\n", true},
		{"10.20.300\n", true},

		{"0.1.0", false},
		{"v0.1.0\n", false},
		{"0.1\n", false},
		{"0.1.0.0\n", false},
		{"01.1.0\n", false},
		{"0.1.0-rc1\n", false},
		{"0.1.0+build\n", false},
		{"", false},
		{"\n", false},

		{" 0.1.0\n", false},
		{"0.1.0 \n", false},
		{"0.1.0\r\n", false},
		{"0.1.0\n\n", false},
		{"0.1.0\nrm -rf /\n", false},
		{"0.1.0\n0.2.0\n", false},
		{"../0.1.0\n", false},
		{"0.1.0/../../x\n", false},
		{"0.1.0;id\n", false},
		{"$(id).1.0\n", false},
		{"0.1.0\x00\n", false},
		{"０.1.0\n", false},
	}
	for _, tt := range tests {
		if got := versionLine.MatchString(tt.in); got != tt.want {
			t.Errorf("versionLine.MatchString(%q) = %t, want %t", tt.in, got, tt.want)
		}
	}
}

// TestPluginManifestVersion keeps plugin.json and VERSION on the same release.
// Claude Code reads plugin.json's version to tell releases apart, and the
// launcher fetches the binary that VERSION names.
func TestPluginManifestVersion(t *testing.T) {
	raw, err := os.ReadFile(".claude-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("plugin.json: %v", err)
	}
	if manifest.Version != solution.Version() {
		t.Errorf("plugin.json version = %q, VERSION = %q; release-prep must bump both", manifest.Version, solution.Version())
	}
}
