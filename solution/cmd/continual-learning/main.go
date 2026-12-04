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
//	hook      answer one Claude Code hook event, read from stdin
//	mcp       serve the plugin's tools to Claude Code on stdin and stdout
//	version   print the release version
//	help      print this help
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"

	"github.com/sunderee/claude-continual-learning/solution"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

const usage = `Usage: continual-learning <command>

Commands:
  hook      answer one Claude Code hook event, read from stdin
  mcp       serve the plugin's tools to Claude Code on stdin and stdout
  version   print the release version
  help      print this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Getenv))
}

// run carries out the command in args and returns the exit code: 0 when it
// worked, 1 when it failed, 2 when it was called wrongly. The hook command
// always returns 0.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch command, rest := args[0], args[1:]; command {
	case "hook":
		runHook(rest, stdin, stdout, stderr, getenv)
		return 0
	case "mcp":
		return runMCP(rest, stdin, stdout, stderr, getenv)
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

// runHook answers one hook event. A hook must never break a session, so it
// has no failure exit: every problem becomes one line in the project's
// errors.log, or on stderr when that cannot be written, and the event gets
// no answer. Claude Code shows a hook's stderr only in its debug log when
// the exit code is 0.
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) {
	log := newLog(stderr, getenv)
	if len(args) > 0 {
		log.Error("hook failed", "err", "hook takes no arguments")
		return
	}
	d := hook.Dispatcher{Handlers: handlers(), Log: log}
	d.Run(context.Background(), stdin, stdout)
}

// runMCP serves the plugin's tools until Claude Code closes stdin, and
// returns the exit code. Claude Code starts it once per session.
func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer, getenv func(string) string) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "continual-learning: mcp takes no arguments")
		return 2
	}
	log := newLog(stderr, getenv)
	server := tools.Server{Name: tools.PluginName, Version: solution.Version(), Tools: tools.Catalog(), Log: log}
	if err := server.Serve(context.Background(), stdin, stdout); err != nil {
		log.Error("tool server stopped", "err", err)
		return 1
	}
	return 0
}

// newLog returns the log of the roles Claude Code starts: the project's
// errors.log, or stderr when there is no project or the file cannot be
// written.
func newLog(stderr io.Writer, getenv func(string) string) *slog.Logger {
	logTo := stderr
	if project := getenv("CLAUDE_PROJECT_DIR"); project != "" {
		logTo = fallback{state.NewErrorLog(project), stderr}
	}
	return slog.New(slog.NewTextHandler(logTo, nil)).With("version", solution.Version())
}

// fallback writes to w, or to other when w fails.
type fallback struct{ w, other io.Writer }

func (f fallback) Write(p []byte) (int, error) {
	if n, err := f.w.Write(p); err == nil {
		return n, nil
	}
	return f.other.Write(p)
}
