// Package solution is the root of the Go module behind the Claude Continual
// Learning plugin. It holds what the whole program takes from the plugin
// folder at build time: the release version.
package solution

import (
	_ "embed"
	"strings"
)

// versionFile is the VERSION file beside go.mod. The launcher reads the same
// file to know which release to fetch, so the two can never disagree.
//
//go:embed VERSION
var versionFile string

// Version returns the release this program was built from, such as "0.1.0".
func Version() string {
	return strings.TrimSpace(versionFile)
}
