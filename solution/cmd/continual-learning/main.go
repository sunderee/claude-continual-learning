// Command continual-learning is the program behind the Claude Continual
// Learning plugin. Claude Code starts it through the plugin's launcher; the
// person can run it in a terminal.
//
// Usage:
//
//	continual-learning <command>
//
// Claude Code runs these commands:
//
//	hook      answer one Claude Code hook event, read from stdin
//	mcp       serve the plugin's tools to Claude Code on stdin and stdout
//
// The person runs these, in a terminal, in the project's folder:
//
//	list                 list the learnings of LEARNINGS.md
//	show <id>            show one learning, as the ledger writes it
//	end <id> <reason>    end a learning, a blocked one too, for the reason given
//	unblock <id>         lift the block of a learning's guard: back to remind
//	doctor               check the ledger, the instruction files, git and the state folder
//	version              print the release version
//	help                 print this help
//
// Claude may run list, show, doctor and version, but not end or unblock:
// a hook refuses them, since they end a learning or lift a block.
package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"github.com/sunderee/claude-continual-learning/solution"
	"github.com/sunderee/claude-continual-learning/solution/internal/cli"
	"github.com/sunderee/claude-continual-learning/solution/internal/hook"
	"github.com/sunderee/claude-continual-learning/solution/internal/state"
	"github.com/sunderee/claude-continual-learning/solution/internal/tools"
)

const usage = `Usage: continual-learning <command>

Commands Claude Code runs:
  hook                 answer one Claude Code hook event, read from stdin
  mcp                  serve the plugin's tools to Claude Code on stdin and stdout

Commands for you, in the project's folder:
` + cli.Commands + `  version              print the release version
  help                 print this help
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr, os.Environ()))
}

// run carries out the command in args, with the environment environ as
// NAME=value, and returns the exit code: 0 when it worked, 1 when it
// failed, 2 when it was called wrongly. The hook command always returns 0.
func run(args []string, stdin io.Reader, stdout, stderr io.Writer, environ []string) int {
	if len(args) == 0 {
		fmt.Fprint(stderr, usage)
		return 2
	}
	switch command, rest := args[0], args[1:]; command {
	case "hook":
		runHook(rest, stdin, stdout, stderr, environ)
		return 0
	case "mcp":
		return runMCP(rest, stdin, stdout, stderr, environ)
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
	case "list", "show", "end", "unblock", "doctor":
		return runPerson(args, stdout, stderr, environ)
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

// runPerson carries out one of the person's commands, for the project
// that holds the working folder, and returns the exit code.
func runPerson(args []string, stdout, stderr io.Writer, environ []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(stderr, "continual-learning: %v\n", err)
		return 1
	}
	return cli.Run(context.Background(), args, dir, environ, stdout, stderr)
}

// runHook answers one hook event. A hook must never break a session, so it
// has no failure exit: every problem becomes one line in the project's
// errors.log, or on stderr when that cannot be written, and the event gets
// no answer. Claude Code shows a hook's stderr only in its debug log when
// the exit code is 0.
func runHook(args []string, stdin io.Reader, stdout, stderr io.Writer, environ []string) {
	log := newLog(stderr, environ)
	if len(args) > 0 {
		log.Error("hook failed", "err", "hook takes no arguments")
		return
	}
	d := hook.Dispatcher{Handlers: handlers(getenv(environ, "CLAUDE_PROJECT_DIR"), environ, log), Log: log}
	d.Run(context.Background(), stdin, stdout)
}

// runMCP serves the plugin's tools until Claude Code closes stdin, and
// returns the exit code. Claude Code starts it once per session.
func runMCP(args []string, stdin io.Reader, stdout, stderr io.Writer, environ []string) int {
	if len(args) > 0 {
		fmt.Fprintln(stderr, "continual-learning: mcp takes no arguments")
		return 2
	}
	log := newLog(stderr, environ)
	project := getenv(environ, "CLAUDE_PROJECT_DIR")
	server := tools.Server{Name: tools.PluginName, Version: solution.Version(), Tools: tools.ForProject(project, environ), Log: log}
	if err := server.Serve(context.Background(), stdin, stdout); err != nil {
		log.Error("tool server stopped", "err", err)
		return 1
	}
	return 0
}

// newLog returns the log of the roles Claude Code starts: the project's
// errors.log, or stderr when there is no project or the file cannot be
// written. Every record passes the secret check first, wherever it goes.
func newLog(stderr io.Writer, environ []string) *slog.Logger {
	errorLog := state.NewErrorLog(getenv(environ, "CLAUDE_PROJECT_DIR"), environ, stderr)
	return slog.New(slog.NewTextHandler(errorLog, nil)).With("version", solution.Version())
}

// getenv returns the value of the variable name in environ, or "".
func getenv(environ []string, name string) string {
	value := ""
	for _, kv := range environ {
		if v, ok := strings.CutPrefix(kv, name+"="); ok {
			value = v
		}
	}
	return value
}
