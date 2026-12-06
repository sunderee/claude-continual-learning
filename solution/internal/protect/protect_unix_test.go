//go:build unix

package protect_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/sunderee/claude-continual-learning/solution/internal/protect"
)

// TestLinks: a path that reaches the ledger, the state folder or an
// instruction file through a symbolic or hard link is treated as the file
// it reaches.
func TestLinks(t *testing.T) {
	project := newProject(t)
	elsewhere := t.TempDir()
	links := map[string]string{ // link: target
		"notes-link.md":            filepath.Join(project, "LEARNINGS.md"),
		"relative-link.md":         "LEARNINGS.md",
		"chain.md":                 "relative-link.md",
		"sub/up.md":                "../LEARNINGS.md",
		"state-link":               filepath.Join(project, ".claude", "continual-learning"),
		"claude-link":              ".claude",
		"instructions.md":          "CLAUDE.md",
		"rules-link":               ".claude/rules",
		elsewhere + "/project":     project,
		elsewhere + "/ledger.md":   filepath.Join(project, "LEARNINGS.md"),
		elsewhere + "/dangling.md": filepath.Join(project, "nosuch", "..", "LEARNINGS.md"),
	}
	for link, target := range links {
		if !filepath.IsAbs(link) {
			link = filepath.Join(project, link)
		}
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Link(filepath.Join(project, "LEARNINGS.md"), filepath.Join(project, "hard.md")); err != nil {
		t.Fatal(err)
	}

	// A link to where the ledger would be, before there is one.
	fresh := t.TempDir()
	if err := os.Symlink(filepath.Join(fresh, "LEARNINGS.md"), filepath.Join(fresh, "new.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("new.md", filepath.Join(fresh, "new2.md")); err != nil {
		t.Fatal(err)
	}

	// A ledger that is a link to a file not there yet: a write through it
	// creates the file the project reads as its ledger.
	danglingLedger := t.TempDir()
	if err := os.Symlink(filepath.Join(elsewhere, "nosuch.md"), filepath.Join(danglingLedger, "LEARNINGS.md")); err != nil {
		t.Fatal(err)
	}

	token := githubToken(t)
	tests := []struct {
		project, path, cwd string
		want               string
	}{
		{project, "notes-link.md", project, ledger},
		{project, "relative-link.md", project, ledger},
		{project, "chain.md", project, ledger},
		{project, "sub/up.md", project, ledger},
		{project, "hard.md", project, ledger},
		{project, "state-link/state.json", project, state},
		{project, "claude-link/continual-learning/x", project, state},
		{project, elsewhere + "/project/LEARNINGS.md", project, ledger},
		{project, elsewhere + "/ledger.md", project, ledger},
		{project, elsewhere + "/dangling.md", project, ledger},
		{project, "LEARNINGS.md", elsewhere + "/project", ledger},
		{project, "../LEARNINGS.md", elsewhere + "/project/sub", ledger},
		{project, "instructions.md", project, secret},
		{project, "rules-link/style.md", project, secret},
		{fresh, "new.md", fresh, ledger},
		{fresh, "new2.md", fresh, ledger},
		{danglingLedger, "LEARNINGS.md", danglingLedger, ledger},
		{elsewhere + "/project", project + "/LEARNINGS.md", project, ledger},
		{elsewhere + "/project", "notes-link.md", project, ledger},

		{project, "notes.md", project, none},
		{project, "src.md", project, none},
	}
	for _, tt := range tests {
		c := protect.New(tt.project, nil)
		path := tt.path
		for _, tool := range fileTools {
			reason := check(t, c, tool.name, input(t, tool.input(path, "token "+token)), tt.cwd)
			if got := kind(t, reason); got != tt.want {
				t.Errorf("%s %q in %q, project %q: got %q, want %q; reason %q", tool.name, tt.path, tt.cwd, tt.project, got, tt.want, reason)
			}
		}
		reason := check(t, c, "Bash", input(t, bash(t, "echo "+token+" > '"+path+"'")), tt.cwd)
		if got := kind(t, reason); got != tt.want {
			t.Errorf("Bash > %q in %q, project %q: got %q, want %q; reason %q", tt.path, tt.cwd, tt.project, got, tt.want, reason)
		}
	}
}

// TestLinkLoop: a link that leads to itself is no error and no refusal.
func TestLinkLoop(t *testing.T) {
	project := newProject(t)
	for _, pair := range [][2]string{{"a.md", "b.md"}, {"b.md", "a.md"}, {"self.md", "self.md"}} {
		if err := os.Symlink(pair[1], filepath.Join(project, pair[0])); err != nil {
			t.Fatal(err)
		}
	}
	c := protect.New(project, nil)
	for _, path := range []string{"a.md", "self.md", "self.md/x"} {
		for _, tool := range fileTools {
			if reason := check(t, c, tool.name, input(t, tool.input(path, "x")), project); reason != "" {
				t.Errorf("%s %s: got %q, want no answer", tool.name, path, reason)
			}
		}
	}
}
