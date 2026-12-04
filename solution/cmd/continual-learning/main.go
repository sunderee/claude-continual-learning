// Command continual-learning is the program behind the Claude Continual
// Learning plugin. Claude Code starts it through the plugin's launcher; the
// person can run it in a terminal.
//
// Usage:
//
//	continual-learning <command>
//
// The commands are:
//
//	version   print the release version
//	help      print this help
package main

import (
	"fmt"
	"io"
	"os"

	"github.com/sunderee/claude-continual-learning/solution"
)

const usage = `Usage: continual-learning <command>

Commands:
  version   print the release version
  help      print this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

// run carries out the command in args and returns the exit code: 0 when it
// worked, 1 when it failed, 2 when it was called wrongly.
func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch command, rest := args[0], args[1:]; command {
	case "version":
		if len(rest) > 0 {
			fmt.Fprintln(stderr, "continual-learning: version takes no arguments")
			return 2
		}
		if _, err := fmt.Fprintln(stdout, solution.Version()); err != nil {
			fmt.Fprintf(stderr, "continual-learning: %v\n", err)
			return 1
		}
		return 0
	case "help", "-h", "--help":
		if _, err := fmt.Fprint(stdout, usage); err != nil {
			fmt.Fprintf(stderr, "continual-learning: %v\n", err)
			return 1
		}
		return 0
	default:
		// %q keeps escape sequences and newlines in the name from reaching the terminal raw.
		fmt.Fprintf(stderr, "continual-learning: unknown command %q\n\n%s", command, usage)
		return 2
	}
}
