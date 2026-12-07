package tools

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution/internal/ledger"
)

// learnings carries out the tools that read and change a project's
// ledger. It holds no ledger between calls: each call reads the file as
// it is then, and the store changes it under its lock.
type learnings struct {
	project string
	environ []string
}

// errNoProject is the error of a tool whose server Claude Code started
// with no project folder.
var errNoProject = errors.New("the plugin's tool server has no project folder, since Claude Code named none, so there is no LEARNINGS.md to use")

// ForProject returns the plugin's tools in the order Claude sees them,
// with each built tool bound to the ledger of project, the absolute path
// of the project's root folder, or "" when Claude Code names none.
// environ, as NAME=value, is the environment the secret check and git
// take values from.
func ForProject(project string, environ []string) []Tool {
	l := &learnings{project: project, environ: environ}
	tools := slices.Clone(catalog)
	for i := range tools {
		switch tools[i].Name {
		case "remember":
			tools[i].Call = l.remember
		case "recall":
			tools[i].Call = l.recall
		case "end":
			tools[i].Call = l.end
		case "guard":
			tools[i].Call = l.guardTool
		case "audit":
			tools[i].Call = l.audit
		}
	}
	return tools
}

// store returns the store of the project's ledger.
func (l *learnings) store() (*ledger.Store, error) {
	switch {
	case l.project == "":
		return nil, errNoProject
	case !filepath.IsAbs(l.project):
		return nil, fmt.Errorf("the plugin's tool server was given the project folder %q, which is not an absolute path, so it uses no LEARNINGS.md", l.project)
	}
	s := ledger.NewStore(l.project, l.environ)
	s.KeepBlocks = true // no tool lifts a block
	return s, nil
}

// oneLine returns s with each run of white space, line and paragraph
// breaks included, made one space, and none at either end.
func oneLine(s string) string {
	return strings.Join(strings.Fields(s), " ")
}
